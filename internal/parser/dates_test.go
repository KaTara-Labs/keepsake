package parser

import (
	"strings"
	"testing"
)

// Made-up names only.

func parseOne(t *testing.T, line string) Entry {
	t.Helper()
	es := Parse([]byte(line+"\n"), FileInfo{Chat: "Bramble Oakes", Type: TypeIM}, nil)
	if len(es) != 1 {
		t.Fatalf("%q: %d entries, want 1", line, len(es))
	}
	return es[0]
}

func TestNewTimeShapes(t *testing.T) {
	for _, tc := range []struct{ line, time string }{
		{"[20.42]  Bramble Oakes: hi", "20:42"},
		{"[20.42.15]  Bramble Oakes: hi", "20:42:15"},
		{"[8:42 p.m.]  Bramble Oakes: hi", "20:42"},
		{"[8.42pm]  Bramble Oakes: hi", "20:42"},
		{"[8:42 P. M.]  Bramble Oakes: hi", "20:42"},
		{"[8:42a.m.]  Bramble Oakes: hi", "08:42"},
		{"[12:00 a.m.]  Bramble Oakes: hi", "00:00"},
		{"[12.05 am]  Bramble Oakes: hi", "00:05"},
		{"[12:00 p.m.]  Bramble Oakes: hi", "12:00"},
		{"[12:30:15 PM]  Bramble Oakes: hi", "12:30:15"}, // an earlier version's shape
		{"[12:30:15 p.m.]  Bramble Oakes: hi", "12:30:15"},
	} {
		e := parseOne(t, tc.line)
		if e.Time != tc.time || e.Kind != KindMessage || e.Speaker != "Bramble Oakes" || e.Text != "hi" {
			t.Errorf("%q: got time %q kind %s speaker %q text %q", tc.line, e.Time, e.Kind, e.Speaker, e.Text)
		}
		if e.Date != "" || e.DateSource != DateUnknown || e.DateKey != "" {
			t.Errorf("%q: a time-only line got date %q (%s) key %q", tc.line, e.Date, e.DateSource, e.DateKey)
		}
	}
	// Not times: the line stays as written, with no clock.
	for _, line := range []string{"[13:00 pm]  Bramble Oakes: hi", "[0:00 a.m.]  Bramble Oakes: hi", "[20.75]  Bramble Oakes: hi", "[24.00]  x"} {
		if e := parseOne(t, line); e.Kind != KindRaw || e.Time != "" {
			t.Errorf("%q: read as a timestamp (%s, %q)", line, e.Kind, e.Time)
		}
	}
}

