package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/reset"
	"keepsake/internal/sorting"
)

var now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

func rowIn(t *testing.T, a *App, place, name string) (index.Person, bool) {
	t.Helper()
	l, err := a.Lists("")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range l.Rows {
		if p.Place == place && p.Name == name {
			return p, true
		}
	}
	return index.Person{}, false
}

func mustDecide(t *testing.T, a *App, d Decision) {
	t.Helper()
	if _, err := a.Decide(d, now); err != nil {
		t.Fatalf("%+v: %v", d, err)
	}
}

// sortingFiles fingerprints sorting.json and its .bak copy.
func sortingFiles(t *testing.T, a *App) map[string]string {
	t.Helper()
	out := map[string]string{}
	for k, v := range tree(t, a.nb.Dir()) {
		if archive.IsSortingFile(k) {
			out[k] = v
		}
	}
	return out
}

// TestSortingSurvivesResets: Reset settings and Delete search index leave
// sorting.json byte for byte; the decisions still apply after the index
// is rebuilt; a backup holds it; only Delete everything removes it, and
// its box says how many decisions go with it.
func TestSortingSurvivesResets(t *testing.T) {
	a, dir, _ := openReset(t)
	cobalt, ok := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !ok {
		t.Fatal("no Cobalt Quill")
	}
	mustDecide(t, a, Decision{Action: "move", Key: cobalt.Key, To: sorting.Groups})
	mustDecide(t, a, Decision{Action: "computer", To: "Studio9"})
	// A rule of the user's (v0.13.0) is kept the same way.
	mustDecide(t, a, Decision{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpContains, Text: "Quill", Do: sorting.DoMove, Place: sorting.Conferences}})
	files := sortingFiles(t, a)
	if len(files) != 2 {
		t.Fatalf("sorting files: %v", files)
	}

	if err := a.StartReset(reset.Settings, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	waitJob(t, a)
	sameTree(t, "sorting after Reset settings", files, sortingFiles(t, a))

	if err := a.StartReset(reset.Index, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	waitJob(t, a)
	wait(t, a)
	sameTree(t, "sorting after Delete search index", files, sortingFiles(t, a))
	if p, ok := rowIn(t, a, sorting.Groups, "Cobalt Quill"); !ok || !p.Chosen {
		t.Error("the move did not survive the rebuilt index")
	}
	if page, err := a.RulesList(); err != nil || len(page.User) != 2 || page.User[1].Spec.Text != "Quill" || page.User[1].Chats == 0 {
		t.Errorf("the rule did not survive the resets: %+v %v", page.User, err)
	}

	// Backup includes it.
	if _, err := a.SetBackupFolder(filepath.Join(dir, "usb", "backup"), false); err != nil {
		t.Fatal(err)
	}
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("backup: %+v", r)
	}
	rel := filepath.Join("notebooks", a.Computer.ID, archive.SortingName)
	inBackup := tree(t, filepath.Join(dir, "usb", "backup"))
	if inBackup[filepath.ToSlash(rel)] != files[archive.SortingName] {
		t.Errorf("backup does not hold sorting.json: %v", inBackup)
	}

	// The health check counts it as part of the archive, intact.
	if err := a.StartCheck(); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); r.Check == nil || len(r.Check.Problems) != 0 {
		t.Errorf("check: %+v", r.Check)
	} else {
		for _, o := range r.Check.Others {
			if strings.Contains(o.Path, archive.SortingName) {
				t.Errorf("sorting file reported as %s", o.Kind)
			}
		}
	}

	// Delete everything shows the count, then removes only Keepsake's files.
	v, err := a.PreviewReset(reset.Everything)
	if err != nil || v.Decisions != 3 {
		t.Fatalf("preview decisions %d, %v", v.Decisions, err)
	}
	found := false
	for _, g := range v.Groups {
		if strings.HasPrefix(g.What, "Your sorting decisions") && g.Files == 2 {
			found = true
		}
	}
	if !found {
		t.Errorf("no sorting line in the box: %+v", v.Groups)
	}
	old := a.nb.Dir()
	if err := a.StartReset(reset.Everything, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	waitJob(t, a)
	left := tree(t, old)
	if len(left) != 1 || left["my notes.txt"] == "" {
		t.Errorf("left in the old notebook: %v", left)
	}
}

