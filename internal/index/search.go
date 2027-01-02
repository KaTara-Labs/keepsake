package index

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"regexp/syntax"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"keepsake/internal/query"
	"keepsake/internal/textnorm"
)

// Line is one indexed chat line as the UI shows it.
type Line struct {
	ID         int64        `json:"id"`
	FP         string       `json:"fp"`
	Avatar     string       `json:"avatar"`
	Chat       string       `json:"chat"`
	ChatType   string       `json:"chatType"`
	File       string       `json:"file"`
	Line       int          `json:"line"`
	Lines      int          `json:"lines"`
	Stamp      string       `json:"stamp"`
	Day        string       `json:"day"`
	Time       string       `json:"time"`
	DateSource string       `json:"dateSource"`
	Speaker    string       `json:"speaker"`
	Kind       string       `json:"kind"`
	Text       string       `json:"text"`
	Parts      []query.Part `json:"parts,omitempty"` // Text split into highlighted pieces
	Where      string       `json:"where,omitempty"` // why an Everywhere result was found (see Where)
	Mine       bool         `json:"mine,omitempty"`  // the user's own line (v0.24.1; set by the server, never stored)
	// Own (v1.2.3) is set by the server too: the line is by the log's own
	// avatar under a name its folder does not show, for "You" in Show chat.
	Own bool `json:"own,omitempty"`
	// NoName (v0.99.14) are the ids of the people the line links to whose
	// name is not known, each once, for "Who is this?".
	NoName []string `json:"noName,omitempty"`

	// Ordering position and conversation, used to page through a conversation.
	sortkey string
	conv    int64
}

// lineFrom joins a line to its names. Search conditions only ever refer to
// l, so counting needs no joins.
const lineFrom = `lines l JOIN chats c ON c.id = l.chat JOIN files f ON f.id = l.file JOIN speakers s ON s.id = l.speaker`

const lineCols = `l.id, l.fp, c.avatar, c.name, c.type, f.name, l.line, l.nlines, l.stamp, l.day, l.time,
	l.date_source, s.name, l.kind, l.text, l.sortkey, l.conv,
	COALESCE((SELECT noname FROM linked WHERE linked.line = l.id), '')`

// newestFirst is the order of search results: newest first, then by file
// name and line number, then id, so the order is total and stable.
const newestFirst = `l.sortkey DESC, f.name DESC, l.line DESC, l.id DESC`

func scanLines(rows *sql.Rows) ([]Line, error) {
	defer rows.Close()
	var out []Line
	for rows.Next() {
		var l Line
		var fp []byte
		var noName string
		if err := rows.Scan(&l.ID, &fp, &l.Avatar, &l.Chat, &l.ChatType, &l.File, &l.Line, &l.Lines, &l.Stamp,
			&l.Day, &l.Time, &l.DateSource, &l.Speaker, &l.Kind, &l.Text, &l.sortkey, &l.conv, &noName); err != nil {
			return nil, err
		}
		l.FP = fpText(fp)
		l.NoName = strings.Fields(noName)
		out = append(out, l)
	}
	return out, rows.Err()
}

// before reports whether a comes before b in newest-first order. Go compares
// strings byte by byte, which is the same order SQLite uses for UTF-8 text.
func (a Line) before(b Line) bool {
	if a.sortkey != b.sortkey {
		return a.sortkey > b.sortkey
	}
	if a.File != b.File {
		return a.File > b.File
	}
	if a.Line != b.Line {
		return a.Line > b.Line
	}
	return a.ID > b.ID
}