func TestNewDateShapes(t *testing.T) {
	for _, tc := range []struct {
		line, date string
		src        DateSource
		key        string
	}{
		{"[14/12/2026 20:42]  Bramble Oakes: hi", "2026-12-14", DateWritten, "~"},
		{"[12/14/2026 8:42 PM]  Bramble Oakes: hi", "2026-12-14", DateWritten, "~"},
		{"[14.12.2026 20.42]  Bramble Oakes: hi", "2026-12-14", DateWritten, "~"},
		{"[14-12-26 20:42]  Bramble Oakes: hi", "2026-12-14", DateWritten, "~"},
		{"[14 12 2026 20:42]  Bramble Oakes: hi", "2026-12-14", DateWritten, "~"},
		{"[14/12/2026, 8:42 p.m.]  Bramble Oakes: hi", "2026-12-14", DateWritten, "~"},
		{"[05/05/2026 10:00]  Bramble Oakes: hi", "2026-05-05", DateWritten, "~"}, // the same either way
		{"[31/12/99 23:59]  Bramble Oakes: hi", "1999-12-31", DateWritten, "~"},
		{"[01/02/69 10:00]  Bramble Oakes: hi", "", DateUnknown, "~"}, // 2069, and the order is not known
		{"[03/04/2026 10:00]  Bramble Oakes: hi", "", DateUnknown, "~"},
		// Year first never needs an order, and is fingerprinted by its date.
		{"[2026.12.14 20:42]  Bramble Oakes: hi", "2026-12-14", DateWritten, ""},
		{"[2026/1/5 8:42 p.m.]  Bramble Oakes: hi", "2026-01-05", DateWritten, ""},
		{"[2026-12-14T20:42]  Bramble Oakes: hi", "2026-12-14", DateWritten, ""},
		{"[99/12/31 23:59]  Bramble Oakes: hi", "1999-12-31", DateWritten, ""},
		// The year is last unless the first number is above 31, so this is
		// 26 December 2014 (the only real date that way round).
		{"[26-12-14 20:42]  Bramble Oakes: hi", "2014-12-26", DateWritten, "~"},
	} {
		e := parseOne(t, tc.line)
		if e.Date != tc.date || e.DateSource != tc.src || e.DateKey != tc.key {
			t.Errorf("%q: got %q %s key %q, want %q %s key %q", tc.line, e.Date, e.DateSource, e.DateKey, tc.date, tc.src, tc.key)
		}
		if e.Kind != KindMessage || e.Text != "hi" {
			t.Errorf("%q: kind %s text %q", tc.line, e.Kind, e.Text)
		}
	}
	// Not dates: kept as written, never dropped.
	for _, line := range []string{"[31/31/2026 10:00]  x", "[2026/02/30 10:00]  x", "[14/12/2026 25:00]  x", "[123/12/2026 10:00]  x", "[14/12-2026 10:00]  x", "[2026/12/2026 10:00]  x"} {
		if e := parseOne(t, line); e.Kind != KindRaw {
			t.Errorf("%q: read as a timestamp", line)
		}
	}
}

func TestTwoDigitYear(t *testing.T) {
	for in, want := range map[int]int{0: 2000, 26: 2026, 69: 2069, 70: 1970, 99: 1999} {
		if got := twoDigitYear(in); got != want {
			t.Errorf("twoDigitYear(%d) = %d, want %d", in, got, want)
		}
	}
}

func dates(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Date+"/"+string(e.DateSource))
	}
	return out
}

func TestDayMonthOrderRules(t *testing.T) {
	im := FileInfo{Chat: "Bramble Oakes", Type: TypeIM}
	for _, tc := range []struct {
		name string
		info FileInfo
		file string
		want []string
	}{
		{"rule 1: a day above 12 means day first", im,
			"[03/04/2026 10:00]  Bramble Oakes: a\n[14/04/2026 10:00]  Bramble Oakes: b\n",
			[]string{"2026-04-03/written", "2026-04-14/written"}},
		{"rule 1: a second number above 12 means month first", im,
			"[03/04/2026 10:00]  Bramble Oakes: a\n[04/14/2026 10:00]  Bramble Oakes: b\n",
			[]string{"2026-03-04/written", "2026-04-14/written"}},
		{"rule 2: the order that never goes backwards", im,
			"[03/04/2026 23:50]  Bramble Oakes: a\n[04/03/2026 00:10]  Bramble Oakes: b\n",
			[]string{"2026-03-04/written", "2026-04-03/written"}},
		{"rule 2: both forward settles nothing", im,
			"[03/04/2026 10:00]  Bramble Oakes: a\n[03/04/2026 10:05]  Bramble Oakes: b\n",
			[]string{"/unknown", "/unknown"}},
		{"rule 3: the file name's day", FileInfo{Chat: "Nearby chat", Type: TypeNearby, DateHint: "2026-04-03"},
			"[03/04/2026 10:00]  Bramble Oakes: a\n[03/04/2026 10:05]  Bramble Oakes: b\n",
			[]string{"2026-04-03/written", "2026-04-03/written"}},
		{"rule 3: the file name's month", FileInfo{Chat: "Bramble Oakes", Type: TypeIM, DateHint: "2026-03"},
			"[03/04/2026 10:00]  Bramble Oakes: a\n",
			[]string{"2026-03-04/written"}},
		{"rule 3: a hint neither order fits settles nothing", FileInfo{Chat: "Bramble Oakes", Type: TypeIM, DateHint: "2025-01"},
			"[03/04/2026 10:00]  Bramble Oakes: a\n",
			[]string{"/unknown"}},
		{"orders mixed in one file: only sure lines get a date", im,
			"[13/04/2026 10:00]  Bramble Oakes: a\n[04/13/2026 10:00]  Bramble Oakes: b\n[03/04/2026 10:00]  Bramble Oakes: c\n",
			[]string{"2026-04-13/written", "2026-04-13/written", "/unknown"}},
	} {
		es := Parse([]byte(tc.file), tc.info, nil)
		got := dates(es)
		if strings.Join(got, " ") != strings.Join(tc.want, " ") {
			t.Errorf("%s:\n got  %v\n want %v", tc.name, got, tc.want)
		}
	}
}

