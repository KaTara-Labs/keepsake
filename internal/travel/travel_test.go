package travel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
)

// Made-up places and times only.
const sample = "{'date':d\"2026-11-02T18:41:12.34Z\",'global_pos':[r256128,r512064,r22.5],'slurl':'','title':'Café Lumière, Brindle Cove'}\r\n" +
	"{'date':d\"2026-11-02T19:05:00Z\",'global_pos':[r257000.75,r511900.2,r40],'slurl':'','title':'Moss, Fern & Co, Ltd, Brindle Cove'}\r\n" +
	"this is not a line Firestorm writes\r\n" +
	"{'date':d\"2026-11-03T08:00:00.5Z\",'global_pos':[r1024,r2048,r30],'slurl':'','title':'~~ http://example.invalid/shop ~~ <b>Shop</b>, Ölmühle'}\n" +
	"\n" +
	"{'date':d\"2026-11-03T09:00:00Z\",'global_pos':[r1,r2],'slurl':'','title':'Too few numbers, Nowhere'}\n" +
	"{'date':d\"2026-11-03T10:00:00Z\",'global_pos':[r300,r300,r10],'slurl':'','title':'Only Region'}\n"

func TestParseHistory(t *testing.T) {
	p := ParseHistory([]byte("\xEF\xBB\xBF" + sample + "{'date':d\"2026-11-04T10:00:00Z\",'global_pos':[r1,r1,r1],'title':'" + strings.Repeat("x", MaxLine) + "'}\n"))
	if len(p.Visits) != 4 || p.Bad != 3 || p.Lines != 7 {
		t.Fatalf("visits %d bad %d lines %d", len(p.Visits), p.Bad, p.Lines)
	}
	v := p.Visits[0]
	if v.Parcel() != "Café Lumière" || v.Region() != "Brindle Cove" {
		t.Errorf("split: %q %q", v.Parcel(), v.Region())
	}
	if l := v.Local(); l != [3]int{128, 64, 23} && l != [3]int{128, 64, 22} {
		t.Errorf("local %v", l)
	}
	if g := v.Grid(); g != [2]int{1000, 2000} {
		t.Errorf("grid %v", g)
	}
	if v.At.Format(time.RFC3339Nano) != "2026-11-02T18:41:12.34Z" {
		t.Errorf("at %v", v.At)
	}
	if p.Visits[1].Parcel() != "Moss, Fern & Co, Ltd" {
		t.Errorf("commas in parcel: %q", p.Visits[1].Parcel())
	}
	if p.Visits[2].Region() != "Ölmühle" || !strings.Contains(p.Visits[2].Parcel(), "<b>Shop</b>") {
		t.Errorf("decorated title kept as text: %q / %q", p.Visits[2].Parcel(), p.Visits[2].Region())
	}
	if p.Visits[3].Parcel() != "" || p.Visits[3].Region() != "Only Region" {
		t.Errorf("one-part title: %q %q", p.Visits[3].Parcel(), p.Visits[3].Region())
	}
	link := MapLink(p.Visits[2].Region(), 4, 5, 6)
	if link != "http://maps.secondlife.com/secondlife/%C3%96lm%C3%BChle/4/5/6" {
		t.Errorf("link %s", link)
	}
}

func TestNotationEscapes(t *testing.T) {
	p := ParseHistory([]byte(`{'date':d"2026-01-01T00:00:00Z",'global_pos':[r1,r2,r3],'title':'It\'s \x41 "fine", Isle'}` + "\n" +
		`{"date":d"2026-01-01T00:00:01Z","global_pos":[i1,i2,i3],"title":s(9)"Bay, Isle"}` + "\n" +
		`{'date':d"2026-01-01T00:00:02Z",'global_pos':[r1,r2,r3],'title':'x', 'extra':[!,1,true,u00000000-0000-0000-0000-000000000000,b64"AAAA",{}]}` + "\n" +
		`[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]` + "\n"))
	if len(p.Visits) != 3 || p.Bad != 1 {
		t.Fatalf("visits %d bad %d", len(p.Visits), p.Bad)
	}
	if p.Visits[0].Parcel() != `It's A "fine"` {
		t.Errorf("escapes: %q", p.Visits[0].Parcel())
	}
	if p.Visits[1].Parcel() != "Bay" {
		t.Errorf("sized: %q", p.Visits[1].Title)
	}
}

func TestStoreMergeKeepsPrunedAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, "pc-1")
	p := ParseHistory([]byte(sample))
	n, err := s.Merge("ava_one", p.Visits)
	if err != nil || n != 4 {
		t.Fatalf("first merge %d %v", n, err)
	}
	info1, _ := os.Stat(Path(dir, "pc-1"))
	// The same file again: nothing new, nothing written.
	time.Sleep(10 * time.Millisecond)
	if n, err := s.Merge("ava_one", p.Visits); err != nil || n != 0 {
		t.Fatalf("second merge %d %v", n, err)
	}
	info2, _ := os.Stat(Path(dir, "pc-1"))
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Error("an idempotent read wrote the file")
	}
	// Firestorm pruned the first two and added one: ours keeps all five.
	pruned := ParseHistory([]byte(strings.Join(strings.Split(sample, "\n")[3:], "\n") +
		"{'date':d\"2026-11-05T10:00:00Z\",'global_pos':[r9,r9,r9],'slurl':'','title':'New, Place'}\n"))
	if n, err := s.Merge("ava_one", pruned.Visits); err != nil || n != 1 {
		t.Fatalf("pruned merge %d %v", n, err)
	}
	f, warn, err := s.Read()
	if err != nil || warn != "" || len(f.Seen["ava_one"]) != 5 {
		t.Fatalf("kept %d, %q %v", len(f.Seen["ava_one"]), warn, err)
	}
	if _, err := os.Stat(Path(dir, "pc-1") + archive.SortingBakSuffix); err != nil {
		t.Error("no .bak copy kept")
	}
	// A fresh store reads the same.
	f2, _, _ := Open(dir, "pc-1").Read()
	if len(f2.Seen["ava_one"]) != 5 || !f2.Seen["ava_one"][0].At.Before(f2.Seen["ava_one"][4].At) {
		t.Error("not kept in time order")
	}
	if trips, changes := Count(dir, "pc-1"); trips != 5 || changes != 0 {
		t.Errorf("count %d %d", trips, changes)
	}
}

func TestStoreDamagedRefusesSaves(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, "pc-1")
	p := ParseHistory([]byte(sample))
	s.Merge("ava_one", p.Visits)
	s.Merge("ava_one", []Visit{{At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Title: "X, Y"}})
	os.WriteFile(Path(dir, "pc-1"), []byte("{broken"), 0o644)
	s2 := Open(dir, "pc-1")
	f, warn, err := s2.Read()
	if err != nil || !strings.Contains(warn, "damaged") || len(f.Seen["ava_one"]) != 4 {
		t.Fatalf("%q %v %d", warn, err, len(f.Seen["ava_one"]))
	}
	if _, err := s2.Add(time.Now(), nil, Entry{Kind: KindPin, Trip: "x", On: true}); err == nil {
		t.Error("a damaged file took a save")
	}
}