// Filters are the search options outside the query text: the avatar picker,
// the chat type, person and date boxes, the Advanced regex box and "Hide
// system lines".
type Filters struct {
	Avatar     string // avatar folder name; "" for all avatars
	Type       string // chat type; "" for all
	Person     string // part of the speaker's name
	Since      string // first day to include: a day, month or year
	Until      string // last day to include: a day, month or year
	Regex      string // extra regular expression the text must match
	HideSystem bool   // leave out viewer notices

	// With limits the search to one person's or group's chat, picked in
	// the Friends or Groups list. Everywhere widens it to what they said in
	// any chat and lines that name them (see everywhereScope).
	With       Pick
	Everywhere bool
	// Mention, with With, is one "maybe" group of Everywhere (v0.11.4):
	// lines naming a first name or nickname that are not sure results.
	Mention *Mention

	// Hidden are the avatars turned off in Settings, Avatars (v0.21.0),
	// by folder name: their lines are left out of every search, with any
	// avatar picked. Nothing is removed from the index.
	Hidden []string

	// Called gives the friends with names from "Also called…" (v1.2.10), so
	// that from: and Person find what they said by those names too. It is
	// asked only when one of the two is used.
	Called func() ([]Called, error)
}

// Page is one page of search results.
type Page struct {
	Lines []Line `json:"lines"`
	More  bool   `json:"more"` // there are more results after this page
}

// Count says how many lines a search matches.
type Count struct {
	Total int `json:"total"` // matching lines
	Chats int `json:"chats"` // distinct conversations they are in
}

// Search returns one page of results, newest lines first. Errors in what the
// user typed come back as *query.Error with a message to show them.
//
// It does not count the results: a page comes back as soon as it is found,
// and Count fills in the totals afterwards. Cancelling ctx stops the search.
func (ix *Index) Search(ctx context.Context, q string, f Filters, offset, limit int) (Page, *query.Highlighter, error) {
	p, err := ix.compile(q, f)
	if err != nil {
		return Page{}, nil, err
	}
	lines, err := ix.findPage(ctx, p, offset, limit+1)
	if err != nil {
		return Page{}, nil, err
	}
	var page Page
	if len(lines) > limit {
		lines, page.More = lines[:limit], true
	}
	page.Lines = lines
	if page.Lines == nil {
		page.Lines = []Line{}
	}
	hl := p.highlighter()
	for i := range page.Lines {
		page.Lines[i].Parts = hl.Parts(page.Lines[i].Text)
	}
	return page, hl, nil
}

