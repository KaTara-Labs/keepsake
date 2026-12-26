//go:build !windows

package places

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// idOf is the folder's device and file number, following links, as
// os.SameFile compares them.
func idOf(p string) (fileID, error) {
	info, err := os.Stat(p)
	if err != nil {
		return fileID{}, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, errors.New("this system does not say which folder it is")
	}
	return fileID{dev: uint64(st.Dev), ino: uint64(st.Ino)}, nil
}

// realOf is the path with every link in it followed.
func realOf(p string) (string, error) { return filepath.EvalSymlinks(p) }

// notReady: macOS and Linux say a missing disc is not there.
func notReady(error) bool { return false }
