package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/profiles"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
)

// Limits on how much one request may ask for, so a stray number in the
// address cannot make the page try to show a million lines at once.
const (
	maxPage    = 200
	maxContext = 2000
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

// fail reports an error as JSON. Mistakes in what the user typed get a 400
// with a friendly message; anything else is a 500.
func fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	var qe *query.Error
	switch {
	case errors.As(err, &qe):
		code = http.StatusBadRequest
	case errors.Is(err, index.ErrNotFound):
		code = http.StatusNotFound
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func intParam(r *http.Request, name string, def, lo, hi int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return min(max(v, lo), hi)
}

func idParam(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		return 0, index.ErrNotFound
	}
	return id, nil
}

// filters reads the search options sent with every search and context call.
func (s *Server) filters(r *http.Request) index.Filters {
	q := r.URL.Query()
	return index.Filters{
		Avatar: q.Get("avatar"), Type: q.Get("type"), Person: q.Get("person"),
		Since: q.Get("since"), Until: q.Get("until"), Regex: q.Get("regex"),
		HideSystem: q.Get("hideSystem") == "1",
		With:       who(r), Everywhere: q.Get("everywhere") == "1",
		// Avatars turned off in Settings, Avatars (v0.21.0) are left out
		// of every search, whichever avatar is picked.
		Hidden: s.app.HiddenAvatars(),
		Called: s.app.Called,
	}
}

// who reads the row picked in the Friends, Conferences or Groups tab, if
// any: one "with" parameter per chat in the row, each "type:key" as the
// list gave it (v0.11.1; see index.ParseWho). The single withType and withKey of v0.11.0 still
// work.
func who(r *http.Request) index.Pick {
	q := r.URL.Query()
	var p index.Pick
	for _, v := range q["with"] {
		p = append(p, index.ParseWho(v))
	}
	if q.Get("withKey") != "" || q.Get("withType") != "" {
		p = append(p, index.Who{Type: q.Get("withType"), Key: q.Get("withKey")})
	}
	return p
}

// highlighter marks the current search in reading-pane lines. A query that
// does not parse just means nothing is marked.
func highlighter(r *http.Request) *query.Highlighter {
	n, _ := query.Parse(r.URL.Query().Get("q"))
	h := query.NewHighlighter(n)
	if re := r.URL.Query().Get("regex"); re != "" {
		h.AddRegex(re)
	}
	return h
}

func mark(h *query.Highlighter, lines []index.Line) []index.Line {
	for i := range lines {
		lines[i].Parts = h.Parts(lines[i].Text)
	}
	return lines
}

// mine sets each line's Mine flag (v0.24.1): the user's own lines, by any
// of their avatars, so the page can set them apart. It only reads.
func (s *Server) mine(lines []index.Line) []index.Line {
	if len(lines) == 0 {
		return lines
	}
	is, own := s.app.Mine(), s.app.OwnLine()
	for i := range lines {
		lines[i].Own = own(lines[i])
		lines[i].Mine = lines[i].Own || is(lines[i].Avatar, lines[i].Speaker, lines[i].Kind)
	}
	return lines
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st, err := s.app.Status()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, st)
}

// startUpdate is Check for new chats. With ?added=1 it reads a folder the
// user has just added, which shows its progress in full (v0.99.5).
func (s *Server) startUpdate(w http.ResponseWriter, r *http.Request) {
	start := s.app.CheckNew
	if r.URL.Query().Get("added") == "1" {
		start = s.app.StartUpdate
	}
	writeJSON(w, map[string]bool{"started": start(true)})
}

// stopUpdate asks a running update to stop safely.
func (s *Server) stopUpdate(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"stopping": s.app.Stop()})
}

// search returns one page of results. The request's context is passed down,
// so when the page sends a newer search and drops this one, the database
// stops working on it instead of piling up work.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	f, err := s.searchFilters(r)
	if err != nil {
		fail(w, err)
		return
	}
	res, _, err := s.app.Index().Search(r.Context(), r.URL.Query().Get("q"), f,
		intParam(r, "offset", 0, 0, 1<<30), intParam(r, "limit", 50, 1, maxPage))
	if err != nil {
		fail(w, err)
		return
	}
	// Everywhere results say why they were found: the person's own chat,
	// something they said elsewhere, or a line that names them.
	if f.With != nil && f.Everywhere && f.Mention == nil {
		for i := range res.Lines {
			res.Lines[i].Where = index.Where(res.Lines[i], f.With)
		}
	}
	s.mine(res.Lines)
	writeJSON(w, res)
}

