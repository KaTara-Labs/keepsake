package index

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/export"
)

// Names in place of links to people (v0.99.14). All names, numbers and
// lines are made up.

const (
	wrenID  = "0f3c1a2b-0000-4000-8000-00000000abcd" // named by an offer she sent
	mapleID = "0f3c1a2b-0000-4000-8000-00000000beef" // named by an offer sent to her
	mossID  = "0f3c1a2b-0000-4000-8000-00000000cafe" // never named by the logs
)

func about(id string) string { return "secondlife:///app/agent/" + id + "/about" }

func linkLogs() map[string]string {
	const day = "[2026/11/0"
	return map[string]string{
		"ivy_quillon/Wren Holloway.txt": day + "1 10:00]  Wren Holloway: hi\n" +
			day + "1 10:01]  Second Life: " + about(wrenID) + " has offered to teleport you to their location (http://maps.secondlife.com/secondlife/Fern%20Hollow/1/2/3): come and see " + about(mossID) + "\n" +
			// Typed by a person: teaches nothing, but shows the name.
			day + "1 10:02]  Wren Holloway: Teleport offer sent to " + about(mossID) + "\n",
		"ivy_quillon/Maple Fairweather.txt":  day + "2 10:00]  Second Life: Teleport offer sent to secondlife:///app/agent/" + mapleID + "/completename\n",
		"ivy_quillon/Tea Garden (group).txt": day + "2 11:00]  Second Life: Teleport offer sent to " + about(mossID) + "\n",
		"ivy_quillon/chat.txt": day + "3 09:00]  " + about(wrenID) + ": the kettle is on\n" +
			day + "3 09:01]  " + about(mossID) + ": what a lovely lantern\n" +
			day + "3 09:02]  Tip Jar: " + about(mapleID) + " and secondlife:///app/agent/" + mossID + "/inspect paid the lantern fund\n" +
			// An object that calls itself Second Life in nearby chat.
			day + "3 09:03]  Second Life: Teleport offer sent to " + about(mossID) + "\n" +
			day + "3 09:04]  Cobalt Quill: no links here\n",
	}
}

func shownLine(t *testing.T, ix *Index, word string) Line {
	t.Helper()
	p, _, err := ix.Search(context.Background(), word, Filters{}, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Lines) != 1 {
		t.Fatalf("%q found %d lines, want 1", word, len(p.Lines))
	}
	return p.Lines[0]
}