// A time-only line after a date the file could not settle gets no date,
// not the file name's, and a DateKey that names the date it follows.
func TestTimeOnlyAfterUnsettledDate(t *testing.T) {
	file := "[03/04/2026 23:50]  Bramble Oakes: a\n[23:55]  Bramble Oakes: b\n[00:05]  Bramble Oakes: c\n"
	es := Parse([]byte(file), FileInfo{Chat: "Bramble Oakes", Type: TypeIM, DateHint: "2026-03"}, nil)
	// The hint settles it month first here, so the dates carry on.
	if got := strings.Join(dates(es), " "); got != "2026-03-04/written 2026-03-04/inferred 2026-03-05/inferred" {
		t.Errorf("settled by the hint: %s", got)
	}
	if es[1].DateKey != "~03/04/2026+0" || es[2].DateKey != "~03/04/2026+1" {
		t.Errorf("keys %q %q", es[1].DateKey, es[2].DateKey)
	}
	es = Parse([]byte(file), FileInfo{Chat: "Bramble Oakes", Type: TypeIM, DateHint: "2025-01"}, nil)
	if got := strings.Join(dates(es), " "); got != "/unknown /unknown /unknown" {
		t.Errorf("unsettled: %s", got)
	}
	if es[1].DateKey != "~03/04/2026+0" || es[2].DateKey != "~03/04/2026+1" {
		t.Errorf("keys %q %q", es[1].DateKey, es[2].DateKey)
	}
}

// Once a line in an earlier version's shape is met, the file is read
// exactly as before: a continuation line that looks like a new-shape stamp
// stays part of its message.
func TestEarlierShapesWinFromTheirFirstLine(t *testing.T) {
	file := "[2026/11/14 20:42]  Maple Fairweather: prices\n[20.42] lamp\n[14/12/2026 20:42] rug\n[2026/11/14 20:43]  Maple Fairweather: ok\n"
	es := Parse([]byte(file), FileInfo{Chat: "Maple Fairweather", Type: TypeIM}, nil)
	if len(es) != 2 || es[0].Lines != 3 || es[0].Text != "prices\n[20.42] lamp\n[14/12/2026 20:42] rug" {
		t.Fatalf("got %d entries: %+v", len(es), es)
	}
	for _, e := range es {
		if e.DateKey != "" {
			t.Errorf("an earlier shape got a DateKey %q", e.DateKey)
		}
	}
	// New-shape lines before the first earlier-shape line are read.
	file = "[14/12/2026 20:40]  Maple Fairweather: first\n[2026/12/14 20:42]  Maple Fairweather: second\n[14/12/2026 20:43] third\n"
	es = Parse([]byte(file), FileInfo{Chat: "Maple Fairweather", Type: TypeIM}, nil)
	if len(es) != 2 || es[0].Date != "2026-12-14" || es[1].Lines != 2 {
		t.Fatalf("got %+v", es)
	}
}

