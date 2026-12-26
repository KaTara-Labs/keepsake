package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/settings"
)

// oldCopyLinkShapes are the Windows test's four OC9 cases (v0.23.6 deleted a
// folder still in use, 4 times of 4, when the settings reached it through
// a junction), the fail-closed case and the last look right before the
// first delete. link makes a symbolic link on macOS and Linux and a
// junction on Windows; unreadable gives a folder in use that is there but
// cannot be looked at. Each case is refused and the old copy is left
// exactly as it was; once everything is put back, Clean up goes ahead,
// which shows the old copy was a good one all along.
func oldCopyLinkShapes(t *testing.T, link func(t *testing.T, target, at string), unreadable func(t *testing.T) string) {
	a, _ := openLive(t, "off")
	start := a.Config()
	old := filepath.Join(t.TempDir(), "oldcopy")
	if err := copyTree(start.DataDir, old); err != nil {
		t.Fatal(err)
	}
	moved := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	b, _ := json.Marshal(oldCopyMark{App: "Keepsake", ID: "oc9", MovedAt: moved})
	os.WriteFile(filepath.Join(old, OldCopyMarker), b, 0o644)
	a.switchTo(func(c *Config) {
		c.Settings.OldArchives = []settings.OldArchive{{ID: "oc9", Path: old, MovedAt: moved}}
	})
	keep := tree(t, old)
	links := t.TempDir()
	put := func() {
		a.switchTo(func(c *Config) {
			c.DataDir, c.Settings.DataDir = start.DataDir, start.Settings.DataDir
			c.Settings.BackupDir = ""
			c.LogRoots, c.Settings.LogRoots = start.LogRoots, start.Settings.LogRoots
		})
	}
	refused := func(name, want string) {
		t.Helper()
		vs := a.OldCopies()
		if len(vs) != 1 || vs[0].Can || !strings.Contains(vs[0].Why, want) {
			t.Errorf("%s: Settings offers Clean up or gives another reason: %+v", name, vs)
		}
		if err := a.StartCleanOldCopy("oc9", ConfirmWord); err == nil {
			r := waitJob(t, a)
			t.Errorf("%s: the job started: %+v", name, r)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		sameTree(t, name, keep, tree(t, old))
	}

	// OC9.live: the archive in use is a link to the old copy.
	live := filepath.Join(links, "live")
	link(t, old, live)
	a.switchTo(func(c *Config) { c.DataDir, c.Settings.DataDir = live, live })
	refused("OC9.live", "your archive now")
	put()
	// OC9.backup: the backup folder is a link to the old copy.
	backup := filepath.Join(links, "backup")
	link(t, old, backup)
	a.switchTo(func(c *Config) { c.Settings.BackupDir = backup })
	refused("OC9.backup", "backup folder")
	put()
	// OC9.through: the backup path goes through a link above the old copy.
	above := filepath.Join(links, "above")
	link(t, filepath.Dir(old), above)
	a.switchTo(func(c *Config) { c.Settings.BackupDir = filepath.Join(above, filepath.Base(old)) })
	refused("OC9.through", "backup folder")
	put()
	// OC9.logs: a chat log folder is a link to the old copy.
	logs := filepath.Join(links, "logs")
	link(t, old, logs)
	a.switchTo(func(c *Config) {
		c.LogRoots = append(append([]string(nil), start.LogRoots...), logs)
		c.Settings.LogRoots = append(append([]string(nil), start.Settings.LogRoots...), logs)
	})
	refused("OC9.logs", "chat log folder")
	put()
	// Fail closed: a folder in use that cannot be looked at.
	locked := unreadable(t)
	a.switchTo(func(c *Config) { c.Settings.BackupDir = locked })
	refused("a folder in use that cannot be looked at", "cannot tell whether that folder is still in use")
	put()

	// The last look right before the first delete: the backup folder is
	// not there while the old copy is checked, and becomes a link to it
	// just before deleting.
	late := filepath.Join(links, "late")
	a.switchTo(func(c *Config) { c.Settings.BackupDir = late })
	if vs := a.OldCopies(); len(vs) != 1 || !vs[0].Can {
		t.Fatalf("a backup folder not made yet must not stop Clean up: %+v", vs)
	}
	BeforeOldCopyDelete = func() { link(t, old, late) }
	err := a.StartCleanOldCopy("oc9", ConfirmWord)
	if err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	BeforeOldCopyDelete = nil
	if r.OK || !strings.Contains(r.Error, "backup folder") || r.Cleanup == nil || r.Cleanup.Deleted != 0 {
		t.Errorf("the last look before deleting: %+v %+v", r, r.Cleanup)
	}
	sameTree(t, "the last look before deleting", keep, tree(t, old))
	put()

	// All put back: it goes, and the archive in use stays.
	for _, l := range []string{live, backup, above, logs, late} {
		os.Remove(l)
	}
	if err := a.StartCleanOldCopy("oc9", ConfirmWord); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK || !r.Cleanup.Gone {
		t.Fatalf("with everything put back: %+v", r)
	}
	if _, err := os.Stat(start.DataDir); err != nil {
		t.Fatal("the archive in use must stay")
	}
}
