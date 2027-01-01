// Package update brings new chat lines from the Firestorm log folders into
// this computer's notebook.
//
// It is built to be cheap to run on every launch: it lists the log folders,
// compares each file's size and time with what any computer has already
// archived, and opens only the files that changed. Changed files are read in
// full and every line is checked by fingerprint (the ones checked before all
// at once, see checked.go), so a truncated or
// duplicated log never loses or doubles a line; anything already archived is
// skipped, and only new lines (or new places an old line was seen) are
// written.
//
// Three rules keep half-finished or non-chat text out of the archive:
//
//   - Only real chat logs are read: files named the way Firestorm names chat
//     logs, in avatar folders, whose content is not one of Firestorm's own
//     XML or LLSD lists (see parser.IsChatLog and parser.LooksLikeChat).
//   - A file that changed in the last Grace is still being written. Its
//     unfinished last line and its last message (which may still gain
//     wrapped lines) wait for the next update, so a line is never archived
//     half written and then again when finished. A file that stays
//     unfinished is read in full once it has been quiet for Grace; if its
//     last line grows after that, the finished line is archived as well and
//     the search index shows only the finished one (see the index
//     package's versions).
//   - A file whose already archived part keeps changing (rewritten in place
//     on two updates in a row, which a chat log never is) adds no lines in
//     that part; see guardRewrites.
//
// No process detection and no file copies are needed: reading a file that
// is being appended to is safe, and these rules only look at the file.
//
// Automatic updates may leave a few new lines unwritten for a while (see
// Options.Hold), so live chat does not become one tiny chunk file every
// 30 seconds. A run that leaves its lines unwritten writes nothing at all
// to disk, not even the manifest, so the files it read still look changed
// and the next run reads them again: if Keepsake is killed meanwhile, the
// lines are still in Firestorm's log and are archived on the next update.
package update

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"keepsake/internal/archive"
	"keepsake/internal/logwalk"
	"keepsake/internal/parser"
	"keepsake/internal/textnorm"
)

// Known answers whether something is already in the archive. The search
// index implements it; tests use a map.
type Known interface {
	HasLine(fp string) (bool, error)
	HasSource(fp, avatar, file string, line int) (bool, error)
}

// Progress is reported while an update runs.
type Progress struct {
	Phase      string // "scanning" (listing folders) or "reading" (reading changed files)
	Done       int    // files handled so far; while scanning, files found so far
	Total      int    // files to read; 0 while scanning
	Bytes      int64  // size of the files read so far, for a fair percentage
	BytesTotal int64  // size of all the files to read
	File       string // file being read, as "avatar/file"
}

// Grace is how long after its last change a log file counts as still being
// written. Firestorm writes each message in one go, so a few seconds is
// plenty; the cost is that the newest message shows up to this much later.
// Tests elsewhere set it to 0 to read files they have just written.
var Grace = 10 * time.Second

// now is the clock, replaced in tests.
var now = time.Now

// Result summarises one update.
type Result struct {
	Files        int      // log files found
	Changed      int      // files that had to be opened
	LinesAdded   int      // new chat lines archived
	Chats        int      // chats those lines are in (v0.99.9)
	SourcesAdded int      // new places an archived line was seen
	Held         int      // files whose newest message was still being written; read again next time
	Problems     []string // files that could not be read this time
	Rewritten    []string // files whose archived part keeps changing; changed lines there were not archived
	Stopped      bool     // ctx was cancelled; the files left are read next time
	Pending      int      // new lines found but left for a later run to write (see Options.Hold); 0 when written
	Skipped      int      // avatar folders not read because Options.Read said no (v0.21.0)

	// ProblemFolders (v0.23.6) is how many of Problems, from the start of
	// the list, are folders rather than files: a chat log folder or an
	// avatar's folder that could not be listed. Those are all found while
	// listing, before any file is read, so they always come first.
	ProblemFolders int

	// UnknownLines counts the lines read that start like a timestamp but
	// are in a date or time style Keepsake does not know (v0.23.0, see
	// parser.UnknownStamps); UnknownFiles the files with many of them
	// (parser.ManyUnknown). Counts only: the lines are kept as written
	// either way.
	UnknownLines int
	UnknownFiles int

	// Where the time went (v1.2.4, for the debug report): listing the
	// folders, reading and parsing the changed files, and finding and
	// writing what is new. LinesRead are the messages in those files.
	LinesRead                        int
	ListTook, ParseTook, ArchiveTook time.Duration

	Activity []Activity // per avatar folder, from the folder listing
	// Unlisted are the avatars with a folder that could not be listed this
	// time, so what Activity says about them may not be all of it.
	Unlisted []string
}

