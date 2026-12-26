package selftest

import (
	"bytes"
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"keepsake/internal/app"
	"keepsake/internal/calendar"
	"keepsake/internal/index"
	"keepsake/internal/parser"
	"keepsake/internal/region"
	"keepsake/internal/server"
)

// datesLogs are made-up chat logs in other viewers' date and time styles
// (v0.23.0), the same as testdata/dates. "settled" is a chats folder whose
// every date its own chats settle; "unsure" one whose dates like
// 03/04/2026 nothing settles.
var datesLogs = map[string]string{
	"settled/ivy_marchetti/Bramble Oakes.txt": "[03/12/2026 21:05]  Bramble Oakes: quokkadate dmy sure\n" +
		"[14/12/2026 09:30]  Bramble Oakes: quokkadate fourteenth\n[14.12.2026 09.31]  Ivy Marchetti waves\n",
	"settled/ivy_marchetti/Fennel Drake.txt":      "[03/04/2026 18:00]  Fennel Drake: quokkadate by folder\n",
	"settled/ivy_marchetti/chat-2026-04-03.txt":   "[03/04/2026 20:00]  Wren Calloway: quokkadate by file name\n",
	"settled/otto_quillfeather/Rosalind Penn.txt": "[12/13/2026 11:58 p.m.]  Rosalind Penn: quokkadate before midnight\n[12/14/2026 12:00 a.m.]  Otto Quillfeather: quokkadate twelve am\n[12/14/26 12:00 PM]  Rosalind Penn: quokkadate twelve pm\n[12/14/26 8.42pm]  Otto Quillfeather: quokkadate nospace pm\n",
	"settled/otto_quillfeather/Juniper Ash.txt":   "[03/04/2026 11:50 p.m.]  Juniper Ash: quokkadate time order a\n[04/03/2026 9:15 a.m.]  Juniper Ash: quokkadate time order b\n",
	"settled/quinn_harrow/Sage Morrow.txt":        "[20.42]  Sage Morrow: quokkadate dot time\n[20.43.10]  Quinn Harrow: quokkadate dot seconds\n",
	"settled/quinn_harrow/Tamsin Vale.txt":        "[8:42 p.m.]  Tamsin Vale: quokkadate twelve hour\n[12:00 a.m.]  Tamsin Vale: quokkadate midnight\n",
	"unsure/pia_lindqvist/Moss Carter.txt":        "[03/04/2026 10:00]  Moss Carter: quokkadate ambiguous first\n[05/06/2026 14:30]  Moss Carter: quokkadate ambiguous later\n",
}

