package index

import (
	"context"
	"path/filepath"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/parser"
	"keepsake/internal/update"
)

// The made-up logs in other date and time styles (testdata/dates).
var dateFixtures = filepath.Join("..", "..", "testdata", "dates")

func buildDates(t *testing.T, r DateReading) (*Index, string, *archive.Notebook, *archive.Manifests) {
	t.Helper()
	data := t.TempDir()
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	ix.SetDateReading(r)
	nb, _ := archive.OpenNotebook(data, "studio-0001")
	ms, _ := archive.LoadManifests(data, "studio-0001", "Studio")
	res, err := update.Run(context.Background(), []string{dateFixtures}, nb, ms, ix, nil)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("update: %v %v", err, res.Problems)
	}
	if res.UnknownFiles != 1 || res.UnknownLines != 25 {
		t.Errorf("unknown style: %d files, %d lines; want 1 and 25", res.UnknownFiles, res.UnknownLines)
	}
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	return ix, data, nb, ms
}

// lineDay gives the indexed day, time and date source of the line with this
// text.
func lineDay(t *testing.T, ix *Index, text string) string {
	t.Helper()
	var day, clock, src string
	if err := ix.db.QueryRow(`SELECT day, time, date_source FROM lines WHERE text = ?`, text).Scan(&day, &clock, &src); err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return day + " " + clock + " " + src
}

