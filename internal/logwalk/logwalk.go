// Package logwalk is the one walk into an avatar's (or an Aurora
// account's) subfolders (v0.22.1). Aurora keeps each account's chats in
// accounts\<key>\chat_logs\<grid>\, not in the account folder itself, so a
// folder read "deep" also has its chat logs read from the folders below
// it. Firestorm's folders are never read this way: they stay flat.
//
// The walk lists folders only and never opens a file. In every subfolder
// it keeps exactly the rules of the top: only plain files named like a
// chat log (parser.IsChatLog), never a hidden file or folder, never a
// viewer's own list or folder (parser.IsAvatarFolderName), and never a
// link or a Windows junction (neither is a directory to os.ReadDir: a
// link's type is a link, a junction's is irregular). It goes MaxDepth
// folders down at most and lists MaxFolders folders at most; past that it
// stops with ErrTooManyFolders and the caller reads none of it, so a
// wrongly chosen big folder can't hang Keepsake or be read part-way.
//
// Everything here is read-only.
package logwalk

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"keepsake/internal/parser"
)

const (
	// MaxDepth is how many folders below an avatar folder are read: the
	// avatar folder is depth 0, so account\chat_logs\<grid>\ (depth 2)
	// and one folder more are read, a folder at depth 4 is not.
	MaxDepth = 3
	// MaxFolders is how many folders one scan lists at most.
	MaxFolders = 500
)

// ErrTooManyFolders is a deep scan that met more than MaxFolders folders:
// counts only, in plain words, never a name or path.
var ErrTooManyFolders = fmt.Errorf("more than %d folders are inside it, so Keepsake read none of it. Choose the folder that holds the chat logs", MaxFolders)

// Budget counts the folders one scan has listed. A zero Budget is ready.
// One scan shares one Budget, so several avatar folders in one chat log
// folder can't list more than MaxFolders between them.
type Budget struct{ n int }

// Folders is how many folders the scan has listed so far.
func (b *Budget) Folders() int { return b.n }

// IsChat says whether a directory entry in a subfolder is a chat log: a
// plain file (not a link, junction or other special file) with a chat
// log's name. Hidden files are not (parser.IsChatLog).
func IsChat(e os.DirEntry) bool { return e.Type().IsRegular() && parser.IsChatLog(e.Name()) }

// isSub says whether a directory entry is a folder the walk goes into: a
// real folder (links and junctions are not), not hidden, not one of a
// viewer's own folders.
func isSub(e os.DirEntry) bool { return e.IsDir() && parser.IsAvatarFolderName(e.Name()) }

// Folder is one subfolder the walk listed.
type Folder struct {
	Dir     string        // its path on this computer
	Rel     string        // its path below the folder walked, parts joined with "/"
	Depth   int           // 1 for a folder directly inside
	Entries []os.DirEntry // its listing
}

// Walk calls fn for every folder below dir (not dir itself), to MaxDepth,
// in name order, folder before the folders inside it. entries is dir's
// own listing, already read. fn returns false to stop early. Walk returns
// ErrTooManyFolders when the budget runs out; folders that can't be
// listed are passed over.
func Walk(b *Budget, dir string, entries []os.DirEntry, fn func(Folder) bool) error {
	_, err := walk(b, dir, "", 0, entries, fn)
	return err
}

func walk(b *Budget, dir, rel string, depth int, entries []os.DirEntry, fn func(Folder) bool) (bool, error) {
	if depth >= MaxDepth {
		return true, nil
	}
	for _, e := range entries {
		if !isSub(e) {
			continue
		}
		b.n++
		if b.n > MaxFolders {
			return false, ErrTooManyFolders
		}
		p := filepath.Join(dir, e.Name())
		sub, err := os.ReadDir(p)
		if err != nil {
			continue
		}
		r := e.Name()
		if rel != "" {
			r = rel + "/" + e.Name()
		}
		if !fn(Folder{Dir: p, Rel: r, Depth: depth + 1, Entries: sub}) {
			return false, nil
		}
		more, err := walk(b, p, r, depth+1, sub, fn)
		if err != nil || !more {
			return more, err
		}
	}
	return true, nil
}

// Any says whether any folder below dir holds a chat log. It stops at the
// first one.
func Any(b *Budget, dir string, entries []os.DirEntry) (bool, error) {
	found := false
	err := Walk(b, dir, entries, func(f Folder) bool {
		for _, e := range f.Entries {
			if IsChat(e) {
				found = true
				return false
			}
		}
		return true
	})
	return found, err
}

// HoldsChatLogs says whether a folder's listing has Aurora's chat_logs
// folder in it: then the folder is one account's own folder, read as one
// avatar, and chat_logs is never an avatar by itself.
func HoldsChatLogs(entries []os.DirEntry) bool {
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), "chat_logs") {
			return true
		}
	}
	return false
}

// TooMany says whether err is a scan that met too many folders.
func TooMany(err error) bool { return errors.Is(err, ErrTooManyFolders) }