// Count counts the lines a search matches and the conversations they are
// in. The page of results never waits for it, so it always counts every
// line: an exact number arrives a moment after the results.
func (ix *Index) Count(ctx context.Context, q string, f Filters) (Count, error) {
	p, err := ix.compile(q, f)
	if err != nil {
		return Count{}, err
	}
	if p.heavy {
		// Testing every line is the slow part here, so it is shared out
		// across the processor's cores.
		return ix.countParallel(ctx, p)
	}
	var c Count
	err = ix.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT l.conv) FROM lines l WHERE `+p.cond, p.args...).
		Scan(&c.Total, &c.Chats)
	return c, err
}

// findPage finds lines offset to offset+n of a search, newest first.
//
// There are two ways to find them, and which is quicker depends on how
// many lines match, which is not known in advance: newestFirstScan is
// fastest when many lines match, fullSearch when few do. Both run at once;
// the first to finish wins and the other is stopped. They always give
// exactly the same lines in the same order, so which one wins never changes
// the results, only how soon they appear.
func (ix *Index) findPage(ctx context.Context, p *plan, offset, n int) ([]Line, error) {
	race, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		lines []Line
		err   error
	}
	done := make(chan result, 2)
	go func() {
		ls, err := ix.newestFirstScan(race, p, offset, n)
		done <- result{ls, err}
	}()
	go func() {
		ls, err := ix.fullSearch(race, p, offset, n)
		done <- result{ls, err}
	}()
	var errs []error
	for range 2 {
		r := <-done
		if r.err == nil {
			return r.lines, nil
		}
		if !errors.Is(r.err, errTryOther) {
			errs = append(errs, r.err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errors.Join(errs...)
}

// errTryOther means the newest-first walk cannot find this page and the
// full search will.
var errTryOther = errors.New("leave it to the full search")

// newestFirstScan finds a page by walking the lines from newest to oldest
// and testing each, stopping once it has found enough. That is very fast
// when many lines match, and slow when few do.
//
// It works in two steps so the walk only reads the time index: first find
// the sortkey of the last line the page needs, then fetch every match at or
// after that sortkey with its names and sort them fully. Lines sharing that
// last sortkey are all fetched, so the order of ties is the same as the
// full search gives.
func (ix *Index) newestFirstScan(ctx context.Context, p *plan, offset, n int) ([]Line, error) {
	var last string
	err := ix.db.QueryRowContext(ctx, `SELECT l.sortkey FROM lines l INDEXED BY lines_time WHERE `+p.probe+
		` ORDER BY l.sortkey DESC LIMIT 1 OFFSET ?`, append(p.args, offset+n-1)...).Scan(&last)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, errTryOther // fewer matches than the page needs: the page is the last one
	case err != nil:
		return nil, err
	}
	rows, err := ix.db.QueryContext(ctx, `SELECT `+lineCols+` FROM lines l INDEXED BY lines_time
		JOIN chats c ON c.id = l.chat JOIN files f ON f.id = l.file JOIN speakers s ON s.id = l.speaker
		WHERE l.sortkey >= ? AND `+p.probe+` ORDER BY `+newestFirst+` LIMIT ? OFFSET ?`,
		append(append([]any{last}, p.args...), n, offset)...)
	if err != nil {
		return nil, err
	}
	return scanLines(rows)
}

// fullSearch finds every match and sorts them. A slow test on every line is
// shared out across the processor's cores.
func (ix *Index) fullSearch(ctx context.Context, p *plan, offset, n int) ([]Line, error) {
	if p.heavy {
		lines, err := ix.pageParallel(ctx, p, offset+n)
		return window(lines, offset, n), err
	}
	rows, err := ix.db.QueryContext(ctx, `SELECT `+lineCols+` FROM `+lineFrom+` WHERE `+p.cond+
		` ORDER BY `+newestFirst+` LIMIT ? OFFSET ?`, append(p.args, n, offset)...)
	if err != nil {
		return nil, err
	}
	return scanLines(rows)
}

// window returns lines[offset:offset+n], clipped to what exists.
func window(lines []Line, offset, n int) []Line {
	if offset >= len(lines) {
		return nil
	}
	return lines[offset:min(len(lines), offset+n)]
}

// parts splits the lines table into one id range per processor core.
func (ix *Index) parts(ctx context.Context) ([][2]int64, error) {
	var lo, hi sql.NullInt64
	if err := ix.db.QueryRowContext(ctx, `SELECT MIN(id), MAX(id) FROM lines`).Scan(&lo, &hi); err != nil {
		return nil, err
	}
	if !lo.Valid {
		return nil, nil
	}
	n := int64(min(runtime.NumCPU(), 8))
	size := (hi.Int64-lo.Int64)/n + 1
	var out [][2]int64
	for a := lo.Int64; a <= hi.Int64; a += size {
		out = append(out, [2]int64{a, min(a+size-1, hi.Int64)})
	}
	return out, nil
}

// eachPart runs fn on every id range at once. If one fails, the others are
// stopped and its error is returned; if ctx is cancelled, ctx's error is.
func (ix *Index) eachPart(ctx context.Context, fn func(ctx context.Context, lo, hi int64) error) error {
	parts, err := ix.parts(ctx)
	if err != nil {
		return err
	}
	inner, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var once sync.Once
	var first error
	for _, r := range parts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(inner, r[0], r[1]); err != nil {
				once.Do(func() { first = err })
				cancel()
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	return first
}

// pageParallel finds the first n results by searching each id range for its
// own first n and merging them. The first n of the whole table are always
// among those, so the result is exactly what one query would give.
func (ix *Index) pageParallel(ctx context.Context, p *plan, n int) ([]Line, error) {
	var mu sync.Mutex
	var all []Line
	err := ix.eachPart(ctx, func(ctx context.Context, lo, hi int64) error {
		rows, err := ix.db.QueryContext(ctx, `SELECT `+lineCols+` FROM `+lineFrom+` WHERE l.id BETWEEN ? AND ? AND `+p.cond+
			` ORDER BY `+newestFirst+` LIMIT ?`, append(append([]any{lo, hi}, p.args...), n)...)
		if err != nil {
			return err
		}
		ls, err := scanLines(rows)
		mu.Lock()
		all = append(all, ls...)
		mu.Unlock()
		return err
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i].before(all[j]) })
	return all[:min(len(all), n)], nil
}

// countParallel counts each id range at once. Conversations are collected
// as sets, since one conversation can have lines in several ranges.
func (ix *Index) countParallel(ctx context.Context, p *plan) (Count, error) {
	var mu sync.Mutex
	var c Count
	convs := map[int64]bool{}
	err := ix.eachPart(ctx, func(ctx context.Context, lo, hi int64) error {
		rows, err := ix.db.QueryContext(ctx, `SELECT l.conv, COUNT(*) FROM lines l WHERE l.id BETWEEN ? AND ? AND `+p.cond+
			` GROUP BY l.conv`, append([]any{lo, hi}, p.args...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var conv int64
			var n int
			if err := rows.Scan(&conv, &n); err != nil {
				return err
			}
			mu.Lock()
			convs[conv] = true
			c.Total += n
			mu.Unlock()
		}
		return rows.Err()
	})
	c.Chats = len(convs)
	return c, err
}

// plan is a search turned into SQL.
type plan struct {
	node  query.Node
	regex string // the Advanced regex box, for highlighting
	cond  string // finds the matching lines all at once: best for the full search
	probe string // the same test asked one line at a time: best for the newest-first walk
	args  []any
	heavy bool // every line must be checked by a slow test: scan in parallel
}

func (p *plan) highlighter() *query.Highlighter {
	hl := query.NewHighlighter(p.node)
	if p.regex != "" {
		hl.AddRegex(p.regex)
	}
	return hl
}

// compile parses a query and its filters into SQL.
func (ix *Index) compile(q string, f Filters) (*plan, error) {
	node, err := query.Parse(q)
	if err != nil {
		return nil, err
	}
	w := &where{kept: ix.keptNames, called: f.Called}
	if err := w.node(node); err != nil {
		return nil, err
	}
	if err := w.filters(f); err != nil {
		return nil, err
	}
	cond := w.sql()
	return &plan{node: node, regex: f.Regex, cond: cond, probe: strings.ReplaceAll(cond, ftsMatch, ftsProbe),
		args: w.args, heavy: w.slow && !w.narrow}, nil
}

// where builds a SQL condition from a query, with its arguments.
type where struct {
	parts []string
	args  []any

	kept   keptNames
	called func() ([]Called, error) // see Filters.Called

	// slow is set when some line test runs Go code or LIKE on the text;
	// narrow is set when a top-level condition uses the trigram index,
	// which keeps the lines to test few. Slow and not narrow means the
	// search has to test every line.
	slow, narrow bool
}

func (w *where) sql() string {
	if len(w.parts) == 0 {
		return "1"
	}
	return strings.Join(w.parts, " AND ")
}

func (w *where) add(s string, args ...any) {
	w.parts = append(w.parts, s)
	w.args = append(w.args, args...)
}

func (w *where) node(n query.Node) error {
	if n == nil {
		return nil
	}
	s, args, err := w.cond(n)
	if err != nil {
		return err
	}
	w.add(s, args...)
	w.slow = w.slow || slow(n)
	w.narrow = w.narrow || narrows(n)
	return nil
}

// slow reports whether checking a node runs a regular expression or LIKE
// on the text of each line.
func slow(n query.Node) bool {
	switch v := n.(type) {
	case query.And:
		return anyNode(v.Items, slow)
	case query.Or:
		return anyNode(v.Items, slow)
	case query.Not:
		return slow(v.Item)
	case query.Text:
		return v.Wildcard || v.Phrase || utf8.RuneCountInString(v.Value) < 3
	case query.Near, query.Regex:
		return true
	}
	return false
}

// narrows reports whether every line a node matches is found through the
// trigram index, so only those lines need testing further.
func narrows(n query.Node) bool {
	switch v := n.(type) {
	case query.And:
		return anyNode(v.Items, narrows)
	case query.Or:
		return len(v.Items) > 0 && !anyNode(v.Items, func(n query.Node) bool { return !narrows(n) })
	case query.Text:
		if v.Wildcard {
			return utf8.RuneCountInString(longestLiteral(v.Value)) >= 3
		}
		if v.Phrase {
			return query.PhraseLen(v.Value) >= 3
		}
		return utf8.RuneCountInString(v.Value) >= 3
	case query.Near:
		return narrows(v.A) || narrows(v.B)
	case query.Regex:
		return regexLiteral(query.UserRegex(v.Pattern)) != ""
	}
	return false
}

func anyNode(items []query.Node, test func(query.Node) bool) bool {
	for _, it := range items {
		if test(it) {
			return true
		}
	}
	return false
}

// cond turns one query node into SQL.
func (w *where) cond(n query.Node) (string, []any, error) {
	switch v := n.(type) {
	case query.And:
		return w.join(v.Items, " AND ")
	case query.Or:
		return w.join(v.Items, " OR ")
	case query.Not:
		s, args, err := w.cond(v.Item)
		return "NOT (" + s + ")", args, err
	case query.Text:
		s, args := textCond(v)
		return s, args, nil
	case query.Near:
		a, aArgs := textCond(v.A)
		b, bArgs := textCond(v.B)
		args := append(append(aArgs, bArgs...), query.PatternFor(v.A), query.PatternFor(v.B), v.Within)
		return "(" + a + " AND " + b + " AND kc_near(l.text, ?, ?, ?))", args, nil
	case query.Regex:
		return regexCond(v.Pattern)
	case query.Filter:
		return w.filterCond(v)
	}
	return "", nil, errors.New("unknown query part")
}

func (w *where) join(items []query.Node, op string) (string, []any, error) {
	var parts []string
	var args []any
	items, merged := mergeWords(items, op)
	if merged != "" {
		parts, args = append(parts, ftsMatch), append(args, merged)
	}
	for _, it := range items {
		s, a, err := w.cond(it)
		if err != nil {
			return "", nil, err
		}
		parts = append(parts, s)
		args = append(args, a...)
	}
	return "(" + strings.Join(parts, op) + ")", args, nil
}

// mergeWords hands the words of an AND or OR that the trigram index can
// find to the index as one query ("love" AND "you"), which is much quicker
// than asking it about each word in turn and gives the same lines. Under
// AND, NOT words join too ("the" NOT "you"); the index needs at least one
// word to subtract from, so a lone NOT word stays as it is. It returns the
// items left over and the index query, or "" when fewer than two words
// could be merged.
func mergeWords(items []query.Node, op string) ([]query.Node, string) {
	var with, without []string
	var rest []query.Node
	for _, it := range items {
		if t, ok := it.(query.Text); ok && indexWord(t) {
			with = append(with, ftsString(t.Value))
			continue
		}
		if n, ok := it.(query.Not); ok && op == " AND " {
			if t, ok := n.Item.(query.Text); ok && indexWord(t) {
				without = append(without, ftsString(t.Value))
				continue
			}
		}
		rest = append(rest, it)
	}
	if len(with) == 0 || len(with)+len(without) < 2 {
		return items, ""
	}
	q := "(" + strings.Join(with, strings.ToUpper(op)) + ")"
	for _, w := range without {
		q += " NOT " + w
	}
	return rest, q
}

// indexWord reports whether the trigram index alone finds a word: three
// characters or more and no wildcards. Quoted text always needs its own
// check that the words are whole.
func indexWord(t query.Text) bool {
	return !t.Wildcard && !t.Phrase && utf8.RuneCountInString(t.Value) >= 3
}

// ftsMatch is the condition for lines the trigram index finds for a string.
// SQLite collects every match first and then tests lines against them.
// ftsProbe asks the same question about one line at a time, which is
// quicker when only a few lines are tested; compile swaps one for the
// other, so both always take the same arguments.
const (
	ftsMatch = "l.id IN (SELECT rowid FROM lines_fts WHERE lines_fts MATCH ?)"
	ftsProbe = "EXISTS (SELECT 1 FROM lines_fts WHERE lines_fts MATCH ? AND rowid = l.id)"
)

// textCond finds a word, phrase or wildcard in the message text.
//
// Three characters or more go through the trigram index. Shorter words
// cannot (a trigram needs three), so they fall back to LIKE, which is
// slower but still correct. Wildcards use the index for their longest
// literal run and then check the exact pattern, and quoted text does the
// same to check that its words are whole (v0.99.16).
func textCond(t query.Text) (string, []any) {
	if t.Wildcard {
		lit := longestLiteral(t.Value)
		if utf8.RuneCountInString(lit) >= 3 {
			return "(" + ftsMatch + " AND kc_regexp(?, l.text))", []any{ftsString(lit), query.PatternFor(t)}
		}
		return "kc_regexp(?, l.text)", []any{query.PatternFor(t)}
	}
	if t.Phrase {
		if query.PhraseLen(t.Value) >= 3 {
			return "(" + ftsMatch + " AND kc_regexp(?, l.text))", []any{ftsString(t.Value), query.PatternFor(t)}
		}
		return "kc_regexp(?, l.text)", []any{query.PatternFor(t)}
	}
	if utf8.RuneCountInString(t.Value) >= 3 {
		return ftsMatch, []any{ftsString(t.Value)}
	}
	return `l.text LIKE ? ESCAPE '\'`, []any{likeContains(t.Value)}
}