// datesSteps checks v0.23.0's "Dates and times from anywhere": every new
// style read with no setting; the shapes earlier versions read read
// exactly as before; a style Keepsake does not know kept and counted, the
// log saying counts only; a folder its own chats settle never asks; a
// folder nothing settles asks once, in plain words; the answer sticks,
// survives a restart and can be undone; "I am not sure" never guesses; a
// day-first computer settles it by itself; nothing in the archive changes;
// the page follows the computer's region; the new words fit 360 px.
// Made-up files only, in the self-test's own folder.
func (r *run) datesSteps() bool {
	// The steps decide what the computer's region says, and put it back.
	restoreRegion := region.Override(region.Info{})
	defer restoreRegion()

	root := filepath.Join(r.dir, "dates")
	settled, unsure := filepath.Join(root, "settled"), filepath.Join(root, "unsure")
	write := func(rel, text string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	for rel, text := range datesLogs {
		write(rel, text)
	}
	var odd strings.Builder
	for i := 0; i < 25; i++ {
		odd.WriteString("[14-Dec-2026 20:42]  Odd Style: quokkaodd\n")
	}
	write("settled/quinn_harrow/Odd Style.txt", odd.String())

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	cfg := app.Config{LogRoots: []string{settled, unsure}, DataDir: data, DefaultDataDir: data, StateDir: state, Locked: map[string]string{}}
	w, err := serve(cfg)
	if err != nil {
		return r.check("open an install with other date styles", false, "%v", err)
	}
	closed := false
	defer func() {
		if !closed {
			w.close()
		}
	}()
	w.a.StartUpdate(true)
	w.idle()
	logsBefore := tree(root + string(filepath.Separator) + "settled")

	day := func(text string) string {
		p, _, err := w.a.Index().Search(context.Background(), `"`+text+`"`, index.Filters{}, 0, 5)
		if err != nil || len(p.Lines) != 1 {
			return "?"
		}
		return p.Lines[0].Day + " " + p.Lines[0].Time + " " + p.Lines[0].DateSource
	}

	// 1. Every new style is read, with no setting.
	want := map[string]string{
		"quokkadate dmy sure":        "2026-12-03 21:05 written",
		"quokkadate fourteenth":      "2026-12-14 09:30 written",
		"quokkadate by folder":       "2026-04-03 18:00 inferred",
		"quokkadate by file name":    "2026-04-03 20:00 written",
		"quokkadate before midnight": "2026-12-13 23:58 written",
		"quokkadate twelve am":       "2026-12-14 00:00 written",
		"quokkadate twelve pm":       "2026-12-14 12:00 written",
		"quokkadate nospace pm":      "2026-12-14 20:42 written",
		"quokkadate time order a":    "2026-03-04 23:50 written",
		"quokkadate time order b":    "2026-04-03 09:15 written",
		"quokkadate dot time":        " 20:42 unknown",
		"quokkadate dot seconds":     " 20:43:10 unknown",
		"quokkadate twelve hour":     " 20:42 unknown",
		"quokkadate midnight":        " 00:00 unknown",
		"quokkadate ambiguous first": " 10:00 unknown",
		"quokkadate ambiguous later": " 14:30 unknown",
	}
	wrong := 0
	for text, d := range want {
		if day(text) != d {
			wrong++
		}
	}
	r.check("other date and time styles are read by themselves", wrong == 0,
		"%d of %d lines dated as expected: day first, month first, dots, two-digit years, a.m./p.m. with and without dots and spaces, 12 AM and 12 PM, by the file, its name, its time order and its folder", len(want)-wrong, len(want))

	// 2. The shapes earlier versions read give exactly what they gave: a
	// continuation line that looks like a new style stays in its message,
	// and no fingerprint uses the new date key.
	legacy := "[2026/11/14 20:42]  Maple Fairweather: prices\n[20.42] lamp\n[14/12/2026 20:42] rug\n[2026/11/14 20:43]  Maple Fairweather: ok\n[20:44]  Maple Fairweather: bye\n"
	es := parser.Parse([]byte(legacy), parser.FileInfo{Chat: "Maple Fairweather", Type: parser.TypeIM}, nil)
	keys, joined := 0, ""
	for _, e := range es {
		if e.DateKey != "" {
			keys++
		}
		joined += e.Raw
	}
	r.check("the styles earlier versions read are read exactly as before", len(es) == 3 && es[0].Lines == 3 && keys == 0 && joined == legacy && es[2].Date == "2026-11-14",
		"%d entries, the look-alike lines kept in their message, %d new date keys, every byte kept", len(es), keys)

	// 3. A style Keepsake does not know is kept, counted, and the bell
	// says so; the log has counts only.
	st, _ := w.a.Status()
	var raw int
	if p, _, err := w.a.Index().Search(context.Background(), "quokkaodd", index.Filters{}, 0, 100); err == nil {
		raw = len(p.Lines)
	}
	ajs, _ := server.WebFile("app.js")
	r.check("a date style Keepsake does not know is kept, counted and named in the bell", raw == 25 && st.Last != nil && st.Last.UnknownStyle == 1 && st.Last.UnknownLines == 25 &&
		strings.Contains(ajs, `"Some lines use a date or time style Keepsake does not know yet.`),
		"%d lines kept as written, %d file with many such lines; the bell's plain line is there", raw, func() int {
			if st.Last == nil {
				return -1
			}
			return st.Last.UnknownStyle
		}())

	// 4 and 5. Only the folder nothing settles asks, once, in plain words.
	var v app.DatesView
	w.get("/api/dates", &v)
	asks := 0
	var ask app.DateFolder
	for _, f := range v.Folders {
		if f.Ask {
			asks++
			ask = f
		}
	}
	// v0.23.1: every folder is listed, always (Dates in your chats), the
	// settled one as "read from your files", never asked about.
	sf, settledListed := folderIn(v, settled)
	r.check("a chats folder whose own chats settle every date never asks", settledListed && !sf.Ask && sf.Why == "files" && sf.Lines == 0,
		"the settled folder is listed as read from its own files (%v), and the bell never asks about it", settledListed)
	r.check("a chats folder nothing settles asks once, in plain words", asks == 1 && ask.Folder == unsure && ask.Sample == "03/04/2026" &&
		ask.DayFirst == "3 April 2026" && ask.MonthFirst == "March 4, 2026" && ask.Lines == 2 && regexp.MustCompile(`^dates-[a-z0-9_.-]+$`).MatchString(ask.NoticeID) &&
		strings.Contains(ajs, `"We found dates like " + f.sample + " in your chats folder “" + f.name + "”. Is that " + f.dayFirst + " or " + f.monthFirst + "?"`),
		"%d question, “We found dates like %s … Is that %s or %s?”, digits and separators only", asks, ask.Sample, ask.DayFirst, ask.MonthFirst)

	// 6. The answer dates the lines, sticks after a restart, and can be
	// undone and redone in Change History.
	answer := func(order string) int {
		code := w.post("/api/dates/order", map[string]string{"folder": unsure, "order": order, "via": "bell"}, nil)
		w.idle()
		return code
	}
	archiveBefore := tree(data)
	code := answer("mdy")
	dated := day("quokkadate ambiguous first") == "2026-03-04 10:00 inferred" && day("quokkadate ambiguous later") == "2026-05-06 14:30 inferred"
	w.close()
	closed = true
	w, err = serve(cfg)
	if err != nil {
		return r.check("open the install again", false, "%v", err)
	}
	closed = false
	w.get("/api/dates", &v)
	uf, _ := folderIn(v, unsure)
	stuck := uf.Answer == "mdy" && !uf.Ask && uf.By == "answer" && uf.Why == "answer"
	var h app.History
	w.get("/api/sorting", &h)
	id := 0
	for _, e := range h.Entries {
		if e.Store == "dates" && e.Kind == app.KindDateOrder {
			id = e.ID
		}
	}
	undo := w.post("/api/dates/undo", map[string]any{"id": id}, nil)
	w.idle()
	w.get("/api/dates", &v)
	uf, _ = folderIn(v, unsure)
	undone := uf.Ask && day("quokkadate ambiguous first") == " 10:00 unknown"
	redo := w.post("/api/dates/undo", map[string]any{"id": id, "redo": true}, nil)
	w.idle()
	redone := day("quokkadate ambiguous first") == "2026-03-04 10:00 inferred"
	r.check("the answer dates the lines, sticks, and can be undone", code == 200 && dated && stuck && id > 0 && undo == 200 && undone && redo == 200 && redone,
		"answered March 4: lines dated %v; after a restart still answered %v; in Change History %v; undo asks again %v; redo %v", dated, stuck, id > 0, undone, redone)

	// 7. "I am not sure" keeps the lines without a date, and asks again
	// only when the folder has more of them.
	code = answer(app.OrderUnsure)
	w.get("/api/dates", &v)
	uf, _ = folderIn(v, unsure)
	quiet := code == 200 && !uf.Ask && day("quokkadate ambiguous first") == " 10:00 unknown"
	write("unsure/pia_lindqvist/Moss Carter.txt", datesLogs["unsure/pia_lindqvist/Moss Carter.txt"]+"[07/08/2026 09:00]  Moss Carter: quokkadate ambiguous more\n")
	w.a.StartUpdate(true)
	w.idle()
	w.get("/api/dates", &v)
	uf, _ = folderIn(v, unsure)
	again := uf.Ask && uf.Lines == 3
	r.check("“I am not sure” does not guess, and asks again only when the folder changes", quiet && again,
		"no date kept %v; asked again after a new line like 07/08/2026 %v", quiet, again)

	// 8. A computer that writes the day first settles it by itself.
	restoreDMY := region.Override(region.Info{Order: parser.OrderDMY, Locale: "en-GB", Hour12Known: true})
	w.get("/api/dates", &v)
	uf, _ = folderIn(v, unsure)
	regionOK := !uf.Ask && uf.By == "region" && uf.Order == "dmy" && uf.Why == "region"
	var page string
	w.get("/", &page)
	rez, _ := calendar.ReadRezday("3/5")
	restoreDMY()
	r.check("a day-first computer settles it without asking, and the page writes dates its way", regionOK &&
		strings.Contains(page, `data-region="en-GB" data-order="dmy" data-hour12="0"`) && rez.Month == 5 && rez.Day == 3 &&
		strings.Contains(ajs, "const REGION = ") && !strings.Contains(ajs, "toLocaleDateString(undefined") && !strings.Contains(ajs, "toLocaleTimeString(undefined"),
		"read day first by the region %v; the page told en-GB, day first, 24-hour; a typed rezday 3/5 is 3 May %v", regionOK, rez.Month == 5)

	// 9. Nothing in the archive changed for any answer, and reading the
	// logs again adds no line.
	w.a.StartUpdate(true)
	w.idle()
	st, _ = w.a.Status()
	chunks := func(t map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range t {
			if strings.Contains(k, "chunk") || strings.HasSuffix(k, ".jsonl.gz") {
				out[k] = v
			}
		}
		return out
	}
	before, after := chunks(archiveBefore), chunks(tree(data))
	kept := 0
	for k, v := range before {
		if after[k] == v {
			kept++
		}
	}
	r.check("answers never change the archive or a fingerprint", kept == len(before) && st.Last != nil && st.Last.LinesAdded == 0 && same(logsBefore, tree(root+string(filepath.Separator)+"settled")),
		"%d of %d archive files unchanged, %d lines added on reading again, the chat logs unchanged", kept, len(before), func() int {
			if st.Last == nil {
				return -1
			}
			return st.Last.LinesAdded
		}())

	// 10. The new words fit 360 px in every look, and the log says
	// counts only.
	css, _ := server.WebFile("app.css")
	html, _ := server.WebFile("index.html")
	newCSS := css[strings.Index(css, "/* Which date is it? (v0.23.0)"):]
	fitOK := strings.Contains(cssRule(css, ".dates-answers {"), "flex-wrap: wrap") && strings.Contains(cssRule(css, ".dates-answer {"), "white-space: normal") &&
		strings.Contains(cssRule(css, ".date-row .date-choice {"), "flex-wrap: wrap") &&
		!regexp.MustCompile(`(?i)yellow|amber|gold|orange|#f[0-9a-f]c[0-9a-f]0`).MatchString(newCSS) && !regexp.MustCompile(`(?i)width: *[4-9][0-9]{2}px`).MatchString(newCSS) &&
		strings.Contains(html, `<dialog id="dates-ask"`) && strings.Contains(html, `id="dates-box" hidden`) && strings.Contains(html, `id="format-dates"`)
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{"Moss", "Bramble", "Odd Style", "quokka", "03/04", root} {
		leaks += strings.Count(logged, s)
	}
	return r.check("the date words fit 360 px and the log says counts only", fitOK && leaks == 0,
		"buttons wrap, no fixed widths, the look's own colours only; %d names, dates or paths in the log", leaks)
}

// folderIn finds a chats folder in Dates in your chats' list.
func folderIn(v app.DatesView, folder string) (app.DateFolder, bool) {
	for _, f := range v.Folders {
		if f.Folder == folder {
			return f, true
		}
	}
	return app.DateFolder{}, false
}
