package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/importer"
	"keepsake/internal/runfrom"
	"keepsake/internal/settings"
)

// The box about the Downloads folder shows what the start found, can be
// hidden for the run only, and never shows an answer that isn't one.
func TestRunFromBox(t *testing.T) {
	dir := t.TempDir()
	open := func(from string) *App {
		a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
			ViewerBases: []string{filepath.Join(dir, "none")}, RunFrom: from})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	for _, from := range []string{runfrom.Downloads, runfrom.Temp} {
		a := open(from)
		if st, _ := a.Status(); st.RunFrom != from {
			t.Fatalf("status says %q, want %q", st.RunFrom, from)
		}
		if a.HideNotice("something") || !a.HideNotice(HideRunFrom) {
			t.Fatal("hide: a wrong name taken, or the right one refused")
		}
		if st, _ := a.Status(); st.RunFrom != "" {
			t.Fatalf("still %q after Hide for now", st.RunFrom)
		}
		a.Close()
	}
	a := open(runfrom.Downloads) // the next start
	if st, _ := a.Status(); st.RunFrom != runfrom.Downloads {
		t.Fatal("not back at the next start")
	}
	a.Close()
	a = open("elsewhere")
	defer a.Close()
	if st, _ := a.Status(); st.RunFrom != "" {
		t.Fatalf("an unknown answer shown: %q", st.RunFrom)
	}
}

// The first copy is told as such from its start to OK, and only the first.
func TestFirstCopy(t *testing.T) {
	_, base, a := freshSetup(t, map[string]string{"wren_holloway": "lantern"})
	if st, _ := a.Status(); st.FirstCopy != "" {
		t.Fatalf("before Start: %q", st.FirstCopy)
	}
	a.PickerViewers(true)
	step, err := a.PickerLook(PickFirestorm, "")
	if err != nil || len(step.Rows) != 1 {
		t.Fatal(err, len(step.Rows))
	}
	if _, err := a.FinishSetup(SetupChoices{Picks: []PickChoice{{Viewer: PickFirestorm, Ticked: []string{step.Rows[0].Ref}}}}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	st, _ := a.Status()
	if st.FirstCopy != firstCopyDone || st.Stats.Lines == 0 {
		t.Fatalf("after the first copy: %q, %d lines", st.FirstCopy, st.Stats.Lines)
	}
	a.HideNotice(HideFirstCopy)
	// More chat later is an ordinary check.
	avatarLogs(t, filepath.Join(base, "Firestorm_x64"), map[string]string{"orla_penhallow": "teapot"})
	a.StartUpdate(true)
	wait(t, a)
	if st, _ := a.Status(); st.FirstCopy != "" {
		t.Fatalf("a later check says %q", st.FirstCopy)
	}
}

func TestFirstCopyEnds(t *testing.T) {
	a := &App{}
	a.cfg.LogRoots = []string{"x"}
	a.firstCopyStarts(true)
	if a.firstCopy != "" {
		t.Fatal("an archive in use is not a first copy")
	}
	for _, c := range []struct {
		sum  Summary
		want string
	}{
		{Summary{LinesAdded: 3}, firstCopyDone},
		{Summary{}, ""},
		{Summary{Stopped: true, LinesAdded: 3}, firstCopyStopped},
		{Summary{Error: "disk full"}, firstCopyStopped},
	} {
		a.firstCopy = ""
		a.firstCopyStarts(false)
		if a.firstCopy != firstCopyRunning {
			t.Fatal("not running")
		}
		a.firstCopyEnds(c.sum)
		if a.firstCopy != c.want {
			t.Errorf("%+v: %q, want %q", c.sum, a.firstCopy, c.want)
		}
	}
	// Stopped half way: what is there already does not make it an
	// ordinary check.
	a.firstCopy = firstCopyStopped
	a.firstCopyStarts(true)
	if a.firstCopy != firstCopyRunning {
		t.Fatal("the check after a Stop is still the first copy")
	}
}

// The counts while a folder is read are real, and gone when it is over.
func TestLooking(t *testing.T) {
	_, base, a := freshSetup(t, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	report, done := a.WatchLook("look-1")
	var seen []LookProgress
	if _, err := a.PreviewLogFolder(context.Background(), filepath.Join(base, "Firestorm_x64"), func(p importer.Progress) {
		report(p)
		seen = append(seen, a.Looking("look-1"))
	}); err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 || seen[0] != (LookProgress{0, 2}) || seen[len(seen)-1].Files > 2 {
		t.Fatalf("counts seen: %+v", seen)
	}
	for i := 1; i < len(seen); i++ {
		if seen[i].Files < seen[i-1].Files || seen[i].Total != 2 {
			t.Fatalf("counts seen: %+v", seen)
		}
	}
	done()
	if a.Looking("look-1") != (LookProgress{}) || a.Looking("unknown") != (LookProgress{}) {
		t.Fatal("a look that is over still counts")
	}
	if report, done := a.WatchLook(""); report != nil {
		t.Fatal("no id, yet it counts")
	} else {
		done()
	}
}

// Every avatar listed with a tick has its folder in full, the folders
// added by hand are listed with their avatars, and a folder that is there
// already says how.
func TestWhereAndByHand(t *testing.T) {
	dir := t.TempDir()
	usual, own := filepath.Join(dir, "base", "Firestorm_x64"), filepath.Join(dir, "old computer", "logs")
	avatarLogs(t, usual, map[string]string{"wren_holloway": "lantern"})
	avatarLogs(t, own, map[string]string{"wren_holloway": "teapot", "orla_penhallow": "teapot"})
	a, err := Open(Config{LogRoots: []string{usual, own}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		ViewerBases: []string{filepath.Join(dir, "base")},
		Settings:    settings.Settings{AutoUpdate: "off", LogRoots: []string{usual, own}, LogRootsChosen: true, ViewersSeen: []string{usual}}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	v := a.PickerViewers(true)
	if len(v.ByHand) != 1 || len(v.ByHand[0].Rows) != 2 || !samePathTest(v.ByHand[0].Path, own) {
		t.Fatalf("by hand: %+v", v.ByHand)
	}
	for _, r := range v.ByHand[0].Rows {
		if !samePathTest(r.Where, filepath.Join(own, r.name)) || !r.Read {
			t.Errorf("row %q: where %q, read %v", r.name, r.Where, r.Read)
		}
	}
	for path, want := range map[string]string{own: "same", filepath.Join(own, "wren_holloway"): "inside", filepath.Dir(own): "holds"} {
		p, err := a.PreviewLogFolder(context.Background(), path, nil)
		if err != nil || p.AlreadyHow != want || !p.Already {
			t.Errorf("%s: %q (already %v), want %q; %v", filepath.Base(path), p.AlreadyHow, p.Already, want, err)
		}
	}
	avs := a.Avatars()
	places := 0
	for _, r := range avs.Avatars {
		places += len(r.Where)
	}
	if places != 3 {
		t.Errorf("%d folders under the avatars' names, want 3 (one avatar is in two places)", places)
	}
}

func samePathTest(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}
