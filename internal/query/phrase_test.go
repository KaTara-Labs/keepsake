package query

import (
	"strings"
	"testing"
)

// marked is text with what the query marks in [ ].
func marked(t *testing.T, q, text string) string {
	t.Helper()
	n, err := Parse(q)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range NewHighlighter(n).Parts(text) {
		if p.Hit {
			b.WriteString("[" + p.Text + "]")
		} else {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func TestPhraseMeansWholeWords(t *testing.T) {
	for _, tc := range []struct{ q, want string }{
		{`"wren"`, "[Wren], [wren], [Wren]! [Wren]'s ([wren].holloway) [wren]_holloway"},
		{`"wren"`, "Siwren Wrennn wren2 2wren [WREN]"},
		{`"wren"`, "Siwren and [wren]"},
		{`wren`, "Si[wren] [Wren]nn"}, // no quotes: inside words, as always
		{`"new boots"`, "[New boots]! new bootstrap, renew boots, [new boots]"},
		{`"new boots"`, "new red boots, boots new"},
		{`" wren "`, "[wren]"},
		{`"zoe"`, "[Zoë] [zoe] [Zoe\u0308] Zoeys zoën"},
		{`"zoë"`, "[Zoe] [ZOË]"},
		{`"wren's"`, "[Wren's] wren"},
		{`"10"`, "[10]:30, 100, [10]% v10"},
		{`"c++"`, "[C++] or [c++]11"},
		{`"灯台"`, "古い[灯台]の下で"},
		{`"コーヒー"`, "朝の[コーヒー]を飲む"},
		{`"สวัสดี"`, "คุณ[สวัสดี]ครับ"},
		{`"2026"`, "[2026]年"},
		{`"🎉"`, "yay[🎉]party[🎉] [🎉]"},
		{`"👍"`, "ok[👍]🏽"},
		{`"boots"`, "[boots]❤️[boots]"},
		{`"маяк"`, "Старый [Маяк], маяки"},
		{`"कम"`, "[कम] कमी"},
	} {
		plain := strings.NewReplacer("[", "", "]", "").Replace(tc.want)
		if got := marked(t, tc.q, plain); got != tc.want {
			t.Errorf("%s\n got  %s\n want %s", tc.q, got, tc.want)
		}
	}
}

func TestNearWithQuotesKeepsWordsWhole(t *testing.T) {
	near := func(q, text string) bool {
		n, err := Parse(q)
		if err != nil {
			t.Fatal(err)
		}
		v := n.(Near)
		a, _ := Compile(PatternFor(v.A))
		b, _ := Compile(PatternFor(v.B))
		return NearMatch(text, a, b, v.Within)
	}
	if !near(`"boot" NEAR "light"`, "one boot by the light") || near(`"boot" NEAR "light"`, "one boot by the lighthouse") ||
		!near(`boot NEAR light`, "boots by the lighthouse") {
		t.Error("NEAR should keep quoted words whole and find plain ones inside words")
	}
}
