//go:build !windows

package selftest

import (
	"os"
	"path/filepath"
)

// makeLink makes a symbolic link at at to target (v0.23.7's link steps).
func makeLink(target, at string) error { return os.Symlink(target, at) }

// unlookable is a folder that is there but cannot be looked at: one in a
// folder made unreadable with chmod 000. how is "" when the self-test runs
// as root, which opens every folder.
func unlookable(dir string) (path string, undo func(), how string, err error) {
	if os.Geteuid() == 0 {
		return "", func() {}, "", nil
	}
	locked := filepath.Join(dir, "locked")
	if err := os.MkdirAll(filepath.Join(locked, "backup"), 0o755); err != nil {
		return "", func() {}, "", err
	}
	os.Chmod(locked, 0)
	return filepath.Join(locked, "backup"), func() { os.Chmod(locked, 0o755) }, "inside a folder made unreadable (chmod 000)", nil
}
