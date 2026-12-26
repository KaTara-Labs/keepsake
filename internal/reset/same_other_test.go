//go:build !windows

package reset

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v0.23.7: a protected folder reached through a symbolic link is still
// seen, though its path does not look like the archive's: the backup
// folder named through a link to the notebook, and a chat log folder
// named through a link to the notebooks folder. Both are refused and
// nothing changes.
func TestRefusesProtectedThroughLinks(t *testing.T) {
	for _, c := range []struct {
		name, want string
		target     func(wd world) string
		which      int
	}{
		{"backup folder is a link to the notebook", "backup folder", func(wd world) string { return filepath.Join(wd.data, "notebooks", me) }, 1},
		{"chat logs are a link to the notebooks folder", "chat log folder", func(wd world) string { return filepath.Join(wd.data, "notebooks") }, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			wd := newWorld(t)
			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(c.target(wd), link); err != nil {
				t.Fatal(err)
			}
			wd.w.Protected[c.which].Path = link
			before := hashes(t, wd.root)
			p, err := Make(Everything, wd.w)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(p.Refused, c.want) || !strings.Contains(p.Refused, "link or junction") || !strings.Contains(p.Refused, "nothing was deleted") {
				t.Fatalf("refusal %q", p.Refused)
			}
			if _, err := Run(context.Background(), p, nil); err == nil {
				t.Error("a refused plan ran")
			}
			if !equal(before, hashes(t, wd.root)) {
				t.Error("files changed after a refusal")
			}
		})
	}
}
