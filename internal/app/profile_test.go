package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"keepsake/internal/profile"
	"keepsake/internal/settings"
)

// profileAppLogs are made-up logs (invented names) for Show profile's Ask
// buttons: IMs with a friend, a group and nearby chat with rezday and
// birthday lines in several date shapes.
var profileAppLogs = map[string]string{
	"ivo_lark/Tamsin Reed.txt": "" +
		"[2026/01/30 20:00]  Tamsin Reed: hey there\n" +
		"[2026/01/30 20:01]  Ivo Lark: hi Tamsin\n" +
		"[2026/02/02 10:00]  Tamsin Reed: left you an offline note\n" +
		"[2026/03/20 18:00]  Ivo Lark: long time\n" +
		"[2026/03/20 18:02]  Tamsin Reed waves hello\n",
	"ivo_lark/Harbour Folk (group).txt": "" +
		"[2026/02/10 19:00]  Tamsin Reed: my rezday is March 5th!\n" +
		"[2026/02/10 19:01]  Orrin Vale: happy early rez day Tamsin, 5 Mar 2009 right?\n" +
		"[2026/02/10 19:02]  Tamsin Reed: I am stubborn about cake\n" +
		"[2026/02/10 19:03]  Tamsin Reed: bday party on the 5th of March\n",
	"ivo_lark/chat.txt": "" +
		"[2026/02/11 20:00]  Orrin Vale: Tamsin Reed's birthday is 3/5 i think\n" +
		"[2026/02/11 20:03]  Orrin Vale: Tamsin Reed joined ages ago\n",
	"ivo_lark/Bryn Hale.txt": "[2026/04/01 10:00]  Bryn Hale: one\n",
}

func openProfileApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	for name, text := range profileAppLogs {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Open(Config{
		LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, dir
}

var profileToday = time.Date(2026, 3, 21, 12, 0, 0, 0, time.Local)

// TestProfileAsk: each button answers with evidence; a typed question
// picks a button or says it does not know; nothing is saved anywhere.
func TestProfileAsk(t *testing.T) {
	a, dir := openProfileApp(t)
	before := tree(t, dir)

	v, err := a.Profile("tamsin reed", "", profileToday)
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "Tamsin Reed" || v.Talk.TalkingDays != 2 || v.Talk.Current.Days != 1 || v.Cover.Percent != 100 {
		t.Errorf("profile = %+v", v)
	}
	if _, err := a.Profile("harbour folk", "", profileToday); err == nil {
		t.Error("a group has a profile")
	}

	ask := func(button, q string) AskAnswer {
		t.Helper()
		ans, err := a.Ask("tamsin reed", "", button, q, profileToday)
		if err != nil {
			t.Fatalf("%s %q: %v", button, q, err)
		}
		return ans
	}

	first := ask(profile.AskFirst, "")
	if len(first.Cards) != 1 || first.Cards[0].Day != "2026-01-30" || len(first.Cards[0].Lines) != 2 || first.Cards[0].Lines[0].Text != "hey there" {
		t.Errorf("first = %+v", first)
	}
	last := ask("", "when did we last talk?")
	if last.Button != profile.AskLast || len(last.Cards) != 1 || last.Cards[0].Day != "2026-03-20" {
		t.Errorf("last = %+v", last)
	}
	mention := ask(profile.AskMention, "")
	if len(mention.Cards) != 2 || !mention.Cards[0].Sure || mention.Cards[0].Day != "2026-01-30" ||
		mention.Cards[1].Sure || !strings.Contains(mention.Cards[1].Lines[0].Text, "rez day Tamsin") {
		t.Errorf("mention = %+v", mention)
	}

	rez := ask("", "when is Tamsin's rezday")
	var titles []string
	for _, c := range rez.Cards {
		mark := "sure"
		if !c.Sure {
			mark = "maybe"
		}
		titles = append(titles, mark+" "+c.Title)
		if len(c.Lines) != 1 || c.Lines[0].ID == 0 {
			t.Errorf("card %q has no line to show in context", c.Title)
		}
	}
	want := []string{
		"sure Possible rezday: no date in the line", // "Tamsin Reed joined ages ago"
		"sure Possible birthday: Mar 5 or May 3",
		"sure Possible birthday: Mar 5",
		"sure Possible rezday: Mar 5",
		"maybe Possible rezday: Mar 5, 2009",
	}
	if !reflect.DeepEqual(titles, want) {
		t.Errorf("rezday cards:\n got %q\nwant %q", titles, want)
	}

	dunno := ask("", "what is her favourite colour")
	if dunno.Button != "" || len(dunno.Cards) != 0 || dunno.Empty != "I don't know how to answer that yet. Try one of the buttons." {
		t.Errorf("dunno = %+v", dunno)
	}
	bryn, err := a.Ask("bryn hale", "", profile.AskFirst, "", profileToday)
	if err != nil || len(bryn.Cards) != 0 || !strings.Contains(bryn.Empty, "no day on which you both said something") {
		t.Errorf("bryn = %+v %v", bryn, err)
	}

	// Show profile saves nothing: no file in the archive, the settings or
	// the logs changed (the index is a cache and may change on its own).
	after := tree(t, dir)
	for k, h := range before {
		if strings.Contains(k, "index") {
			continue
		}
		if after[k] != h {
			t.Errorf("%s changed", k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok && !strings.Contains(k, "index") {
			t.Errorf("%s was made", k)
		}
	}
}
