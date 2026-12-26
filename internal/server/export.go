package server

import (
	"log"
	"mime"
	"net/http"
	"strconv"
	"time"

	"keepsake/internal/brand"
	"keepsake/internal/export"
	"keepsake/internal/index"
	"keepsake/internal/query"
	"keepsake/internal/version"
)

// Export (v0.17.0): GET /api/export saves a piece of chat as a file. The
// page asks first with count=1 for the size line (JSON), then opens the
// same address without it as a download, which the browser or Keepsake's
// window hands to the person's own Save dialog, the same way as "Save a
// copy as .txt". Keepsake writes no file of its own and keeps no copy:
// the file is written straight into the reply, a batch of lines at a
// time. It only reads; nothing in the archive, index or settings changes.
//
// Query parameters:
//
//	scope    around | day | conversation | results
//	format   md | csv | html
//	context  0, 5, 10, 20 or 50: lines around each match (around, results); default 10
//	names    full | initials (default full)
//	source   1 (default) adds each line's log file name and line number; 0 leaves them out
//	look     html only: katara | plum | light draws the page in that look of the app; plain or empty, the plain page (v0.18.0)
//	newest   1: over the limit, keep the newest 100,000 lines
//	count    1: answer the size line as JSON instead of the file
//	id       the line, for around and day; for conversation, that line's conversation instead of with
//	name     the row's name for the title, for conversation (optional)
//	q, avatar, type, person, since, until, regex, hideSystem, with, everywhere, group, row:
//	         the search and its filters, as /api/search takes them (results);
//	         with, avatar, since and until pick the chat and dates (conversation)

// exportContexts are the context choices, the same as the reading pane's.
var exportContexts = map[int]bool{0: true, 5: true, 10: true, 20: true, 50: true}

// exportWords are a format's name for the log line.
var exportWords = map[string]string{export.Markdown: "markdown", export.CSV: "csv", export.HTML: "html"}

// exportRequest is what an export request asks for.
type exportRequest struct {
	sel      index.ExportSel
	format   string
	initials bool
	source   bool
	name     string
	query    string
	look     string
}

func (s *Server) readExport(r *http.Request) (exportRequest, error) {
	q := r.URL.Query()
	var e exportRequest
	e.format = q.Get("format")
	if e.format == "" {
		e.format = export.Markdown
	}
	if !export.Valid(e.format) {
		return e, &query.Error{Msg: "Unknown file type."}
	}
	switch q.Get("names") {
	case "", "full":
	case "initials":
		e.initials = true
	default:
		return e, &query.Error{Msg: "Unknown names choice."}
	}
	e.source = q.Get("source") != "0"
	e.look = q.Get("look")
	if !export.ValidLook(e.look) {
		return e, &query.Error{Msg: "Unknown look."}
	}
	e.name = q.Get("name")
	e.sel.Scope = q.Get("scope")
	e.sel.Newest = q.Get("newest") == "1"
	e.sel.Limit = s.exportLimit
	e.sel.Context = 10
	if c := q.Get("context"); c != "" {
		n, err := strconv.Atoi(c)
		if err != nil || !exportContexts[n] {
			return e, &query.Error{Msg: "Lines around each match can be 0, 5, 10, 20 or 50."}
		}
		e.sel.Context = n
	}
	switch e.sel.Scope {
	case index.ExportAround, index.ExportDay:
		id, err := idParam(r)
		if err != nil {
			return e, err
		}
		e.sel.ID = id
	case index.ExportConversation:
		e.sel.Filters = s.filters(r)
		if q.Get("id") != "" { // the conversation of a line in the reading pane
			id, err := idParam(r)
			if err != nil {
				return e, err
			}
			e.sel.ID = id
		}
	case index.ExportResults:
		f, err := s.searchFilters(r)
		if err != nil {
			return e, err
		}
		e.sel.Filters = f
		e.sel.Query = q.Get("q")
		e.query = e.sel.Query
	default:
		return e, &query.Error{Msg: "Unknown export."}
	}
	return e, nil
}