// Activity is what an avatar folder's listing says about which chats
// Firestorm is saving. It comes from file names and times only.
type Activity struct {
	Avatar       string
	Dir          string    // the folder the newest IM log is in, on this computer
	IMs          int       // IM, group and conference logs
	NewestIM     time.Time // last change to any of them
	Nearby       int       // nearby (local) chat logs: chat.txt, or one per day with dates in the names
	NewestNearby time.Time
}

// Thresholds for NearbyMissing.
const (
	activeWithin = 14 * 24 * time.Hour // IMs this recent mean the avatar is in use
	nearbyBehind = 7 * 24 * time.Hour  // nearby chat this much older than the IMs looks switched off
)

// NearbyMissing reports whether the viewer looks as if it is not saving
// nearby (local) chat for an avatar: IM logs keep changing, but there is no
// nearby chat log, or it stopped changing long before the IMs did. Firestorm
// saves the two separately ("Save nearby chat transcript" is its own
// checkbox), so this is the usual sign that it is unticked. An avatar with
// no recent activity at all is left alone. Nearby chat is chat.txt or
// chat-YYYY-MM-DD.txt (parser.ClassifyFile), which is also how Aurora
// names it, so an Aurora account saving nearby chat is not flagged.
func NearbyMissing(a Activity, now time.Time) bool {
	if a.IMs == 0 || now.Sub(a.NewestIM) > activeWithin {
		return false
	}
	return a.Nearby == 0 || a.NewestIM.Sub(a.NewestNearby) > nearbyBehind
}

// ByAvatar puts each avatar's folders together (v1.2.1): one avatar can have
// chats in more than one place, such as the viewer's usual folder and one
// they were moved to, and nearby chat saved in any of them is saved. Dir is
// the folder with the newest IMs. The order is that of first appearance.
func ByAvatar(folders []Activity) []Activity {
	var out []Activity
	at := map[string]int{}
	for _, f := range folders {
		k := textnorm.Key(f.Avatar)
		i, ok := at[k]
		if !ok {
			at[k] = len(out)
			out = append(out, f)
			continue
		}
		a := &out[i]
		a.IMs += f.IMs
		a.Nearby += f.Nearby
		if f.NewestIM.After(a.NewestIM) {
			a.Avatar, a.NewestIM, a.Dir = f.Avatar, f.NewestIM, f.Dir
		}
		if f.NewestNearby.After(a.NewestNearby) {
			a.NewestNearby = f.NewestNearby
		}
	}
	return out
}

// Avatar is one avatar folder found in a source root.
type Avatar struct {
	Name string // folder name, accents composed
	Dir  string // absolute path on this computer
	// Deep: its chat logs are read from its subfolders too (v0.22.1,
	// package logwalk), as Aurora keeps them in chat_logs\<grid>\. Files
	// directly in the folder are read exactly as in a flat folder.
	Deep bool
}

// FindAvatars lists the avatar folders in a Firestorm log root. Firestorm
// keeps one folder per avatar; a folder is an avatar only if it holds at
// least one file named like a chat log. Firestorm's own folders ("logs" with
// the viewer's debug logs, "user_settings" and so on) and avatar-named
// folders holding only Firestorm's lists are skipped. If the root itself
// holds chat logs, the user picked a single avatar's folder, which then
// counts as the only avatar.
//
// It reads folder listings only, never file contents. It reads flat:
// FindAvatarsIn reads a folder deep.
func FindAvatars(root string) ([]Avatar, error) { return FindAvatarsIn(root, false) }