// people lists one tab (Friends, Conferences, Groups, or the hidden rows)
// of one avatar or all, for the left panel, with how many rows each tab
// holds. ms is how long the list took, for test reports.
func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	list := r.URL.Query().Get("list")
	if !sorting.IsPlace(list) {
		fail(w, &query.Error{Msg: "Unknown list."})
		return
	}
	// With find (v0.99.9), only the rows whose names hold what was typed,
	// and how many each tab has. The chats' text is never looked at.
	var l app.Lists
	var err error
	var by map[string]app.FoundBy
	var found map[string]int
	avatar, typed := r.URL.Query().Get("avatar"), r.URL.Query().Get("find")
	if strings.TrimSpace(typed) == "" {
		l, err = s.app.Lists(avatar)
	} else {
		l, by, err = s.app.FindNames(avatar, typed)
	}
	if err != nil {
		fail(w, err)
		return
	}
	if strings.TrimSpace(typed) != "" {
		found = map[string]int{}
		for _, p := range sorting.Places {
			found[p] = 0
		}
		for _, p := range l.Rows {
			found[p.Place]++
		}
	}
	// Each row with the picture it shows, if it has one (v0.15.0), and
	// the name it was found by when the row does not show it, or that name's
	// plain spelling when that is what was typed.
	type row struct {
		index.Person
		Picture string `json:"picture,omitempty"`
		FoundBy string `json:"foundBy,omitempty"`
		Matches string `json:"matches,omitempty"`
	}
	pics := s.app.Pictures(l.Rows)
	rows := []row{}
	for _, p := range l.Rows {
		if p.Place == list {
			rows = append(rows, row{p, pics[p.Key], by[p.Key].Name, by[p.Key].Plain})
		}
	}
	writeJSON(w, map[string]any{"people": rows, "counts": l.Counts, "found": found, "warn": l.Warn, "ms": time.Since(start).Milliseconds()})
}

// sortingHistory is the Inbox Archive: every sorting decision, newest
// first, and "My other computers".
func (s *Server) sortingHistory(w http.ResponseWriter, r *http.Request) {
	h, err := s.app.SortingHistory()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, h)
}

// decide records one sorting decision (Move to..., Hide, Merge into...,
// Unmerge, a conference's name, Undo, Redo, Edit, or a computer name).
func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var d app.Decision
	if !readJSON(w, r, &d) {
		return
	}
	added, err := s.app.Decide(d, time.Now())
	if err != nil {
		var locked sorting.ErrLocked
		if errors.As(err, &locked) {
			failPlain(w, err)
			return
		}
		fail(w, err)
		return
	}
	// later: a check for new chats is running, and shows the names when it
	// ends (v0.99.14).
	writeJSON(w, map[string]any{"added": added, "later": s.app.Index().NamesWaiting()})
}

// rules is the Rules page (v0.13.0): the user's rules, then the built-in
// ones, each with what it catches now. It only reads; changes to a rule go
// through decide, like every other sorting decision.
func (s *Server) rules(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	page, err := s.app.RulesList()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"user": page.User, "builtin": page.Builtin, "warn": page.Warn, "nextName": page.NextName, "ms": time.Since(start).Milliseconds()})
}

// rulePreview says what a new or changed rule would do, before it is
// saved. Nothing is saved.
func (s *Server) rulePreview(w http.ResponseWriter, r *http.Request) {
	var d app.Decision
	if !readJSON(w, r, &d) {
		return
	}
	start := time.Now()
	pv, err := s.app.Preview(d)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"sentence": pv.Sentence, "chats": pv.Chats, "verb": pv.Verb, "items": pv.Items, "more": pv.More, "note": pv.Note, "ms": time.Since(start).Milliseconds()})
}

// why answers "Why is this here?" for one row of the lists.
func (s *Server) why(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wh, err := s.app.WhyHere(q.Get("key"), q.Get("avatar"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, wh)
}

// profile is Show profile (v0.14.0): one friend's numbers. It only reads
// and saves nothing. ms is how long it took, for test reports.
func (s *Server) profile(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	p, err := s.app.Profile(q.Get("key"), q.Get("avatar"), time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"profile": p, "ms": time.Since(start).Milliseconds()})
}

// notesBody is a "Your notes" save. Notes can be 4,000 characters, each
// up to four bytes and escaped in JSON, so the body may be larger than
// other requests.
type notesBody struct {
	Key   string         `json:"key"`
	Notes profiles.Notes `json:"notes"`
}

