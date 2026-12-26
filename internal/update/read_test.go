package update

import (
	"context"
	"testing"

	"keepsake/internal/archive"
)

// Options.Read (v0.21.0, Settings, Avatars): an avatar folder it says no
// to is not listed or opened, and is read in full once it says yes, with
// nothing archived twice.
func TestReadOnlyChosenAvatars(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	runRead := func(read func(string) bool) Result {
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
	res := runRead(func(av string) bool { return av == "wren_holloway" })
	if res.Skipped != 1 || res.Files != 9 || len(res.Activity) != 1 || res.Activity[0].Avatar != "wren_holloway" {
		t.Fatalf("orla turned off: %+v", res)
	}
	for _, r := range loadMem(t, e.data).all {
		if r.Avatar == "orla_penhallow" {
			t.Fatal("a line of an avatar not read was archived")
		}
	}
	res = runRead(nil)
	if res.Skipped != 0 || res.Changed != 2 || res.LinesAdded == 0 {
		t.Fatalf("orla turned on again: %+v", res)
	}
	if again := runRead(nil); again.Changed != 0 || again.LinesAdded != 0 {
		t.Fatalf("a third run should find nothing new: %+v", again)
	}
}
