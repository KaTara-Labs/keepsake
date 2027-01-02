package index

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"

	"keepsake/internal/query"
)

// Export (v0.17.0) picks the lines of a piece of chat a person wants to
// keep as a file. It only reads. It works in two steps, so a big export
// never sits in memory: Plan finds which lines the export holds (their
// ids and order, no text), then Each reads their text a batch at a time
// in that order for the file to be written as it goes.

// ExportLimit is the most lines one export may hold.
const ExportLimit = 100_000

// Export scopes.
const (
	ExportAround       = "around"       // a line and the lines around it
	ExportDay          = "day"          // the whole day of a line's conversation
	ExportConversation = "conversation" // a person's or group's whole chat
	ExportResults      = "results"      // every result of a search, with lines around each
)

// ExportSel says which lines to export.
type ExportSel struct {
	Scope   string
	ID      int64   // the line, for ExportAround and ExportDay
	Context int     // lines either side of each match, for ExportAround and ExportResults
	Query   string  // the search, for ExportResults
	Filters Filters // the search's filters for ExportResults; With, Avatar, Since and Until for ExportConversation
	Newest  bool    // over the limit: keep the newest ExportLimit lines instead
	Limit   int     // 0 means ExportLimit (tests set a smaller one)
}

// exportKey is one line of an export without its text: enough to put the
// lines in order and to read them afterwards.
type exportKey struct {
	id, conv, chat int64
	sortkey, file  string
	line           int
	day            string
	match          bool
}

// ExportPlan is the lines an export holds, in the order the file gives
// them.
type ExportPlan struct {
	Lines   int      // lines in the export
	Matches int      // lines that matched (the line asked for, or the search's results)
	Over    bool     // more than the limit: nothing is exported unless Newest is set
	Cut     bool     // Newest was set and the export holds only the newest lines
	Limit   int      // the limit that applied
	First   string   // the earliest day in the export ("" when none is known)
	Last    string   // the latest day
	Chats   []string // the distinct chat names, sorted
	IMs     []string // the names of the IM chats among them (the other person)
	Avatars []string // the avatars whose chats these are
	keys    []exportKey
	ix      *Index
}

// keyCols are the columns of an exportKey, from lines l JOIN files f.
const keyCols = `l.id, l.conv, l.chat, l.sortkey, f.name, l.line, l.day`

func scanKeys(rows *sql.Rows, match bool, add func(exportKey) bool) error {
	defer rows.Close()
	for rows.Next() {
		var k exportKey
		if err := rows.Scan(&k.id, &k.conv, &k.chat, &k.sortkey, &k.file, &k.line, &k.day); err != nil {
			return err
		}
		k.match = match
		if !add(k) {
			break
		}
	}
	return rows.Err()
}

// convLess is conversation order (convOrder) for keys.
func convLess(a, b exportKey) bool {
	if a.sortkey != b.sortkey {
		return a.sortkey < b.sortkey
	}
	if a.file != b.file {
		return a.file < b.file
	}
	if a.line != b.line {
		return a.line < b.line
	}
	return a.id < b.id
}

// PlanExport works out which lines an export holds. Errors in what the
// page sent come back as *query.Error.
func (ix *Index) PlanExport(ctx context.Context, sel ExportSel) (*ExportPlan, error) {
	limit := sel.Limit
	if limit <= 0 {
		limit = ExportLimit
	}
	p := &ExportPlan{Limit: limit, ix: ix}
	var err error
	switch sel.Scope {
	case ExportAround:
		err = ix.planAround(ctx, p, sel)
	case ExportDay:
		err = ix.planDay(ctx, p, sel)
	case ExportConversation:
		err = ix.planConversation(ctx, p, sel)
	case ExportResults:
		err = ix.planResults(ctx, p, sel)
	default:
		err = &query.Error{Msg: "Unknown export."}
	}
	if err != nil {
		return nil, err
	}
	if p.Over {
		p.keys = nil
		return p, nil
	}
	p.Lines = len(p.keys)
	return p, ix.finishPlan(ctx, p)
}

