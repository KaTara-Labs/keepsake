//go:build !windows

package places

import (
	"os"
	"path/filepath"
	"testing"
)

func symlink(t *testing.T, target, at string) {
	t.Helper()
	if err := os.Symlink(target, at); err != nil {
		t.Fatal(err)
	}
}

func TestExamineSymlinks(t *testing.T) { linkShapes(t, symlink) }

// A folder under one that cannot be opened (chmod 000).
func TestExamineFailsClosed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens every folder")
	}
	locked := filepath.Join(t.TempDir(), "locked")
	os.MkdirAll(filepath.Join(locked, "backup"), 0o755)
	os.Chmod(locked, 0)
	defer os.Chmod(locked, 0o755)
	failClosed(t, filepath.Join(locked, "backup"))
}
