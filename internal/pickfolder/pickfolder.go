// Package pickfolder opens the operating system's own "choose a folder"
// window: File Explorer's folder picker on Windows, the standard Choose
// Folder window on a Mac.
//
// The page runs in a browser, and a browser's own file dialogs never tell a
// page the full path of what was chosen, so the dialog has to be opened by
// the program itself, which then hands the chosen path back to the page.
// Only the path the user picked leaves this package; nothing is read from
// or written to the folder.
package pickfolder

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	// ErrCancelled means the user closed the window without choosing.
	ErrCancelled = errors.New("no folder was chosen")
	// ErrUnavailable means the system window could not be opened here; the
	// page then offers its own folder list instead.
	ErrUnavailable = errors.New("the system folder window could not be opened")
	// ErrBusy means a folder window is already open.
	ErrBusy = errors.New("a folder window is already open. Choose a folder there, or close it, first")
)

// one keeps it to one window at a time: a second click while the window is
// open (perhaps hidden behind the browser) must not stack another on top.
var one sync.Mutex

// native opens the system window and returns the chosen path. It is set
// per operating system and replaced in tests.
var native = openNative

// Pick opens the system folder window with a title, starting in start (or
// the nearest folder above it that exists), and returns the folder chosen.
// It blocks until the window closes.
func Pick(title, start string) (string, error) {
	if !one.TryLock() {
		return "", ErrBusy
	}
	defer one.Unlock()
	path, err := native(title, StartFolder(start))
	if err != nil {
		return "", err
	}
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", ErrUnavailable
	}
	return filepath.Clean(path), nil
}

// StartFolder returns the folder the window should open in: start itself
// if it is a folder, or else the nearest folder above it that exists, so a
// path the user half typed still opens somewhere useful. It returns "" when
// there is nothing to start from, and the window opens in its usual place.
func StartFolder(start string) string {
	p := strings.TrimSpace(start)
	if p == "" || !filepath.IsAbs(p) {
		return ""
	}
	for p = filepath.Clean(p); ; {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return p
		}
		up := filepath.Dir(p)
		if up == p {
			return ""
		}
		p = up
	}
}
