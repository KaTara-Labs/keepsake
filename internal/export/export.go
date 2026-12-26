// Package export writes a piece of chat as a file a person keeps or
// shares (v0.17.0): Markdown (.md), a spreadsheet (.csv) or a printable
// page (.html). It only writes to the io.Writer it is given; the server
// sends that straight to the person's own Save dialog, so Keepsake keeps
// no copy and writes no file of its own.
//
// Everything from the chat logs is treated as text: escaped for Markdown
// and HTML, and guarded in CSV so a spreadsheet never runs a cell as a
// formula.
package export

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"html"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Formats and their file name extensions.
const (
	Markdown = "md"
	CSV      = "csv"
	HTML     = "html"
)

// Line is one chat line to write.
type Line struct {
	Day      string // "YYYY-MM-DD", "YYYY-MM" or "" (as in the archive)
	Time     string // "HH:MM" or "" (as in the archive)
	Speaker  string
	Kind     string // "message", "emote", "system", "raw"
	Text     string
	Chat     string
	ChatType string
	File     string // the log file's name; only its base name is ever written
	LineNo   int
	Match    bool // a result of the search, or the line the export was made around
}

// Options say how to write the file.
type Options struct {
	Format  string
	Product string // "Keepsake"
	Version string
	Title   string   // a name, or "Chat export"
	What    string   // the scope in words, for the header
	First   string   // the earliest day, "" if none
	Last    string   // the latest day
	Today   string   // the export's date, "YYYY-MM-DD"
	Source  bool     // add each line's log file name and line number
	Names   *Names   // non-nil for Initials only
	Cut     string   // a note that the export holds only part of what was asked
	Matches bool     // the export marks matching lines (say what the mark means)
	Chats   []string // chat names, when the lines come from more than one
	Look    string   // HTML only: one of Looks, or "" or Plain for the plain page
}

// Plain is the plain printable page (v0.17.0's), and Looks are the app's
// looks an HTML export can be drawn in (v0.18.0): KaTara Labs, Plum and
// Rose ("light"). The colours are the app's own; on paper every look
// prints as the plain page does, dark text on white.
const Plain = "plain"

// Looks are the looks an HTML export can be drawn in.
var Looks = []string{"katara", "plum", "light"}

// ValidLook reports whether look is a choice this package knows.
func ValidLook(look string) bool {
	if look == "" || look == Plain {
		return true
	}
	for _, l := range Looks {
		if l == look {
			return true
		}
	}
	return false
}

// Unknown dates and times are written as the app shows them.
const (
	NoDate = "Date unknown"
	NoTime = "time unknown"
)

// ContentType is the Content-Type of a format.
func ContentType(format string) string {
	switch format {
	case Markdown:
		return "text/markdown; charset=utf-8"
	case CSV:
		return "text/csv; charset=utf-8"
	case HTML:
		return "text/html; charset=utf-8"
	}
	return ""
}

// Valid reports whether format is one this package writes.
func Valid(format string) bool { return ContentType(format) != "" }

// Writer writes one export.
type Writer struct {
	o       Options
	w       *bufio.Writer
	csv     *csv.Writer
	day     string
	chat    string
	started bool
	days    int
	n       int
}

// New starts an export. Write each line with Line, then call Close.
func New(w io.Writer, o Options) (*Writer, error) {
	if !Valid(o.Format) {
		return nil, errors.New("unknown export format")
	}
	x := &Writer{o: o, w: bufio.NewWriterSize(w, 64<<10)}
	switch o.Format {
	case Markdown:
		x.mdHead()
	case CSV:
		x.w.WriteString("\uFEFF") // a BOM, so Excel reads the file as UTF-8
		x.csv = csv.NewWriter(x.w)
		x.csv.UseCRLF = true
		head := []string{"date", "time", "speaker", "text", "chat", "kind"}
		if o.Source {
			head = append(head, "source file", "source line")
		}
		x.csv.Write(head)
	case HTML:
		x.htmlHead()
	}
	return x, nil
}

// Lines is how many lines were written.
func (x *Writer) Lines() int { return x.n }

// name is a speaker or chat name as the file shows it.
func (x *Writer) name(s string) string {
	if x.o.Names != nil {
		return x.o.Names.Name(s)
	}
	return s
}