// FindAvatarsIn is FindAvatars, and with deep also finds avatar folders
// whose chat logs are only in their subfolders (v0.22.1: Aurora's
// accounts\<key>\chat_logs\<grid>\), and reads them deep. A folder holding
// Aurora's chat_logs folder, or named with a key, is one account's own
// folder: it is the only avatar. A deep scan that meets more than
// logwalk.MaxFolders folders answers logwalk.ErrTooManyFolders and finds
// nothing, never part of it.
func FindAvatarsIn(root string, deep bool) ([]Avatar, error) {
	avs, _, err := findAvatars(root, deep)
	return avs, err
}

// findAvatars is FindAvatarsIn, also giving the folders in root that look
// like an avatar's but could not be listed (v0.23.7), so a check for new
// chats can say so; FindAvatarsIn passes over them quietly, as before.
// "Look like an avatar's": named first_last, as viewers name an avatar's
// folder, or with an avatar's key, as Aurora does. Other folders that
// cannot be listed stay quiet, as they always have.
func findAvatars(root string, deep bool) ([]Avatar, []lockedFolder, error) {
	var locked []lockedFolder
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, err
	}
	base := filepath.Base(root)
	lone := []Avatar{{Name: textnorm.Compose(base), Dir: root, Deep: deep}}
	if parser.IsAvatarFolderName(base) && hasChatLogs(entries) {
		return lone, nil, nil
	}
	var b logwalk.Budget
	if deep && parser.IsAvatarFolderName(base) && (parser.IsAccountKey(base) || logwalk.HoldsChatLogs(entries)) {
		ok, err := logwalk.Any(&b, root, entries)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			return lone, nil, nil
		}
	}
	var out []Avatar
	for _, e := range entries {
		if !e.IsDir() || !parser.IsAvatarFolderName(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		sub, err := os.ReadDir(dir)
		if err != nil {
			if avatarShaped.MatchString(e.Name()) || parser.IsAccountKey(e.Name()) {
				locked = append(locked, lockedFolder{Avatar{Name: textnorm.Compose(e.Name()), Dir: dir, Deep: deep}, err})
			}
			continue
		}
		ok := hasChatLogs(sub)
		if !ok && deep {
			if ok, err = logwalk.Any(&b, dir, sub); err != nil {
				return nil, nil, err
			}
		}
		if ok {
			out = append(out, Avatar{Name: textnorm.Compose(e.Name()), Dir: dir, Deep: deep})
		}
	}
	return out, locked, nil
}

// lockedFolder is an avatar's folder that could not be listed, and why.
type lockedFolder struct {
	av  Avatar
	err error
}

// avatarShaped is the name viewers give an avatar's folder: first_last
// ("username_resident" for a name with no last name), in any case.
var avatarShaped = regexp.MustCompile(`(?i)^[a-z0-9][a-z0-9.-]*_[a-z0-9][a-z0-9.-]*$`)

func hasChatLogs(entries []os.DirEntry) bool {
	for _, e := range entries {
		if !e.IsDir() && parser.IsChatLog(e.Name()) {
			return true
		}
	}
	return false
}

// SelfNames guesses an avatar's own display names from its folder name:
// Firestorm names the folder "first_last", and the avatar's own lines are
// written as "First Last".
func SelfNames(folder string) []string {
	words := strings.FieldsFunc(folder, func(r rune) bool { return r == '_' || r == '.' || r == ' ' })
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return []string{strings.Join(words, " "), folder}
}

// sourceFile is one log file waiting to be checked.
type sourceFile struct {
	avatar   Avatar
	name     string    // on-disk name, for parser.ClassifyFile
	rel      string    // its path inside the avatar folder, parts joined with "/": the name for a file directly in it (v0.22.1)
	key      string    // archive.SourceKey, the same on every computer
	path     string    // full path on this computer
	mod      time.Time // last change, to full precision
	state    archive.FileState
	siblings map[string]bool
}