// whatWords is the export's scope in words, for the file's header.
func (e exportRequest) whatWords() string {
	around := func() string {
		if e.sel.Context == 0 {
			return "no lines around"
		}
		return strconv.Itoa(e.sel.Context) + " lines before and after"
	}
	switch e.sel.Scope {
	case index.ExportAround:
		return "Around one line, " + around()
	case index.ExportDay:
		return "One whole day"
	case index.ExportConversation:
		f := e.sel.Filters
		w := "Whole conversation"
		if f.Since != "" {
			w += " from " + f.Since
		}
		if f.Until != "" {
			w += " to " + f.Until
		}
		return w
	}
	w := "All results of a search"
	if e.query != "" && !e.initials {
		w = "All results of the search “" + e.query + "”"
	}
	return w + ", " + around()
}

// title is the file's title: the chat's name, or "Chat export" when the
// lines come from several chats or Initials only is on.
func (e exportRequest) title(p *index.ExportPlan) string {
	switch {
	case e.initials:
		return "Chat export"
	case e.sel.Scope == index.ExportConversation && e.name != "":
		return e.name
	case len(p.Chats) == 1:
		return p.Chats[0]
	}
	return "Chat export"
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	e, err := s.readExport(r)
	if err != nil {
		fail(w, err)
		return
	}
	plan, err := s.app.Index().PlanExport(r.Context(), e.sel)
	if err != nil {
		fail(w, err)
		return
	}
	today := time.Now().Format("2006-01-02")
	title := e.title(plan)
	shortName := brand.Get().ShortName
	file := export.FileName(shortName, title, today, e.format)
	if r.URL.Query().Get("count") == "1" {
		writeJSON(w, map[string]any{"lines": plan.Lines, "matches": plan.Matches, "over": plan.Over,
			"limit": plan.Limit, "file": file, "ms": time.Since(start).Milliseconds()})
		return
	}
	if plan.Over {
		fail(w, &query.Error{Msg: "This export would be more than " + num(plan.Limit) + " lines. Export the newest " + num(plan.Limit) + ", or narrow the search."})
		return
	}
	o := export.Options{
		Format: e.format, Product: shortName, Version: version.Version, Title: title,
		What: e.whatWords(), First: plan.First, Last: plan.Last, Today: today, Source: e.source,
		Matches: e.sel.Scope == index.ExportAround || e.sel.Scope == index.ExportResults,
		Chats:   plan.Chats, Look: e.look,
	}
	if plan.Cut {
		o.Cut = "This file holds only the newest " + num(plan.Limit) + " lines of what was asked for."
	}
	if e.initials {
		speakers, err := plan.Speakers(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		linked, err := plan.LinkNames(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		names := append(append(append(speakers, plan.IMs...), plan.Avatars...), linked...)
		o.Names = export.NewNames(names)
	}
	h := w.Header()
	h.Set("Content-Type", export.ContentType(e.format))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file}))
	x, err := export.New(w, o)
	if err != nil {
		fail(w, err)
		return
	}
	err = plan.Each(r.Context(), func(l index.Line, match bool) error {
		return x.Line(export.Line{Day: l.Day, Time: l.Time, Speaker: l.Speaker, Kind: l.Kind, Text: l.Text,
			Chat: l.Chat, ChatType: l.ChatType, File: l.File, LineNo: l.Line, Match: match})
	})
	if err == nil {
		err = x.Close()
	}
	// Counts and time only: never chat text, names or paths.
	if err != nil {
		log.Printf("export: stopped after %d lines, %s, %d ms", x.Lines(), exportWords[e.format], time.Since(start).Milliseconds())
		return
	}
	log.Printf("export: %d lines, %s, %d ms", x.Lines(), exportWords[e.format], time.Since(start).Milliseconds())
}

// num writes a count with thousands commas: 100,000.
func num(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