// TestSortingFollowsNewLogsAndNeverTouchesOriginals: decisions apply to
// logs that arrive later under the same name; merging, hiding and naming
// work; and the chat log folder is byte for byte what it was, apart from
// the file this test adds itself.
func TestSortingFollowsNewLogsAndNeverTouchesOriginals(t *testing.T) {
	logs := copyLogs(t)
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	before := tree(t, logs)

	rowan, _ := rowIn(t, a, sorting.Friends, "Rowan Ellery")
	maple, _ := rowIn(t, a, sorting.Friends, "Maple Fairweather")
	cobalt, _ := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	conf, ok := rowIn(t, a, sorting.Conferences, "Conference 4f1c9a2e")
	if !ok {
		t.Fatal("no conference row")
	}
	mustDecide(t, a, Decision{Action: "move", Key: rowan.Key, To: sorting.Hidden})
	mustDecide(t, a, Decision{Action: "merge", Key: maple.Key, To: "cobalt quill", ToName: "Cobalt Quill"})
	mustDecide(t, a, Decision{Action: "rename", Key: conf.Key, To: "Market day"})
	if _, err := a.Decide(Decision{Action: "merge", Key: conf.Key, To: "cobalt quill"}, now); err == nil {
		t.Error("a conference was merged")
	}
	if _, err := a.Decide(Decision{Action: "merge", Key: "cobalt quill", To: maple.Key}, now); err == nil {
		t.Error("a row was merged into itself through a chain")
	}
	after := tree(t, logs)
	sameTree(t, "chat logs after sorting", before, after)

	h, _ := rowIn(t, a, sorting.Hidden, "Rowan Ellery")
	// A new log for Rowan arrives: still hidden, with the new lines.
	os.WriteFile(filepath.Join(logs, "orla_penhallow", "Rowan Ellery-2026-12.txt"), []byte("[2026/12/01 10:00]  Rowan Ellery: a new month\n"), 0o644)
	a.StartUpdate(true)
	wait(t, a)
	if h2, ok := rowIn(t, a, sorting.Hidden, "Rowan Ellery"); !ok || h2.Lines != h.Lines+1 {
		t.Errorf("new logs do not follow the decision: %+v", h2)
	}
	cq, ok := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !ok || len(cq.Merged) != 1 || cq.Lines != cobalt.Lines+maple.Lines || len(cq.Members) != len(cobalt.Members)+len(maple.Members) {
		t.Errorf("merge: %+v", cq)
	}
	if _, ok := rowIn(t, a, sorting.Conferences, "Market day"); !ok {
		t.Error("rename")
	}

	// Nothing was written outside this computer's notebook folder.
	for k := range tree(t, filepath.Join(a.Config().DataDir, archive.NotebooksDir)) {
		if strings.Contains(k, archive.SortingName) && !strings.HasPrefix(k, a.Computer.ID+"/") {
			t.Errorf("sorting file in another notebook: %s", k)
		}
	}
	// The decisions are in sorting.json only: no chunk mentions them.
	for _, c := range mustChunks(t, a) {
		if strings.Contains(c, "Market day") {
			t.Error("a decision reached the archive's chunks")
		}
	}
	added := tree(t, logs)
	delete(added, "orla_penhallow/Rowan Ellery-2026-12.txt")
	sameTree(t, "chat logs after the update", before, added)
}

// mustChunks returns the text of every record in the archive.
func mustChunks(t *testing.T, a *App) []string {
	t.Helper()
	chunks, err := archive.ListChunks(a.Config().DataDir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range chunks {
		recs, err := archive.ReadRecords(a.Config().DataDir, c)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			out = append(out, r.Raw+" "+r.Chat)
		}
	}
	return out
}
