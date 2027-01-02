package index

import (
	"database/sql"
	"sort"

	"keepsake/internal/parser"
)

// Dates whose day/month order their own file did not settle (v0.23.0).
//
// The parser reads a date like 03/04/2026 only when its file settles the
// order (see parser.decideOrder); otherwise the archive keeps the line with
// no date. The index fills such a date in from, in order:
//
//  4. the other lines of the same log file, and then of the same avatar
//     folder, that were dated with a settled order (one order only: a
//     folder that shows both settles nothing);
//  5. the user's answer for the viewer folder (Settings > Chats, or the
//     bell's "Is that 3 April or March 4?");
//  6. this computer's regional date order, as the tie-break.
//
// Such a date is "inferred", never "written", and a line none of them
// settles keeps no date: never a confident wrong date. Only the index's day
// and date_source change; the archive and every fingerprint stay exactly
// as they are, so an answer can be changed or undone at any time.

// DateReading is what the index is told by the app.
type DateReading struct {
	// Answer is the user's answer for the viewer folder an avatar folder
	// is read from: parser.OrderDMY, parser.OrderMDY or "" (none, or "I
	// am not sure"). Nil answers "" for every folder.
	Answer func(avatar string) parser.Order
	// Region is this computer's regional date order: DMY, MDY, or ""
	// when it is year first or not known.
	Region parser.Order
}

// How a line's date order was found, for Settings > Chats.
const (
	OrderByFile   = "file"   // the same log file's other lines
	OrderByFolder = "folder" // the same avatar folder's other files
	OrderByAnswer = "answer" // the user's answer
	OrderByRegion = "region" // this computer's region
)

// SetDateReading tells the index how to settle dates. It does not change
// lines already indexed: Redate does that.
func (ix *Index) SetDateReading(r DateReading) {
	ix.readingMu.Lock()
	// The first reading after opening re-dates once: the computer's
	// region, or an answer, may have changed since the index was last
	// written (a different computer, or settings carried over).
	if ix.readingVer == 0 {
		ix.redate = true
	}
	ix.reading = r
	ix.readingVer++
	ix.readingMu.Unlock()
}

// WantRedate asks the next Sync to run Redate.
func (ix *Index) WantRedate() {
	ix.readingMu.Lock()
	ix.redate = true
	ix.readingMu.Unlock()
}

func (ix *Index) takeRedate() bool {
	ix.readingMu.Lock()
	defer ix.readingMu.Unlock()
	r := ix.redate
	ix.redate = false
	return r
}

// readOrderDate reads a stamp's date when it is day first or month first:
// the only dates whose reading can need an order. Year-first and time-only
// stamps (every Firestorm line) are ruled out without a regexp.
func readOrderDate(stamp string) (parser.StampDate, bool) {
	if !parser.MayNeedOrder(stamp) {
		return parser.StampDate{}, false
	}
	d, ok := parser.ReadStampDate(stamp)
	return d, ok && !d.YearFirst
}

func (ix *Index) dateReading() DateReading {
	ix.readingMu.Lock()
	defer ix.readingMu.Unlock()
	return ix.reading
}

// stampGlob finds, cheaply, the stamps that could hold a date in a new
// shape: three numbers parted by "/", "-", "." or a space. Go checks each
// one it finds (parser.NeedsOrder).
const stampGlob = `*[0-9][-/. ][0-9]*[-/. ][0-9]*`

// unsettledLine is true for the lines whose date may need an order from
// outside their file. The lines_unsettled index has the same condition.
const unsettledLine = `date_source <> 'written' AND stamp GLOB '` + stampGlob + `'`

// querier is a *sql.DB or a *sql.Tx.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// fileEvidence gives the lines of one log file that may hold a date. They
// are found by where they were seen (sources). Nothing else leads from a
// file to its lines, and going through every line of the index for each
// file took seconds (v1.2.8).
const fileEvidence = `SELECT l.stamp, l.day FROM sources s CROSS JOIN lines l ON l.fp = s.fp CROSS JOIN files f ON f.id = l.file
	WHERE s.canon = ?1 AND f.canon = ?1 AND l.date_source = 'written' AND l.stamp GLOB ?2
	GROUP BY l.id ORDER BY l.id LIMIT 500`