// The first part of a file still being written gives the same entries, and
// above all the same fingerprint dates, as the whole file, even when a
// later line settles the order.
func TestOrderSettledLaterKeepsFingerprints(t *testing.T) {
	head := "[03/04/2026 10:00]  Bramble Oakes: a\n[10.05]  Bramble Oakes: b\n[03/04/2026 10:06]  Bramble Oakes: a\n"
	full := head + "[14/04/2026 09:00]  Bramble Oakes: c\n"
	info := FileInfo{Chat: "Bramble Oakes", Type: TypeIM}
	p, f := Parse([]byte(head), info, nil), Parse([]byte(full), info, nil)
	if p[0].Date != "" || f[0].Date != "2026-04-03" {
		t.Fatalf("dates: head %q, full %q", p[0].Date, f[0].Date)
	}
	for i := range p {
		if p[i].FingerprintDate() != f[i].FingerprintDate() || p[i].Occurrence != f[i].Occurrence || p[i].Stamp != f[i].Stamp {
			t.Errorf("entry %d: head %q/%d, full %q/%d", i, p[i].FingerprintDate(), p[i].Occurrence, f[i].FingerprintDate(), f[i].Occurrence)
		}
	}
	if p[2].Occurrence != 0 || p[0].Occurrence != 0 {
		t.Errorf("same text, different stamps are not repeats")
	}
}

// "[10:05]" is a shape earlier versions read, so from it on the file is
// read as before and a later "[03/04/2026 10:06]" is part of its message.
// That is the price of never changing what is archived already.
func TestTimeOnlyInAnEarlierShapeClosesTheGate(t *testing.T) {
	file := "[03/04/2026 10:00]  Bramble Oakes: a\n[10:05]  Bramble Oakes: b\n[03/04/2026 10:06]  Bramble Oakes: c\n"
	es := Parse([]byte(file), FileInfo{Chat: "Bramble Oakes", Type: TypeIM}, nil)
	if len(es) != 2 || es[1].Lines != 2 || es[1].Text != "b\n[03/04/2026 10:06]  Bramble Oakes: c" {
		t.Fatalf("got %+v", es)
	}
}

func TestReadStampDate(t *testing.T) {
	if _, ok := ReadStampDate("2026/11/14 20:42"); ok {
		t.Error("an earlier shape needs no reading")
	}
	d, ok := ReadStampDate("03/04/2026 8:42 p.m.")
	if !ok || !d.Ambiguous() || d.Text != "03/04/2026" {
		t.Fatalf("%+v %v", d, ok)
	}
	if a, _ := d.In(OrderDMY); a != "2026-04-03" {
		t.Error(a)
	}
	if b, _ := d.In(OrderMDY); b != "2026-03-04" {
		t.Error(b)
	}
	if !NeedsOrder("03/04/2026 10:00") || NeedsOrder("13/04/2026 10:00") || NeedsOrder("2026.04.03 10:00") || NeedsOrder("10:00") {
		t.Error("NeedsOrder")
	}
	if d, _ := ReadStampDate("13/04/2026 10:00"); d.OrderSure() != OrderDMY {
		t.Error("OrderSure dmy")
	}
	if d, _ := ReadStampDate("04/13/2026 10:00"); d.OrderSure() != OrderMDY {
		t.Error("OrderSure mdy")
	}
}

func TestUnknownStamps(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 25; i++ {
		b.WriteString("[14-Dec-2026 20:42]  Bramble Oakes: hello\n")
	}
	es := Parse([]byte(b.String()), FileInfo{Chat: "Bramble Oakes", Type: TypeIM}, nil)
	if got := strings.Join(func() []string {
		var raw []string
		for _, e := range es {
			raw = append(raw, e.Raw)
		}
		return raw
	}(), ""); got != b.String() {
		t.Fatal("lines were lost")
	}
	u, s := UnknownStamps(es)
	if u != 25 || s != 0 || !ManyUnknown(u, s) {
		t.Errorf("unknown %d stamped %d", u, s)
	}
	es = Parse([]byte("[2026/11/14 20:42]  Maple Fairweather: a\n[14-Dec-2026] b\n"), FileInfo{Chat: "Maple Fairweather", Type: TypeIM}, nil)
	if u, s := UnknownStamps(es); u != 1 || s != 1 || ManyUnknown(u, s) {
		t.Errorf("unknown %d stamped %d", u, s)
	}
}
