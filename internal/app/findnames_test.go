package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/sorting"
)

// TestFindNames: a row is found by the name shown, its log names, the
// names on the messages, a merged name, a nickname or a chosen name;
// capitals, accents, "." and "_" don't matter; chat text never counts;
// and the avatar picked is followed. All names are made up.
func TestFindNames(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	at := func(who, text string) string { return "[2026/11/01 10:00]  " + who + ": " + text + "\n" }
	files := map[string]string{
		"wren_holloway/marlow.finch.txt":           at("Old Moon (marlow.finch)", "a teapot") + at("Zoë Étoile (marlow.finch)", "hello"),
		"wren_holloway/Cobalt Quill.txt":           at("Cobalt Quill", "a lantern"),
		"wren_holloway/Dax Penn.txt":               at("Dax Penn", "hello"),
		"wren_holloway/Harbour Lights (group).txt": at("Dax Penn", "hello all"),
		"wren_holloway/Conference 7a2b9c1d.txt":    at("Juno Brightwell", "quick") + at("Dax Penn", "yes"),
		"orla_penhallow/Pip Vale.txt":              at("Pip Vale", "hello"),
	}
	for name, text := range files {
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
	defer a.Close()
	a.StartUpdate(true)
	wait(t, a)
	find := func(avatar, typed string) (names []string, by map[string]string) {
		t.Helper()
		l, err := a.Lists(avatar)
		if err != nil {
			t.Fatal(err)
		}
		rows, by, err := a.FindNames(l.Rows, typed)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			names = append(names, r.Place+":"+r.Name)
		}
		return names, by
	}
	key := func(name string) string {
		l, _ := a.Lists("")
		for _, r := range l.Rows {
			if r.Name == name || r.Place == name {
				return r.Key
			}
		}
		t.Fatalf("no row %s", name)
		return ""
	}
	for _, d := range []Decision{
		{Action: "nickname", Key: key("Cobalt Quill"), Name: "Cobalt Quill", To: "Bluebird"},
		{Action: "rename", Key: key(sorting.Conferences), To: "Boat trip"},
		{Action: "merge", Key: key("Dax Penn"), Name: "Dax Penn", To: key("Cobalt Quill"), ToName: "Cobalt Quill"},
	} {
		if _, err := a.Decide(d, time.Now()); err != nil {
			t.Fatal(d.Action, err)
		}
	}
	friend, cobalt := "friends:marlow.finch", "friends:Cobalt Quill"
	for _, c := range []struct{ avatar, typed, want, by string }{
		{"", "finch", friend, ""},
		{"", "MARLOW.FI", friend, ""},
		{"", "marlow_finch", friend, ""},
		{"", "zoe", friend, "Zoë Étoile (marlow.finch)"},
		{"", "etoile zoe", friend, "Zoë Étoile (marlow.finch)"},
		{"", "old moon", friend, "Old Moon (marlow.finch)"},
		{"", "𝓬𝓸𝓫𝓪𝓵𝓽", cobalt, ""},
		{"", "blueb", cobalt, "Bluebird"},
		{"", "dax penn", cobalt, "Dax Penn"},
		{"", "harbour", "groups:Harbour Lights", ""},
		{"", "group", "", ""},
		{"", "boat", "conferences:Boat trip", ""},
		{"", "juno", "conferences:Boat trip", "Dax, Juno"},
		{"", "7a2b9c1d", "", ""},
		{"", "teapot", "", ""},
		{"", "lantern", "", ""},
		{"", "finch quill", "", ""},
		{"", "..", "", ""},
		{"", "pip", "friends:Pip Vale", ""},
		{"wren_holloway", "pip", "", ""},
		{"orla_penhallow", "pip", "friends:Pip Vale", ""},
		{"orla_penhallow", "finch", "", ""},
	} {
		names, by := find(c.avatar, c.typed)
		said := ""
		for _, v := range by {
			said = v
		}
		if got := strings.Join(names, " "); got != c.want || said != c.by {
			t.Errorf("%q on %q: %q by %q, want %q by %q", c.typed, c.avatar, got, said, c.want, c.by)
		}
	}
}
