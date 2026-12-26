package query

import (
	"reflect"
	"regexp"
	"testing"
)

func w(s string) Text { return Text{Value: s} }

func TestParse(t *testing.T) {
	tests := []struct {
		in   string
		want Node
	}{
		{"", nil},
		{"lighthouse", w("lighthouse")},
		{"lighthouse boots", And{[]Node{w("lighthouse"), w("boots")}}},
		{"lighthouse AND (boots OR coat) NOT bot", And{[]Node{
			w("lighthouse"), Or{[]Node{w("boots"), w("coat")}}, Not{w("bot")},
		}}},
		{"a OR b c", Or{[]Node{w("a"), And{[]Node{w("b"), w("c")}}}}},
		{"not and or", And{[]Node{w("not"), w("and"), w("or")}}}, // lower case: plain words
		{`"new boots"`, Text{Value: "new boots", Phrase: true}},
		{`“new boots”`, Text{Value: "new boots", Phrase: true}}, // curly quotes from a phone
		{"light*", Text{Value: "light*", Wildcard: true}},
		{"boots NEAR lighthouse", Near{A: w("boots"), B: w("lighthouse"), Within: DefaultNear}},
		{`boots NEAR/3 "the dock"`, Near{A: w("boots"), B: Text{Value: "the dock", Phrase: true}, Within: 3}},
		{"/b[o0]{2}ts/", Regex{Pattern: "b[o0]{2}ts"}},
		{`/a\/b/`, Regex{Pattern: "a/b"}},
		{"/me", w("/me")},
		{`from:"Maple Fairweather" in:Market`, And{[]Node{Filter{"from", "Maple Fairweather"}, Filter{"in", "Market"}}}},
		{"type:Groups after:2026-11", And{[]Node{Filter{"type", "group"}, Filter{"after", "2026-11"}}}},
		{"10:30", w("10:30")}, // unknown "field" is just text
		{"NOT bot", Not{w("bot")}},
	}
	for _, tc := range tests {
		got, err := Parse(tc.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", tc.in, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Parse(%q)\n got  %#v\n want %#v", tc.in, got, tc.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{
		"(boots", "boots)", `"open`, "boots AND", "OR boots", "type:spaceship",
		"before:yesterday", "from:", "boots NEAR (a OR b)", "NEAR/0", "()", `""`,
	} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) should fail", in)
		} else if _, ok := err.(*Error); !ok {
			t.Errorf("Parse(%q) should give a user-facing error, got %T", in, err)
		}
	}
}

func TestParsePeriod(t *testing.T) {
	tests := []struct{ in, start, next string }{
		{"2026-11-14", "2026-11-14", "2026-11-15"},
		{"2026/11/30", "2026-11-30", "2026-12-01"},
		{"2026-11", "2026-11-01", "2026-12-01"},
		{"2026-12", "2026-12-01", "2027-01-01"},
		{"2026", "2026-01-01", "2027-01-01"},
	}
	for _, tc := range tests {
		p, err := ParsePeriod(tc.in)
		if err != nil || p.Start != tc.start || p.Next != tc.next {
			t.Errorf("ParsePeriod(%q) = %+v, %v", tc.in, p, err)
		}
	}
}

func TestWildcards(t *testing.T) {
	re := regexp.MustCompile(WildcardRegex("light*house"))
	if !re.MatchString("the LIGHTHOUSE") || re.MatchString("light in the house") {
		t.Error("* should match within one word only")
	}
	if got := WildcardLike("50%_b?ot*"); got != `%50\%\_b_ot%%` {
		t.Errorf("WildcardLike = %q", got)
	}
}

func TestNearMatch(t *testing.T) {
	a := regexp.MustCompile("(?i)boots")
	b := regexp.MustCompile("(?i)lighthouse")
	text := "meet at the lighthouse around 8, bring the new boots"
	if !NearMatch(text, a, b, 10) {
		t.Error("6 words apart should match within 10")
	}
	if NearMatch(text, a, b, 3) {
		t.Error("6 words apart should not match within 3")
	}
}

func TestHighlight(t *testing.T) {
	n, _ := Parse(`lighthouse NOT bot "new boots"`)
	got := NewHighlighter(n).Parts("meet at the Lighthouse, bring the new boots")
	want := []Part{
		{Text: "meet at the "}, {Text: "Lighthouse", Hit: true},
		{Text: ", bring the "}, {Text: "new boots", Hit: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v", got)
	}
	// Terms under NOT are not marked.
	if parts := NewHighlighter(n).Parts("bot"); len(parts) != 1 || parts[0].Hit {
		t.Errorf("NOT terms should not be highlighted: %#v", parts)
	}
}