func TestDatesFromAnywhere(t *testing.T) {
	ix, data, nb, ms := buildDates(t, DateReading{})
	for text, want := range map[string]string{
		// Day first, settled by the file itself (14/12) and the folder.
		"hey Ivy":                       "2026-12-03 21:05 written",
		"morning":                       "2026-12-14 09:30 written",
		"Ivy Marchetti waves":           "2026-12-14 09:31 written",
		"are you coming to the market?": "2026-04-03 18:00 inferred", // rule 4: the folder's other file
		"evening all":                   "2026-04-03 20:00 written",  // rule 3: the file name
		// Month first, 12-hour, two-digit years, 12 AM and 12 PM.
		"almost midnight":    "2026-12-13 23:58 written",
		"happy rezday!":      "2026-12-14 00:00 written",
		"noon now":           "2026-12-14 12:00 written",
		"night":              "2026-12-14 20:42 written",
		"see you next month": "2026-03-04 23:50 written", // rule 2: time order
		"I am back!":         "2026-04-03 09:15 written",
		// Nothing settles these: no date rather than a wrong one.
		"hello":     " 10:00 unknown",
		"long time": " 14:30 unknown",
		// Time only, 24-hour and 12-hour in one folder.
		"hi Quinn":               " 20:42 unknown",
		"hi Sage":                " 20:43:10 unknown",
		"midnight":               " 00:01 unknown",
		"hello Tamsin":           " 20:43 unknown",
		"good evening":           " 20:42 unknown",
		"twelve at night":        " 00:00 unknown",
		"lunch":                  " 12:30 unknown",
		"hi Moss":                " 10:01 unknown",
		"evening Wren":           "2026-04-03 20:01 written",
		"yes, at 7":              "2026-04-03 18:02 inferred",
		"hi! back from the fair": "2026-12-03 21:06 written",
	} {
		if got := lineDay(t, ix, text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}

	// The unknown style is kept, as written, as lines of the file.
	var raw int
	if err := ix.db.QueryRow(`SELECT count(*) FROM lines WHERE kind = 'raw'`).Scan(&raw); err != nil || raw != 25 {
		t.Errorf("unknown-style lines indexed as raw: %d (%v), want 25", raw, err)
	}

	// Only Pia's folder is left unsettled.
	un, err := ix.UnsettledDates()
	if err != nil {
		t.Fatal(err)
	}
	if len(un) != 1 || un[0].Avatar != "pia_lindqvist" || un[0].Lines != 3 || un[0].Sample != "03/04/2026" || un[0].By != "" {
		t.Fatalf("unsettled: %+v", un)
	}

	count := func() int {
		var n int
		ix.db.QueryRow(`SELECT count(*) FROM lines`).Scan(&n)
		return n
	}
	before := count()

	// The region settles it, as the tie-break.
	ix.SetDateReading(DateReading{Region: parser.OrderDMY})
	if n, err := ix.Redate(); err != nil || n != 3 {
		t.Fatalf("redate by region: %d %v", n, err)
	}
	if got := lineDay(t, ix, "hi Moss"); got != "2026-04-03 10:01 inferred" {
		t.Errorf("by region: %q", got)
	}
	if got := lineDay(t, ix, "long time"); got != "2026-06-05 14:30 inferred" {
		t.Errorf("by region: %q", got)
	}
	// Settled folders never follow the region.
	if got := lineDay(t, ix, "see you next month"); got != "2026-03-04 23:50 written" {
		t.Errorf("a settled file moved: %q", got)
	}

	// The user's answer beats the region.
	ix.SetDateReading(DateReading{Region: parser.OrderDMY, Answer: func(av string) parser.Order {
		if av == "pia_lindqvist" {
			return parser.OrderMDY
		}
		return ""
	}})
	if _, err := ix.Redate(); err != nil {
		t.Fatal(err)
	}
	if got := lineDay(t, ix, "hi Moss"); got != "2026-03-04 10:01 inferred" {
		t.Errorf("by answer: %q", got)
	}
	if un, _ := ix.UnsettledDates(); len(un) != 1 || un[0].By != OrderByAnswer || un[0].Order != parser.OrderMDY {
		t.Errorf("unsettled after the answer: %+v", un)
	}

	// Undo: back to no date at all.
	ix.SetDateReading(DateReading{})
	if _, err := ix.Redate(); err != nil {
		t.Fatal(err)
	}
	if got := lineDay(t, ix, "hi Moss"); got != " 10:01 unknown" {
		t.Errorf("after undo: %q", got)
	}
	if count() != before {
		t.Errorf("re-dating added or removed lines: %d, then %d", before, count())
	}

	// Reading the logs again adds nothing: the fingerprints never followed
	// the order.
	ix.SetDateReading(DateReading{Region: parser.OrderMDY})
	res, err := update.Run(context.Background(), []string{dateFixtures}, nb, ms, ix, nil)
	if err != nil {
		t.Fatal(err)
	}
	ms2, _ := archive.LoadManifests(data, "studio-0002", "Laptop")
	nb2, _ := archive.OpenNotebook(data, "studio-0002")
	res2, err := update.Run(context.Background(), []string{dateFixtures}, nb2, ms2, ix, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.LinesAdded != 0 || res2.LinesAdded != 0 {
		t.Errorf("read again: %d and %d new lines, want 0", res.LinesAdded, res2.LinesAdded)
	}
}

// An index opened again on a computer that writes the day first re-dates
// its lines on the first Sync, with no new lines to read: the region is
// only known once Keepsake runs.
func TestRedateOnOpen(t *testing.T) {
	dir := t.TempDir()
	data := t.TempDir()
	db := filepath.Join(dir, "index.db")
	ix, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ix.SetDateReading(DateReading{})
	nb, _ := archive.OpenNotebook(data, "studio-0001")
	ms, _ := archive.LoadManifests(data, "studio-0001", "Studio")
	if _, err := update.Run(context.Background(), []string{dateFixtures}, nb, ms, ix, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	if got := lineDay(t, ix, "hi Moss"); got != " 10:01 unknown" {
		t.Fatalf("before: %q", got)
	}
	ix.Close()

	ix, err = Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	ix.SetDateReading(DateReading{Region: parser.OrderDMY})
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	if got := lineDay(t, ix, "hi Moss"); got != "2026-04-03 10:01 inferred" {
		t.Errorf("after opening on a day-first computer: %q, want 2026-04-03 inferred", got)
	}
	// Later readings re-date only when asked.
	ix.SetDateReading(DateReading{Region: parser.OrderMDY})
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	if got := lineDay(t, ix, "hi Moss"); got != "2026-04-03 10:01 inferred" {
		t.Errorf("a later reading re-dated without being asked: %q", got)
	}
}
