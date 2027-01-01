package debugreport

import (
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
)

// Letters and digits of many scripts, each of which must be masked.
var scripts = map[string]string{
	"Latin with accents": "Zoë Étoile ŁÓDŹ ß ǅ ªº",
	"Cyrillic":           "Привет Мир 42",
	"Greek":              "Καλημέρα Ωμέγα",
	"Arabic":             "مرحبا ١٢٣٤ ۴۵۶",
	"Hebrew":             "שלום עולם",
	"Devanagari":         "नमस्ते १२३",
	"Thai":               "สวัสดี ๑๒๓",
	"Chinese":            "你好世界 二〇二六",
	"Japanese":           "こんにちは カタカナ ｶﾀｶﾅ １２３",
	"Korean":             "안녕하세요",
	"Georgian":           "გამარჯობა",
	"Cherokee":           "ᏣᎳᎩ ꮳꮃꭹ",
	"fancy letters":      "𝓦𝓻𝓮𝓷 𝕄𝕒𝕣𝕝𝕠𝕨 𝟙𝟚𝟛 ⓦⓡⓔⓝ 🅆 ½ Ⅷ",
	"full width":         "Ｗｒｅｎ ９９",
	"decomposed":         "Zoe\u0308 E\u0301toile",
	"emoji":              "🦊🌙 1️⃣ 🇫🇷",
	"hidden":             "a\u200db\u2060c\u202ed \U000e0041\U000e0042",
}

var marks = regexp.MustCompile(`<(space|hidden|symbol|bad)>`)

// onlyMasks says whether a masked text holds nothing of the original: no
// letter but x and X, no digit, and ASCII only.
func onlyMasks(t *testing.T, what, masked string) {
	t.Helper()
	for _, r := range marks.ReplaceAllString(masked, "") {
		if r > 0x7e || r < ' ' || unicode.IsLetter(r) && r != 'x' && r != 'X' || unicode.IsDigit(r) {
			t.Errorf("%s: %q is left in %q", what, r, masked)
			return
		}
	}
}

func TestMasksEveryScript(t *testing.T) {
	for name, s := range scripts {
		onlyMasks(t, name+", Exact", Exact(s))
		onlyMasks(t, name+", Words", Words(s))
		for _, line := range []string{
			"[2026/12/31 20:42]  " + s + ": " + s,
			"[2026/12/31 20:42] " + s,
			"[" + s + " 7] " + s + ": hi", "[" + s + "] x: y", s, s + ": " + s, "20:42 " + s + ": a",
			"2026-12-31 20:42 " + s + ": a",
		} {
			shape, _ := Line(line)
			if !strings.HasPrefix(shape, "(empty") {
				onlyMasks(t, name+", Line", shape)
			}
		}
	}
	// Every letter and number there is, one by one.
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xd800 && r < 0xe000 {
			continue
		}
		m := Exact(string(r))
		switch {
		case unicode.IsLetter(r) && m != "x" && m != "X":
			t.Fatalf("letter %U shows as %q", r, m)
		case unicode.IsNumber(r) && m != "#":
			t.Fatalf("number %U shows as %q", r, m)
		case r > 0x7e && m != "" && m != "x" && m != "X" && m != "#" && !marks.MatchString(m):
			t.Fatalf("%U shows as %q", r, m)
		}
	}
	if got := Exact("a\xffb"); got != "x<bad>x" {
		t.Errorf("a broken byte: %q", got)
	}
}

func TestLineShapes(t *testing.T) {
	for _, c := range []struct{ line, shape, speaker string }{
		{"[2026/11/14 20:42]  Wren Holloway: On my way", "[####/##/## ##:##]  Xxxx Xxxx: xxxx", "Wren Holloway"},
		{"[2026-11-14 8:42 PM] wren.holloway: hi\r", "[####-##-## #:## XX] xxxx.xxxx: xxxx", "wren.holloway"},
		{"[14 Dec 2026 20.42] Old Moon (marlow.finch42): hi", "[## Xxx #### ##.##] Xxxx Xxxx (xxxx.xxxx#): xxxx", "Old Moon (marlow.finch42)"},
		{"[20:42] WREN: ", "[##:##] XXXX: ", "WREN"},
		{"[20:42] Wren waves", "[##:##] xxxx", ""},
		{"[2026/11/14\u202f20:42] Wren: hi", "[####/##/##<space>##:##] Xxxx: xxxx", "Wren"},
		{"\ufeff[2026/11/14 20:42] Wren: hi", "<hidden>[####/##/## ##:##] Xxxx: xxxx", "Wren"},
		{"2026-11-14 20:42 Wren: hi", "####-##-## ##:## Xxxx: xxxx", "Wren"},
		{"[my secret] is out", "xxxx", ""},
		{"  carried on to a second line", "  xxxx", ""},
		{"https://example.com/wren", "xxxx", ""},
		{"", "(empty line)", ""},
		{"[20:42] 🦊 Wren 🦊🦊: hi", "[##:##] <symbol> Xxxx <symbol>: xxxx", "🦊 Wren 🦊🦊"},
	} {
		shape, speaker := Line(c.line)
		if shape != c.shape || speaker != c.speaker {
			t.Errorf("%q:\n got %q, %q\nwant %q, %q", c.line, shape, speaker, c.shape, c.speaker)
		}
	}
	// How long a name is does not show, nor how long the line is.
	a, _ := Line("[20:42] Al Oh: hi")
	b, _ := Line("[20:42] Bartholomew Featherstonehaugh: " + strings.Repeat("a long story ", 90))
	if a != b {
		t.Errorf("%q and %q differ", a, b)
	}
	if s, _ := Line("[20:42] " + strings.Repeat("A-b.", 25) + ": hi"); len(s) > maxShape+3 {
		t.Errorf("a shape of %d characters", len(s))
	}
}

