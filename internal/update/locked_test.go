//go:build !windows

package update

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/archive"
)

// v0.23.7 (the Windows test's RP4): an avatar's folder that cannot be listed,
// inside a chat log folder that can, is a folder problem: it is in
// Problems, counted in ProblemFolders, and the other avatars are read as
// usual. A locked folder not named like an avatar's stays quiet, as
// before, and so does an avatar turned off in Settings, Avatars.
func TestLockedAvatarFolderReported(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens every folder")
	}
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	odd := filepath.Join(e.logs, "Viewer Cache")
	os.MkdirAll(odd, 0o755)
	orla := filepath.Join(e.logs, "orla_penhallow")
	for _, d := range []string{orla, odd} {
		os.Chmod(d, 0)
		defer os.Chmod(d, 0o755)
	}
	run := func(read func(string) bool) Result {
		t.Helper()
		nb, err := archive.OpenNotebook(e.data, e.computer)
		if err != nil {
			t.Fatal(err)
		}
		ms, err := archive.LoadManifests(e.data, e.computer, e.computer)
		if err != nil {
			t.Fatal(err)
		}
		res, err := RunWith(context.Background(), []string{e.logs}, nb, ms, loadMem(t, e.data), nil, Options{Read: read})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := run(nil)
	if len(res.Problems) != 1 || res.ProblemFolders != 1 || !strings.HasPrefix(res.Problems[0], orla+": ") ||
		!strings.Contains(res.Problems[0], "permission denied") || len(res.Activity) != 1 || res.Activity[0].Avatar != "wren_holloway" {
		t.Fatalf("a locked avatar folder: %+v", res)
	}
	if res := run(func(av string) bool { return av != "orla_penhallow" }); len(res.Problems) != 0 {
		t.Fatalf("an avatar turned off is not a problem: %v", res.Problems)
	}
	// The other callers (the picker, Settings, the welcome) pass over it.
	if avs, err := FindAvatarsIn(e.logs, false); err != nil || len(avs) != 1 {
		t.Fatalf("FindAvatarsIn: %v %+v", err, avs)
	}
}

// The names that count as an avatar's folder.
func TestAvatarShaped(t *testing.T) {
	for name, want := range map[string]bool{
		"wren_holloway": true, "tobin_ash": true, "katara_resident": true, "x.y_resident": true, "Wren_Holloway": true,
		"Viewer Cache": false, "logs": false, "cache": false, "_x": false, "x_": false, "a_b_c": false,
	} {
		if avatarShaped.MatchString(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}