func TestDeriveUndoRedo(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, "pc-1")
	now := time.Now()
	add := func(e Entry) Entry {
		out, err := s.Add(now, nil, e)
		if err != nil {
			t.Fatal(err)
		}
		return out[0]
	}
	d := add(Entry{Kind: KindTrip, Trip: "a/1", Details: &Details{Name: "Date night", Notes: "lanterns"}})
	pin := add(Entry{Kind: KindPin, Trip: "a/1", On: true})
	add(Entry{Kind: KindPictures, Trip: "a/1", Pictures: []string{strings.Repeat("a", 64) + ".jpg"}})
	f, _, _ := s.Read()
	st := Derive(f.Entries)
	if st.Details["a/1"].Name != "Date night" || !st.Pinned["a/1"] || len(st.Pictures["a/1"]) != 1 {
		t.Fatalf("state %+v", st)
	}
	add(Entry{Kind: KindUndo, Ref: pin.ID})
	add(Entry{Kind: KindUndo, Ref: d.ID})
	f, _, _ = s.Read()
	st = Derive(f.Entries)
	if st.Pinned["a/1"] || st.Details["a/1"].Name != "" {
		t.Fatal("undo did not take")
	}
	if err := st.CheckUndo(d.ID); err == nil {
		t.Error("undid twice")
	}
	add(Entry{Kind: KindRedo, Ref: d.ID})
	f, _, _ = s.Read()
	if Derive(f.Entries).Details["a/1"].Notes != "lanterns" {
		t.Error("redo did not take")
	}
	if len(Pictures(f.Entries)) != 1 {
		t.Error("pictures not listed")
	}
}

func TestParseOrigin(t *testing.T) {
	o, ok := ParseOrigin("Teleport completed from http://maps.secondlife.com/secondlife/Brindle%20Cove/128/64/22")
	if !ok || o.Region != "Brindle Cove" || o.Pos != [3]int{128, 64, 22} || !o.HasPos {
		t.Fatalf("%+v %v", o, ok)
	}
	o, ok = ParseOrigin("Teleport completed from <http://maps.secondlife.com/secondlife/%C3%96lm%C3%BChle/1/2/3>")
	if !ok || o.Region != "Ölmühle" {
		t.Fatalf("%+v %v", o, ok)
	}
	if _, ok := ParseOrigin("Teleport completed from somewhere nice"); ok {
		t.Error("read a line with no link")
	}
}

func TestMatchOrigins(t *testing.T) {
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skip("no time zone data")
	}
	at := func(s string) time.Time { tt, _ := time.Parse(time.RFC3339, s); return tt }
	visits := []Visit{ // oldest first, as travel.json keeps them
		{At: at("2026-03-29T01:10:00Z")}, // 02:10 BST; 01:10 local never happened
		{At: at("2026-07-01T12:00:30Z")}, // 13:00:30 BST
		{At: at("2026-07-01T12:30:10Z")}, // two lines claim it
		{At: at("2026-07-01T14:00:00Z")},
		{At: at("2026-07-01T14:01:00Z")}, // one line could be either of these two
		{At: at("2026-10-25T00:30:20Z")}, // 01:30 BST, the first of the two 01:30s
	}
	o := Origin{Region: "Somewhere"}
	lines := []OriginLine{
		{Day: "2026-07-01", Time: "13:00", Origin: o},
		{Day: "2026-07-01", Time: "13:30", Origin: o},
		{Day: "2026-07-01", Time: "13:30:40", Origin: o},
		{Day: "2026-07-01", Time: "15:00", Origin: o},
		{Day: "2026-10-25", Time: "01:30", Origin: o},
		{Day: "2026-03-29", Time: "01:10", Origin: o},
		{Day: "2026-07-01", Time: "20:00", Origin: o}, // no arrival near it
	}
	m := MatchOrigins(visits, lines, loc)
	if _, ok := m[1]; !ok {
		t.Error("a plain match was missed")
	}
	if _, ok := m[2]; ok {
		t.Error("an arrival two lines claim was matched")
	}
	if _, ok := m[3]; ok {
		t.Error("an ambiguous line was matched")
	}
	if _, ok := m[5]; !ok {
		t.Error("the hour the clocks go back was not matched")
	}
	if _, ok := m[0]; ok {
		t.Error("a time that never happened was matched")
	}
	if len(m) != 2 {
		t.Errorf("%d matches", len(m))
	}
}

