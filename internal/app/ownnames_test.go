package app

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/profile"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
	"keepsake/internal/viewers"
)

// ownKey is the made-up account of testdata/ownname.
const ownKey = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

// openOwn opens an archive of its own on one of testdata/ownname's folders.
func openOwn(t *testing.T, variant string) (*App, string, string) {
	t.Helper()
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	if err := os.CopyFS(logs, os.DirFS(filepath.Join("..", "..", "testdata", "ownname", variant))); err != nil {
		t.Fatal(err)
	}
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true, DeepLogRoots: []string{logs}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, dir, logs
}

var ownToday = time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)

func ownProfile(t *testing.T, a *App, friend string) ProfileView {
	t.Helper()
	v, err := a.Profile(friend, "", ownToday)
	if err != nil {
		t.Fatalf("%s: %v", friend, err)
	}
	return v
}

// The bug of v1.2.2: "You 0% of lines" in a two-way chat, in an account
// whose folder is named with a key, for each way its viewer may write the
// user's own lines. Once the account is named it is right; before that the
// profile says it can't tell, never 0%.
func TestOwnLinesInAnAccount(t *testing.T) {
	for _, c := range []struct{ variant, name, speaker string }{
		{"name", "Wren Ashdown", "Wren Ashdown"},
		{"display", "Starlight", "Starlight"},
		{"you", "", "You"},
		{"resident", "", "Fennick"},
	} {
		t.Run(c.variant, func(t *testing.T) {
			a, dir, logs := openOwn(t, c.variant)
			logsBefore, dataBefore := tree(t, logs), chatFiles(t, dir)
			if c.name != "" {
				v := ownProfile(t, a, "tamsin reed")
				if v.Self.Unsure != 1 || len(v.Self.Accounts) != 1 || v.Self.Accounts[0] != ownKey || v.Talk.TalkingDays != 0 || v.Self.Other != 2 {
					t.Errorf("before the name: %+v, %d talking days", v.Self, v.Talk.TalkingDays)
				}
				ans, err := a.Ask("tamsin reed", "", profile.AskFirst, "", ownToday)
				if err != nil || !strings.Contains(ans.Empty, "can't tell yet which lines are yours") {
					t.Errorf("Ask says %q, %v", ans.Empty, err)
				}
				if _, err := a.SetAvatarLabel(ownKey, c.name, "", time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			v := ownProfile(t, a, "tamsin reed")
			if v.Talk.YouLines != 2 || v.Talk.ThemLines != 4 || v.Talk.TalkingDays != 2 || v.Self.Unsure != 0 || v.Self.Other != 0 {
				t.Errorf("you %d, them %d, %d talking days, %+v", v.Talk.YouLines, v.Talk.ThemLines, v.Talk.TalkingDays, v.Self)
			}
			if got := [3]int{v.Self.Given, v.Self.Folder, v.Self.Word}; got != map[string][3]int{"name": {2}, "display": {2}, "you": {0, 0, 2}, "resident": {0, 2}}[c.variant] {
				t.Errorf("found by %v", got)
			}
			// A friend who really got no answer still says so.
			if o := ownProfile(t, a, "orrin vale"); o.Talk.YouLines != 0 || o.Talk.ThemLines != 1 || o.Self.Unsure != 0 {
				t.Errorf("a one-sided chat: %+v %+v", o.Talk, o.Self)
			}
			// Nearby chat, and Show chat's "You".
			avatar := ownKey
			if c.variant == "resident" {
				avatar = "fennick_resident"
			}
			if is := a.Mine(); !is(avatar, c.speaker, "message") || is(avatar, "Tamsin Reed", "message") || is(avatar, "Pell Avery", "message") {
				t.Error("Mine is wrong")
			}
			if is := a.selfName(avatar); !is(c.speaker) || is("Tamsin Reed") {
				t.Error("Travel's own name is wrong")
			}
			res, _, err := a.Index().Search(t.Context(), "harbour OR home", index.Filters{}, 0, 10)
			if err != nil || len(res.Lines) != 2 {
				t.Fatalf("%d lines, %v", len(res.Lines), err)
			}
			own := a.OwnLine()
			for _, l := range res.Lines {
				if own(l) != (l.Speaker == c.speaker) {
					t.Errorf("own = %v for a line of %q", own(l), l.Speaker)
				}
			}
			sameTree(t, "the chat logs", logsBefore, tree(t, logs))
			sameTree(t, "the archived chats", dataBefore, chatFiles(t, dir))
		})
	}
}

// A name that is in front of no line, or is the friend's, never turns into
// a certain number; taking the name back or undoing that follows at once.
func TestOwnLinesWrongName(t *testing.T) {
	a, _, _ := openOwn(t, "name")
	name := func(s string) ProfileView {
		t.Helper()
		if _, err := a.SetAvatarLabel(ownKey, s, "profile", time.Now()); err != nil {
			t.Fatal(err)
		}
		return ownProfile(t, a, "tamsin reed")
	}
	for _, wrong := range []string{"My main", "Tamsin Reed", ""} {
		if v := name(wrong); v.Self.Unsure != 1 || v.Talk.YouLines != 0 || v.Talk.TalkingDays != 0 {
			t.Errorf("named %q: %+v, you %d", wrong, v.Self, v.Talk.YouLines)
		}
	}
	if v := name("wren.ashdown"); v.Self.Unsure != 0 || v.Talk.YouLines != 2 || v.Self.Typed != 0 {
		t.Errorf("%+v", v.Self)
	}
	h := a.labelHistory()
	if _, err := a.UndoLabel(h[len(h)-1].ID, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	// The name before it is back: "Tamsin Reed" was cleared, so none.
	if v := ownProfile(t, a, "tamsin reed"); v.Self.Unsure != 1 {
		t.Errorf("after Undo: %+v", v.Self)
	}
	// Named while adding the account, as in the setup guide.
	if err := a.nameAccounts(map[string]string{ownKey: "Wren Ashdown"}, "guide", time.Now()); err != nil {
		t.Fatal(err)
	}
	if v := ownProfile(t, a, "tamsin reed"); v.Self.Typed != 2 || v.Self.Given != 2 {
		t.Errorf("typed in the guide: %+v", v.Self)
	}
}

// An avatar that was renamed: its older lines are by the old name, so those
// days read one-sided until the name is under Also known as…. The folder
// with the old name follows too. Undo and Redo work, and nothing in the
// chats changes.
func TestOwnLinesRenamedAvatar(t *testing.T) {
	a, dir, logs := openOwn(t, "renamed")
	logsBefore := tree(t, logs)
	check := func(when string, days, you, also, junoDays int) {
		t.Helper()
		v, j := ownProfile(t, a, "tamsin reed"), ownProfile(t, a, "juno marsh")
		if v.Talk.TalkingDays != days || v.Talk.YouLines != you || v.Self.Also != also || j.Talk.TalkingDays != junoDays {
			t.Errorf("%s: %d talking days, you %d, %+v; the older folder %d", when, v.Talk.TalkingDays, v.Talk.YouLines, v.Self, j.Talk.TalkingDays)
		}
		known := also > 0
		if is := a.Mine(); is("corin_ashlark", "Corin Vesper", "message") != true || is("corin_ashlark", "Pell Avery", "message") {
			t.Errorf("%s: Mine is wrong", when) // the older folder is one of the user's, so its name always was
		}
		if a.selfName("corin_ashlark")("Corin Vesper") != known || a.Index().Self("corin_ashlark").Is("Corin Vesper") != known {
			t.Errorf("%s: Travel, nearby chat or Conferences", when)
		}
	}
	check("before", 1, 1, 0, 0)
	do := func(d Decision) []sorting.Entry {
		t.Helper()
		added, err := a.Decide(d, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return added
	}
	added := do(Decision{Action: "ownname", Key: "corin_ashlark", To: " Corin   Vesper "})
	check("with the old name", 2, 2, 1, 1)
	if o := ownProfile(t, a, "orrin vale"); o.Talk.YouLines != 0 || o.Talk.ThemLines != 1 {
		t.Errorf("a one-sided chat: %+v", o.Talk)
	}
	for _, row := range a.Avatars().Avatars {
		if want := row.Name == "corin_ashlark"; (len(row.Also) == 1 && row.Also[0] == "Corin Vesper") != want {
			t.Errorf("%s shows %q", row.Name, row.Also)
		}
	}
	h, err := a.SortingHistory()
	if err != nil || len(h.Entries) != 1 || h.Entries[0].Kind != sorting.KindOwnName || !h.Entries[0].Current || h.Entries[0].Name != "corin_ashlark" || h.Entries[0].Key != "" {
		t.Fatalf("history %+v, %v", h.Entries, err)
	}
	if pv, err := a.UndoSorting(added[0].ID); err != nil || len(pv.Changes) != 1 || !strings.Contains(pv.Changes[0], "no longer count as yours") {
		t.Errorf("the Undo box says %+v, %v", pv, err)
	}
	do(Decision{Action: "undo", ID: added[0].ID})
	check("after Undo", 1, 1, 0, 0)
	do(Decision{Action: "redo", ID: added[0].ID})
	check("after Redo", 2, 2, 1, 1)
	for _, bad := range []string{"", "Co", "A. B", "corin vesper", "CORIN.VESPER", "Corin Ashlark", "<b>Old</b>", ownKey, strings.Repeat("a", 101)} {
		if _, err := a.Decide(Decision{Action: "ownname", Key: "corin_ashlark", To: bad}, time.Now()); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, err := a.Decide(Decision{Action: "ownname", Key: "nobody_here", To: "Old Name"}, time.Now()); err == nil {
		t.Error("an unknown avatar was accepted")
	}
	// The name is in the archive: a new index still counts by it.
	if err := a.StartRebuild(); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	check("after a new index", 2, 2, 1, 1)
	do(Decision{Action: "unownname", Key: "corin_ashlark", To: "corin vesper"})
	check("taken off", 1, 1, 0, 0)
	// A friend's name typed by mistake never turns the friend into the user.
	do(Decision{Action: "ownname", Key: "corin_ashlark", To: "Tamsin Reed"})
	check("a friend's name", 1, 1, 0, 0)
	sameTree(t, "the chat logs", logsBefore, tree(t, logs))
	if b, err := os.ReadFile(filepath.Join(dir, "state", "keepsake.log")); err == nil && strings.Contains(string(b), "Vesper") {
		t.Error("a name is in the log")
	}
}

// An account shown by a key: the page gets its label in Change History.
func TestOldNameOfAnAccount(t *testing.T) {
	a, _, _ := openOwn(t, "name")
	if _, err := a.Decide(Decision{Action: "ownname", Key: viewers.Ref(ownKey), To: "Wren Ashdown"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if v := ownProfile(t, a, "tamsin reed"); v.Self.Unsure != 0 || v.Self.Also != 2 || v.Talk.YouLines != 2 {
		t.Errorf("%+v", v.Self)
	}
	h, err := a.SortingHistory()
	if b, _ := json.Marshal(h); err != nil || strings.Contains(string(b), ownKey) || !strings.Contains(string(b), "ccount 1") {
		t.Errorf("Change History: %s, %v", b, err)
	}
}

// An index from before v1.2.3 has no note of what its talk rows were worked
// out with: they are worked out again by themselves, and the index is kept.
func TestOwnLinesAfterUpgrade(t *testing.T) {
	a, _, _ := openOwn(t, "name")
	if _, err := a.SetAvatarLabel(ownKey, "Wren Ashdown", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	cfg := a.Config()
	a.Close()
	db, err := sql.Open("sqlite", filepath.Join(cfg.indexDir(), index.FileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DELETE FROM meta WHERE key = 'self'`, `DELETE FROM talkcover WHERE reason LIKE 'you:%'`,
		`UPDATE talkdays SET them = them + you, you = 0`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	b, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.Index().Created {
		t.Error("the index was made anew")
	}
	if v := ownProfile(t, b, "tamsin reed"); v.Talk.YouLines != 2 || v.Self.Unsure != 0 {
		t.Errorf("you %d, %+v", v.Talk.YouLines, v.Self)
	}
}

// chatFiles are the archive but for the names given: what must never change.
func chatFiles(t *testing.T, dir string) map[string]string {
	out := map[string]string{}
	for k, v := range tree(t, filepath.Join(dir, "data")) {
		if !strings.HasSuffix(k, "avatar-names.json") {
			out[k] = v
		}
	}
	return out
}