// finishPlan fills the day range and the chat names.
func (ix *Index) finishPlan(ctx context.Context, p *ExportPlan) error {
	chats := map[int64]bool{}
	for _, k := range p.keys {
		chats[k.chat] = true
		if k.day == "" {
			continue
		}
		if p.First == "" || k.day < p.First {
			p.First = k.day
		}
		if k.day > p.Last {
			p.Last = k.day
		}
	}
	names, err := ix.chatNames(ctx, chats)
	if err != nil {
		return err
	}
	chatSeen, imSeen, avSeen := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, n := range names {
		if !chatSeen[n.name] {
			chatSeen[n.name] = true
			p.Chats = append(p.Chats, n.name)
		}
		if n.typ == "im" && !imSeen[n.name] {
			imSeen[n.name] = true
			p.IMs = append(p.IMs, n.name)
		}
		if !avSeen[n.avatar] {
			avSeen[n.avatar] = true
			p.Avatars = append(p.Avatars, n.avatar)
		}
	}
	sort.Strings(p.Chats)
	sort.Strings(p.IMs)
	sort.Strings(p.Avatars)
	return nil
}

type chatInfo struct{ name, avatar, typ string }

// chatNames looks up the names of some chats by id.
func (ix *Index) chatNames(ctx context.Context, ids map[int64]bool) (map[int64]chatInfo, error) {
	out := map[int64]chatInfo{}
	list := make([]int64, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	for len(list) > 0 {
		n := min(len(list), 500)
		batch := list[:n]
		list = list[n:]
		args := make([]any, len(batch))
		for i, id := range batch {
			args[i] = id
		}
		rows, err := ix.db.QueryContext(ctx, `SELECT id, name, avatar, type FROM chats WHERE id IN (`+marks(len(batch))+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var c chatInfo
			if err := rows.Scan(&id, &c.name, &c.avatar, &c.typ); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = c
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// marks is "?, ?, ?" for n arguments.
func marks(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// lineKey reads one line's key.
func (ix *Index) lineKey(ctx context.Context, id int64) (exportKey, error) {
	var k exportKey
	err := ix.db.QueryRowContext(ctx, `SELECT `+keyCols+` FROM lines l JOIN files f ON f.id = l.file WHERE l.id = ?`, id).
		Scan(&k.id, &k.conv, &k.chat, &k.sortkey, &k.file, &k.line, &k.day)
	if errors.Is(err, sql.ErrNoRows) {
		return k, ErrNotFound
	}
	return k, err
}

// neighborKeys returns up to n keys of the conversation just before (or
// after) k, nearest first.
func (ix *Index) neighborKeys(ctx context.Context, k exportKey, before bool, n int, add func(exportKey) bool) error {
	if n <= 0 {
		return nil
	}
	cmp, bound, order := ">", ">=", convOrder
	if before {
		cmp, bound, order = "<", "<=", convOrderDesc
	}
	rows, err := ix.db.QueryContext(ctx, `SELECT `+keyCols+` FROM lines l JOIN files f ON f.id = l.file
		WHERE l.conv = ? AND l.sortkey `+bound+` ? AND (l.sortkey, f.name, l.line, l.id) `+cmp+` (?, ?, ?, ?)
		ORDER BY `+order+` LIMIT ?`,
		k.conv, k.sortkey, k.sortkey, k.file, k.line, k.id, n)
	if err != nil {
		return err
	}
	return scanKeys(rows, false, add)
}

// planAround is a line with Context lines before and after it.
func (ix *Index) planAround(ctx context.Context, p *ExportPlan, sel ExportSel) error {
	a, err := ix.lineKey(ctx, sel.ID)
	if err != nil {
		return err
	}
	a.match = true
	p.Matches = 1
	var before []exportKey
	if err := ix.neighborKeys(ctx, a, true, sel.Context, func(k exportKey) bool { before = append(before, k); return true }); err != nil {
		return err
	}
	for i := len(before) - 1; i >= 0; i-- {
		p.keys = append(p.keys, before[i])
	}
	p.keys = append(p.keys, a)
	return ix.neighborKeys(ctx, a, false, sel.Context, func(k exportKey) bool { p.keys = append(p.keys, k); return true })
}

// planOrdered gathers the lines matching cond in conversation order,
// counting them first so an export over the limit reads nothing more.
func (ix *Index) planOrdered(ctx context.Context, p *ExportPlan, sel ExportSel, cond string, args []any) error {
	var n int
	if err := ix.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lines l WHERE `+cond, args...).Scan(&n); err != nil {
		return err
	}
	order := convOrder
	if n > p.Limit {
		if !sel.Newest {
			p.Over, p.Lines = true, n
			return nil
		}
		p.Cut = true
		order = convOrderDesc
	}
	rows, err := ix.db.QueryContext(ctx, `SELECT `+keyCols+` FROM lines l JOIN files f ON f.id = l.file WHERE `+cond+
		` ORDER BY `+order+` LIMIT ?`, append(append([]any{}, args...), p.Limit)...)
	if err != nil {
		return err
	}
	if err := scanKeys(rows, false, func(k exportKey) bool { p.keys = append(p.keys, k); return true }); err != nil {
		return err
	}
	if p.Cut {
		sort.Slice(p.keys, func(i, j int) bool { return convLess(p.keys[i], p.keys[j]) })
	}
	return nil
}

// planDay is the whole day of a line's conversation, like the reading
// pane's "Whole day" but with no cap below the export limit.
func (ix *Index) planDay(ctx context.Context, p *ExportPlan, sel ExportSel) error {
	a, err := ix.lineKey(ctx, sel.ID)
	if err != nil {
		return err
	}
	if a.day == "" {
		p.keys = []exportKey{a} // no known date: the day is just this line
		return nil
	}
	return ix.planOrdered(ctx, p, sel, `l.conv = ? AND l.sortkey >= ? AND l.sortkey < ? AND l.day = ?`,
		[]any{a.conv, a.day, a.day + "\x7f", a.day})
}

// planConversation is a person's or group's whole chat, for one avatar
// or all, optionally From and To a date. With a line's ID instead of a
// picked row it is that line's conversation (the reading pane's "Whole
// conversation").
func (ix *Index) planConversation(ctx context.Context, p *ExportPlan, sel ExportSel) error {
	if sel.ID != 0 {
		a, err := ix.lineKey(ctx, sel.ID)
		if err != nil {
			return err
		}
		pl, err := ix.compile("", Filters{Since: sel.Filters.Since, Until: sel.Filters.Until})
		if err != nil {
			return err
		}
		return ix.planOrdered(ctx, p, sel, "l.conv = ? AND "+pl.cond, append([]any{a.conv}, pl.args...))
	}
	f := Filters{With: sel.Filters.With, Avatar: sel.Filters.Avatar, Since: sel.Filters.Since, Until: sel.Filters.Until}
	if f.With == nil {
		return &query.Error{Msg: "No chat picked."}
	}
	pl, err := ix.compile("", f)
	if err != nil {
		return err
	}
	return ix.planOrdered(ctx, p, sel, pl.cond, pl.args)
}

// planResults is every result of a search, as the results list shows
// them, each with Context lines before and after it; lines that belong
// to more than one result are given once. The results are taken newest
// first, so when the export is over the limit and Newest is set it holds
// the newest results whole.
func (ix *Index) planResults(ctx context.Context, p *ExportPlan, sel ExportSel) error {
	pl, err := ix.compile(sel.Query, sel.Filters)
	if err != nil {
		return err
	}
	var matches []exportKey
	// One more than the limit is enough to know the export is over it.
	rows, err := ix.db.QueryContext(ctx, `SELECT `+keyCols+` FROM `+lineFrom+` WHERE `+pl.cond+
		` ORDER BY `+newestFirst+` LIMIT ?`, append(append([]any{}, pl.args...), p.Limit+1)...)
	if err != nil {
		return err
	}
	if err := scanKeys(rows, true, func(k exportKey) bool { matches = append(matches, k); return true }); err != nil {
		return err
	}
	have := map[int64]int{} // id -> position in p.keys
	add := func(k exportKey) {
		if i, ok := have[k.id]; ok {
			if k.match {
				p.keys[i].match = true
			}
			return
		}
		have[k.id] = len(p.keys)
		p.keys = append(p.keys, k)
	}
	for _, m := range matches {
		// This result with the lines around it that are not in yet.
		window := []exportKey{m}
		var err error
		if sel.Context > 0 {
			take := func(k exportKey) bool { window = append(window, k); return true }
			if err = ix.neighborKeys(ctx, m, true, sel.Context, take); err == nil {
				err = ix.neighborKeys(ctx, m, false, sel.Context, take)
			}
		}
		if err != nil {
			return err
		}
		fresh := 0
		for _, k := range window {
			if _, ok := have[k.id]; !ok {
				fresh++
			}
		}
		if len(p.keys)+fresh > p.Limit {
			if !sel.Newest {
				p.Over = true
				p.Lines = len(p.keys) + fresh // at least this many
				return nil
			}
			p.Cut = true
			break
		}
		for _, k := range window {
			add(k)
		}
		p.Matches++
	}
	// The file gives the lines by day, each day's chats one after the
	// other in reading order.
	chats, err := ix.chatNames(ctx, chatSet(p.keys))
	if err != nil {
		return err
	}
	sort.SliceStable(p.keys, func(i, j int) bool {
		a, b := p.keys[i], p.keys[j]
		if a.day != b.day {
			return a.day < b.day
		}
		if a.conv != b.conv {
			ca, cb := chats[a.chat], chats[b.chat]
			if ka, kb := key(ca.name), key(cb.name); ka != kb {
				return ka < kb
			}
			if ka, kb := key(ca.avatar), key(cb.avatar); ka != kb {
				return ka < kb
			}
			return a.conv < b.conv
		}
		return convLess(a, b)
	})
	return nil
}

func chatSet(keys []exportKey) map[int64]bool {
	out := map[int64]bool{}
	for _, k := range keys {
		out[k.chat] = true
	}
	return out
}

// exportBatch is how many lines Each reads at once.
const exportBatch = 500

// Each reads the export's lines in order and passes each to fn with
// whether it matched. It reads exportBatch lines at a time, so only one
// batch of text is ever in memory.
func (p *ExportPlan) Each(ctx context.Context, fn func(l Line, match bool) error) error {
	keys := p.keys
	for len(keys) > 0 {
		n := min(len(keys), exportBatch)
		batch := keys[:n]
		keys = keys[n:]
		args := make([]any, n)
		for i, k := range batch {
			args[i] = k.id
		}
		rows, err := p.ix.db.QueryContext(ctx, `SELECT `+lineCols+` FROM `+lineFrom+` WHERE l.id IN (`+marks(n)+`)`, args...)
		if err != nil {
			return err
		}
		lines, err := scanLines(rows)
		if err != nil {
			return err
		}
		byID := make(map[int64]Line, len(lines))
		for _, l := range lines {
			byID[l.ID] = l
		}
		for _, k := range batch {
			l, ok := byID[k.id]
			if !ok {
				continue // gone since the plan (a rebuild): leave it out
			}
			if err := fn(l, k.match); err != nil {
				return err
			}
		}
	}
	return nil
}

// Speakers lists the distinct speaker names of the export's lines, for
// Initials only.
func (p *ExportPlan) Speakers(ctx context.Context) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	err := p.Each(ctx, func(l Line, _ bool) error {
		if l.Speaker != "" && !seen[l.Speaker] {
			seen[l.Speaker] = true
			out = append(out, l.Speaker)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// LinkNames lists the names the export's lines show for a link to a person
// (v0.99.14), for Initials only: they are in the text, and need not be
// anyone who speaks in the export.
func (p *ExportPlan) LinkNames(ctx context.Context) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for keys := p.keys; len(keys) > 0; {
		n := min(len(keys), 500)
		args := make([]any, n)
		for i, k := range keys[:n] {
			args[i] = k.id
		}
		keys = keys[n:]
		rows, err := p.ix.db.QueryContext(ctx, `SELECT DISTINCT a.name FROM agent_lines k JOIN agents a ON a.id = k.agent
			WHERE k.line IN (`+marks(n)+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return nil, err
			}
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}
