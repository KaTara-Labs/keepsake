package export

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

// Made-up names and lines only.

func write(t *testing.T, o Options, lines ...Line) string {
	t.Helper()
	var b bytes.Buffer
	x, err := New(&b, o)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		x.Line(l)
	}
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func opts(format string) Options {
	return Options{Format: format, Product: "Keepsake", Version: "0.17.0", Title: "Maple Fairweather", What: "One whole day",
		First: "2026-11-14", Last: "2026-11-15", Today: "2026-12-04", Source: true, Matches: true, Chats: []string{"Maple Fairweather"}}
}

var sample = []Line{
	{Day: "2026-11-14", Time: "20:38", Speaker: "Maple Fairweather", Kind: "message", Text: "meet at the *lighthouse* [here](x)", Chat: "Maple Fairweather", ChatType: "im", File: `C:\logs\wren\Maple Fairweather-2026-11.txt`, LineNo: 1, Match: true},
	{Day: "2026-11-14", Time: "20:43", Speaker: "Maple Fairweather", Kind: "emote", Text: "Maple Fairweather waves", Chat: "Maple Fairweather", ChatType: "im", File: "Maple Fairweather-2026-11.txt", LineNo: 6},
	{Day: "2026-11-15", Time: "", Speaker: "Wren Holloway", Kind: "message", Text: "# not a heading\n- not a list\n1. nor this", Chat: "Maple Fairweather", ChatType: "im", File: "Maple Fairweather-2026-11.txt", LineNo: 9},
	{Day: "", Time: "", Kind: "system", Text: "Maple Fairweather is Offline", Chat: "Maple Fairweather", ChatType: "im", File: "Maple Fairweather-2026-11.txt", LineNo: 12},
}