// text is chat text (or a file or group name) as the file shows it.
func (x *Writer) text(s string) string {
	if x.o.Names != nil {
		return x.o.Names.Text(s)
	}
	return s
}

// chatName is the chat's name as the file shows it: with Initials only,
// an IM's name is the other person's name, so it becomes their initials.
func (x *Writer) chatName(l Line) string {
	if x.o.Names != nil && l.ChatType == "im" {
		return x.o.Names.Name(l.Chat)
	}
	return x.text(l.Chat)
}

// body is a line's words after the time, as the reading pane shows them:
// "Speaker: text" for a message, the text alone for an emote (it starts
// with the name) or a notice.
func (x *Writer) body(l Line) (speaker, text string) {
	t := l.Text
	if l.Kind == "emote" && l.Speaker != "" && strings.HasPrefix(t, l.Speaker) {
		return "", x.name(l.Speaker) + x.text(t[len(l.Speaker):])
	}
	if l.Kind == "message" && l.Speaker != "" {
		return x.name(l.Speaker), x.text(t)
	}
	return "", x.text(t)
}

// source is a line's log file name (never a folder) and line number.
func (x *Writer) source(l Line) (string, string) {
	f := path.Base(strings.ReplaceAll(l.File, `\`, "/"))
	if f == "." || f == "/" {
		f = ""
	}
	return x.text(f), strconv.Itoa(l.LineNo)
}

// Line writes one line.
func (x *Writer) Line(l Line) error {
	x.n++
	switch x.o.Format {
	case Markdown:
		x.mdLine(l)
	case CSV:
		x.csvLine(l)
	case HTML:
		x.htmlLine(l)
	}
	return nil
}

// Close finishes the file.
func (x *Writer) Close() error {
	switch x.o.Format {
	case Markdown:
		x.mdFoot()
	case CSV:
		x.csv.Flush()
		if err := x.csv.Error(); err != nil {
			return err
		}
	case HTML:
		x.htmlFoot()
	}
	return x.w.Flush()
}

// dayWords is a day heading.
func dayWords(day string) string {
	if day == "" {
		return NoDate
	}
	return day
}

func timeWords(t string) string {
	if t == "" {
		return NoTime
	}
	return t
}

// rangeWords is the export's date range.
func (o Options) rangeWords() string {
	switch {
	case o.First == "":
		return "Dates unknown"
	case o.First == o.Last:
		return o.First
	}
	return o.First + " to " + o.Last
}

func (o Options) footWords() string {
	return "Exported by " + o.Product + " " + o.Version + " on " + o.Today + "."
}

// ---------- Markdown ----------

// mdSpecial are the characters that could change a Markdown layout
// anywhere in a line; each is written with a backslash before it.
const mdSpecial = "\\`*_[]<>#|~&"

// mdLead matches what could start a list, a heading or a quote at the
// start of a line of text.
var mdLead = regexp.MustCompile(`^(\s*)([-+=>]|\d+[.)])`)

// mdEscape escapes chat text so it reads as itself in Markdown: no line
// can become a heading, list, link, table, picture or HTML.
func mdEscape(s string) string {
	var b strings.Builder
	for i, part := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if i > 0 {
			b.WriteString("\\\n  ") // a hard line break inside the same list item
		}
		if m := mdLead.FindStringSubmatchIndex(part); m != nil {
			// The backslash goes before the punctuation: "\-", "1\.".
			at := m[5] - 1
			b.WriteString(part[:at])
			b.WriteString("\\")
			part = part[at:]
		}
		for _, r := range part {
			if r < utf8.RuneSelf && strings.ContainsRune(mdSpecial, r) {
				b.WriteByte('\\')
			}
			if r == '\r' {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (x *Writer) mdHead() {
	o := x.o
	fmt.Fprintf(x.w, "# %s\n\n", mdEscape(o.Title))
	fmt.Fprintf(x.w, "%s · %s\n\n", mdEscape(o.What), mdEscape(o.rangeWords()))
	if o.Matches {
		x.w.WriteString("Lines marked ★ are the ones that matched; the lines around them are given as they were said.\n\n")
	}
	if o.Cut != "" {
		fmt.Fprintf(x.w, "> %s\n\n", mdEscape(o.Cut))
	}
}

func (x *Writer) mdLine(l Line) {
	fresh := false
	if !x.started || l.Day != x.day {
		fmt.Fprintf(x.w, "\n## %s\n\n", mdEscape(dayWords(l.Day)))
		x.day, x.chat, x.started, fresh = l.Day, "", true, true
	}
	if c := x.chatName(l); len(x.o.Chats) > 1 && c != x.chat {
		if !fresh {
			x.w.WriteString("\n")
		}
		fmt.Fprintf(x.w, "### %s\n\n", mdEscape(c))
		x.chat = c
	}
	speaker, text := x.body(l)
	x.w.WriteString("- ")
	if l.Match {
		x.w.WriteString("★ ")
	}
	fmt.Fprintf(x.w, "**%s** ", mdEscape(timeWords(l.Time)))
	if speaker != "" {
		x.w.WriteString(mdEscape(speaker) + ": ")
	}
	x.w.WriteString(mdEscape(text))
	if x.o.Source {
		f, n := x.source(l)
		fmt.Fprintf(x.w, " *(%s, line %s)*", mdEscape(f), n)
	}
	x.w.WriteString("\n")
}

func (x *Writer) mdFoot() {
	fmt.Fprintf(x.w, "\n---\n\n%s\n", mdEscape(x.o.footWords()))
}

// ---------- CSV ----------

// CSVCell guards one cell: a cell starting with =, +, -, @, a tab or a
// line break gets a leading ' so a spreadsheet shows it as text and never
// runs it as a formula.
func CSVCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (x *Writer) csvLine(l Line) {
	speaker, text := x.body(l)
	kind := "context"
	if l.Match {
		kind = "match"
	}
	rec := []string{l.Day, l.Time, speaker, text, x.chatName(l), kind}
	if x.o.Source {
		f, n := x.source(l)
		rec = append(rec, f, n)
	}
	for i := range rec {
		rec[i] = CSVCell(rec[i])
	}
	x.csv.Write(rec)
}

// ---------- printable HTML ----------

// htmlStyle is the page's only styling: inline, nothing fetched. On paper
// it prints black on white, each day on a new page, no line split. A
// match is the Rose look's soft pink on screen (a yellow highlighter
// until v0.21.1: only theme colours).
const htmlStyle = `
:root { color-scheme: light; }
body { margin: 32px auto; max-width: 820px; padding: 0 20px; font: 15px/1.55 Georgia, "Times New Roman", serif; color: #111; background: #fff; }
header { border-bottom: 2px solid #111; margin-bottom: 18px; }
h1 { font-size: 26px; margin: 0 0 4px; }
.meta { margin: 0 0 12px; color: #333; }
.cut { border-left: 4px solid #555; padding: 6px 10px; background: #f2f2f2; }
section.day { margin-top: 22px; }
h2 { font-size: 18px; margin: 0 0 8px; padding-bottom: 4px; border-bottom: 1px solid #999; }
h3 { font-size: 15px; margin: 14px 0 6px; color: #333; }
p.line { margin: 0 0 4px; padding-left: 4.2em; text-indent: -4.2em; break-inside: avoid; page-break-inside: avoid; }
.t { font-family: Consolas, Menlo, monospace; font-size: 13px; color: #444; }
.who { font-weight: bold; }
.match { background: #f8e0ea; }
.mark { font-weight: bold; }
.src { color: #666; font-size: 12px; }
footer { margin-top: 28px; border-top: 1px solid #999; color: #555; font-size: 13px; }
@media print {
  body { margin: 0; max-width: none; color: #000; background: #fff; }
  section.day + section.day { break-before: page; page-break-before: always; }
  h2, h3 { break-after: avoid; page-break-after: avoid; }
  .match { background: none; outline: 1px solid #000; }
  .t, .src, .meta, footer { color: #000; }
}
`

// lookColours are each look's colours, the same as app.css's: the page,
// a card, its edge, text, quiet text, the accent, headings, and the
// background and text of a matching line.
var lookColours = map[string][9]string{
	//          page       card       edge       text       muted      accent     heading    match bg   match text
	"katara": {"#0e1626", "#111a2d", "#344460", "#d3dcf0", "#99a8c4", "#62e4ec", "#eef3ff", "#221d3c", "#fa77b4"},
	"plum":   {"#22112a", "#2b1733", "#5a3a55", "#d9c6da", "#a58fa8", "#e8b4a0", "#fff1e8", "#33193d", "#e0608e"},
	"light":  {"#fffaf8", "#f6e8ee", "#d9bfcc", "#3a2340", "#6f5672", "#9c3f64", "#2a1030", "#f8e0ea", "#c2416f"},
}

// lookStyle is the extra styling for a look. It is for the screen only,
// so printing falls back to the plain page's black on white.
func lookStyle(look string) string {
	c, ok := lookColours[look]
	if !ok {
		return ""
	}
	scheme := "dark"
	if look == "light" {
		scheme = "light"
	}
	return fmt.Sprintf(`
@media screen {
  :root { color-scheme: %[10]s; }
  body { background: %[1]s; color: %[4]s; font-family: system-ui, -apple-system, "Segoe UI", Roboto, Arial, sans-serif; }
  header { border-bottom-color: %[6]s; }
  h1, h2 { color: %[7]s; font-family: Georgia, "Times New Roman", serif; }
  h2 { border-bottom-color: %[3]s; }
  h3, .meta, .t, .src, footer { color: %[5]s; }
  footer { border-top-color: %[3]s; }
  section.day { background: %[2]s; border: 1px solid %[3]s; border-radius: 12px; padding: 12px 16px; }
  .cut { background: %[2]s; border-left-color: %[6]s; }
  .who { color: %[6]s; }
  .match { background: %[8]s; box-shadow: inset 3px 0 0 %[9]s; }
  .mark { color: %[9]s; }
}
`, c[0], c[1], c[2], c[3], c[4], c[5], c[6], c[7], c[8], scheme)
}

func esc(s string) string { return html.EscapeString(s) }

func (x *Writer) htmlHead() {
	o := x.o
	x.w.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	// No script, nothing fetched: the page says so to the browser too.
	x.w.WriteString("<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'\">\n")
	x.w.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(x.w, "<title>%s</title>\n<style>%s%s</style>\n</head>\n<body>\n", esc(o.Title), htmlStyle, lookStyle(o.Look))
	fmt.Fprintf(x.w, "<header>\n<h1>%s</h1>\n<p class=\"meta\">%s · %s</p>\n", esc(o.Title), esc(o.What), esc(o.rangeWords()))
	if o.Matches {
		x.w.WriteString("<p class=\"meta\">Lines marked ★ are the ones that matched; the lines around them are given as they were said.</p>\n")
	}
	if o.Cut != "" {
		fmt.Fprintf(x.w, "<p class=\"cut\">%s</p>\n", esc(o.Cut))
	}
	x.w.WriteString("</header>\n<main>\n")
}

func (x *Writer) htmlLine(l Line) {
	if !x.started || l.Day != x.day {
		if x.started {
			x.w.WriteString("</section>\n")
		}
		fmt.Fprintf(x.w, "<section class=\"day\">\n<h2>%s</h2>\n", esc(dayWords(l.Day)))
		x.day, x.chat, x.started = l.Day, "", true
	}
	if c := x.chatName(l); len(x.o.Chats) > 1 && c != x.chat {
		fmt.Fprintf(x.w, "<h3>%s</h3>\n", esc(c))
		x.chat = c
	}
	speaker, text := x.body(l)
	cls := "line"
	if l.Match {
		cls += " match"
	}
	fmt.Fprintf(x.w, "<p class=\"%s\">", cls)
	if l.Match {
		x.w.WriteString("<span class=\"mark\">★ </span>")
	}
	fmt.Fprintf(x.w, "<span class=\"t\">%s</span> ", esc(timeWords(l.Time)))
	if speaker != "" {
		fmt.Fprintf(x.w, "<span class=\"who\">%s:</span> ", esc(speaker))
	}
	x.w.WriteString(strings.ReplaceAll(esc(text), "\n", "<br>"))
	if x.o.Source {
		f, n := x.source(l)
		fmt.Fprintf(x.w, " <span class=\"src\">(%s, line %s)</span>", esc(f), n)
	}
	x.w.WriteString("</p>\n")
}

func (x *Writer) htmlFoot() {
	if x.started {
		x.w.WriteString("</section>\n")
	}
	fmt.Fprintf(x.w, "</main>\n<footer><p>%s</p></footer>\n</body>\n</html>\n", esc(x.o.footWords()))
}

// ---------- names ----------

// Names turns names into initials for Initials only: every speaker, and
// the name of every IM (the other person). The full names are also
// replaced wherever they appear in chat text, file names and group names,
// in any case, and with a dot or underscore between the parts as legacy
// names and log file names write them. A first name or nickname on its
// own in a message is not changed.
type Names struct {
	short map[string]string // folded full name -> initials
	re    *regexp.Regexp
}

// NewNames makes the initials for a set of names. Two names with the same
// initials are told apart by a number ("M.F.", "M.F. 2"), given in
// alphabetical order so the same export always gets the same ones.
func NewNames(names []string) *Names {
	n := &Names{short: map[string]string{}}
	uniq := map[string]string{}
	for _, s := range names {
		if k := fold(s); k != "" {
			if _, ok := uniq[k]; !ok {
				uniq[k] = s
			}
		}
	}
	keys := make([]string, 0, len(uniq))
	for k := range uniq {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	used := map[string]int{}
	var forms []string
	for _, k := range keys {
		ini := Initials(uniq[k])
		used[ini]++
		if used[ini] > 1 {
			ini += " " + strconv.Itoa(used[ini])
		}
		n.short[k] = ini
		for _, f := range nameForms(uniq[k]) {
			forms = append(forms, f)
			n.short[fold(f)] = ini
		}
	}
	// Longest first, so a full name wins over a shorter one inside it.
	sort.Slice(forms, func(i, j int) bool { return len(forms[i]) > len(forms[j]) })
	var quoted []string
	seen := map[string]bool{}
	for _, f := range forms {
		k := strings.ToLower(f)
		if seen[k] || utf8.RuneCountInString(f) < 2 {
			continue
		}
		seen[k] = true
		quoted = append(quoted, regexp.QuoteMeta(f))
	}
	if len(quoted) > 0 {
		n.re = regexp.MustCompile(`(?i)` + strings.Join(quoted, "|"))
	}
	return n
}

// nameForms are the ways a name is written: as it is, and with its parts
// joined by a space, a dot or an underscore.
func nameForms(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '.' || r == '_' })
	out := []string{s}
	if len(parts) > 1 {
		for _, sep := range []string{" ", ".", "_"} {
			out = append(out, strings.Join(parts, sep))
		}
	}
	return out
}

func fold(s string) string {
	return strings.ToLower(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '.' || r == '_' }), " "))
}

// Initials is "M.F." for "Maple Fairweather" (or maple.fairweather), "Z.A."
// for "Zoë Ashgrove", "C." for a one-word name.
func Initials(s string) string {
	var b strings.Builder
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '.' || r == '_' || r == '-' }) {
		for _, r := range w {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteString(strings.ToUpper(string(r)) + ".")
				break
			}
		}
	}
	if b.Len() == 0 {
		return "?"
	}
	return b.String()
}

