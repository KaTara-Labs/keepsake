package app

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/importer"
	"keepsake/internal/logwalk"
	"keepsake/internal/parser"
	"keepsake/internal/places"
	"keepsake/internal/query"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
	"keepsake/internal/viewers"
)

// Find my chat logs myself (v0.21.2): for a viewer Keepsake doesn't look
// for by itself (another third-party viewer that writes plain-text logs),
// or a moved folder. The user picks a folder; Keepsake first only reads
// it and says what it found, with a plain verdict, and nothing is added
// until the user confirms. Confirming adds it as a chat log folder,
// exactly as Settings, Chats, Add folder does, so its avatar folders
// follow the usual avatar rules. The folder is never written to.
//
// The preview uses Import chats' scan (importer.Preview): the very reader
// an update uses, so its counts are the lines an update would read.
//
// A lone avatar folder (chat files directly inside the folder picked) is
// treated as update.FindAvatars treats it: as the only avatar, named with
// the folder's own name. The preview says so.
//
// Since v0.22.1 a folder found this way is read with its subfolders, to
// logwalk.MaxDepth below each avatar folder (Aurora keeps an account's
// chats in chat_logs\<grid>\), and added so (Settings.DeepLogRoots). A
// folder that is a chat log folder already is previewed as it is read.
//
// Log lines say counts only.

// FolderSkipped counts what the preview found and does not read, and why.
type FolderSkipped struct {
	NotText    int `json:"notText"`    // files that are not .txt
	Lists      int `json:"lists"`      // a viewer's own lists: conversation.log, teleport_history.txt…
	Hidden     int `json:"hidden"`     // hidden files (their names start with a dot)
	NotChat    int `json:"notChat"`    // .txt files holding settings or lists (XML, LLSD), not chat lines
	Unreadable int `json:"unreadable"` // files that could not be read
	Folders    int `json:"folders"`    // folders with no chat files in them
}

// Total is how many files were skipped.
func (s FolderSkipped) Total() int { return s.NotText + s.Lists + s.Hidden + s.NotChat + s.Unreadable }

// FolderPreview is what Find my chat logs myself shows before anything is
// added.
type FolderPreview struct {
	Path string `json:"path"`
	// Looks: "Looks like chat logs". Otherwise Reason says why not, in
	// plain words, to follow "This doesn't look like chat logs: ".
	Looks  bool   `json:"looks"`
	Reason string `json:"reason,omitempty"`
	// Lone: the folder picked holds chat files itself, so it is read as
	// one avatar, named LoneName (the folder's name, or an account's
	// label).
	Lone     bool             `json:"lone"`
	LoneName string           `json:"loneName,omitempty"`
	Avatars  []viewers.Avatar `json:"avatars"` // the avatar folders, with their chat files
	Files    int              `json:"files"`   // chat files that read as chats
	Lines    int              `json:"lines"`
	Stamped  int              `json:"stamped"` // lines that start with a [time]
	First    string           `json:"first,omitempty"`
	Last     string           `json:"last,omitempty"`
	New      int              `json:"new"`  // lines not in the archive yet
	Have     int              `json:"have"` // lines already in it
	About    bool             `json:"about"`
	Skipped  FolderSkipped    `json:"skipped"`
	Skips    int              `json:"skips"` // Skipped.Total()
	// Already: this folder is a chat log folder already, or is inside one
	// or holds one. AlreadyHow says which (v0.99.3): "same", "inside" or
	// "holds". The first two have nothing more to add; the last can't be
	// added as it is.
	Already    bool   `json:"already"`
	AlreadyHow string `json:"alreadyHow,omitempty"`
	Building   bool   `json:"building,omitempty"`
	// Ref is the folder by ref, for Show me this folder (v0.22.4).
	Ref string `json:"ref"`
}