func TestBuildFilterStats(t *testing.T) {
	at := func(s string) time.Time { tt, _ := time.Parse(time.RFC3339, s); return tt }
	seen := map[string][]Visit{"ava_one": {
		{At: at("2026-10-01T10:00:00Z"), Pos: [3]float64{256, 256, 20}, Title: "Shop, Brindle Cove"},
		{At: at("2026-10-01T10:30:00Z"), Pos: [3]float64{512, 256, 20}, Title: "Beach, Fernwick"},
		{At: at("2026-12-01T09:00:00Z"), Pos: [3]float64{256, 256, 20}, Title: "Home, Brindle Cove"},
	}}
	k := TripKey("ava_one", seen["ava_one"][1])
	st := State{Details: map[string]Details{k: {Notes: "sandcastles", Origin: "Typed Isle"}}, Pinned: map[string]bool{k: true}, Hidden: map[string]bool{}, Pictures: map[string][]string{}}
	trips, regions := Build(seen, []string{"ava_one"}, st, map[string]Origin{k: {Region: "Chat Isle"}}, time.UTC)
	if len(trips) != 3 || trips[0].Region != "Brindle Cove" || trips[2].StaySec != 1800 || trips[0].StaySec != -1 {
		t.Fatalf("%+v", trips)
	}
	if regions[RegionKey("brindle cove")].Count != 2 || trips[0].Visits != 2 {
		t.Error("region visits")
	}
	if trips[1].From == nil || trips[1].From.Region != "Typed Isle" || trips[1].From.How != "you" {
		t.Error("what the user typed should win")
	}
	if got := (Filter{Text: "SANDCASTLE"}).Apply(trips); len(got) != 1 {
		t.Error("notes not searched")
	}
	if got := (Filter{Pinned: true}).Apply(trips); len(got) != 1 {
		t.Error("pinned only")
	}
	if got := (Filter{Since: "2026-11-01"}).Apply(trips); len(got) != 1 {
		t.Error("date range")
	}
	s := MakeStats(trips, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	if s.Trips != 3 || s.Regions != 2 || s.ThisMonth != 1 || s.LastMonth != 0 || len(s.Months) != 3 || !s.Months[1].Gap || s.Top[0].Count != 2 || s.Pinned != 1 || s.Noted != 1 {
		t.Errorf("stats %+v", s)
	}
	if s.Busiest.Day != "2026-10-01" || s.Busiest.Count != 2 {
		t.Errorf("busiest %+v", s.Busiest)
	}
}

func TestTripsIgnoreOwnFolder(t *testing.T) {
	// Nothing in this package writes outside the notebook folder.
	dir := t.TempDir()
	fs := filepath.Join(dir, "firestorm")
	os.MkdirAll(fs, 0o755)
	s := Open(filepath.Join(dir, "data"), "pc")
	s.Merge("a", ParseHistory([]byte(sample)).Visits)
	entries, _ := os.ReadDir(fs)
	if len(entries) != 0 {
		t.Error("wrote into another folder")
	}
}

// Stays over a day are left out of Longest stays and Quickest hops, and
// counted (2026-12-05).
func TestStatsCapStays(t *testing.T) {
	var trips []Trip
	for i, sec := range []int{-1, 500000, 86401, MaxStay, 3600, 60} {
		trips = append(trips, Trip{Key: string(rune('a' + i)), Day: "2026-11-01", Time: "10:00", Region: "Brindle Cove", StaySec: sec})
	}
	s := MakeStats(trips, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	if s.LongOut != 2 || len(s.Longest) != 3 || s.Longest[0].Sec != MaxStay || s.Quickest[0].Sec != 60 {
		t.Errorf("long out %d, longest %+v, quickest %+v", s.LongOut, s.Longest, s.Quickest)
	}
	for _, x := range append(s.Longest, s.Quickest...) {
		if x.Sec > MaxStay {
			t.Errorf("a stay over a day counted: %d", x.Sec)
		}
	}
}
