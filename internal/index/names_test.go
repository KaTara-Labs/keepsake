package index

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"keepsake/internal/parser"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// Every name here is made up.

func im(names ...string) (p Pick) {
	for _, n := range names {
		p = append(p, Who{Type: "im", Key: textnorm.Key(n)})
	}
	return p
}

func said(day, who string) string { return "[2026/" + day + " 10:00]  " + who + ": hello\n" }

// known writes a friend's names as "name first last", newest first.
func known(t *testing.T, ix *Index, w Pick, avatar string, hidden ...string) string {
	t.Helper()
	got, err := ix.KnownNames(w, avatar, hidden)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range got {
		out = append(out, strings.TrimSpace(n.Name+" "+n.First+" "+n.Last))
	}
	return strings.Join(out, " | ")
}

func nameLogs() map[string]string {
	return map[string]string{
		"wren_tester/lara.moon.txt": said("10/01", "Lara (lara.moon)") + said("10/05", "ʟᴀʀᴀ (lara.moon)") +
			said("10/07", "Birdie (wren.tester)") + said("10/09", "~ Moonbeam ~ (lara.moon)"),
		// Somebody else who shows the same name, in plain letters.
		"wren_tester/lara.vale.txt": said("10/02", "Lara (lara.vale)"),
		// The same friend in a group, and in the other avatar's chats.
		"wren_tester/Kite Makers (group).txt": said("10/20", "ʟᴀʀᴀ (lara.moon)") + said("10/21", "Dov Ashcombe"),
		"ivy_quillon/lara.moon.txt":           said("09/01", "First Light (lara.moon)"),
		// No display name, no date.
		"wren_tester/dov.ashcombe.txt": said("10/03", "Dov Ashcombe"),
		"wren_tester/gus.moor.txt":     "[10:00]  Gus (gus.moor): no date\n",
		// Too long for the parser, and with a bracket it never takes.
		"wren_tester/cleo.marsh.txt": said("10/01", strings.Repeat("\U0001D4DC", 20)+" (cleo.marsh)") + said("10/02", "[Cleo] (cleo.marsh)") +
			said("10/03", "This is a sentence that only happens to have a name in it, Cleo (cleo.marsh)"),
	}
}

func TestKnownNames(t *testing.T) {
	ix := buildPeople(t, nameLogs())
	moon := "ʟᴀʀᴀ 2026-10-05 2026-10-20 | ~ Moonbeam ~ 2026-10-09 2026-10-09 | Lara 2026-10-01 2026-10-01"
	for _, c := range []struct {
		pick   Pick
		avatar string
		hidden []string
		want   string
	}{
		{im("lara.moon"), "", nil, moon + " | First Light 2026-09-01 2026-09-01"},
		{im("lara.moon"), "wren_tester", nil, moon},
		{im("lara.moon"), "", []string{"wren_tester"}, "First Light 2026-09-01 2026-09-01"},
		{im("lara.vale"), "", nil, "Lara 2026-10-02 2026-10-02"},
		{im("dov.ashcombe"), "", nil, ""},
		{im("gus.moor"), "", nil, "Gus"},
		{im("cleo.marsh"), "", nil, "[Cleo] 2026-10-02 2026-10-02 | " + strings.Repeat("\U0001D4DC", 20) + " 2026-10-01 2026-10-01"},
		{im("wren_tester"), "", nil, ""}, // the user's own
		{Pick{{Type: "group", Key: "kite makers"}}, "", nil, ""},
	} {
		if got := known(t, ix, c.pick, c.avatar, c.hidden...); got != c.want {
			t.Errorf("%v on %q:\n got %s\nwant %s", c.pick, c.avatar, got, c.want)
		}
	}
	for name, want := range map[string]bool{"Lara": true, "lara": true, "Moonbeam": false, "Gus": true, "Dov Ashcombe": false} {
		if got, err := ix.SharedName(name); got != want || err != nil {
			t.Errorf("SharedName(%q) = %v, want %v (%v)", name, got, want, err)
		}
	}
}