// Options change how RunWith writes. The zero value writes everything at
// once, as Run does.
type Options struct {
	// Hold, when set, is asked at the end of a run that found fewer than
	// HoldMax new records (lines plus new places an old line was seen)
	// whether to leave them unwritten for now. If it says yes, the run
	// writes nothing to disk and Result.Pending says how many new lines
	// were found. The next run finds them again, because nothing about
	// the files was recorded.
	Hold func(records int) bool

	// Read, when set, says whether an avatar folder is read at all
	// (v0.21.0: Settings, Avatars). A folder it says no to is not listed,
	// so none of its files is opened; Result.Skipped counts them. Nil
	// reads every avatar folder.
	Read func(avatar string) bool

	// Deep, when set, says whether a log root is read with its
	// subfolders (v0.22.1: Aurora's, and folders added with Find my chat
	// logs myself); see FindAvatarsIn. Nil reads every root flat.
	Deep func(root string) bool

	// Folder, when set, says whether the chat logs directly in a folder
	// of a deep avatar folder are read (v0.22.2: the folders the user
	// ticked, such as one grid's chat_logs folder; a new folder found
	// later waits until the user says). It is asked for the avatar folder
	// itself too, and never for a flat avatar folder. Nil reads them all.
	Folder func(av Avatar, dir string) bool
}

// HoldMax is how many new records a run may keep in memory while Hold
// could still leave them unwritten. A run that finds more writes them,
// as a run without Hold does; that also keeps memory small during a big
// first import.
const HoldMax = 2000

// Run updates the notebook from the given Firestorm log roots, writing
// every new line at once.
//
// Cancelling ctx stops it between files. Nothing is lost: everything read so
// far is saved, and the files not yet read still look changed, so the next
// update reads them.
func Run(ctx context.Context, roots []string, nb *archive.Notebook, ms *archive.Manifests, known Known, progress func(Progress)) (Result, error) {
	return RunWith(ctx, roots, nb, ms, known, progress, Options{})
}