// orderEvidence works out the order the dated lines of one log file (canon
// > 0) or one avatar folder (avatarKey) show: "" when they show none, or
// both.
func orderEvidence(q querier, canon int64, avatarKey string) (parser.Order, error) {
	// Both look at the first 500 in the order they were indexed.
	query, args := `SELECT l.stamp, l.day FROM lines l JOIN files f ON f.id = l.file
		WHERE f.avatar_key = ? AND l.date_source = 'written' AND l.stamp GLOB ? LIMIT 500`, []any{avatarKey, stampGlob}
	if canon != 0 {
		query, args = fileEvidence, []any{canon, stampGlob}
	}
	rows, err := q.Query(query, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	seen := map[parser.Order]bool{}
	for rows.Next() {
		var stamp, day string
		if err := rows.Scan(&stamp, &day); err != nil {
			return "", err
		}
		d, ok := parser.ReadStampDate(stamp)
		if !ok || d.YearFirst {
			continue
		}
		if o := d.OrderSure(); o != "" {
			seen[o] = true
			continue
		}
		if !d.Ambiguous() {
			continue
		}
		for _, o := range []parser.Order{parser.OrderDMY, parser.OrderMDY} {
			if x, _ := d.In(o); x == day {
				seen[o] = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(seen) != 1 {
		return "", nil
	}
	for o := range seen {
		return o, nil
	}
	return "", nil
}

// orderFinder settles orders for one pass, remembering each file's and
// avatar folder's answer.
type orderFinder struct {
	q       querier
	r       DateReading
	files   map[int64]parser.Order
	folders map[string]parser.Order
}

func newOrderFinder(q querier, r DateReading) *orderFinder {
	return &orderFinder{q: q, r: r, files: map[int64]parser.Order{}, folders: map[string]parser.Order{}}
}

// order settles a line's order: by its file, its avatar folder, the
// user's answer for avatar, or the region; "" and "" when none does.
func (f *orderFinder) order(canon int64, avatarKey, avatar string) (parser.Order, string, error) {
	o, ok := f.files[canon]
	if !ok {
		var err error
		if o, err = orderEvidence(f.q, canon, ""); err != nil {
			return "", "", err
		}
		f.files[canon] = o
	}
	if o != "" {
		return o, OrderByFile, nil
	}
	o, ok = f.folders[avatarKey]
	if !ok {
		var err error
		if o, err = orderEvidence(f.q, 0, avatarKey); err != nil {
			return "", "", err
		}
		f.folders[avatarKey] = o
	}
	if o != "" {
		return o, OrderByFolder, nil
	}
	if f.r.Answer != nil {
		if o := f.r.Answer(avatar); o == parser.OrderDMY || o == parser.OrderMDY {
			return o, OrderByAnswer, nil
		}
	}
	if f.r.Region == parser.OrderDMY || f.r.Region == parser.OrderMDY {
		return f.r.Region, OrderByRegion, nil
	}
	return "", "", nil
}

// dateFor gives the day and date source to index a line with whose date
// needs an order from outside its file: the date read in the order found,
// "inferred", or no date, "unknown".
func dateFor(d parser.StampDate, o parser.Order) (string, string) {
	if day, ok := d.In(o); ok && o != "" {
		return day, string(parser.DateInferred)
	}
	return "", string(parser.DateUnknown)
}

// Redate settles again the dates of every indexed line whose day/month
// order its own file did not settle, after the user answered or the
// region changed, or after a Sync brought lines that may settle a folder.
// It reports how many lines got another date.
func (ix *Index) Redate() (int, error) {
	_, changed, err := ix.settleDates()
	return changed, err
}

// settleDates is Redate, also saying how many lines it looked at.
func (ix *Index) settleDates() (looked, changed int, err error) {
	rows, err := ix.db.Query(`SELECT l.id, l.stamp, l.day, l.date_source, l.chat, f.canon, f.avatar_key, f.avatar
		FROM lines l JOIN files f ON f.id = l.file
		WHERE ` + unsettledLine)
	if err != nil {
		return 0, 0, err
	}
	type line struct {
		id, chat, canon             int64
		stamp, day, src, avKey, avN string
	}
	var todo []line
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.id, &l.stamp, &l.day, &l.src, &l.chat, &l.canon, &l.avKey, &l.avN); err != nil {
			rows.Close()
			return len(todo), 0, err
		}
		if parser.NeedsOrder(l.stamp) {
			todo = append(todo, l)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return len(todo), 0, err
	}
	if len(todo) == 0 {
		return len(todo), 0, nil
	}
	tx, err := ix.db.Begin()
	if err != nil {
		return len(todo), 0, err
	}
	defer tx.Rollback()
	of := newOrderFinder(tx, ix.dateReading())
	touched := map[int64]bool{}
	n := 0
	for _, l := range todo {
		d, _ := parser.ReadStampDate(l.stamp)
		o, _, err := of.order(l.canon, l.avKey, l.avN)
		if err != nil {
			return len(todo), 0, err
		}
		day, src := dateFor(d, o)
		if day == l.day && src == l.src {
			continue
		}
		if _, err := tx.Exec(`UPDATE lines SET day = ?, date_source = ? WHERE id = ?`, day, src, l.id); err != nil {
			return len(todo), 0, err
		}
		touched[l.chat] = true
		n++
	}
	if n == 0 {
		return len(todo), 0, nil
	}
	if err := markTalkDirty(tx, touched); err != nil {
		return len(todo), 0, err
	}
	if err := tx.Commit(); err != nil {
		return len(todo), 0, err
	}
	_, err = ix.refreshTalk(func() {})
	ix.settled() // also after an error: the lines are changed
	return len(todo), n, err
}

// UnsettledFolder is an avatar folder with dates neither its own files nor
// its other files settle: what the bell's question and Settings > Chats
// are about.
type UnsettledFolder struct {
	Avatar string // the avatar folder's name, as written
	Lines  int    // lines whose date needs the order
	// Sample is the date of one of them as written ("03/04/2026"):
	// digits and separators only.
	Sample string
	// Order is how they are read now, and By why (OrderByAnswer,
	// OrderByRegion, or "" for not at all).
	Order parser.Order
	By    string
}

// unsettledResult is UnsettledDates' answer, kept until the lines or the
// reading change: the page asks after every update.
type unsettledResult struct {
	gen, ver int64
	list     []UnsettledFolder
}

// UnsettledDates lists the avatar folders with lines whose date needs a
// day/month order their own folder does not show, by avatar name.
func (ix *Index) UnsettledDates() ([]UnsettledFolder, error) {
	ix.statsMu.Lock()
	gen := ix.gen
	ix.statsMu.Unlock()
	ix.readingMu.Lock()
	ver, c := ix.readingVer, ix.unsettled
	ix.readingMu.Unlock()
	if c != nil && c.gen == gen && c.ver == ver {
		return append([]UnsettledFolder(nil), c.list...), nil
	}
	list, err := ix.unsettledDates()
	if err != nil {
		return nil, err
	}
	ix.readingMu.Lock()
	ix.unsettled = &unsettledResult{gen: gen, ver: ver, list: list}
	ix.readingMu.Unlock()
	return append([]UnsettledFolder(nil), list...), nil
}

func (ix *Index) unsettledDates() ([]UnsettledFolder, error) {
	rows, err := ix.db.Query(`SELECT l.stamp, f.canon, f.avatar_key, f.avatar
		FROM lines l JOIN files f ON f.id = l.file
		WHERE ` + unsettledLine)
	if err != nil {
		return nil, err
	}
	type cand struct {
		stamp, avKey, av string
		canon            int64
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.stamp, &c.canon, &c.avKey, &c.av); err != nil {
			rows.Close()
			return nil, err
		}
		if parser.NeedsOrder(c.stamp) {
			cands = append(cands, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	of := newOrderFinder(ix.db, ix.dateReading())
	by := map[string]*UnsettledFolder{}
	for _, c := range cands {
		o, why, err := of.order(c.canon, c.avKey, c.av)
		if err != nil {
			return nil, err
		}
		if why == OrderByFile || why == OrderByFolder {
			continue
		}
		u := by[c.avKey]
		if u == nil {
			d, _ := parser.ReadStampDate(c.stamp)
			u = &UnsettledFolder{Avatar: c.av, Sample: d.Text, Order: o, By: why}
			by[c.avKey] = u
		}
		u.Lines++
	}
	out := make([]UnsettledFolder, 0, len(by))
	for _, u := range by {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Avatar < out[j].Avatar })
	return out, nil
}