func TestShapesAreCountedAndCapped(t *testing.T) {
	var s Shapes
	for range 3 {
		s.File()
		s.Add("a")
		s.Add("a")
	}
	s.Add("b")
	s.Add("c")
	top, more := s.Top(2)
	if len(top) != 2 || more != 1 || top[0].Text != "a" || top[0].Lines != 6 || top[0].Files != 3 || top[1].Text != "b" {
		t.Errorf("got %+v and %d more", top, more)
	}
	s.Name(Yours, "Wren Holloway")
	if top, _ := s.TopNames(Yours, 5); len(top) != 1 || top[0].Text != "Xxxx Xxxx" {
		t.Errorf("names: %+v", top)
	}
}

// One byte changed anywhere, the fingerprint's own line too, is noticed.
func TestFingerprint(t *testing.T) {
	r := Seal(Top + "\n----- 1. About -----\nChat lines: 2,405,713\n")
	if !Check(r) {
		t.Fatal("an unchanged report does not check")
	}
	for i := range len(r) - 1 {
		b := []byte(r)
		b[i] ^= 1
		if Check(string(b)) {
			t.Fatalf("byte %d changed from %q to %q and it still checks", i, r[i], b[i])
		}
	}
	for what, changed := range map[string]string{
		"a line taken out":  strings.Replace(r, "Chat lines: 2,405,713\n", "", 1),
		"a line put in":     strings.Replace(r, "Chat lines", "one more\nChat lines", 1),
		"text at the end":   r + "x",
		"no marker":         strings.Replace(r, Marker+"\n", "", 1),
		"no last line":      r[:len(r)-66],
		"nothing":           "",
		"only a last line":  strings.Repeat("a", 64),
		"a space at an end": strings.Replace(r, "2,405,713", "2,405,713 ", 1),
	} {
		if Check(changed) {
			t.Errorf("%s: it still checks", what)
		}
	}
	// Mail and chat programs change line ends, and drop the last one.
	if !Check(strings.ReplaceAll(r, "\n", "\r\n")) || !Check(strings.TrimSuffix(r, "\n")) {
		t.Error("other line ends count as a change")
	}
	lines := strings.Split(strings.TrimSuffix(r, "\n"), "\n")
	if len(lines[len(lines)-1]) != 64 || lines[len(lines)-2] != Marker {
		t.Errorf("the last lines are %q", lines[len(lines)-2:])
	}
}

// The first lines, in the order they were asked for.
func TestFirstLines(t *testing.T) {
	lines := strings.Split(Top, "\n")
	for i, want := range []string{
		"Keepsake debug report", "",
		"This holds only numbers and masked shapes. No chat text, names, file names or paths. You can read all of it before you send it.",
		"Do not edit any lines below this line, or the debug report may read as corrupt and become useless.",
		"If anything in it looks private to you, don't send it, and tell us instead.",
	} {
		if lines[i] != want {
			t.Errorf("line %d is %q", i+1, lines[i])
		}
	}
	if !strings.Contains(Top, "The last line lets us check the report was not changed by accident.") {
		t.Error("nothing says what the last line is for")
	}
}

func TestTimings(t *testing.T) {
	ms := time.Millisecond
	a := Timing{Name: "a", Runs: []time.Duration{30 * ms, 10 * ms, 1200 * ms}, Note: "2 lines"}
	if got := a.String(); got != "a: median 30 ms, worst 1,200 ms, 3 runs (2 lines)" {
		t.Error(got)
	}
	b := Timing{Name: "b", Runs: []time.Duration{2405 * ms}}
	if got := b.String(); got != "b: median 2,405 ms, worst 2,405 ms, 1 run  ** over 1 second **" {
		t.Error(got)
	}
	got := Slowest([]Timing{a, {Name: "failed", Failed: "not there"}, b}, 5)
	if len(got) != 2 || got[0].Name != "b" {
		t.Errorf("slowest: %+v", got)
	}
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 2405713: "2,405,713", -1234: "-1,234"} {
		if Num(n) != want {
			t.Errorf("Num(%d) = %q", n, Num(n))
		}
	}
}

func TestThisComputer(t *testing.T) {
	if s := System(); !regexp.MustCompile(`^[A-Za-z]+( [0-9.]+)? \([a-z0-9]+\)$`).MatchString(s) {
		t.Errorf("the system is %q", s)
	}
	if m := Memory(); m != 0 && m < 1<<28 {
		t.Errorf("memory: %d bytes", m)
	}
	if p := PeakMemory(); p != 0 && (p < 1<<20 || p > 1<<40) {
		t.Errorf("peak memory: %d bytes", p)
	}
}
