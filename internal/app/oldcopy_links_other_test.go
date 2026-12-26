//go:build !windows

package app

import (
	"os"
	"path/filepath"
	"testing"
)

// The OC9 shapes with symbolic links, on macOS and Linux (v0.23.7).
func TestOldCopySymlinks(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens every folder")
	}
	oldCopyLinkShapes(t, func(t *testing.T, target, at string) {
		t.Helper()
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}, func(t *testing.T) string {
		locked := filepath.Join(t.TempDir(), "locked")
		os.MkdirAll(filepath.Join(locked, "backup"), 0o755)
		os.Chmod(locked, 0)
		t.Cleanup(func() { os.Chmod(locked, 0o755) })
		return filepath.Join(locked, "backup")
	})
}