// regexCond checks a regular expression typed by the user. When every
// match must contain a run of literal text, the trigram index first picks
// out the lines containing that run, so far fewer lines are tested; the
// regular expression still decides, so the results are the same.
func regexCond(pattern string) (string, []any, error) {
	p := query.UserRegex(pattern)
	if _, err := regexp.Compile(p); err != nil {
		return "", nil, &query.Error{Msg: "The regular expression has a mistake: " + err.Error()}
	}
	if lit := regexLiteral(p); lit != "" {
		return "(" + ftsMatch + " AND kc_regexp(?, l.text))", []any{ftsString(lit), p}, nil
	}
	return "kc_regexp(?, l.text)", []any{p}, nil
}

// regexLiteral returns the longest run of plain text that every match of
// the regular expression must contain, if it is three characters or more
// and safe to look up in the trigram index; otherwise "".
//
// Only top-level runs count: text inside a repeat, an alternative or an
// optional part may be skipped by a match. The run must also be plain ASCII
// without k or s. Case-insensitive matching treats those two as equal to
// the Kelvin sign and the long s, and accented letters have more than one
// spelling; the trigram index might not see either the same way, and a
// line it missed would be a result lost.
func regexLiteral(pattern string) string {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return ""
	}
	re = re.Simplify()
	for re.Op == syntax.OpCapture {
		re = re.Sub[0]
	}
	var items []*syntax.Regexp
	switch re.Op {
	case syntax.OpConcat:
		items = re.Sub
	case syntax.OpLiteral:
		items = []*syntax.Regexp{re}
	}
	best := ""
	for _, it := range items {
		for it.Op == syntax.OpCapture {
			it = it.Sub[0]
		}
		if it.Op != syntax.OpLiteral {
			continue
		}
		// Each top-level literal is required; within one, split at letters
		// the trigram index cannot be trusted with.
		for _, run := range strings.FieldsFunc(string(it.Rune), unsafeForIndex) {
			if len(run) > len(best) {
				best = run
			}
		}
	}
	if len(best) < 3 {
		return ""
	}
	return best
}

