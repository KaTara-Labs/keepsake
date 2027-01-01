package update

import (
	"os"
	"time"

	"keepsake/internal/parser"
)

// LogFile is one chat log file in an avatar folder, listed the way an
// update lists them (v0.20.0, for Import chats, which reads another
// folder with exactly the reader's rules).
type LogFile struct {
	Avatar Avatar
	Name   string // on-disk name
	Rel    string // its path inside the avatar folder, "/" between parts: the name for a file directly in it (v0.22.1); the archive's file name
	Path   string
	Size   int64
	Mod    time.Time

	f sourceFile
}

// ListLogs lists one avatar folder's chat log files, originals before
// their sync copies, as an update does. It reads the folder listing only.
func ListLogs(av Avatar) ([]LogFile, error) {
	files, err := listLogs(av)
	if err != nil {
		return nil, err
	}
	out := make([]LogFile, len(files))
	for i, f := range files {
		out[i] = LogFile{Avatar: f.avatar, Name: f.name, Rel: f.rel, Path: f.path, Size: f.state.Size, Mod: f.mod, f: f}
	}
	return out, nil
}

// Info is what the file's name says about its chat.
func (lf LogFile) Info() parser.FileInfo { return parser.ClassifyFile(lf.f.name, lf.f.siblings) }

// ReadLog reads one log file with the reader's rules and returns what an
// update would archive from it: the file's chat name and type, and its
// entries (a file still being written leaves out its newest message, for
// the next read). chat is false for one of Firestorm's own lists with a
// chat-like name, which is never archived. The file is only read.
func ReadLog(lf LogFile) (info parser.FileInfo, entries []parser.Entry, chat bool, err error) {
	data, err := os.ReadFile(lf.f.path)
	if err != nil {
		return info, nil, false, err
	}
	if !parser.LooksLikeChat(data) {
		return info, nil, false, nil
	}
	info = parser.ClassifyFile(lf.f.name, lf.f.siblings)
	entries, _ = readable(data, info, SelfNames(lf.f.avatar.Name), recent(lf.f.mod))
	return info, entries, true, nil
}