func hits(t *testing.T, ix *Index, q string, f Filters) int {
	t.Helper()
	p, _, err := ix.Search(context.Background(), q, f, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	n, err := ix.Count(context.Background(), q, f)
	if err != nil {
		t.Fatal(err)
	}
	if n.Total != len(p.Lines) {
		t.Errorf("%q: %d lines, counted %d", q, len(p.Lines), n.Total)
	}
	return n.Total
}

func TestLinksShowNames(t *testing.T) {
	ix := buildPeople(t, linkLogs())
	for word, want := range map[string]string{
		"kettle":           "Wren Holloway: the kettle is on",
		"lovely":           "Relayed: name not saved: what a lovely lantern",
		"fund":             "Maple Fairweather and Name not saved paid the lantern fund",
		`"has offered to"`: "Wren Holloway has offered to teleport you to their location (http://maps.secondlife.com/secondlife/Fern%20Hollow/1/2/3): come and see Name not saved",
	} {
		l := shownLine(t, ix, word)
		if l.Text != want {
			t.Errorf("%s: %q, want %q", word, l.Text, want)
		}
		if unknown := strings.Contains(want, "not saved"); unknown != slices.Equal(l.NoName, []string{mossID}) {
			t.Errorf("%s: NoName %v", word, l.NoName)
		}
	}
	// The name finds the line, as words, a pattern and a regular expression.
	for _, q := range []string{`"Wren Holloway: the kettle"`, "hollo* AND kettle", "holloway NEAR kettle"} {
		if n := hits(t, ix, q, Filters{}); n != 1 {
			t.Errorf("%s: %d lines", q, n)
		}
	}
	if n := hits(t, ix, "", Filters{Regex: `^Wren \w+: the`}); n != 1 {
		t.Errorf("regex: %d lines", n)
	}
	if n := hits(t, ix, "app/agent", Filters{}); n != 0 {
		t.Errorf("%d lines still show a link", n)
	}
	// An offer's line reads as it was written, for the Travel tab.
	offers, err := ix.OfferLines("ivy_quillon", "Second Life", "teleport")
	if err != nil || len(offers) != 2 || !strings.Contains(offers[0].Text, about(wrenID)) {
		t.Errorf("offers: %d, %v", len(offers), err)
	}
}

// TestNameGivenAndUndone: a name the user gives shows everywhere at once
// and is found; taking it back leaves nothing of it behind.
func TestNameGivenAndUndone(t *testing.T) {
	ix := buildPeople(t, linkLogs())
	give := func(m map[string]string) {
		t.Helper()
		ix.SetAgentNames(m)
		if !ix.NamesWaiting() {
			t.Error("the names should be waiting")
		}
		if done, err := ix.NameAgents(); !done || err != nil || ix.NamesWaiting() {
			t.Fatalf("NameAgents: %v %v", done, err)
		}
		// The word index holds exactly what the lines say.
		if _, err := ix.db.Exec(`INSERT INTO lines_fts(lines_fts, rank) VALUES('integrity-check', 1)`); err != nil {
			t.Fatalf("word index: %v", err)
		}
	}
	unknown := hits(t, ix, `"name not saved"`, Filters{})
	if unknown != 6 {
		t.Fatalf("%d lines with no name, want 6", unknown)
	}
	give(map[string]string{mossID: "Juniper  Vale"})
	if n := hits(t, ix, `"Juniper Vale"`, Filters{}); n != unknown {
		t.Errorf("the name finds %d lines, want %d", n, unknown)
	}
	if n := hits(t, ix, `"not saved"`, Filters{}); n != 0 {
		t.Errorf("%d lines still have no name", n)
	}
	if l := shownLine(t, ix, "lovely"); l.Text != "Juniper Vale: what a lovely lantern" || len(l.NoName) != 0 {
		t.Errorf("%q %v", l.Text, l.NoName)
	}
	// The user's answer wins over an offer's.
	give(map[string]string{mossID: "Juniper Vale", wrenID: "Wren of the Hollow"})
	if l := shownLine(t, ix, "kettle"); l.Text != "Wren of the Hollow: the kettle is on" {
		t.Errorf("%q", l.Text)
	}
	give(nil)
	if n := hits(t, ix, "Juniper", Filters{}); n != 0 {
		t.Errorf("%d lines keep the name after it was undone", n)
	}
	if n := hits(t, ix, `"name not saved"`, Filters{}); n != unknown {
		t.Errorf("%d lines with no name, want %d", n, unknown)
	}
	if l := shownLine(t, ix, "kettle"); l.Text != "Wren Holloway: the kettle is on" {
		t.Errorf("%q", l.Text)
	}
	got, err := ix.LinkedLines(context.Background(), []int64{shownLine(t, ix, "lovely").ID, shownLine(t, ix, "links").ID})
	if err != nil || len(got) != 1 {
		t.Errorf("LinkedLines: %d, %v", len(got), err)
	}
}

// TestNamesLearntLater: lines already searchable get the name when an
// offer turns up later, the newest offer counts, a line replaced by its
// finished form leaves nothing behind, and neither the logs nor the
// archive's copy of them change.
func TestNamesLearntLater(t *testing.T) {
	l := newLive(t)
	avatar := "ivy_quillon"
	if err := os.MkdirAll(filepath.Join(l.logs, avatar), 0o755); err != nil {
		t.Fatal(err)
	}
	add := func(file, text string) {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(l.logs, avatar, file), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	add("chat.txt", "[2026/11/03 09:00]  "+about(wrenID)+": the copper kettle")
	l.update()
	if s := shownLine(t, l.ix, "copper"); s.Text != "Relayed: name not saved: the copper kettle" {
		t.Errorf("%q", s.Text)
	}
	add("chat.txt", " sings\n")
	add("Wren Holloway.txt", "[2026/11/04 09:00]  Second Life: Teleport offer sent to "+about(wrenID)+"\n")
	l.update()
	if s := shownLine(t, l.ix, "copper"); s.Text != "Wren Holloway: the copper kettle sings" {
		t.Errorf("%q", s.Text)
	}
	var orphans int
	if err := l.ix.db.QueryRow(`SELECT (SELECT count(*) FROM linked WHERE line NOT IN (SELECT id FROM lines)) +
		(SELECT count(*) FROM agent_lines WHERE line NOT IN (SELECT line FROM linked))`).Scan(&orphans); err != nil || orphans != 0 {
		t.Errorf("%d links of lines that are gone, %v", orphans, err)
	}
	add("Wren Vale.txt", "[2026/11/05 09:00]  Second Life: "+about(wrenID)+" has offered you a teleport to Fern Hollow\n")
	l.update()
	if s := shownLine(t, l.ix, "copper"); s.Text != "Wren Vale: the copper kettle sings" {
		t.Errorf("after a new name: %q", s.Text)
	}
	raw, err := l.ix.RawFile(l.data, avatar, "chat.txt")
	disk, _ := os.ReadFile(filepath.Join(l.logs, avatar, "chat.txt"))
	if err != nil || raw != string(disk) || !strings.Contains(raw, about(wrenID)) {
		t.Errorf("the original log view changed: %v", err)
	}
	// A new index of the same archive says the same, from the first look.
	fresh, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	fresh.SetAgentNames(map[string]string{wrenID: "Wren of the Hollow"})
	if _, err := fresh.Sync(context.Background(), l.data, nil); err != nil {
		t.Fatal(err)
	}
	if s := shownLine(t, fresh, "copper"); s.Text != "Wren of the Hollow: the copper kettle sings" {
		t.Errorf("after a rebuild: %q", s.Text)
	}
	if n, err := archive.ListChunks(l.data); err != nil || len(n) == 0 {
		t.Error("no chunks")
	}
}

// TestExportShowsNames: an export says what the page says, and Initials
// only also covers a name that is only in a link.
func TestExportShowsNames(t *testing.T) {
	ix := buildPeople(t, linkLogs())
	ctx := context.Background()
	p, err := ix.PlanExport(ctx, ExportSel{Scope: ExportDay, ID: shownLine(t, ix, "kettle").ID})
	if err != nil {
		t.Fatal(err)
	}
	var text []string
	if err := p.Each(ctx, func(l Line, _ bool) error { text = append(text, l.Text); return nil }); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(text, "\n")
	if strings.Contains(all, "app/agent") || !strings.Contains(all, "Wren Holloway: the kettle is on") || !strings.Contains(all, "Relayed: name not saved: what a lovely lantern") {
		t.Errorf("export:\n%s", all)
	}
	names, err := p.LinkNames(ctx)
	if err != nil || !slices.Equal(names, []string{"Maple Fairweather", "Wren Holloway"}) {
		t.Errorf("LinkNames = %v, %v", names, err)
	}
	if s := export.NewNames(names).Text(all); strings.Contains(s, "Wren") || strings.Contains(s, "Holloway") || strings.Contains(s, "Maple") {
		t.Errorf("Initials only left a name:\n%s", s)
	}
}