// PreviewLogFolder reads a folder picked with Find my chat logs myself and
// says what it holds. It writes nothing anywhere. report, when given, hears
// how many files are read (WatchLook).
func (a *App) PreviewLogFolder(ctx context.Context, path string, report func(importer.Progress)) (FolderPreview, error) {
	cfg := a.Config()
	path, err := importer.CheckPath(path, cfg.DataDir)
	if err != nil {
		return FolderPreview{}, err
	}
	// Never one of Keepsake's own folders (v0.22.2).
	if path, err = a.checkChatFolder(path); err != nil {
		return FolderPreview{}, err
	}
	start := time.Now()
	out := FolderPreview{Path: path, Avatars: []viewers.Avatar{}, Ref: shown.remember(path)}
	a.mu.Lock()
	out.Building = a.building
	firstSetup := a.welcomeFresh
	a.mu.Unlock()
	// A first setup's usual folder is only a guess until the guide's Start,
	// so it is not "already added" there (v0.99.3).
	added := cfg.LogRoots
	if firstSetup && !cfg.Settings.LogRootsChosen && cfg.Locked["logs"] == "" {
		added = nil
	}
	for _, r := range added {
		switch {
		case same(r, path):
			out.AlreadyHow = "same"
		case places.Inside(path, r) && out.AlreadyHow != "same":
			out.AlreadyHow = "inside"
		case places.Inside(r, path) && out.AlreadyHow == "":
			out.AlreadyHow = "holds"
		}
	}
	out.Already = out.AlreadyHow != ""

	entries, err := os.ReadDir(path)
	if err != nil {
		return FolderPreview{}, errors.New("that folder can't be read")
	}
	deep := out.AlreadyHow != "same" || cfg.deep(path)
	avs, err := update.FindAvatarsIn(path, deep)
	if logwalk.TooMany(err) {
		return FolderPreview{}, errTooMany
	}
	if err != nil {
		return FolderPreview{}, errors.New("that folder can't be read")
	}
	l := a.labeler()
	aurora := isAuroraRoot(path)
	out.Lone = len(avs) == 1 && sameFolder(avs[0].Dir, path)
	skipFiles := func(es []os.DirEntry) {
		for _, e := range es {
			if e.IsDir() || !e.Type().IsRegular() {
				continue
			}
			name := e.Name()
			switch {
			case strings.HasPrefix(name, "."):
				out.Skipped.Hidden++
			case !strings.EqualFold(filepath.Ext(name), ".txt") && !parser.IsViewerList(name):
				out.Skipped.NotText++
			case parser.IsViewerList(name):
				out.Skipped.Lists++
			}
		}
	}
	// skipBelow counts what is skipped in a deep avatar folder's
	// subfolders, the ones a read goes into.
	skipBelow := func(dir string, es []os.DirEntry) {
		if deep {
			var b logwalk.Budget
			logwalk.Walk(&b, dir, es, func(f logwalk.Folder) bool { skipFiles(f.Entries); return true })
		}
	}
	if out.Lone {
		skipFiles(entries)
		skipBelow(path, entries)
	} else {
		skipFiles(entries) // loose files beside the avatar folders are not read
		read := map[string]bool{}
		for _, av := range avs {
			read[textnorm.Key(filepath.Base(av.Dir))] = true
			if sub, err := os.ReadDir(av.Dir); err == nil {
				skipFiles(sub)
				skipBelow(av.Dir, sub)
			}
		}
		for _, e := range entries {
			if e.IsDir() && !read[textnorm.Key(e.Name())] {
				out.Skipped.Folders++
				// Their files say why, one level down only.
				if !strings.HasPrefix(e.Name(), ".") {
					if sub, err := os.ReadDir(filepath.Join(path, e.Name())); err == nil {
						skipFiles(sub)
					}
				}
			}
		}
	}
	for _, av := range avs {
		n, newest := update.Tally(av)
		v := l.avatar(av.Name, aurora)
		v.Files, v.Newest = n, newest
		out.Avatars = append(out.Avatars, v)
	}
	if out.Lone {
		out.LoneName = out.Avatars[0].Name
	}

	c, err := importer.Preview(ctx, path, deep, a.Index(), report)
	if logwalk.TooMany(err) {
		return FolderPreview{}, errTooMany
	}
	if err != nil && !errors.Is(err, importer.ErrNoChats) {
		return FolderPreview{}, err
	}
	out.Files, out.Lines, out.Stamped, out.First, out.Last = c.Files, c.Lines, c.Stamped, c.First, c.Last
	out.New, out.Have, out.About = c.New, c.Have, c.About() || out.Building
	out.Skipped.NotChat, out.Skipped.Unreadable = c.NotChat, c.Unreadable
	out.Skips = out.Skipped.Total()
	out.Looks, out.Reason = verdict(out, len(entries))
	// Counts only: never a name, a key or a path.
	log.Printf("find logs preview: %d avatar folders, %d chat files, %d lines, %d new, %d files skipped, %d folders skipped, looks like chat logs %v, %d ms",
		len(out.Avatars), out.Files, out.Lines, out.New, out.Skips, out.Skipped.Folders, out.Looks, time.Since(start).Milliseconds())
	return out, nil
}

// verdict says whether a folder looks like chat logs and, if not, why, in
// plain words.
func verdict(p FolderPreview, entries int) (bool, string) {
	s := p.Skipped
	switch {
	case p.Files > 0 && p.Stamped > 0:
		return true, ""
	case entries == 0:
		return false, "the folder is empty."
	case p.Files > 0:
		return false, "none of its lines starts with a time in square brackets, such as [2026/11/14 20:42]."
	case s.NotChat > 0:
		return false, "its .txt files hold a viewer's settings or lists, not chat lines."
	case s.Unreadable > 0:
		return false, "its files could not be read."
	case s.Lists > 0 && s.NotText == 0:
		return false, "its only .txt files are a viewer's own lists (such as teleport_history.txt), not chats."
	case s.NotText > 0 || s.Hidden > 0 || s.Lists > 0:
		return false, "none of its files is a plain-text (.txt) chat log. If your viewer saves logs in another format (a database, web pages or JSON), Keepsake can't read them yet."
	default:
		return false, "there are no chat files in it, or in the folders inside it. Choose the folder that holds one folder per avatar, or one avatar's own folder."
	}
}

// errTooMany is a deep look (v0.22.1) that met more folders than
// logwalk.MaxFolders: counts only, plain words, nothing read part-way.
var errTooMany = &query.Error{Msg: "That folder is too big to look through: " + logwalk.ErrTooManyFolders.Error() + "."}

// sameFolder says whether two paths are the same folder.
func sameFolder(a, b string) bool { return same(filepath.Clean(a), filepath.Clean(b)) }
