package app

import (
	"os"
	"path/filepath"
	"sync"
)

// "Show me this folder" (v0.22.4): every place that lists a
// chat log folder (the viewer picker's steps, Find my chat logs myself,
// Settings, Chats and the bell's "Found a new chat folder") has a link
// that opens it in File Explorer or Finder, so people can check it is the
// right one, or see that it was moved.
//
// The page names a folder by its ref (folderRef), never by a path. A ref
// opens only a folder Keepsake itself knows: one it put on the page from
// a look (found by detection, or a folder the user chose and Keepsake
// read), or one in the settings (the chat log folders, the folders read
// or not read inside them, those read with their subfolders). Anything
// else is refused. Opening only: nothing is written, moved or deleted.

// maxShown caps the refs remembered from looks; past it the oldest look's
// refs go (the settings' folders are always known).
const maxShown = 4096

// shownFolders are the folders put on the page by a look, by ref.
type shownFolders struct {
	mu sync.Mutex
	m  map[string]string
}

var shown = &shownFolders{m: map[string]string{}}

// remember notes a folder put on the page and returns its ref.
func (s *shownFolders) remember(dir string) string {
	if dir == "" {
		return ""
	}
	dir = filepath.Clean(dir)
	ref := folderRef(dir)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.m) >= maxShown {
		s.m = map[string]string{}
	}
	s.m[ref] = dir
	return ref
}

func (s *shownFolders) get(ref string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.m[ref]
	return p, ok
}

// ChatFolder is the folder behind a "Show me this folder" ref, if
// Keepsake knows it; gone says it is not there now (moved or deleted).
func (a *App) ChatFolder(ref string) (path string, gone bool, ok bool) {
	if ref == "" {
		return "", false, false
	}
	cfg := a.Config()
	known := [][]string{cfg.LogRoots, cfg.Settings.LogFolders, cfg.Settings.LogFoldersOff, cfg.Settings.DeepLogRoots}
	for _, list := range known {
		for _, p := range list {
			if p != "" && folderRef(filepath.Clean(p)) == ref {
				path, ok = filepath.Clean(p), true
			}
		}
	}
	if !ok {
		path, ok = shown.get(ref)
	}
	if !ok {
		return "", false, false
	}
	info, err := os.Stat(path)
	return path, err != nil || !info.IsDir(), true
}