const maxNotesBody = 64 << 10

// saveNotes saves a friend's notes (v0.15.0) as one entry in profiles.json.
func (s *Server) saveNotes(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "bad request", http.StatusUnsupportedMediaType)
		return
	}
	var b notesBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxNotesBody)).Decode(&b); err != nil {
		failPlain(w, &query.Error{Msg: "Those notes are too long to save. Nothing was saved, and your text is still in the box."})
		return
	}
	added, err := s.app.SaveNotes(b.Key, b.Notes, time.Now())
	if err != nil {
		failMine(w, err)
		return
	}
	writeJSON(w, map[string]any{"added": added})
}

// failMine reports a refused picture or notes save in plain words.
func failMine(w http.ResponseWriter, err error) {
	var locked profiles.ErrLocked
	if errors.As(err, &locked) {
		failPlain(w, err)
		return
	}
	fail(w, err)
}

// setPicture keeps a small copy of the picture file the page sends (its
// bytes are the request's body) as a friend's picture. Nothing else of
// the file is kept, and the user's own file is never touched.
func (s *Server) setPicture(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		http.Error(w, "bad request", http.StatusUnsupportedMediaType)
		return
	}
	if r.ContentLength > profiles.MaxSource {
		failPlain(w, profiles.ErrTooBig)
		return
	}
	src, err := io.ReadAll(http.MaxBytesReader(w, r.Body, profiles.MaxSource))
	if err != nil {
		failPlain(w, profiles.ErrTooBig)
		return
	}
	added, err := s.app.SetPicture(r.URL.Query().Get("key"), src, time.Now())
	if err != nil {
		failMine(w, err)
		return
	}
	writeJSON(w, map[string]any{"added": added})
}

// mineAction is Remove picture, or Undo or Redo of a picture or notes
// save from the Inbox Archive.
type mineAction struct {
	Action string `json:"action"` // "removepicture", "undo", "redo"
	Key    string `json:"key"`
	ID     int    `json:"id"`
}

func (s *Server) mineAct(w http.ResponseWriter, r *http.Request) {
	var m mineAction
	if !readJSON(w, r, &m) {
		return
	}
	var added []profiles.Entry
	var err error
	switch m.Action {
	case "removepicture":
		added, err = s.app.RemovePicture(m.Key, time.Now())
	case "undo", "redo":
		added, err = s.app.UndoProfile(m.ID, m.Action == "redo", time.Now())
	default:
		err = &query.Error{Msg: "Unknown action."}
	}
	if err != nil {
		failMine(w, err)
		return
	}
	writeJSON(w, map[string]any{"added": added})
}

// picture serves one kept picture from the archive.
// Its name is the SHA-256 of its contents, so it never changes and the
// browser may keep it.
func (s *Server) picture(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, ok := archive.PictureSum(name); !ok {
		http.NotFound(w, r)
		return
	}
	b, err := os.ReadFile(s.app.PictureFile(name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := "image/png"
	if strings.HasSuffix(name, ".jpg") {
		ct = "image/jpeg"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Write(b)
}

// ask answers one of Show profile's Ask buttons (button), or a question
// typed in the Ask line (q), with evidence. It only reads.
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	a, err := s.app.Ask(q.Get("key"), q.Get("avatar"), q.Get("button"), q.Get("q"), time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"answer": a, "ms": time.Since(start).Milliseconds()})
}

// undoPreview says what undoing a sorting decision would do (v0.99.7). It
// only reads.
func (s *Server) undoPreview(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.URL.Query().Get("id"))
	pv, err := s.app.UndoSorting(id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, pv)
}

// suggestions lists the "Same chat?" matches. It only reads.
func (s *Server) suggestions(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sug, err := s.app.Suggestions()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"groups": sug.Groups, "fresh": sug.Fresh, "cards": sug.Cards, "veryLikely": sug.VeryLikely, "warn": sug.Warn, "ms": time.Since(start).Milliseconds()})
}

// answer records what the user said in the "Same chat?" box.
func (s *Server) answer(w http.ResponseWriter, r *http.Request) {
	var a app.Answer
	if !readJSONUpTo(w, r, &a, maxTicks) {
		return
	}
	added, err := s.app.Answer(a, time.Now())
	if err != nil {
		var locked sorting.ErrLocked
		if errors.As(err, &locked) {
			failPlain(w, err)
			return
		}
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"added": added})
}