// Two friends whose names read the same stay two rows, each with its own
// names, and the keys decisions are saved under do not change.
func TestDisplayNamesNeverJoin(t *testing.T) {
	ix := buildPeople(t, nameLogs())
	rows, err := ix.People(sorting.Friends, "", plainRules)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range rows {
		if strings.Contains(p.Key, ".") || p.Plain != "" { // not the others buildPeople has
			got = append(got, strings.Join([]string{p.Key, p.Name, p.Display, p.User, p.Plain}, "|"))
		}
	}
	want := []string{
		"abby lark|𝓐bby Lark|||abby lark", // a log's own name can be in other letters too
		"cleo.marsh|cleo.marsh|[Cleo]|cleo.marsh|",
		"elise thorne|Élise Thorne|||elise thorne",
		"gus.moor|gus.moor|Gus|gus.moor|",
		"lara.moon|lara.moon|ʟᴀʀᴀ|lara.moon|lara",
		"lara.vale|lara.vale|Lara|lara.vale|",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// What is added chunk by chunk is what reading everything again gives.
func (c *countsArchive) namesRight(when string) {
	c.t.Helper()
	dump := func() (out []string) {
		rows, err := c.ix.db.Query(`SELECT conv || '|' || name || '|' || first || '|' || last || '|' || line FROM shownnames ORDER BY conv, name`)
		if err != nil {
			c.t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				c.t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	kept := dump()
	c.do(`DELETE FROM shownnames; INSERT OR IGNORE INTO namedirty SELECT DISTINCT conv FROM lines`)
	if _, err := c.ix.refreshNames(); err != nil {
		c.t.Fatal(err)
	}
	if fresh := dump(); !reflect.DeepEqual(kept, fresh) {
		c.t.Errorf("%s: kept\n%s\nfrom the lines\n%s", when, strings.Join(kept, "\n"), strings.Join(fresh, "\n"))
	}
}

func TestNamesAreKeptUp(t *testing.T) {
	c := newCounts(t, nameLogs())
	c.namesRight("at first")
	// More lines, an older one among them, and a name cut off while it was
	// being written.
	c.archive(map[string]string{
		"wren_tester/lara.moon.txt": said("12/01", "Lara (lara.moon)") + said("08/01", "Lara (lara.moon)"),
		"wren_tester/gus.moor.txt":  "[2026/12/02 10:00]  Gus (gus.a):",
	})
	c.sync()
	c.namesRight("with a name cut off")
	c.archive(map[string]string{"wren_tester/gus.moor.txt": "b (gus.moor): hi\n"})
	c.sync()
	if got := known(t, c.ix, im("gus.a"), ""); got != "" {
		t.Errorf("a name that was cut off is kept: %s", got)
	}
	if got := known(t, c.ix, im("lara.moon"), "wren_tester"); !strings.HasPrefix(got, "Lara 2026-08-01 2026-12-01 | ") {
		t.Errorf("after more lines: %s", got)
	}
	c.namesRight("after more lines")
	// A date changes.
	c.do(`UPDATE lines SET day = '2027-01-01' WHERE speaker = (SELECT id FROM speakers WHERE name = '~ Moonbeam ~ (lara.moon)')`)
	if n := c.one(`SELECT COUNT(*) FROM namedirty`); n != 1 {
		t.Errorf("%d chats to read again after a date changed, want 1", n)
	}
	c.sync()
	c.ix.Forget()
	if got := known(t, c.ix, im("lara.moon"), "wren_tester"); !strings.HasPrefix(got, "~ Moonbeam ~ 2027-01-01 2027-01-01 | ") {
		t.Errorf("after a date changed: %s", got)
	}
	c.namesRight("after a date changed")
}

// as129 makes the index what v1.2.9 would have made of the same logs: its
// numbers, its own tables, and the lines with a name it could not read left
// as lines nobody said.
func (c *countsArchive) as129() {
	c.t.Helper()
	c.do(`CREATE TABLE namestrange(chunk INTEGER PRIMARY KEY);
		CREATE TRIGGER chunks_names AFTER INSERT ON chunks BEGIN INSERT OR IGNORE INTO namestrange(chunk) VALUES (new.id); END;
		INSERT INTO meta VALUES('names', '1'); DELETE FROM meta WHERE key = 'reader'; UPDATE meta SET value = '7' WHERE key = 'schema';
		CREATE INDEX lines_longname ON lines(id) WHERE ` + longNameLine)
}

// An index v1.2.9 made, which Not now keeps, works as it did: a friend whose
// name that version could not read on the line is still found by it, and new
// lines keep the names right. It hands the index back to v1.2.9 in order.
func TestKeptIndexOf129(t *testing.T) {
	// The reader of v1.2.9 for the lines there are.
	readLine = func(_ string, _ parser.ChatType, speaker string, kind parser.Kind, text string) (string, parser.Kind, string) {
		return speaker, kind, text
	}
	c := newCounts(t, nameLogs())
	readLine = parser.Read
	c.as129()
	c.do(`INSERT OR IGNORE INTO namedirty SELECT DISTINCT conv FROM lines`)
	c.reopen()
	if !c.ix.Older || c.ix.keptNames != namesFrom129 {
		t.Fatalf("older %v, names %v", c.ix.Older, c.ix.keptNames)
	}
	c.sync()
	if n := c.one(`SELECT COUNT(*) FROM lines WHERE kind = 'system' AND text LIKE '𝓜%'`); n != 1 {
		t.Fatalf("%d lines with a name v1.2.9 could not read, want 1", n)
	}
	from := func(typed string) int {
		r, _, err := c.ix.Search(context.Background(), `from:"`+typed+`"`, Filters{}, 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(r.Lines)
	}
	if from("mmm") != 1 || from("lara.moon") != 5 || from("cleo.marsh") != 2 {
		t.Errorf("from: finds %d, %d and %d lines, want 1, 5 and 2", from("mmm"), from("lara.moon"), from("cleo.marsh"))
	}
	c.namesRight("the kept index")
	c.archive(map[string]string{"wren_tester/lara.moon.txt": said("12/01", "Lara (lara.moon)")})
	c.sync()
	c.namesRight("with more lines")
	if n := c.one(`SELECT COUNT(*) FROM namestrange`); n != 0 {
		t.Errorf("v1.2.9 would read every name again (%d chunks)", n)
	}
}

// An index from before v1.2.9 never had the names people showed. Not now
// keeps it so: friends are found by every name, nothing is read through
// first, and the rebuild brings the dates.
func TestKeptIndexFromBeforeNames(t *testing.T) {
	c := newCounts(t, nameLogs())
	c.do(`DROP TRIGGER lines_names; DROP TABLE shownnames; DROP TABLE namedirty; DELETE FROM meta WHERE key = 'reader'; UPDATE meta SET value = '7' WHERE key = 'schema'`)
	for _, when := range []string{"before the first check", "after it"} {
		c.reopen()
		if got := known(t, c.ix, im("lara.moon"), ""); got != "" {
			t.Errorf("%s: names with no dates are shown: %s", when, got)
		}
		if got, err := c.ix.ShownNames(im("lara.moon")); len(got) != 4 || err != nil {
			t.Errorf("%s: a friend is not found by every name: %q %v", when, got, err)
		}
		c.archive(map[string]string{"wren_tester/lara.moon.txt": said("12/01", "Lara (lara.moon)")})
		c.sync()
	}
	if err := c.ix.Rebuild(); err != nil {
		t.Fatal(err)
	}
	c.sync()
	if got := known(t, c.ix, im("lara.moon"), ""); !strings.HasPrefix(got, "Lara 2026-10-01 2026-12-01 | ") || !strings.HasSuffix(got, " | First Light 2026-09-01 2026-09-01") {
		t.Errorf("after the rebuild: %s", got)
	}
	c.namesRight("after the rebuild")
}

// A name given in "Also called…" finds what the friend said, by any of their
// accounts; two friends with the same one are both found and stay two, and
// without it nobody is.
func TestFromFindsGivenNames(t *testing.T) {
	ix := buildPeople(t, map[string]string{
		"wren_tester/lrl.moss.txt":     said("10/01", "L·ΛRΛ (lrl.moss)") + said("10/02", "lrl.moss"),
		"wren_tester/nicholas.fen.txt": said("10/03", "nicholas.fen"),
		"wren_tester/Hall (group).txt": said("10/04", "L·ΛRΛ (lrl.moss)") + said("10/05", "Nic (nicholas.fen)") + said("10/06", "pia.reed"),
		"wren_tester/pia.reed.txt":     said("10/07", "pia.reed"),
	})
	called := []Called{{Names: []string{"Lara", "Nicky"}, Accounts: Accounts(im("lrl.moss"))}, {Names: []string{"nicky"}, Accounts: Accounts(im("nicholas.fen"))}}
	for typed, want := range map[string][2]int{"lara": {3, 0}, "LARA": {3, 0}, "nicky": {5, 0}, "lrl": {3, 3}, "pia": {2, 2}, "zzz": {0, 0}} {
		for i, f := range []Filters{{Called: func() ([]Called, error) { return called, nil }}, {}} {
			r, _, err := ix.Search(context.Background(), `from:`+typed, f, 0, 50)
			if err != nil || len(r.Lines) != want[i] {
				t.Errorf("from:%s, names given %v: %d lines, want %d (%v)", typed, i == 0, len(r.Lines), want[i], err)
			}
			f.Person = typed
			if r, _, err = ix.Search(context.Background(), "", f, 0, 50); err != nil || len(r.Lines) != want[i] {
				t.Errorf("the Person box with %s, names given %v: %d lines, want %d (%v)", typed, i == 0, len(r.Lines), want[i], err)
			}
		}
	}
}

func TestTitleFold(t *testing.T) {
	for in, want := range map[string]string{"~ Zoë ~": "zoe ~", "꧁ʟᴀʀᴀ꧂": "lara꧂", "♥": "♥", "Лара": "лара"} {
		if got := titleFold(in); got != want {
			t.Errorf("titleFold(%q) = %q, want %q", in, got, want)
		}
	}
}

// from: and the Person box find a line by any name of its writer, typed
// plainly, and nobody else's line for it.
func TestFromFindsEveryName(t *testing.T) {
	ix := buildPeople(t, nameLogs())
	for typed, want := range map[string]int{
		"lara":             6, // both friends called Lara
		"lara.moon":        5,
		"ʟᴀʀᴀ":             6, // typed as it is written
		"lara.vale":        1,
		"first light":      1,
		"moonbeam":         1,
		"[cleo]":           1,
		"𝓜𝓜𝓜":              1, // too long for the parser
		"mmm":              1,
		"cleo.marsh":       2,
		"this is a senten": 0, // a sentence is no name
		"лара":             0,
	} {
		for _, c := range []struct {
			q string
			f Filters
		}{{`from:"` + typed + `"`, Filters{}}, {"", Filters{Person: typed}}} {
			r, _, err := ix.Search(context.Background(), c.q, c.f, 0, 50)
			if err != nil {
				t.Fatal(typed, err)
			}
			if len(r.Lines) != want {
				t.Errorf("%q with the Person box %q finds %d lines, want %d", c.q, c.f.Person, len(r.Lines), want)
			}
		}
	}
}
