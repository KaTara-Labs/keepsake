package selftest

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/profiles"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// exportBig is the made-up group chat's size for the limit: one line more
// than an export may hold.
const exportBig = 100_001

// exportSteps checks Export (v0.17.0) through the local web server, the way
// the page asks, on an archive of its own in an "export" folder: Markdown
// content and grouping, Initials only, CSV formula safety, HTML escaping,
// the 100,000-line limit, that exporting writes nothing (archive, settings,
// sorting.json and profiles.json compared byte for byte), the log line,
// and timing. Only counts and timings are reported.
func (r *run) exportSteps() bool {
	root := filepath.Join(r.dir, "export")
	logs := filepath.Join(root, "logs")
	var big strings.Builder
	for i := 0; i < exportBig; i++ {
		who := "Odile Marsh"
		if i%2 == 1 {
			who = "Teo Brack"
		}
		fmt.Fprintf(&big, "[2026/07/%02d %02d:%02d]  %s: filler line %d\n", 1+i/1440%28, i/60%24, i%60, who, i)
	}
	files := map[string]string{
		"pell_arden/Juno Sparrow.txt": "" +
			"[2026/06/01 20:00]  Juno Sparrow: hey, did you bring the lantern?\n" +
			"[2026/06/01 20:01]  Pell Arden: =SUM(A1:A9) is what the sheet said\n" +
			"[2026/06/01 20:02]  Juno Sparrow: +1 for the lantern\n" +
			"[2026/06/01 20:03]  Pell Arden: -5 degrees out there\n" +
			"[2026/06/01 20:04]  Juno Sparrow: @Pell Arden look at this\n" +
			"[2026/06/01 20:05]  Pell Arden: she said \"fine, bring it\", then left\n" +
			"[2026/06/02 09:00]  Juno Sparrow: <script>alert(1)</script> & co\n" +
			"[2026/06/02 09:01]  Pell Arden: say hi to Juno Sparrow's cousin\n" +
			"[2026/06/02 09:02]  Juno Sparrow waves at the lantern\n",
		"pell_arden/Big Hall (group).txt": big.String(),
	}
	for name, text := range files {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return r.check("make the export logs", false, "%v", err)
		}
		r.settle(p)
	}
	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"),
		DefaultDataDir: filepath.Join(root, "archive"), DefaultLogRoots: []string{logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		return r.check("open the export archive", false, "%v", err)
	}
	defer a.Close()
	a.StartUpdate(true)
	for deadline := time.Now().Add(10 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if st, err := a.Status(); err == nil && !st.Running {
			break
		}
	}
	srv, err := server.New(a, 0)
	if err != nil {
		return r.check("start the local server", false, "%v", err)
	}
	go srv.Serve()
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 5 * time.Minute}
	if res, err := c.Get(srv.URL()); err != nil || res.StatusCode != http.StatusOK {
		return r.check("open the page", false, "%v", err)
	} else {
		res.Body.Close()
	}
	base := strings.SplitN(srv.URL(), "/?", 2)[0]
	getJSON := func(path string, q url.Values, v any) int {
		res, err := c.Get(base + path + "?" + q.Encode())
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		json.NewDecoder(res.Body).Decode(v)
		return res.StatusCode
	}
	type sizeLine struct {
		Lines, Matches, Limit int
		Over                  bool
		File                  string
	}
	size := func(q url.Values) sizeLine {
		var s sizeLine
		q2 := url.Values{"count": {"1"}}
		for k, v := range q {
			q2[k] = v
		}
		getJSON("/api/export", q2, &s)
		return s
	}
	// file downloads an export: its status, the Save dialog's file name and
	// the file.
	file := func(q url.Values) (int, string, string) {
		res, err := c.Get(base + "/api/export?" + q.Encode())
		if err != nil {
			return 0, "", ""
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		_, params, _ := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
		return res.StatusCode, params["filename"], string(b)
	}

	// The friend's row, as the Friends list gives it, and the search's
	// results, as the results list gives them.
	var people struct {
		People []struct {
			Key, Name string
			Members   []struct{ Type, Key string }
		}
	}
	getJSON("/api/people", url.Values{"list": {"friends"}}, &people)
	var with []string
	rowKey := ""
	for _, p := range people.People {
		if p.Name == "Juno Sparrow" {
			rowKey = p.Key
			for _, m := range p.Members {
				with = append(with, m.Type+":"+m.Key)
			}
		}
	}
	var found struct {
		Lines []struct {
			ID   int64
			Time string
		}
	}
	getJSON("/api/search", url.Values{"q": {"lantern"}}, &found)
	if rowKey == "" || len(found.Lines) != 3 {
		return r.check("export: find the made-up chat", false, "%d friend rows, %s", len(people.People), plural(len(found.Lines), "result"))
	}
	var mid int64 // the 20:02 line
	for _, l := range found.Lines {
		if l.Time == "20:02" {
			mid = l.ID
		}
	}

	// sorting.json and profiles.json exist before the exports, so the
	// byte-for-byte check below covers them.
	_, sortErr := a.Decide(app.Decision{Action: "nickname", Key: rowKey, Name: "Juno Sparrow", To: "Junie"}, time.Now())
	_, notesErr := a.SaveNotes(rowKey, profiles.Notes{Rezday: "Jun 1"}, time.Now())
	notebook := filepath.Join(root, "archive", archive.NotebooksDir, a.Computer.ID)
	_, sErr := os.Stat(filepath.Join(notebook, archive.SortingName))
	_, pErr := os.Stat(filepath.Join(notebook, archive.ProfilesName))
	if sortErr != nil || notesErr != nil || sErr != nil || pErr != nil {
		return r.check("export: make sorting.json and profiles.json", false, "%v %v", sortErr, notesErr)
	}
	archiveBefore := tree(filepath.Join(root, "archive"))
	stateBefore := tree(filepath.Join(root, "state"))
	logsBefore := tree(logs)
	topBefore, _ := os.ReadDir(root)

	conv := url.Values{"scope": {"conversation"}, "with": with, "avatar": {"pell_arden"}, "name": {"Juno Sparrow"}}
	setQ := func(q url.Values, kv ...string) url.Values {
		out := url.Values{}
		for k, v := range q {
			out[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			out.Set(kv[i], kv[i+1])
		}
		return out
	}

	// 1. Markdown: the whole chat grouped by day, a search's results
	// marked, and the lines around one line.
	_, mdName, md := file(setQ(conv, "format", "md"))
	day1, day2 := strings.Index(md, "\n## 2026-06-01\n"), strings.Index(md, "\n## 2026-06-02\n")
	_, _, res := file(url.Values{"scope": {"results"}, "q": {"lantern"}, "context": {"0"}, "format": {"md"}})
	around := size(url.Values{"scope": {"around"}, "id": {fmt.Sprint(mid)}, "context": {"5"}})
	_, _, aroundMd := file(url.Values{"scope": {"around"}, "id": {fmt.Sprint(mid)}, "context": {"5"}, "format": {"md"}})
	r.check("export markdown", strings.HasPrefix(md, "# Juno Sparrow\n") && day1 > 0 && day2 > day1 &&
		strings.Count(md, "\n- ") == 9 && strings.Contains(md, "*(Juno Sparrow.txt, line 1)*") &&
		strings.Contains(md, "- **20:01** Pell Arden: \\=SUM(A1:A9)") && strings.Contains(md, "\\<script\\>") &&
		strings.HasPrefix(mdName, "Keepsake export - Juno Sparrow - ") && strings.HasSuffix(mdName, ".md") &&
		strings.Count(res, "★ ") == 3+1 && strings.Count(res, "\n- ") == 3 && // the key line names the mark once
		around.Lines == 8 && around.Matches == 1 && strings.Count(aroundMd, "\n- ★ ") == 1,
		"whole chat: %s in 2 days; search: %s marked; around one line: %s",
		plural(strings.Count(md, "\n- "), "line"), plural(strings.Count(res, "\n- "), "result"), plural(around.Lines, "line"))

	// 2. Initials only: no speaker's name anywhere in the file or its name.
	ini := setQ(conv, "names", "initials")
	leaks := 0
	var iniName string
	for _, f := range []string{"md", "csv", "html"} {
		_, name, body := file(setQ(ini, "format", f))
		iniName = name
		low := strings.ToLower(body + "\n" + name)
		for _, n := range []string{"juno", "sparrow", "pell", "arden"} {
			if strings.Contains(low, n) {
				leaks++
			}
		}
		if !strings.Contains(body, "J.S.") || !strings.Contains(body, "P.A.") {
			leaks++
		}
	}
	r.check("export initials only", leaks == 0 && strings.HasPrefix(iniName, "Keepsake export - Chat export - "),
		"3 formats, %d names found; the file is called Chat export with the date", leaks)

	// 3. CSV: a formula never runs; quotes and commas come back as said.
	_, _, csvText := file(setQ(conv, "format", "csv"))
	rows, csvErr := csv.NewReader(strings.NewReader(strings.TrimPrefix(csvText, "\uFEFF"))).ReadAll()
	guarded, roundTrip := 0, false
	for _, row := range rows {
		if len(row) < 4 {
			continue
		}
		for _, p := range []string{"'=SUM", "'+1 ", "'-5 ", "'@Pell"} {
			if strings.HasPrefix(row[3], p) {
				guarded++
			}
		}
		if row[3] == `she said "fine, bring it", then left` {
			roundTrip = true
		}
	}
	r.check("export csv safety", csvErr == nil && len(rows) == 10 && guarded == 4 && roundTrip &&
		strings.HasPrefix(csvText, "\uFEFF") && strings.Count(csvText, "\n") == strings.Count(csvText, "\r\n"),
		"%s; %d of 4 cells starting with = + - @ given a leading '; quotes and commas read back the same; UTF-8 with a BOM, CRLF",
		plural(len(rows)-1, "row"), guarded)

	// 4. Printable HTML: everything escaped, nothing fetched, no script.
	_, _, page := file(setQ(conv, "format", "html"))
	low := strings.ToLower(page)
	bad := 0
	for _, s := range []string{"<script", "http:", "https:", "href=", "src=", "url(", "@import", "<link", "<iframe"} {
		if strings.Contains(low, s) {
			bad++
		}
	}
	r.check("export html escaping", bad == 0 && strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; co") &&
		strings.Contains(page, "@media print") && strings.HasSuffix(page, "</html>\n"),
		"<script> and & escaped; no script, link or outside reference (%d found); a print stylesheet", bad)

	// 5. The limit: a chat one line over it is refused with the reason,
	// and "the newest 100,000" gives exactly that many.
	var groups struct {
		People []struct {
			Name    string
			Members []struct{ Type, Key string }
		}
	}
	getJSON("/api/people", url.Values{"list": {"groups"}}, &groups)
	hall := url.Values{"scope": {"conversation"}, "avatar": {"pell_arden"}, "format": {"csv"}, "source": {"0"}}
	for _, g := range groups.People {
		for _, m := range g.Members {
			hall.Add("with", m.Type+":"+m.Key)
		}
	}
	overSize := size(hall)
	code, _, refused := file(hall)
	start := time.Now()
	newestCode, _, newest := file(setQ(hall, "newest", "1"))
	took := time.Since(start)
	newestRows := strings.Count(newest, "\r\n") - 1
	r.check("export limit", overSize.Over && overSize.Lines == exportBig && overSize.Limit == 100_000 &&
		code == http.StatusBadRequest && strings.Contains(refused, "more than 100,000 lines") &&
		newestCode == http.StatusOK && newestRows == 100_000 && strings.Contains(newest, "filler line 100000") && !strings.Contains(newest, "filler line 0\r\n"),
		"%s asked for: said plainly, nothing exported; the newest gave %s", plural(overSize.Lines, "line"), plural(newestRows, "line"))

	// 6. Exporting writes nothing: the archive (sorting.json and
	// profiles.json in it), the settings and the chat logs are byte for
	// byte the same, and no file was left behind. The log has counts and
	// times only.
	topAfter, _ := os.ReadDir(root)
	logText, _ := os.ReadFile(filepath.Join(r.dir, LogName))
	exportLog := regexp.MustCompile(`(?m)^.*export: .*$`).FindAllString(string(logText), -1)
	plain := regexp.MustCompile(`export: \d+ lines, (markdown|csv|html), \d+ ms$`)
	tidyLog := len(exportLog) > 0
	for _, l := range exportLog {
		if !plain.MatchString(l) || strings.Contains(strings.ToLower(l), "juno") {
			tidyLog = false
		}
	}
	r.check("export saves nothing", same(archiveBefore, tree(filepath.Join(root, "archive"))) &&
		sameButIndex(stateBefore, tree(filepath.Join(root, "state"))) && same(logsBefore, tree(logs)) &&
		len(topBefore) == len(topAfter) && tidyLog,
		"archive (%s, sorting.json and profiles.json among them), settings and chat logs compared byte for byte; %s with counts and ms only",
		plural(len(archiveBefore), "file"), plural(len(exportLog), "log line"))

	r.check("export timing", true, "the newest 100,000 lines as a spreadsheet took %d ms", took.Milliseconds())
	return true
}