// RunWith is Run with options; see Options.
func RunWith(ctx context.Context, roots []string, nb *archive.Notebook, ms *archive.Manifests, known Known, progress func(Progress), opts Options) (Result, error) {
	if progress == nil {
		progress = func(Progress) {}
	}
	var res Result

	// Phase 1: list files. Only directory metadata is read here.
	began := time.Now()
	var changed []sourceFile
	for _, root := range roots {
		avatars, locked, err := findAvatars(root, opts.Deep != nil && opts.Deep(root))
		if err != nil {
			res.Problems = append(res.Problems, fmt.Sprintf("%s: %v", root, err))
			continue
		}
		// An avatar's folder that could not be listed is a folder problem,
		// like a chat log folder (v0.23.7); not for an avatar turned off.
		for _, l := range locked {
			if opts.Read == nil || opts.Read(l.av.Name) {
				res.Problems = append(res.Problems, fmt.Sprintf("%s: %v", l.av.Dir, l.err))
				res.Unlisted = append(res.Unlisted, l.av.Name)
			}
		}
		for _, av := range avatars {
			if opts.Read != nil && !opts.Read(av.Name) {
				res.Skipped++
				continue
			}
			progress(Progress{Phase: "scanning", Done: res.Files, File: av.Name})
			var keep func(string) bool
			if opts.Folder != nil && av.Deep {
				av := av
				keep = func(dir string) bool { return opts.Folder(av, dir) }
			}
			files, err := listLogsIn(av, keep)
			if err != nil {
				res.Problems = append(res.Problems, fmt.Sprintf("%s: %v", av.Dir, err))
				res.Unlisted = append(res.Unlisted, av.Name)
				continue
			}
			res.Files += len(files)
			act := Activity{Avatar: av.Name}
			for _, f := range files {
				if !ms.Seen(f.key, f.state) {
					changed = append(changed, f)
				}
				switch parser.ClassifyFile(f.name, f.siblings).Type {
				case parser.TypeNearby:
					act.Nearby++
					if f.mod.After(act.NewestNearby) {
						act.NewestNearby = f.mod
					}
				default:
					act.IMs++
					if f.mod.After(act.NewestIM) {
						act.NewestIM, act.Dir = f.mod, filepath.Dir(f.path)
					}
				}
			}
			res.Activity = append(res.Activity, act)
		}
	}
	res.ProblemFolders = len(res.Problems)
	res.Changed = len(changed)
	res.ListTook = time.Since(began)
	var bytesTotal, bytesDone int64
	for _, f := range changed {
		bytesTotal += f.state.Size
	}

	// Phase 2: read changed files and archive what is new.
	var out sink
	var hw *heldWriter
	if opts.Hold == nil {
		w, err := nb.NewWriter()
		if err != nil {
			return res, err
		}
		out = w
	} else {
		hw = &heldWriter{nb: nb}
		out = hw
	}
	batch := newBatch()
	var done []sourceFile
	marks := map[string]archive.ReadMark{}
	chats := map[[3]string]bool{} // the chats that got new lines: avatar, type, name
	handled := 0
	for i, f := range changed {
		progress(Progress{Phase: "reading", Done: i, Total: len(changed), Bytes: bytesDone, BytesTotal: bytesTotal,
			File: f.avatar.Name + "/" + f.rel})
		if ctx.Err() != nil {
			res.Stopped = true
			break
		}
		bytesDone += f.state.Size
		handled++
		one := time.Now()
		r, err := importFile(f, out, known, batch, ms)
		res.ParseTook += r.parse
		res.ArchiveTook += time.Since(one) - r.parse
		res.LinesRead += r.lines
		res.LinesAdded += r.added
		if r.added > 0 {
			info := parser.ClassifyFile(f.name, f.siblings)
			chats[[3]string{textnorm.Key(f.avatar.Name), string(info.Type), textnorm.Key(info.Chat)}] = true
			res.Chats = len(chats)
		}
		res.SourcesAdded += r.sources
		res.UnknownLines += r.unknown
		if r.manyUnknown {
			res.UnknownFiles++
		}
		if err != nil {
			// Leave it out of the manifest so the next update tries again.
			res.Problems = append(res.Problems, fmt.Sprintf("%s/%s: %v", f.avatar.Name, f.rel, err))
			continue
		}
		if r.guarded > 0 {
			res.Rewritten = append(res.Rewritten, fmt.Sprintf("%s/%s: %d changed line(s) not archived", f.avatar.Name, f.rel, r.guarded))
		}
		if r.read {
			marks[archive.ReadKey(f.path)] = r.mark
		}
		if r.held {
			// Not recorded as done: the next update reads it again even if
			// it has not changed by then, and picks up what was held back.
			res.Held++
			continue
		}
		done = append(done, f)
	}
	progress(Progress{Phase: "reading", Done: handled, Total: len(changed), Bytes: bytesDone, BytesTotal: bytesTotal})
	if hw != nil && hw.w == nil && len(hw.recs) > 0 && opts.Hold(len(hw.recs)) {
		// Leave everything for a later run: no chunk, no manifest, no
		// read marks. Only memory held these records.
		res.Pending, res.LinesAdded, res.SourcesAdded, res.Chats = res.LinesAdded, 0, 0, 0
		return res, nil
	}
	began = time.Now()
	if hw != nil {
		if err := hw.spill(); err != nil {
			return res, err
		}
		out = hw.w
	}
	if w, ok := out.(*archive.Writer); ok && w != nil {
		if err := w.Close(); err != nil {
			return res, err
		}
	}

	// The manifest is saved only after the chunks are on disk; see Manifests.Save.
	for _, f := range done {
		ms.Record(f.key, f.state)
	}
	for k, m := range marks {
		ms.SetRead(k, m)
	}
	if len(done) > 0 || len(marks) > 0 {
		if err := ms.Save(nb.DataDir); err != nil {
			return res, err
		}
	}
	res.ArchiveTook += time.Since(began)
	return res, nil
}

