package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/sorting"
)

// openShown is an archive of made-up friends with display names: two who
// show the same one, one known by the account alone, one merged from two
// accounts, and somebody only a group knows.
func openShown(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	at := func(day, who string) string { return "[2026/" + day + " 10:00]  " + who + ": hello\n" }
	for name, text := range map[string]string{
		"wren_holloway/lara.moon.txt":           at("03/01", "Moonbeam (lara.moon)") + at("09/03", "ʟᴀʀᴀ (lara.moon)") + at("09/04", "Wren Holloway"),
		"wren_holloway/lara.vale.txt":           at("04/01", "Lara (lara.vale)"),
		"wren_holloway/dov.ashby.txt":           at("04/02", "dov.ashby"),
		"wren_holloway/Cobalt Quill.txt":        at("05/01", "Cobalt Quill"),
		"wren_holloway/cobalt.two.txt":          at("06/01", "Blue (cobalt.two)"),
		"wren_holloway/Juno Brightwell.txt":     at("05/01", "Juno Brightwell"),
		"wren_holloway/juno.copy.txt":           at("06/01", "Juno Brightwell (juno.copy)"),
		"wren_holloway/Kite Makers (group).txt": at("10/01", "ʟᴀʀᴀ (lara.moon)") + at("10/02", "Pia (pia.reed)"),
		"orla_penhallow/Pip Vale.txt":           at("05/01", "Pip Vale"),
	} {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	if _, err := a.Decide(Decision{Action: "merge", Key: "cobalt.two", Name: "cobalt.two", To: "cobalt quill", ToName: "Cobalt Quill"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return a
}

// TestWhoIs: a name on a line is the friend with that account and nobody
// else's; whatever could be two people is no one.
func TestWhoIs(t *testing.T) {
	a := openShown(t)
	for _, c := range []struct{ name, avatar, row, from string }{
		{"ʟᴀʀᴀ (lara.moon)", "", "lara.moon", "lara.moon"},
		{"Moonbeam (lara.moon)", "", "lara.moon", "lara.moon"}, // an old name
		{"Never Seen (lara.moon)", "", "lara.moon", "lara.moon"},
		{"Lara (lara.vale)", "", "lara.vale", "lara.vale"}, // the same plain letters, somebody else
		{"Lara", "", "", "Lara"},
		{"ʟᴀʀᴀ", "", "", "ʟᴀʀᴀ"},
		{"dov.ashby", "", "dov.ashby", "dov.ashby"},
		{"Blue (cobalt.two)", "", "cobalt quill", "cobalt.two"}, // merged
		{"Cobalt Quill", "", "cobalt quill", "Cobalt Quill"},
		{"Juno Brightwell", "", "", "Juno Brightwell"}, // an account, and another's display name
		{"Juno Brightwell (juno.copy)", "", "juno.copy", "juno.copy"},
		{"Pia (pia.reed)", "", "", "pia.reed"},     // only in a group
		{"Wren Holloway", "", "", "Wren Holloway"}, // the user
		{"Pip Vale", "orla_penhallow", "pip vale", "Pip Vale"},
		{"Pip Vale", "wren_holloway", "", "Pip Vale"}, // not in that avatar's chats
		{"", "", "", ""},
	} {
		w, err := a.WhoIs(c.name, c.avatar)
		if err != nil {
			t.Fatal(err)
		}
		row := ""
		if w.Row != nil {
			row = w.Row.Key
		}
		if row != c.row || w.From != c.from {
			t.Errorf("%q on %q is row %q, from %q; want %q, %q", c.name, c.avatar, row, w.From, c.row, c.from)
		}
	}
	// A hidden friend has no row to open, and comes back with it.
	hide := Decision{Action: "move", Key: "dov.ashby", Name: "dov.ashby", To: sorting.Hidden}
	if _, err := a.Decide(hide, time.Now()); err != nil {
		t.Fatal(err)
	}
	if w, err := a.WhoIs("dov.ashby", ""); err != nil || w.Row != nil {
		t.Errorf("hidden: %+v, %v", w.Row, err)
	}
}

// TestDisplayNameInRows: the newest display name is the title, other tabs
// keep the log's name, and a merged friend's profile has the names of both
// accounts.
func TestDisplayNameInRows(t *testing.T) {
	a := openShown(t)
	row := func(key string) string {
		t.Helper()
		l, err := a.Lists("")
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range l.Rows {
			if p.Key == key {
				return strings.Join([]string{p.Place, p.Name, p.Display, p.User, p.Plain}, "|")
			}
		}
		return "no row"
	}
	do := func(d Decision) {
		t.Helper()
		if _, err := a.Decide(d, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when, key, want string) {
		t.Helper()
		if got := row(key); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}
	want("at first", "lara.moon", "friends|lara.moon|ʟᴀʀᴀ|lara.moon|lara")
	want("no display name", "dov.ashby", "friends|dov.ashby|||")
	do(Decision{Action: "move", Key: "lara.moon", Name: "lara.moon", To: sorting.Groups})
	want("moved to Groups", "lara.moon", "groups|lara.moon|||")
	do(Decision{Action: "move", Key: "lara.moon", Name: "lara.moon", To: sorting.Hidden})
	want("hidden", "lara.moon", "hidden|lara.moon|ʟᴀʀᴀ|lara.moon|lara")
	do(Decision{Action: "move", Key: "lara.moon", Name: "lara.moon", To: sorting.Friends})
	want("back", "lara.moon", "friends|lara.moon|ʟᴀʀᴀ|lara.moon|lara")

	v, err := a.Profile("cobalt quill", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Known) != 1 || v.Known[0].Name != "Blue" || v.Known[0].User != "cobalt.two" || v.Known[0].First != "2026-06-01" {
		t.Errorf("the merged friend's names: %+v", v.Known)
	}
}