func unsafeForIndex(r rune) bool {
	return r >= utf8.RuneSelf || r == 'k' || r == 'K' || r == 's' || r == 'S'
}

// ftsString quotes text as one FTS5 string, so operators and punctuation in
// it are searched for literally.
func ftsString(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func likeContains(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// longestLiteral returns the longest run of a wildcard word without * or ?.
func longestLiteral(w string) string {
	best := ""
	for _, part := range strings.FieldsFunc(w, func(r rune) bool { return r == '*' || r == '?' }) {
		if len(part) > len(best) {
			best = part
		}
	}
	return best
}

// nameLike matches part of a name typed by a person against a folded name
// column of a lookup table, ignoring case and accents: "zoe" finds "Zoë"
// and "zoë" finds "Zoe". The lookup tables are small, so this is quick.
func nameLike(lineCol, table, column, typed string) (string, []any) {
	return "l." + lineCol + " IN (SELECT id FROM " + table + " WHERE " + column + ` LIKE ? ESCAPE '\')`,
		[]any{likeContains(textnorm.Fold(typed))}
}

// speakerLike is nameLike for who wrote a line. It also finds
//
//   - a name in lookalike letters by its plain spelling, so "lara" finds
//     "ʟᴀʀᴀ" (v1.2.9). That is worked out only for the names that are not in
//     plain letters already;
//   - everything a friend said by a name the user gave them in "Also
//     called…" (v1.2.10), by the friend's accounts;
//   - in an index v1.2.9 made, which Not now kept, the lines whose name its
//     reader took for part of the text.
//
// This decides what is found, never who is who.
func (w *where) speakerLike(typed string) (string, []any, error) {
	accounts, err := w.accountsCalled(typed)
	if err != nil {
		return "", nil, err
	}
	plain := likeContains(textnorm.Plain(typed))
	given, in := "", []any{} // the accounts, as a condition on a name
	if len(accounts) > 0 {
		given = ` OR kc_account(%s) IN (?` + strings.Repeat(",?", len(accounts)-1) + `)`
		for _, a := range accounts {
			in = append(in, a)
		}
	}
	on := func(name string) string { return strings.ReplaceAll(given, "%s", name) }
	s := `l.speaker IN (SELECT id FROM speakers WHERE fold LIKE ? ESCAPE '\'
		OR name GLOB '*[^ -~]*' AND kc_plain(name) LIKE ? ESCAPE '\'` + on("name") + `)`
	args := append([]any{plain, plain}, in...)
	if w.kept == namesFrom129 {
		s += ` OR l.id IN (SELECT id FROM lines WHERE ` + longNameLine + ` AND (kc_plain(kc_longname(text)) LIKE ? ESCAPE '\'` + on("kc_longname(text)") + `))`
		args = append(append(args, plain), in...)
	}
	return "(" + s + ")", args, nil
}

// Called is a friend with the names the user gave them in "Also called…".
type Called struct {
	Names    []string
	Accounts []string // see Accounts
}

// accountsCalled are the accounts of the friends one of whose given names
// holds what was typed. Two friends may have the same name: both are found.
func (w *where) accountsCalled(typed string) ([]string, error) {
	typed = textnorm.Plain(strings.TrimSpace(typed))
	if w.called == nil || typed == "" {
		return nil, nil
	}
	friends, err := w.called()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range friends {
		if slices.ContainsFunc(f.Names, func(n string) bool { return strings.Contains(plainForms(n), typed) }) {
			out = append(out, f.Accounts...)
		}
	}
	return out, nil
}

// speakerAccount is the FriendKey of the account a line's name shows, or of
// the name itself where it shows none.
func speakerAccount(name string) string {
	display, user := SplitSpeaker(name)
	if user == "" {
		user = display
	}
	return FriendKey(user)
}

// plainForms is a name typed plainly, as it is and word by word: a name
// like "ʟᴀʀᴀ♥ᴍᴏᴏɴ" is found by "lara moon" too.
func plainForms(name string) string {
	return textnorm.Plain(name) + "\n" + textnorm.PlainWords(name)
}

// knownDay excludes lines with no known date from date filters.
const knownDay = "l.day <> ''"

func (w *where) filterCond(f query.Filter) (string, []any, error) {
	switch f.Field {
	case "from":
		return w.speakerLike(f.Value)
	case "in":
		s, a := nameLike("chat", "chats", "chat_fold", f.Value)
		return s, a, nil
	case "avatar":
		s, a := nameLike("chat", "chats", "avatar_fold", f.Value)
		return s, a, nil
	case "type":
		return "l.chat IN (SELECT id FROM chats WHERE type = ?)", []any{f.Value}, nil
	case "before", "after":
		p, err := query.ParsePeriod(f.Value)
		if err != nil {
			return "", nil, &query.Error{Msg: f.Field + ": needs a date like 2026-11-14."}
		}
		if f.Field == "before" {
			return "(" + knownDay + " AND l.sortkey < ?)", []any{p.Start}, nil
		}
		return "(" + knownDay + " AND l.sortkey >= ?)", []any{p.Next}, nil
	}
	return "", nil, &query.Error{Msg: "Unknown filter " + f.Field + ":"}
}

// filters adds the conditions from the boxes outside the query text.
func (w *where) filters(f Filters) error {
	if f.Avatar != "" {
		w.add("l.chat IN (SELECT id FROM chats WHERE avatar_key = ?)", key(f.Avatar))
	}
	if s, a := hiddenScope(f.Hidden); s != "" {
		w.add(s, a...)
	}
	if f.Type != "" {
		t, ok := query.ChatTypes[strings.ToLower(f.Type)]
		if !ok {
			return &query.Error{Msg: "Unknown chat type."}
		}
		w.add("l.chat IN (SELECT id FROM chats WHERE type = ?)", t)
	}
	if f.With != nil {
		if err := checkPick(f.With); err != nil {
			return err
		}
		switch {
		case f.Mention != nil:
			s, a := mentionScope(f.With, *f.Mention)
			w.add(s, a...)
			w.slow = true
			w.narrow = w.narrow || utf8.RuneCountInString(f.Mention.Fold) >= 3
		case f.Everywhere:
			s, a := everywhereScope(f.With, f.Avatar)
			w.add(s, a...)
		default:
			s, a := whoScope(f.With, f.Avatar)
			w.add(s, a...)
		}
	}
	if f.Person != "" {
		s, a, err := w.speakerLike(f.Person)
		if err != nil {
			return err
		}
		w.add(s, a...)
	}
	if f.Since != "" {
		p, err := query.ParsePeriod(f.Since)
		if err != nil {
			return &query.Error{Msg: "The From date should look like 2026-11-14."}
		}
		w.add("("+knownDay+" AND l.sortkey >= ?)", p.Start)
	}
	if f.Until != "" {
		p, err := query.ParsePeriod(f.Until)
		if err != nil {
			return &query.Error{Msg: "The To date should look like 2026-11-14."}
		}
		w.add("("+knownDay+" AND l.sortkey < ?)", p.Next)
	}
	if f.HideSystem {
		w.add("l.kind <> 'system'")
	}
	if f.Regex != "" {
		s, a, err := regexCond(f.Regex)
		if err != nil {
			return err
		}
		w.add(s, a...)
		w.slow = true
		w.narrow = w.narrow || regexLiteral(query.UserRegex(f.Regex)) != ""
	}
	return nil
}

// Older reports whether line a comes before line b in the order lines
// were said: the reverse of newest first (v0.16.0, for the Calendar's
// "first mention").
func Older(a, b Line) bool { return b.before(a) }