// Look lists the log folders and says how many log files there are and how
// many of them changed: what RunWith does first, and all it does when there
// is nothing new. It reads no log and writes nothing (v1.2.4, for the debug
// report).
func Look(roots []string, ms *archive.Manifests, opts Options) (Result, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()                                   // stops RunWith before the first changed file
	opts.Hold = func(int) bool { return true } // and with nothing read, nothing is written
	return RunWith(ctx, roots, nil, ms, nil, nil, opts)
}

// Tally counts an avatar folder's chat log files and says when the newest
// of them last changed, for Settings, Avatars (v0.21.0). It reads the
// folder listing only, never a file.
func Tally(av Avatar) (files int, newest time.Time) {
	list, err := listLogs(av)
	if err != nil {
		return 0, time.Time{}
	}
	for _, f := range list {
		if f.mod.After(newest) {
			newest = f.mod
		}
	}
	return len(list), newest
}

// listLogs lists one avatar folder's log files with their size and time.
// A deep avatar's subfolders are listed too (v0.22.1): a file there is
// named in the archive by its path inside the avatar folder
// ("chat_logs/secondlife/Name-2026-12.txt"), so two folders' files of the
// same name stay apart, while a file directly in the folder keeps its own
// name, exactly as before. Sync copies are recognised among the files of
// their own folder only.
func listLogs(av Avatar) ([]sourceFile, error) { return listLogsIn(av, nil) }

// listLogsIn is listLogs reading only the folders keep says yes to (nil:
// every folder). The walk still lists every folder, so the folder cap and
// a folder's place in it do not depend on what is ticked.
func listLogsIn(av Avatar, keep func(dir string) bool) ([]sourceFile, error) {
	entries, err := os.ReadDir(av.Dir)
	if err != nil {
		return nil, err
	}
	var out []sourceFile
	if keep == nil || keep(av.Dir) {
		out = logFiles(av, av.Dir, "", entries, func(e os.DirEntry) bool { return !e.IsDir() && parser.IsChatLog(e.Name()) })
	}
	if av.Deep {
		var b logwalk.Budget
		err := logwalk.Walk(&b, av.Dir, entries, func(f logwalk.Folder) bool {
			if keep == nil || keep(f.Dir) {
				out = append(out, logFiles(av, f.Dir, f.Rel, f.Entries, logwalk.IsChat)...)
			}
			return true
		})
		if err != nil {
			return nil, err
		}
	}
	// Originals before their sync copies, so a line's first recorded source
	// is the original log and the copies are listed as duplicates of it.
	isCopy := func(f sourceFile) bool { return parser.ClassifyFile(f.name, f.siblings).Copy != "" }
	sort.SliceStable(out, func(i, j int) bool {
		if ci, cj := isCopy(out[i]), isCopy(out[j]); ci != cj {
			return cj
		}
		return out[i].rel < out[j].rel
	})
	return out, nil
}

// Place is one folder of an avatar folder that holds chat logs directly
// (v0.22.2): the avatar folder itself, or for a deep one a subfolder such
// as Aurora's chat_logs\<grid>. The user ticks places, not files.
type Place struct {
	Dir    string    // its path on this computer
	Rel    string    // its path inside the avatar folder, "/" between parts; "" for the avatar folder itself
	Files  int       // chat log files directly in it
	Newest time.Time // when the newest of them last changed
}

