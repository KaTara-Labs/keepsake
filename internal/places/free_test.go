package places

import (
	"path/filepath"
	"testing"
)

func TestFree(t *testing.T) {
	dir := t.TempDir()
	if n, err := Free(dir); err != nil || n <= 0 {
		t.Errorf("%d bytes free (%v)", n, err)
	}
	if _, err := Free(filepath.Join(dir, "not there")); err == nil {
		t.Error("a folder that is not there has room")
	}
}