func TestMarkdown(t *testing.T) {
	md := write(t, opts(Markdown), sample...)
	for _, want := range []string{
		"# Maple Fairweather\n",
		"One whole day · 2026-11-14 to 2026-11-15",
		"\n## 2026-11-14\n", "\n## 2026-11-15\n", "\n## Date unknown\n",
		"- ★ **20:38** Maple Fairweather: meet at the \\*lighthouse\\* \\[here\\](x) *(Maple Fairweather-2026-11.txt, line 1)*",
		"- **20:43** Maple Fairweather waves",
		"**time unknown** Wren Holloway: \\# not a heading\\\n  \\- not a list\\\n  1\\. nor this",
		"Exported by Keepsake 0.17.0 on 2026-12-04.",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, `C:\`) || strings.Contains(md, "logs") {
		t.Error("a folder path was written")
	}
	// No source when the box is not ticked.
	o := opts(Markdown)
	o.Source = false
	if strings.Contains(write(t, o, sample...), "line 1)") {
		t.Error("source written without the box ticked")
	}
}

func TestCSVSafety(t *testing.T) {
	lines := []Line{
		{Day: "2026-11-14", Time: "20:38", Speaker: "Maple Fairweather", Kind: "message", Text: "=HYPERLINK(\"x\")", Chat: "Maple Fairweather", ChatType: "im", File: "a.txt", LineNo: 1, Match: true},
		{Day: "2026-11-14", Time: "20:39", Speaker: "Maple Fairweather", Kind: "message", Text: "+1 for that", Chat: "c", File: "a.txt", LineNo: 2},
		{Day: "2026-11-14", Time: "20:40", Speaker: "Maple Fairweather", Kind: "message", Text: "-2 degrees", Chat: "c", File: "a.txt", LineNo: 3},
		{Day: "2026-11-14", Time: "20:41", Speaker: "Maple Fairweather", Kind: "message", Text: "@here look", Chat: "c", File: "a.txt", LineNo: 4},
		{Day: "2026-11-14", Time: "20:42", Speaker: "Maple Fairweather", Kind: "message", Text: "\tsum", Chat: "c", File: "a.txt", LineNo: 5},
		{Day: "2026-11-14", Time: "20:43", Speaker: "Maple Fairweather", Kind: "message", Text: "she said \"hi, you\", then left", Chat: "c", File: "a.txt", LineNo: 6},
	}
	out := write(t, opts(CSV), lines...)
	if !strings.HasPrefix(out, "\uFEFF") {
		t.Fatal("no BOM")
	}
	if !strings.Contains(out, "\r\n") || strings.Count(out, "\n") != strings.Count(out, "\r\n") {
		t.Error("line ends should be CRLF")
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(out, "\uFEFF")))
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(recs[0], "|"); got != "date|time|speaker|text|chat|kind|source file|source line" {
		t.Errorf("header %q", got)
	}
	want := []string{"'=HYPERLINK(\"x\")", "'+1 for that", "'-2 degrees", "'@here look", "'\tsum", "she said \"hi, you\", then left"}
	for i, w := range want {
		if recs[i+1][3] != w {
			t.Errorf("row %d text %q, want %q", i+1, recs[i+1][3], w)
		}
	}
	if recs[1][5] != "match" || recs[2][5] != "context" || recs[1][6] != "a.txt" || recs[1][7] != "1" {
		t.Errorf("kind or source columns wrong: %q", recs[1])
	}
	for _, c := range []string{"=", "+", "-", "@", "\t", "\r", "\n"} {
		if CSVCell(c + "x")[0] != '\'' {
			t.Errorf("%q not guarded", c)
		}
	}
	if CSVCell("plain") != "plain" || CSVCell("") != "" {
		t.Error("plain cells should stay as they are")
	}
}

func TestHTMLEscaping(t *testing.T) {
	lines := append([]Line{{Day: "2026-11-14", Time: "20:50", Speaker: "Maple Fairweather", Kind: "message",
		Text: `<script>alert(1)</script> & <b onclick=y> "quoted"`, Chat: "Maple Fairweather", ChatType: "im", File: "a.txt", LineNo: 3, Match: true}}, sample...)
	out := write(t, opts(HTML), lines...)
	low := strings.ToLower(out)
	for _, bad := range []string{"<script", "<b onclick", "<img", "href=", "src=", "url(", "@import", "http:", "https:", "<link", "<iframe"} {
		if strings.Contains(low, bad) {
			t.Errorf("page holds %q", bad)
		}
	}
	for _, want := range []string{"&lt;script&gt;alert(1)&lt;/script&gt; &amp; &lt;b onclick", "@media print", "break-before: page", "break-inside: avoid", "<h2>2026-11-14</h2>", "<h2>Date unknown</h2>", "Exported by Keepsake 0.17.0"} {
		if !strings.Contains(out, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if !strings.HasPrefix(out, "<!DOCTYPE html>") || !strings.HasSuffix(out, "</html>\n") {
		t.Error("not a whole page")
	}
}

func TestInitials(t *testing.T) {
	n := NewNames([]string{"Maple Fairweather", "Wren Holloway", "Mira Fen", "Zoë Ashgrove", "Cobalt"})
	if n.Name("Maple Fairweather") != "M.F." || n.Name("maple.fairweather") != "M.F." || n.Name("Mira Fen") != "M.F. 2" || n.Name("Zoë Ashgrove") != "Z.A." || n.Name("Cobalt") != "C." {
		t.Errorf("initials: %q %q %q %q", n.Name("Maple Fairweather"), n.Name("Mira Fen"), n.Name("Zoë Ashgrove"), n.Name("Cobalt"))
	}
	if got := n.Text("ask maple fairweather or Wren_Holloway; Maple Fairweathers is someone else"); got != "ask M.F. or W.H.; Maple Fairweathers is someone else" {
		t.Errorf("text: %q", got)
	}
	o := opts(Markdown)
	o.Names, o.Title = n, "Chat export"
	for _, f := range []string{Markdown, CSV, HTML} {
		o.Format = f
		out := strings.ToLower(write(t, o, sample...))
		for _, name := range []string{"maple", "fairweather", "wren", "holloway"} {
			if strings.Contains(out, name) {
				t.Errorf("%s with Initials only still holds %q", f, name)
			}
		}
	}
}

func TestFileName(t *testing.T) {
	for _, c := range [][2]string{
		{"Maple Fairweather", "Keepsake export - Maple Fairweather - 2026-12-04.md"},
		{`a<b>c:d"e/f\g|h?i*j. . `, "Keepsake export - abcdefghij - 2026-12-04.md"},
		{"", "Keepsake export - Chat export - 2026-12-04.md"},
		{"...", "Keepsake export - Chat export - 2026-12-04.md"},
	} {
		if got := FileName("Keepsake", c[0], "2026-12-04", "md"); got != c[1] {
			t.Errorf("%q: %q", c[0], got)
		}
	}
	if got := FileName("Keepsake", strings.Repeat("x", 300), "2026-12-04", "csv"); len(got) > 120 {
		t.Errorf("too long: %d", len(got))
	}
}