// Places lists an avatar folder's places, the avatar folder's own first,
// then by path. It reads folder listings only.
func Places(av Avatar) ([]Place, error) {
	files, err := listLogs(av)
	if err != nil {
		return nil, err
	}
	byDir := map[string]*Place{}
	var out []*Place
	for _, f := range files {
		dir := filepath.Dir(f.path)
		p := byDir[dir]
		if p == nil {
			rel := ""
			if i := strings.LastIndex(f.rel, "/"); i >= 0 {
				rel = f.rel[:i]
			}
			p = &Place{Dir: dir, Rel: rel}
			byDir[dir] = p
			out = append(out, p)
		}
		p.Files++
		if f.mod.After(p.Newest) {
			p.Newest = f.mod
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	places := make([]Place, len(out))
	for i, p := range out {
		places[i] = *p
	}
	return places, nil
}

// logFiles lists the chat log files in one folder of an avatar folder:
// dir is the folder, rel its path inside the avatar folder ("" for the
// avatar folder itself), entries its listing, and chat says which entries
// are read.
func logFiles(av Avatar, dir, rel string, entries []os.DirEntry, chat func(os.DirEntry) bool) []sourceFile {
	siblings := map[string]bool{}
	for _, e := range entries {
		siblings[textnorm.Key(e.Name())] = true
	}
	var out []sourceFile
	for _, e := range entries {
		if !chat(e) {
			continue
		}
		info, err := e.Info() // a directory lookup only; does not open the file
		if err != nil {
			continue
		}
		r := e.Name()
		if rel != "" {
			r = rel + "/" + e.Name()
		}
		out = append(out, sourceFile{
			avatar: av, name: e.Name(), rel: r, state: archive.StateOf(info), siblings: siblings,
			key:  archive.SourceKey(textnorm.Key(av.Name), textnorm.Key(r)),
			path: filepath.Join(dir, e.Name()), mod: info.ModTime(),
		})
	}
	return out
}

// sink takes the records a run writes: the notebook's writer, or a
// heldWriter in front of it.
type sink interface {
	Add(archive.Record) error
}

// heldWriter keeps a run's records in memory until it is clear they are to
// be written: when there are HoldMax of them, or at the end of the run if
// Options.Hold says not to wait. Until then nothing touches the disk.
type heldWriter struct {
	nb   *archive.Notebook
	w    *archive.Writer // set once the records are being written
	recs []archive.Record
}

func (h *heldWriter) Add(r archive.Record) error {
	if h.w != nil {
		return h.w.Add(r)
	}
	h.recs = append(h.recs, r)
	if len(h.recs) >= HoldMax {
		return h.spill()
	}
	return nil
}

// spill opens the notebook's writer and writes the records kept so far;
// later records go straight to the writer. With nothing kept and nothing
// open it does nothing, so a run without new lines opens no writer.
func (h *heldWriter) spill() error {
	if h.w != nil || len(h.recs) == 0 {
		return nil
	}
	w, err := h.nb.NewWriter()
	if err != nil {
		return err
	}
	h.w = w
	for _, r := range h.recs {
		if err := w.Add(r); err != nil {
			return err
		}
	}
	h.recs = nil
	return nil
}

// batch remembers what this run has already written, since the index only
// learns about it after the run.
type batch struct {
	lines   map[string]bool
	sources map[string]bool
}

func newBatch() *batch { return &batch{lines: map[string]bool{}, sources: map[string]bool{}} }

// fileResult is what importFile did with one file.
type fileResult struct {
	added, sources int
	held           bool // the newest message was held back; read the file again next time
	guarded        int  // new lines left out because the file's archived part keeps changing
	read           bool // the file is a chat log and mark says how far it was read
	mark           archive.ReadMark
	unknown        int           // lines in a timestamp style no shape reads (v0.23.0)
	manyUnknown    bool          // enough of them to tell the user
	lines          int           // messages in it
	parse          time.Duration // reading and parsing it
}

// importFile reads one log file and writes its new lines and new source
// references.
func importFile(f sourceFile, w sink, known Known, b *batch, ms *archive.Manifests) (fileResult, error) {
	var r fileResult
	start := time.Now()
	data, err := os.ReadFile(f.path)
	if err != nil {
		return r, err
	}
	if !parser.LooksLikeChat(data) {
		return r, nil // one of Firestorm's own lists with a chat-like name
	}
	info := parser.ClassifyFile(f.name, f.siblings)
	entries, end := readable(data, info, SelfNames(f.avatar.Name), recent(f.mod))
	r.held = end < len(data)
	r.lines, r.parse = len(entries), time.Since(start)
	var stamped int
	r.unknown, stamped = parser.UnknownStamps(entries)
	r.manyUnknown = parser.ManyUnknown(r.unknown, stamped)

	prev, hadPrev := ms.Read(archive.ReadKey(f.path))
	r.read = true
	r.mark = archive.ReadMark{Bytes: int64(end), Lines: countLines(data[:end]), Hash: archive.HashPrefix(data[:end])}
	if hadPrev && !(int64(len(data)) >= prev.Bytes && archive.HashPrefix(data[:prev.Bytes]) == prev.Hash) {
		r.mark.Rewr = prev.Rewr + 1
	}
	guard := guardRewrites(r.mark.Rewr)

	c, err := newChecker(known, f, info, entries)
	if err != nil {
		return r, err
	}
	for i, e := range entries {
		if i < c.skip {
			continue // found in the index on an earlier run
		}
		rec := archive.LineRecord(f.avatar.Name, f.rel, info, e)
		if c.found(i, rec) {
			continue
		}
		srcKey := rec.FP + "\x00" + rec.Avatar + "\x00" + textnorm.Key(rec.File) + "\x00" + fmt.Sprint(rec.Line)

		have := b.lines[rec.FP]
		if !have {
			if have, err = known.HasLine(rec.FP); err != nil {
				return r, err
			}
		}
		if !have {
			if guard && e.Line <= prev.Lines {
				r.guarded++
				continue
			}
			if err := w.Add(rec); err != nil {
				return r, err
			}
			b.lines[rec.FP], b.sources[srcKey] = true, true
			r.added++
			continue
		}

		// The line is archived already; note this file as another place it
		// appears, unless we already know.
		if b.sources[srcKey] {
			continue
		}
		seen, err := known.HasSource(rec.FP, rec.Avatar, rec.File, rec.Line)
		if err != nil {
			return r, err
		}
		b.sources[srcKey] = true
		if seen {
			c.add(i, rec)
			continue
		}
		if err := w.Add(archive.SourceRecord(rec.FP, rec.Avatar, rec.File, rec.Line)); err != nil {
			return r, err
		}
		r.sources++
	}
	return r, c.save()
}

// recent reports whether a file changed so lately that Firestorm may still
// be writing it. A time far in the future (a computer with a wrong clock)
// does not count, or that file would wait for ever.
func recent(mod time.Time) bool {
	d := now().Sub(mod)
	return d < Grace && d > -Grace
}

// readable parses the part of a log file that is safe to archive now and
// returns its entries and where that part ends. For a quiet file that is the
// whole file. For a file still being written it ends before the last line if
// that has no newline yet, and before the last message, whose wrapped lines
// may still be coming. The held part is read on a later update; parsing a
// file's first entries gives exactly the entries a full read gives them
// (see the parser tests), so nothing already archived changes.
func readable(data []byte, info parser.FileInfo, self []string, busy bool) ([]parser.Entry, int) {
	if !busy {
		return parser.Parse(data, info, self), len(data)
	}
	end := bytes.LastIndexByte(data, '\n') + 1
	entries := parser.Parse(data[:end], info, self)
	if n := len(entries); n > 0 {
		end -= len(entries[n-1].Raw)
		entries = entries[:n-1]
	}
	return entries, end
}

// guardRewrites decides, from how many updates in a row found a file's
// archived part changed, whether new lines in that part are left out. A chat
// log only ever grows at the end. The first change is still archived in
// full, because it may be a log the user cleared that then started again;
// from the second in a row on, the file is behaving like a list that is
// rewritten in place, and archiving its changed lines would add a new line
// on every update. Lines past the old end are always archived.
func guardRewrites(inARow int) bool { return inARow >= 2 }

// countLines counts the physical lines in b, a last line without a newline
// included.
func countLines(b []byte) int {
	n := bytes.Count(b, []byte{'\n'})
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n
}
