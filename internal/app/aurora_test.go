package app

import (
	"context"
	"encoding/json"
	"keepsake/internal/textnorm"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/settings"
	"keepsake/internal/viewers"
)

// A made-up Aurora account key: not a real avatar's.
const testKey = "5c6d7e8f-9a0b-4c1d-8e2f-3a4b5c6d4c3d"

// auroraAccount writes made-up files with the shape of an Aurora account
// (v0.21.2) under base and returns the accounts folder.
func auroraAccount(t *testing.T, base string) string {
	t.Helper()
	acc := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts")
	files := map[string]string{
		"Juno Brightwell-2026-12.txt": "[2026/12/03 09:58] Juno Brightwell waves\r\n[2026/12/03 10:00] Juno Brightwell: a long line\r\n  wrapped here\r\n",
		"chat-2026-12-03.txt":         "[2026/12/03 10:05] Pell Avery: borealis\r\n",
		"settings.xml":                "<llsd/>\r\n",
		"teleport_history.txt":        "<llsd/>\r\n",
	}
	for name, text := range files {
		p := filepath.Join(acc, testKey, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return acc
}

// Aurora is read like Firestorm; its account is shown by a label, never
// the key; Name this account sets and clears a label only.
func TestAuroraReadAndNamed(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	acc := auroraAccount(t, base)
	state := filepath.Join(dir, "state")
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: state, ViewerBases: []string{base},
		Settings: settings.Settings{LogRootsChosen: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	v := a.Viewers(true)
	if len(v.Viewers) != 1 || !v.Viewers[0].Supported || !v.Viewers[0].Beta || !v.Viewers[0].New {
		t.Fatalf("%+v", v.Viewers)
	}
	res, err := a.AddViewer("aurora")
	if err != nil || !res.Added || res.Avatars != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	st := wait(t, a)
	if st.Stats.Lines != 3 || avHits(t, a, "borealis", nil) != 1 {
		t.Fatalf("lines %d", st.Stats.Lines)
	}
	want := "Aurora account 1" // v0.23.1: a number, never the key's end
	if st.AvatarLabels[testKey] != want || st.Accounts[testKey].Default != want || st.Accounts[testKey].End != viewers.KeyEnd(testKey) || len(st.Accounts[testKey].End) != viewers.AccountEndLen {
		t.Fatalf("labels %v", st.AvatarLabels)
	}
	row := avatarRow(a.Avatars(), testKey)
	if row == nil || row.Label != want || !row.Account || !row.Beta || row.Own != "" || row.Default != want || row.KeyEnd != viewers.KeyEnd(testKey) {
		t.Fatalf("%+v", row)
	}
	before, _ := os.ReadDir(filepath.Join(acc, testKey))
	ch, err := a.SetAvatarLabel(viewers.Ref(testKey), " Northern  Lights ", "", time.Now())
	if err != nil || ch.Label != "Northern Lights" || !ch.Changed {
		t.Fatalf("%+v %v", ch, err)
	}
	if st, _ := a.Status(); st.AvatarLabels[testKey] != "Northern Lights" {
		t.Fatalf("%v", st.AvatarLabels)
	}
	if _, err := a.SetAvatarLabel(testKey, strings.Repeat("x", 61), "", time.Now()); err == nil {
		t.Fatal("a long name was taken")
	}
	if _, err := a.SetAvatarLabel("wren_holloway", "x", "", time.Now()); err == nil {
		t.Fatal("an unknown avatar was named")
	}
	if ch, err := a.SetAvatarLabel(testKey, "", "", time.Now()); err != nil || ch.Label != want {
		t.Fatalf("%+v %v", ch, err)
	}
	after, _ := os.ReadDir(filepath.Join(acc, testKey))
	if len(before) != len(after) {
		t.Fatal("naming touched the account's folder")
	}
	// Travel never reads Aurora's teleport list in this build, and says
	// nothing about it in the bell.
	tv, err := a.Travel(TravelQuery{Avatar: testKey})
	if err != nil || tv.Notice != "" || len(tv.Avatars) != 1 || tv.Avatars[0].Found || !tv.Avatars[0].Account {
		t.Fatalf("%+v %v", tv.Avatars, err)
	}
}

// The guide sends an Aurora account by its ref: unticked, it is saved
// off; a name typed for it is saved at Start.
func TestWelcomeAuroraByRef(t *testing.T) {
	_, base, a := freshSetup(t, map[string]string{"wren_holloway": "lantern"})
	auroraAccount(t, base)
	a.Viewers(true)
	w := a.Welcome()
	if !w.Show {
		t.Fatal("no guide")
	}
	ref := viewers.Ref(testKey)
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64", "aurora"}, Off: []string{ref}, Names: map[string]string{ref: "Northern Lights"}}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if !a.Viewers(false).Viewers[0].Confirmed {
		t.Fatal("not confirmed")
	}
	if len(a.Config().LogRoots) != 2 {
		t.Fatalf("roots %v", a.Config().LogRoots)
	}
	row := avatarRow(a.Avatars(), testKey)
	if row == nil || row.On || row.Label != "Northern Lights" {
		t.Fatalf("%+v", row)
	}
	if w := a.Welcome(); len(w.Off) != 1 || w.Off[0] != ref {
		t.Fatalf("off %v", w.Off)
	}
}

// Find my chat logs myself: the verdicts, a lone avatar folder, and
// nothing added or written by a preview.
func TestPreviewLogFolder(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	mk := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	good := filepath.Join(dir, "good")
	mk(filepath.Join(good, "ivy_tamsin", "Rowan Ellery.txt"), "[2026/11/02 18:00] Rowan Ellery: kettle\n")
	mk(filepath.Join(good, "ivy_tamsin", "teleport_history.txt"), "<llsd/>\n")
	mk(filepath.Join(dir, "plain", "notes", "a.txt"), "no time here\n")
	mk(filepath.Join(dir, "plain", "notes", "b.txt"), "nor here\n")
	mk(filepath.Join(dir, "xml", "av", "list.txt"), "<llsd/>\n")
	mk(filepath.Join(dir, "other", "av", "log.html"), "<p>hi</p>\n")
	os.MkdirAll(filepath.Join(dir, "empty"), 0o755)
	ctx := context.Background()

	p, err := a.PreviewLogFolder(ctx, good, nil)
	if err != nil || !p.Looks || p.Files != 1 || p.Lines != 1 || p.New != 1 || p.Skipped.Lists != 1 || p.First != "2026-11-02" || p.Lone {
		t.Fatalf("good: %+v %v", p, err)
	}
	if p, _ := a.PreviewLogFolder(ctx, filepath.Join(good, "ivy_tamsin"), nil); !p.Lone || p.LoneName != "ivy_tamsin" {
		t.Fatalf("lone: %+v", p)
	}
	for name, want := range map[string]string{
		"plain": "square brackets", "xml": "settings or lists", "other": "plain-text (.txt)", "empty": "the folder is empty.",
	} {
		p, err := a.PreviewLogFolder(ctx, filepath.Join(dir, name), nil)
		if err != nil || p.Looks || !strings.Contains(p.Reason, want) {
			t.Fatalf("%s: %+v %v", name, p, err)
		}
	}
	if _, err := a.PreviewLogFolder(ctx, "relative/path", nil); err == nil {
		t.Fatal("a relative path was taken")
	}
	if len(a.Config().LogRoots) != 0 {
		t.Fatal("a preview added a folder")
	}
}

// v0.23.1: an account's number is given once and kept: a second account
// gets the next one, a restart keeps both, and clearing a name goes back
// to it. Every name given, changed or cleared is in Change History, with
// Undo and Redo, and a name can't copy another account's.
func TestAccountNumbersAndNameHistory(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	acc := auroraAccount(t, base)
	state := filepath.Join(dir, "state")
	cfg := Config{DataDir: filepath.Join(dir, "data"), StateDir: state, ViewerBases: []string{base},
		Settings: settings.Settings{LogRootsChosen: true}}
	a, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.Viewers(true)
	if _, err := a.AddViewer("aurora"); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	// A second account turns up: its key sorts before the first one's,
	// yet it is number 2, and the first keeps 1.
	const key2 = "0a0b0c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d"
	os.MkdirAll(filepath.Join(acc, key2), 0o755)
	os.WriteFile(filepath.Join(acc, key2, "Pell Avery.txt"), []byte("[2026/12/04 10:00] Pell Avery: aurora two\r\n"), 0o644)
	a.Viewers(true)
	l := a.labeler()
	if l.label(testKey) != "Aurora account 1" || l.label(key2) != "Aurora account 2" {
		t.Fatalf("%q %q", l.label(testKey), l.label(key2))
	}
	now := time.Now()
	if _, err := a.SetAvatarLabel(testKey, "Juno", "chip", now); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"juno", "Aurora account 7", "account 3", "<b>x</b>"} {
		if _, err := a.SetAvatarLabel(key2, bad, "", now); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	// Its own default label is the same as clearing: nothing to write.
	if ch, err := a.SetAvatarLabel(key2, "aurora account 2", "", now); err != nil || ch.Changed {
		t.Fatalf("%+v %v", ch, err)
	}
	if _, err := a.SetAvatarLabel(testKey, "Juno Bright", "", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if ch, err := a.SetAvatarLabel(testKey, "", "", now.Add(2*time.Second)); err != nil || ch.Label != "Aurora account 1" {
		t.Fatalf("%+v %v", ch, err)
	}
	a.Close()

	// A restart keeps the numbers and the history.
	a, err = Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Viewers(true)
	l = a.labeler()
	if l.label(testKey) != "Aurora account 1" || l.label(key2) != "Aurora account 2" {
		t.Fatalf("after a restart: %q %q", l.label(testKey), l.label(key2))
	}
	h, err := a.SortingHistory()
	if err != nil {
		t.Fatal(err)
	}
	var names []HistoryEntry
	for _, e := range h.Entries {
		if e.Store == "names" {
			names = append(names, e)
			if strings.Contains(e.Name+e.From+e.To, testKey[:8]) || e.Name != "Aurora account 1" {
				t.Fatalf("history shows %+v", e)
			}
		}
	}
	// Newest first: cleared, changed, given.
	if len(names) != 3 || names[0].To != "" || names[0].From != "Juno Bright" || names[1].To != "Juno Bright" || names[1].From != "Juno" ||
		names[2].To != "Juno" || names[2].Via != "chip" || !names[0].Current || names[2].Current {
		t.Fatalf("%+v", names)
	}
	// Undo the clearing: the name before it is back. Redo: cleared again.
	if _, err := a.UndoLabel(names[0].ID, false, time.Now()); err != nil || a.labeler().label(testKey) != "Juno Bright" {
		t.Fatalf("undo: %v %q", err, a.labeler().label(testKey))
	}
	if _, err := a.UndoLabel(names[0].ID, false, time.Now()); err == nil {
		t.Fatal("undone twice")
	}
	if _, err := a.UndoLabel(names[0].ID, true, time.Now()); err != nil || a.labeler().label(testKey) != "Aurora account 1" {
		t.Fatalf("redo: %v %q", err, a.labeler().label(testKey))
	}
	// A Keepsake before v0.23.1 reads "labels" only: it holds the names
	// in effect now.
	b, _ := os.ReadFile(filepath.Join(state, labelsName))
	var old struct {
		Labels map[string]string `json:"labels"`
	}
	if json.Unmarshal(b, &old) != nil || len(old.Labels) != 0 {
		t.Fatalf("labels for older versions: %s", b)
	}
	a.UndoLabel(names[0].ID, false, time.Now())
	b, _ = os.ReadFile(filepath.Join(state, labelsName))
	if json.Unmarshal(b, &old) != nil || old.Labels[textnorm.Key(testKey)] != "Juno Bright" {
		t.Fatalf("labels for older versions: %s", b)
	}
}

// A version 1 avatar-labels.json (v0.21.2 to v0.23.0) keeps its names:
// they are the start, with no Change History entry.
func TestLabelsVersionOne(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	os.MkdirAll(state, 0o755)
	os.WriteFile(filepath.Join(state, labelsName), []byte(`{"version":1,"labels":{"`+textnorm.Key(testKey)+`":"Old Name"}}`), 0o644)
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: state, Settings: settings.Settings{LogRootsChosen: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if got := a.labeler().label(testKey); got != "Old Name" {
		t.Fatalf("%q", got)
	}
	if len(a.labelHistory()) != 0 {
		t.Fatal("a version 1 name has a history entry")
	}
}