// Name is one name's initials.
func (n *Names) Name(s string) string {
	if v, ok := n.short[fold(s)]; ok {
		return v
	}
	if s == "" {
		return ""
	}
	return Initials(s)
}

// Text replaces every full name in s, where it stands as a word of its
// own, with its initials.
func (n *Names) Text(s string) string {
	if n.re == nil || s == "" {
		return s
	}
	locs := n.re.FindAllStringIndex(s, -1)
	if locs == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range locs {
		if !wordEdge(s, m[0], true) || !wordEdge(s, m[1], false) {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(n.Name(s[m[0]:m[1]]))
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// wordEdge reports whether position i of s is not inside a word: the
// rune before it (start) or at it (end) is not a letter or digit.
func wordEdge(s string, i int, start bool) bool {
	var r rune
	if start {
		if i == 0 {
			return true
		}
		r, _ = utf8.DecodeLastRuneInString(s[:i])
	} else {
		if i >= len(s) {
			return true
		}
		r, _ = utf8.DecodeRuneInString(s[i:])
	}
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.Mn, r)
}

// ---------- file names ----------

// FileName is the name offered in the Save dialog:
// "Keepsake export - <name> - <YYYY-MM-DD>.<ext>", with characters Windows
// does not allow, and dots or spaces at the end, removed, and not too long.
func FileName(product, name, day, format string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	name = strings.TrimRight(name, ". ")
	if name == "" {
		name = "Chat export"
	}
	product = strings.TrimRight(strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, product), ". ")
	if product == "" {
		product = "Keepsake"
	}
	return product + " export - " + name + " - " + day + "." + format
}