// conversation returns one piece (at most a month) of a person's or
// group's chat for the conversation view; see index.Conversation.
func (s *Server) conversation(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wh := who(r)
	if wh == nil {
		fail(w, &query.Error{Msg: "No chat picked."})
		return
	}
	from, _ := strconv.ParseInt(q.Get("from"), 10, 64)
	page, err := s.app.Index().Conversation(wh, q.Get("avatar"), q.Get("month"), from, q.Get("dir") == "newer",
		intParam(r, "n", 300, 1, index.MaxConvPage), s.app.HiddenAvatars())
	if err != nil {
		fail(w, err)
		return
	}
	s.mine(page.Lines)
	writeJSON(w, page)
}

// whoIs says whose a clicked name is (v1.2.9), for the menu under it.
func (s *Server) whoIs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	who, err := s.app.WhoIs(q.Get("name"), q.Get("avatar"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, who)
}

// months lists the months of a person's or group's chat, for Jump to date.
func (s *Server) months(w http.ResponseWriter, r *http.Request) {
	wh := who(r)
	if wh == nil {
		fail(w, &query.Error{Msg: "No chat picked."})
		return
	}
	ms, err := s.app.Index().Months(wh, r.URL.Query().Get("avatar"), s.app.HiddenAvatars())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"months": ms})
}

// count counts a search's results. The page asks for it after showing the
// first page, so results never wait for the count.
func (s *Server) count(w http.ResponseWriter, r *http.Request) {
	f, err := s.searchFilters(r)
	if err != nil {
		fail(w, err)
		return
	}
	c, err := s.app.Index().Count(r.Context(), r.URL.Query().Get("q"), f)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, c)
}

// errNoGroup means a first name or nickname group the page asked for is
// not the friend's any more (the nickname was removed, or the switch
// turned on, in the meantime).
var errNoGroup = &query.Error{Msg: "That name is not looked for any more. Search again to see the current groups."}

// searchFilters are filters plus, when the page asks for one "maybe"
// group of an Everywhere search (v0.11.4: group is its folded word, row
// the friend's row key), that group. The groups are worked out here from
// the row and sorting.json, never taken from the page.
func (s *Server) searchFilters(r *http.Request) (index.Filters, error) {
	f := s.filters(r)
	g := r.URL.Query().Get("group")
	if g == "" {
		return f, nil
	}
	if f.With == nil || !f.Everywhere {
		return f, &query.Error{Msg: "A name group needs a friend picked and Everywhere on."}
	}
	_, groups, err := s.app.Mentions(r.URL.Query().Get("row"))
	if err != nil {
		return f, err
	}
	for _, m := range groups {
		if m.Fold == g {
			f.Mention = &index.Mention{Fold: m.Fold, Skip: m.Skip}
			return f, nil
		}
	}
	return f, errNoGroup
}

// mentionGroup is one "maybe" group with its count, for the page.
type mentionGroup struct {
	index.MentionGroup
	Total int `json:"total"`
	Chats int `json:"chats"`
}

// mentions lists the "maybe" groups of an Everywhere search for a friend
// (their nicknames, then their first name), each with how many lines it
// holds for the search on screen, plus the friend's nicknames and switch
// for the "Also called…" box. ms is how long the counts took.
func (s *Server) mentions(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	row, groups, err := s.app.Mentions(r.URL.Query().Get("row"))
	if err != nil {
		fail(w, err)
		return
	}
	out := []mentionGroup{}
	f := s.filters(r)
	if f.With != nil && f.Everywhere {
		for _, m := range groups {
			f.Mention = &index.Mention{Fold: m.Fold, Skip: m.Skip}
			c, err := s.app.Index().Count(r.Context(), r.URL.Query().Get("q"), f)
			if err != nil {
				fail(w, err)
				return
			}
			out = append(out, mentionGroup{m, c.Total, c.Chats})
		}
	}
	nicks := row.Nicknames
	if nicks == nil {
		nicks = []string{}
	}
	suggest := []string{}
	if r.URL.Query().Get("suggest") != "" { // the box is open
		if suggest, err = s.app.SuggestNames(row); err != nil {
			fail(w, err)
			return
		}
	}
	writeJSON(w, map[string]any{"groups": out, "firstName": row.FirstName, "nicknames": nicks,
		"suggest": suggest, "plain": row.Plain, "noPlain": row.NoPlain, "noFirst": row.NoFirst, "friend": row.Place == sorting.Friends, "ms": time.Since(start).Milliseconds()})
}

// source is one place a line was seen, plus whether that file is still on
// this computer's disk.
type source struct {
	index.Source
	OnDisk bool `json:"onDisk"`
}

