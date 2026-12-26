package app

import (
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Read problems you can't miss (v0.23.6, the eyes-on pass on the Windows
// release candidate): a check for new chats that could not read a file
// or a folder says so on the status line in the attention colour, with
// the reason in plain words and whether Keepsake tries again, and the
// line opens a small window with what, where and why. Until v0.23.5 it
// said only "1 file(s) could not be read yet", in small grey text, with
// the system's words in the hover text.
//
// The reason is worked out from the system's own message. Both Windows'
// messages and those of macOS and Linux are known, because the Mac port
// comes next. Keepsake never says a file is damaged here: it only knows
// it could not open it.

// The kinds of read problem, as ReadProblem.Kind.
const (
	ProblemDenied  = "denied"  // the system would not let Keepsake open it
	ProblemInUse   = "inuse"   // another program has it open right now
	ProblemGone    = "gone"    // not there: moved, renamed or its drive not connected
	ProblemSyncing = "syncing" // a cloud placeholder the sync service has not downloaded yet
	ProblemOther   = "other"   // anything else: the system's own words
	// ProblemNoSave (v0.23.9): Keepsake read the chat log but could not
	// write to its own archive folder (read-only, full, or not allowed).
	// Until then it was said as "1 file could not be read", about the
	// chat log, which was wrong. Its What is "archive".
	ProblemNoSave = "nosave"
)

// ReadProblem is one file or folder the last check for new chats could
// not read. Keepsake tries every one again at each check: a file that
// could not be read is never marked as read.
type ReadProblem struct {
	What   string `json:"what"`   // "file" or "folder"
	Where  string `json:"where"`  // the folder's path, or avatar/file for a chat log; the page hides archive keys
	Kind   string `json:"kind"`   // one of the Problem kinds
	Reason string `json:"reason"` // why, in plain words starting in lower case, ending with whether Keepsake tries again
	System string `json:"system"` // the system's own words, as they came
}

// readProblems turns an update's or an index sync's problem lines
// ("<where>: <system's words>") into ReadProblems. The first folders of
// them are folders, the rest files. archive is the archive folder when
// the lines come from archiving chat logs (an index sync's lines are
// reads of the archive itself, so they pass ""): a file's problem whose
// path is inside it is Keepsake failing to save there (v0.23.9).
func readProblems(lines []string, folders int, archive string) []ReadProblem {
	out := make([]ReadProblem, 0, len(lines))
	for i, l := range lines {
		what := "file"
		if i < folders {
			what = "folder"
		}
		where, system := splitProblem(l)
		kind := problemKind(system)
		if what == "file" && inArchive(l, archive, runtime.GOOS) {
			what, kind = "archive", ProblemNoSave
		}
		out = append(out, ReadProblem{What: what, Where: where, Kind: kind, Reason: problemReason(kind, system, runtime.GOOS, false), System: system})
	}
	return out
}

// inArchive says whether a problem line ("<where>: <op> <path>: <system's
// words>") names a path inside the archive folder: the part between the
// first and the last ": " holds it. Windows' paths are compared without
// case and with either slash.
func inArchive(line, archive, goos string) bool {
	if archive == "" {
		return false
	}
	first, last := strings.Index(line, ": "), strings.LastIndex(line, ": ")
	if first < 0 || last <= first {
		return false
	}
	mid, dir, sep := line[first+2:last], filepath.Clean(archive), "/"
	if goos == "windows" {
		mid, dir, sep = strings.ToLower(strings.ReplaceAll(mid, "/", `\`)), strings.ToLower(strings.ReplaceAll(dir, "/", `\`)), `\`
	}
	return strings.Contains(mid, strings.TrimRight(dir, `/\`)+sep)
}

// NoSaveWords is the plain sentence for Keepsake failing to write to its
// archive folder (v0.23.9), from the system's own words: "Keepsake could
// not save to its archive folder: Access is denied; it tries again at the
// next check". The system's last full stop is dropped. A refusal that may
// be another program's doing says so.
func NoSaveWords(system string) string {
	words := strings.TrimRight(strings.TrimSpace(system), ". ")
	if words == "" {
		words = "the system did not say why"
	}
	if k := problemKind(system); k == ProblemDenied || k == ProblemInUse {
		// It was tried several times (v0.99.14, see fsretry).
		return "Keepsake could not save to its archive folder: " + words + ". Another program, such as a sync service, may be holding the file; Keepsake tries again at the next check"
	}
	return "Keepsake could not save to its archive folder: " + words + "; it tries again at the next check"
}

// noSave is NoSaveWords for an error that stopped a check outright when
// it names a path inside the archive folder, else "".
func noSave(err error, archive string) string {
	if err == nil {
		return ""
	}
	line := "check: " + err.Error()
	if !inArchive(line, archive, runtime.GOOS) {
		return ""
	}
	_, system := splitProblem(line)
	return NoSaveWords(system)
}

// splitProblem splits "<where>: <op> <path>: <system's words>" into where
// and the system's words. A Windows path's drive ("C:\") has no space
// after its colon, so it is never taken for the split.
func splitProblem(line string) (where, system string) {
	first := strings.Index(line, ": ")
	if first < 0 {
		return "", strings.TrimSpace(line)
	}
	last := strings.LastIndex(line, ": ")
	return line[:first], strings.TrimSpace(line[last+2:])
}

// problemKind sorts the system's words into a kind. Syncing comes first,
// because a cloud file's own "access denied" is about the sync service,
// not about permissions.
func problemKind(system string) string {
	s := strings.ToLower(system)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	switch {
	// Windows' cloud files (OneDrive and the like: "The cloud file
	// provider is not running.", "The cloud operation was not
	// completed..."), and macOS's answer for an iCloud file that is not
	// downloaded yet.
	case has("cloud file", "cloud operation", "cloud provider", "cloud sync", "not in sync with the cloud", "resource deadlock avoided"):
		return ProblemSyncing
	// Windows: "being used by another process", "another process has
	// locked a portion of the file"; macOS and Linux: "resource busy",
	// "text file busy".
	case has("used by another process", "another process has locked", "sharing violation", "lock violation", "resource busy", "text file busy"):
		return ProblemInUse
	// Windows: "Access is denied."; macOS and Linux: "permission
	// denied", and macOS's privacy settings: "operation not permitted".
	case has("access is denied", "permission denied", "operation not permitted"):
		return ProblemDenied
	// Windows: "The system cannot find the file specified." and "... the
	// path specified.", a drive that is not connected ("The device is not
	// ready.", "The network path was not found."); macOS and Linux: "no
	// such file or directory".
	case has("cannot find the file", "cannot find the path", "no such file or directory", "device is not ready", "network path was not found", "network name is no longer available", "no such device"):
		return ProblemGone
	}
	return ProblemOther
}

// problemReason is the plain words for a kind, starting in lower case
// and ending with whether Keepsake tries again, for one problem or for
// several of the same kind (many). goos names the system ("windows",
// "darwin").
func problemReason(kind, system, goos string, many bool) string {
	it, they := "it", "it isn't"
	if many {
		it, they = "them", "they aren't"
	}
	switch kind {
	case ProblemDenied:
		return systemName(goos) + " won't let Keepsake open " + it + "; Keepsake tries again at each check"
	case ProblemInUse:
		return "another program is using " + it + " right now; Keepsake tries again at the next check"
	case ProblemGone:
		return they + " there any more (moved, renamed, or " + map[bool]string{false: "its drive isn't", true: "their drive isn't"}[many] + " connected); Keepsake tries again at each check"
	case ProblemSyncing:
		return "your sync service hasn't finished downloading " + it + " yet; Keepsake tries again at each check"
	case ProblemNoSave:
		return NoSaveWords(system)
	}
	words := strings.TrimRight(strings.TrimSpace(system), ".")
	if words == "" {
		words = "the system did not say why"
	}
	return words + "; Keepsake tries again at each check"
}

// unreadLine is the status line's part for the problems (v0.23.6): how
// many files and folders, with folder and file said right, and why, when
// they share one reason. The page puts a "!" before it and shows it in
// the attention colour; it is empty when there are none.
func unreadLine(ps []ReadProblem, goos string) string {
	// Not saving to the archive (v0.23.9) is said first, once, however many
	// files it hit; anything that could not be read follows.
	var rest []ReadProblem
	save := ""
	for _, p := range ps {
		if p.Kind == ProblemNoSave {
			if save == "" {
				save = NoSaveWords(p.System)
			}
			continue
		}
		rest = append(rest, p)
	}
	if save != "" {
		if len(rest) == 0 {
			return save
		}
		return save + ". Also " + readLine(rest, goos)
	}
	return readLine(ps, goos)
}

// readLine is unreadLine's words for problems that are all reads.
func readLine(ps []ReadProblem, goos string) string {
	if len(ps) == 0 {
		return ""
	}
	files, folders := 0, 0
	for _, p := range ps {
		if p.What == "folder" {
			folders++
		} else {
			files++
		}
	}
	count := func(n int, word string) string {
		if n == 1 {
			return "1 " + word
		}
		return strconv.Itoa(n) + " " + word + "s"
	}
	var what string
	switch {
	case files > 0 && folders > 0:
		what = count(files, "file") + " and " + count(folders, "folder")
	case folders > 0:
		what = count(folders, "folder")
	default:
		what = count(files, "file")
	}
	line := what + " could not be read"
	kind, system := ps[0].Kind, ps[0].System
	for _, p := range ps[1:] {
		if p.Kind != kind || (kind == ProblemOther && p.System != system) {
			return line + ", for different reasons; Keepsake tries again at each check"
		}
	}
	return line + ": " + problemReason(kind, system, goos, len(ps) > 1)
}

func systemName(goos string) string {
	switch goos {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	}
	return "Your computer"
}

// ExplainReadProblem is the same as the status line's words for one
// problem line ("<where>: <op> <path>: <system's words>") on the system
// named by goos, for the self-test's table (v0.23.6).
func ExplainReadProblem(line, goos string) ReadProblem {
	where, system := splitProblem(line)
	kind := problemKind(system)
	return ReadProblem{What: "file", Where: where, Kind: kind, Reason: problemReason(kind, system, goos, false), System: system}
}