// context returns a line with the lines around it and every place it was
// seen: what the reading pane shows when a result is clicked.
func (s *Server) context(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, err)
		return
	}
	n := intParam(r, "n", 20, 0, maxContext)
	anchor, err := s.app.Index().Get(id)
	if err != nil {
		fail(w, err)
		return
	}
	before, moreBefore, err := s.app.Index().Neighbors(id, true, n)
	if err != nil {
		fail(w, err)
		return
	}
	after, moreAfter, err := s.app.Index().Neighbors(id, false, n)
	if err != nil {
		fail(w, err)
		return
	}
	srcs, err := s.app.Index().Sources(anchor)
	if err != nil {
		fail(w, err)
		return
	}
	var out []source
	for _, src := range srcs {
		_, ok := s.app.Locate(src.Avatar, src.File)
		out = append(out, source{src, ok})
	}
	h := highlighter(r)
	all := s.mine(append(append(append([]index.Line{}, before...), anchor), after...))
	anchor = all[len(before)]
	before, after = all[:len(before)], all[len(before)+1:]
	writeJSON(w, map[string]any{
		"anchor": mark(h, []index.Line{anchor})[0],
		"before": mark(h, before), "after": mark(h, after),
		"moreBefore": moreBefore, "moreAfter": moreAfter,
		"sources": out,
	})
}

// lines loads more lines above or below a line already shown.
func (s *Server) lines(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, err)
		return
	}
	ls, more, err := s.app.Index().Neighbors(id, r.URL.Query().Get("dir") == "before", intParam(r, "n", 20, 1, maxContext))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"lines": s.mine(mark(highlighter(r), ls)), "more": more})
}

// lineNames reads again those of the lines on the page that link to a
// person (v0.99.14), after a name was given or undone, so the page can show
// it without moving anything. The body lists the lines' ids.
func (s *Server) lineNames(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	if !readJSONUpTo(w, r, &ids, maxTicks) {
		return
	}
	ls, err := s.app.Index().LinkedLines(r.Context(), ids)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"lines": s.mine(mark(highlighter(r), ls))})
}

// day returns the whole day of a line's conversation.
func (s *Server) day(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, err)
		return
	}
	ls, err := s.app.Index().Day(id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"lines": s.mine(mark(highlighter(r), ls))})
}

// raw sends a log file rebuilt from the archive, to view or to save.
func (s *Server) raw(w http.ResponseWriter, r *http.Request) {
	avatar, file := r.URL.Query().Get("avatar"), r.URL.Query().Get("file")
	text, err := s.app.Index().RawFile(s.app.Config().DataDir, avatar, file)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.URL.Query().Get("download") == "1" {
		name := saveName(file)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.Write([]byte(text))
}

// saveName makes a safe download name from a log file name: the base name
// only, always ending in .txt.
func saveName(file string) string {
	name := filepath.Base(strings.ReplaceAll(file, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	if !strings.EqualFold(filepath.Ext(name), ".txt") {
		name += ".txt"
	}
	return name
}

// reveal shows an original log file in Finder or Explorer. Only files that
// Locate finds inside the configured log folders can be shown.
func (s *Server) reveal(w http.ResponseWriter, r *http.Request) {
	var req struct{ Avatar, File string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	path, ok := s.app.Locate(req.Avatar, req.File)
	if !ok {
		fail(w, index.ErrNotFound)
		return
	}
	if err := revealFile(path); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// calendar is one month of the Calendar page (v0.16.0). It only reads.
func (s *Server) calendar(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	year, _ := strconv.Atoi(q.Get("year"))
	month, _ := strconv.Atoi(q.Get("month"))
	v, err := s.app.Calendar(q.Get("avatar"), year, month, time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"calendar": v, "ms": time.Since(start).Milliseconds()})
}

// banner is the opening banner (v0.16.0): the typed rezdays and the
// anniversaries from today to a week later. It only reads.
func (s *Server) banner(w http.ResponseWriter, r *http.Request) {
	v, err := s.app.RezdayBanner(time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// setBanner is the banner's Not today button and the Settings switch.
func (s *Server) setBanner(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // "nottoday", "on" or "off"
	}
	if !readJSON(w, r, &req) {
		return
	}
	var err error
	switch req.Action {
	case "nottoday":
		err = s.app.RezdayBannerNotToday(time.Now())
	case "on", "off":
		err = s.app.SetRezdayBanner(req.Action == "on")
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
