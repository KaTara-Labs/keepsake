// Package index is the local search index: a SQLite database built from the
// notebooks.
//
// It is only a cache. It lives on this computer, is never synced, and can be
// deleted at any time; Rebuild reads every notebook again and produces the
// same result. Nothing the user cares about is stored only here: the raw
// bytes of every log line, for example, stay in the notebooks, and the index
// only remembers where in the notebooks to find them.
//
// Text search uses an FTS5 trigram index, which finds any run of three or
// more characters anywhere in a message (so "boot" finds "boots" and
// "reboot") and ignores case and accents.
package index

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/parser"
)

// schemaVersion changes when the tables change. When only the reading of a
// line changes (who said it, what kind it is), parser.ReaderVersion goes up
// instead. Either way the user is asked to have the index built again (see
// made.go). Version 3 moved names into lookup tables, dropped the second copy
// of each raw line and changed how names are folded for matching. Version 4
// leaves out lines that earlier versions archived from files that are not
// chat logs (see parser.Archived). Version 5 shows a line that grew after it
// was archived (see versions.settle) once, in its finished form. Version 6
// adds the talk tables behind Show profile (v0.14.0, see talk.go). Version 7
// shows names where a line links to a person (v0.99.14, see agents.go).
// Version 8 (v1.2.10) has the tables of 7 and says which reader filled it;
// the number went up so that no earlier Keepsake adds lines to it that it
// read its own way.
const schemaVersion = "8"

// The schema is built for size: an index row holds small integer ids
// instead of repeating names, and fingerprints are stored as 16 bytes
// instead of 32 hex characters.
const schema = `
CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL);

-- Chunks already read, so each update only reads new ones. A line points at
-- its chunk and its record number there to find its raw bytes.
CREATE TABLE chunks(id INTEGER PRIMARY KEY, path TEXT NOT NULL UNIQUE, size INTEGER NOT NULL);

-- One row per avatar, chat name and chat type, exactly as written. conv is
-- the id of the first row with the same avatar and chat keys: lines that
-- share it are one conversation, however the names were spelled. The *_fold
-- columns hold names in textnorm.Fold form, so a typed "Zoe" finds "Zoë"
-- without folding anything at search time.
CREATE TABLE chats(
  id INTEGER PRIMARY KEY, avatar TEXT NOT NULL, name TEXT NOT NULL, type TEXT NOT NULL,
  conv INTEGER NOT NULL, avatar_key TEXT NOT NULL, chat_key TEXT NOT NULL,
  avatar_fold TEXT NOT NULL, chat_fold TEXT NOT NULL,
  UNIQUE(avatar, name, type)
);

-- One row per speaker name, exactly as written.
CREATE TABLE speakers(id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, fold TEXT NOT NULL);

-- One row per avatar folder and log file name, exactly as written. canon is
-- the id of the first row with the same keys: rows that share it are the
-- same file on disk, whatever case or accent form the name was read in.
CREATE TABLE files(
  id INTEGER PRIMARY KEY, avatar TEXT NOT NULL, name TEXT NOT NULL,
  canon INTEGER NOT NULL, avatar_key TEXT NOT NULL, file_key TEXT NOT NULL,
  UNIQUE(avatar, name)
);
CREATE INDEX files_key ON files(avatar_key, file_key);

-- One row per unique chat line. sortkey orders lines in time (see sortKey);
-- it is worked out from day and time rather than stored, and only the
-- indexes keep a copy of it.
CREATE TABLE lines(
  id INTEGER PRIMARY KEY,
  fp BLOB NOT NULL UNIQUE,
  chat INTEGER NOT NULL, conv INTEGER NOT NULL,
  file INTEGER NOT NULL, line INTEGER NOT NULL, nlines INTEGER NOT NULL,
  speaker INTEGER NOT NULL,
  stamp TEXT NOT NULL, day TEXT NOT NULL, time TEXT NOT NULL,
  date_source TEXT NOT NULL, kind TEXT NOT NULL, text TEXT NOT NULL,
  chunk INTEGER NOT NULL, rec INTEGER NOT NULL,
  sortkey TEXT GENERATED ALWAYS AS (
    IIF(day = '', '0000-00-00', day) || IIF(time = '', '', ' ' || time)
  ) VIRTUAL
);
CREATE INDEX lines_conversation ON lines(conv, sortkey);
CREATE INDEX lines_time ON lines(sortkey);

-- Every place a line was seen: its first file and all duplicate copies.
-- Sources point at lines by fingerprint, not row id, because another
-- computer's notebook may list a copy before the line itself is indexed.
CREATE TABLE sources(
  fp BLOB NOT NULL, canon INTEGER NOT NULL, line INTEGER NOT NULL, file INTEGER NOT NULL,
  PRIMARY KEY(fp, canon, line)
) WITHOUT ROWID;
CREATE INDEX sources_file ON sources(canon, line);

-- Lines replaced by a later, longer version of themselves: a line archived
-- before Firestorm had finished writing it, then archived again finished
-- (see versions.settle). Both stay in the archive; only the finished one is
-- in lines. by is the fingerprint of the version that replaced it.
CREATE TABLE superseded(fp BLOB PRIMARY KEY, by BLOB NOT NULL) WITHOUT ROWID;

-- columnsize=0 leaves out per-line word counts, which only ranking uses;
-- results are always sorted by time, so they are never needed.
CREATE VIRTUAL TABLE lines_fts USING fts5(
  text, content='lines', content_rowid='id', tokenize='trigram remove_diacritics 1', columnsize=0
);
` + talkSchema + agentSchema + countSchema + namesSchema + checkedSchema + seekSchema

// Index is an open search index.
//
// Searches may run from many goroutines at once. Sync, Tidy and Rebuild
// write, and must not run at the same time as each other. NameAgents may be
// called at any time: it gives way to a Sync, which does the same work.
type Index struct {
	db   *sql.DB
	path string

	Created bool // Open made a new, empty index
	Older   bool // an older reader filled it (see LookAt)

	keptNames keptNames // what such an index has of the names people showed

	names *lookups // ids of names already stored; loaded on first Sync

	statsMu sync.Mutex
	stats   *Stats
	statsAt time.Time
	dirty   bool // lines changed since stats were counted

	// gen is the number of the last change (under statsMu, see gens), so
	// the Friends and Groups totals (see chatTotals) know when to count
	// again. settledGen is the change that settled or Forget last noted:
	// totals from before it are never shown, however fresh.
	gen        int64
	settledGen int64
	totals     []chatTotal
	totalsAt   time.Time
	totalsGen  int64
	// speakers of each conference chat, worked out with the totals (see
	// confSpeakers), for the Conferences tab's "who was there".
	confSpk map[int64][]speakerCount
	confGen int64

	// The talk rows behind Show profile (v0.14.0, see talk.go), loaded
	// once per change, and how long working them out last took.
	talkData  *talkData
	talkGen   int64
	talkMs    int64
	talkStale map[int64]bool // chats worked out again since talkData was loaded
	talkMu    sync.Mutex     // held while talk loads

	shown shownNames // the names people showed (v1.2.9, see shownnames.go)

	// How dates whose day/month order their file did not settle are read
	// (v0.23.0, see dates.go), and whether a Sync indexed lines that make
	// a Redate worth running.
	readingMu  sync.Mutex
	reading    DateReading
	redate     bool
	readingVer int64            // bumped by SetDateReading, for unsettled
	unsettled  *unsettledResult // UnsettledDates' last answer

	scratch bool // see CountFromLines
	beside  bool // see OpenBeside

	agents agentNames // the names shown for links to people (v0.99.14, see agents.go)
	own    selfNames  // the user's names for their avatars (v1.2.3, see self.go)
}

// Open opens the index at path, or creates it when there is none. An index
// from an older reader opens too if its tables can be used; its lines stay
// as they are. Open never deletes an index another version made: it answers
// ErrOlder or ErrNewer, and the file is untouched.
func Open(path string) (*Index, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	made, err := LookAt(path)
	switch {
	case err != nil:
		return nil, err
	case made.Age == AgeNewer:
		return nil, ErrNewer
	case made.Age == AgeOlder && !made.Usable:
		return nil, ErrOlder
	}
	if made.Age == AgeMissing {
		// What is there has no version: Keepsake was stopped while it made it.
		if err := removeIndex(path); err != nil {
			return nil, err
		}
	}
	ix, err := open(path)
	if err != nil {
		return nil, err
	}
	if made.Age != AgeMissing {
		if ix.Older = made.Age == AgeOlder; ix.Older {
			if ix.keptNames, err = lookAtNames(ix.db); err != nil {
				ix.db.Close()
				return nil, err
			}
		}
		// What was added to the index without a new schemaVersion.
		if _, err := ix.db.Exec(countSchema + namesSchema + checkedSchema); err != nil {
			ix.db.Close()
			return nil, fmt.Errorf("add to index: %w", err)
		}
		return ix, nil
	}
	ix.Created = true
	// auto_vacuum must be chosen before the first table exists. Incremental
	// mode lets Tidy hand free pages back to the disk without rewriting the
	// whole file the way VACUUM does.
	if _, err := ix.db.Exec(`PRAGMA auto_vacuum=INCREMENTAL`); err != nil {
		ix.db.Close()
		return nil, err
	}
	if _, err := ix.db.Exec(schema); err != nil {
		ix.db.Close()
		return nil, fmt.Errorf("create index: %w", err)
	}
	if err := stamp(ix.db); err != nil {
		ix.db.Close()
		return nil, err
	}
	return ix, nil
}

func open(path string) (*Index, error) {
	// WAL lets searches run while an update writes. synchronous=NORMAL is
	// enough for a cache: the worst a crash can do is lose the last few
	// chunks read, which the next update reads again. journal_size_limit
	// shrinks the WAL file back after each checkpoint, so a big update
	// cannot leave a huge -wal file behind.
	dsn := "file:" + filepath.ToSlash(path) +
		fmt.Sprintf("?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(%d)&_pragma=foreign_keys(OFF)", busyWait.Milliseconds()) +
		"&_pragma=journal_size_limit(67108864)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Index{db: db, path: path, dirty: true, gen: gens.Add(1)}, nil
}

// removeIndex deletes the index file and SQLite's side files.
func removeIndex(path string) error {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Close closes the index, folding the WAL file back into the database first
// so no large side file is left on disk.
func (ix *Index) Close() error {
	ix.checkpoint()
	return ix.db.Close()
}

// Rebuild throws the index away and starts an empty one. The next Sync
// fills it again from the notebooks.
func (ix *Index) Rebuild() error {
	ix.db.Close()
	if err := removeIndex(ix.path); err != nil {
		return err
	}
	fresh, err := Open(ix.path)
	if err != nil {
		return err
	}
	ix.db, ix.names, ix.Created, ix.Older, ix.keptNames = fresh.db, nil, true, false, namesWhole
	ix.agents.forget()
	ix.settled()
	return nil
}

// checkpoint copies everything in the WAL file into the database and
// empties the WAL file. It waits for running searches to finish (they are
// short) and is harmless if it cannot finish. It reports whether it did.
func (ix *Index) checkpoint() bool { return ix.checkpointWithin(busyWait) }

// busyWait is how long the database waits for others in general.
const busyWait = 10 * time.Second

// syncWait is how long the checkpoint after a Sync waits for what is being
// read (v1.2.8). Until then it waited as long as everything else, so a check
// that found one new line could stand still for ten seconds because a long
// search or the Calendar was being read. Nothing hangs on it: the lines are
// safe in the WAL file and every search sees them there. What is left is
// copied by a later commit or Sync, or by Tidy or Close, which do wait.
const syncWait = 250 * time.Millisecond

func (ix *Index) checkpointWithin(wait time.Duration) bool {
	ctx := context.Background()
	c, err := ix.db.Conn(ctx) // the wait is the connection's own
	if err != nil {
		return false
	}
	defer c.Close()
	timeout := func(d time.Duration) error {
		_, err := c.ExecContext(ctx, fmt.Sprintf(`PRAGMA busy_timeout = %d`, d.Milliseconds()))
		return err
	}
	if timeout(wait) != nil {
		return false
	}
	var busy, pages, moved int
	err = c.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &pages, &moved)
	if timeout(busyWait) != nil {
		c.Raw(func(any) error { return driver.ErrBadConn }) // never used again
	}
	return err == nil && busy == 0
}

// TidyParts names the parts of Tidy in order, for the progress bar.
var TidyParts = []string{"merging its pieces", "freeing disk space", "saving"}

// Tidy is quiet upkeep after a big change: it merges the search index's
// pieces, hands free pages back to the disk and empties the WAL file.
// Searches keep working while it runs. Merging can take a few seconds on a
// big index, so progress (if not nil) is told as each part starts and when
// all are done, and the bar never sits without a label.
func (ix *Index) Tidy(progress func(done int, label string)) error {
	return ix.TidyUntil(context.Background(), progress)
}

// TidyUntil is Tidy that stops when ctx ends.
func (ix *Index) TidyUntil(ctx context.Context, progress func(done int, label string)) error {
	if progress == nil {
		progress = func(int, string) {}
	}
	parts := []func() error{
		func() error {
			return ix.merge(ctx, func(steps int) { progress(0, fmt.Sprintf("%s (%d)", TidyParts[0], steps)) })
		},
		func() error { _, err := ix.db.ExecContext(ctx, `PRAGMA incremental_vacuum`); return err },
		func() error { ix.checkpoint(); return nil },
	}
	for i, part := range parts {
		progress(i, TidyParts[i])
		if err := part(); err != nil {
			return err
		}
	}
	progress(len(parts), "done")
	return nil
}

// mergeStep is how much of the text index one merge step rewrites, in
// pages. A step takes a fraction of a second, so progress keeps moving.
const mergeStep = 1000

// merge does what FTS5's 'optimize' does (merges the text index's pieces
// into one), but in small steps, reporting after each, so a big index never
// sits for seconds with nothing to show. A negative step size tells FTS5 to
// work towards a full merge; a step that changes almost nothing means it is
// done (this is FTS5's documented way to tell).
func (ix *Index) merge(ctx context.Context, step func(steps int)) error {
	conn, err := ix.db.Conn(ctx) // total_changes counts per connection
	if err != nil {
		return err
	}
	defer conn.Close()
	changes := func() (int64, error) {
		var n int64
		err := conn.QueryRowContext(ctx, `SELECT total_changes()`).Scan(&n)
		return n, err
	}
	for steps := 1; ; steps++ {
		before, err := changes()
		if err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO lines_fts(lines_fts, rank) VALUES('merge', ?)`, -mergeStep); err != nil {
			return err
		}
		after, err := changes()
		if err != nil {
			return err
		}
		if after-before < 2 {
			return nil
		}
		step(steps)
	}
}

// ChunkPaths lists every notebook chunk the index has read, by its path in
// the data location. The health check uses it as one more record of which
// chunks the archive should hold: a chunk listed here but gone from disk
// was there once.
func (ix *Index) ChunkPaths() ([]string, error) {
	rows, err := ix.db.Query(`SELECT path FROM chunks ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SyncProgress is reported while Sync runs.
type SyncProgress struct {
	Chunks, ChunksTotal int   // chunks done and to do
	Bytes, BytesTotal   int64 // compressed size of those chunks, for a fair percentage
	Lines               int   // new lines indexed so far
	Saving              bool  // every chunk is in; the index file is being saved
	Counting            bool  // every chunk is in; Show profile's numbers are being worked out (v0.14.0)
}

// SyncResult summarises one Sync.
type SyncResult struct {
	Chunks   int      // chunks read
	Lines    int      // new lines indexed
	Problems []string // chunks that could not be read yet (for example still syncing)
	Stopped  bool     // ctx was cancelled; the rest is left for the next Sync
	Took     SyncTook // where the time went (v1.2.8)
}

// Sync reads every notebook chunk the index has not seen yet. A chunk that
// cannot be read is reported and left for the next Sync. Each chunk is saved
// as it is read, so stopping (by cancelling ctx) loses nothing: the next
// Sync carries on with the chunks that are left.
//
// A Sync that wrote nothing keeps every count (v1.2.5): most checks for new
// chats find none, and counting a very large archive again takes a while.
func (ix *Index) Sync(ctx context.Context, dataDir string, progress func(SyncProgress)) (res SyncResult, err error) {
	w := &stopwatch{took: &res.Took, last: time.Now()}
	ix.agents.write.Lock()
	defer ix.agents.write.Unlock()
	w.lap(PartWait)
	// wrote says that something the counts rest on may be different now.
	// After an error nobody knows how far it got, so that counts too.
	wrote := false
	defer func() {
		if wrote || err != nil {
			ix.settled()
		}
	}()
	if err := ix.loadAgents(); err != nil {
		return res, err
	}
	chunks, err := archive.ListChunks(dataDir)
	if err != nil {
		return res, err
	}
	var todo []archive.Chunk
	var p SyncProgress
	for _, c := range chunks {
		var n int
		if ix.db.QueryRow(`SELECT 1 FROM chunks WHERE path=?`, c.Path).Scan(&n) != nil {
			todo = append(todo, c)
			p.BytesTotal += c.Size
		}
	}
	p.ChunksTotal, res.Took.Files = len(todo), len(chunks)
	if progress == nil {
		progress = func(SyncProgress) {}
	}
	// Lines read from chunks a tidy has since merged are pointed at the
	// merged chunk, once it is indexed: now for merged chunks read
	// earlier, and below as each new one is read.
	moves := archive.Retirements(dataDir)
	moved, err := ix.repoint(moves, "")
	wrote = wrote || moved
	if err != nil {
		return res, err
	}
	// An index from before the counts were kept is counted once, before
	// anything else, so the page need not count it itself meanwhile.
	w.lap(PartLook)
	n, err := ix.refreshCounts(func() { p.Counting = true; progress(p) })
	res.Took.Counted += n
	if err != nil {
		w.lap(PartCount)
		return res, err
	}
	read, err := ix.refreshNames()
	wrote = wrote || read
	w.lap(PartCount)
	if err != nil {
		return res, err
	}
	p.Counting = false
	countedAt, countTook := time.Now(), time.Duration(0)
	if len(todo) > 0 && ix.names == nil {
		if ix.names, err = loadLookups(ix.db); err != nil {
			return res, err
		}
		w.lap(PartRead)
	}
	for _, c := range todo {
		progress(p)
		if ctx.Err() != nil {
			res.Stopped = true
			break
		}
		// A chunk holds up to 20,000 lines and takes a second or more to
		// index on a slow PC, so progress is also reported inside it: the
		// bar never sits still for long.
		base := p
		added, err := ix.applyChunk(dataDir, c, func(done, total, lines int) {
			q := base
			q.Bytes += c.Size * int64(done) / int64(max(total, 1))
			q.Lines += lines
			progress(q)
		}, w)
		p = base
		p.Chunks++
		p.Bytes += c.Size
		if err != nil {
			res.Problems = append(res.Problems, err.Error())
			continue
		}
		wrote = true
		res.Chunks++
		res.Lines += added
		p.Lines = res.Lines
		ix.changed()
		if _, err := ix.repoint(moves, c.Path); err != nil {
			return res, err
		}
		w.lap(PartLook)
		// During a big first read the page asks for the counts all the
		// time, so they are written down now and then, for at most a
		// small part of the time the lines take.
		if time.Since(countedAt) > max(time.Second, 20*countTook) {
			began := time.Now()
			n, err := ix.refreshCounts(nil)
			res.Took.Counted += n
			w.lap(PartRecount)
			if err != nil {
				return res, err
			}
			countedAt = time.Now()
			countTook = countedAt.Sub(began)
		}
	}
	progress(p)
	if res.Stopped && ix.beside {
		return res, nil // all of it is thrown away
	}
	// Lines with a date like 03/04/2026 may settle, or need, the order of
	// lines indexed before them (v0.23.0).
	if ix.takeRedate() {
		looked, n, err := ix.settleDates()
		res.Took.Dates = looked
		w.lap(PartDates)
		wrote = wrote || n > 0
		if err != nil {
			ix.WantRedate() // try again next time
			return res, err
		}
	}
	// The lines just read may say whose link is whose (v0.99.14).
	ix.agents.offers = 0
	named, err := ix.nameAgents()
	res.Took.Links = ix.agents.offers
	w.lap(PartNames)
	wrote = wrote || named > 0
	if err != nil {
		return res, err
	}
	// The avatars, or the names the user gave them, may have changed which
	// lines are the user's own (v1.2.3).
	own, err := ix.markOwn()
	w.lap(PartOwn)
	wrote = wrote || own > 0
	if err != nil {
		return res, err
	}
	// The talk numbers of every IM chat that changed are worked out again,
	// even after a stop: each chunk read is in for good. Some may be left
	// from a run that was cut short.
	talked, err := ix.refreshTalk(func() { p.Counting = true; progress(p) })
	res.Took.Talked = talked
	w.lap(PartTalk)
	wrote = wrote || talked > 0
	if err != nil {
		return res, err
	}
	n, err = ix.refreshCounts(nil)
	res.Took.Counted += n
	if err == nil {
		read, err = ix.refreshNames()
		wrote = wrote || read
	}
	w.lap(PartRecount)
	if err != nil {
		return res, err
	}
	p.Counting = false
	if res.Chunks > 0 {
		p.Saving = true
		progress(p)
		res.Took.Side = ix.sideSize()
		res.Took.Kept = !ix.checkpointWithin(syncWait)
		w.lap(PartSave)
	}
	return res, nil
}

// repointBatch is how many retired chunks one statement repoints; each
// takes three parameters, well within SQLite's limit.
const repointBatch = 1000

// repoint moves the lines the index read from chunks a tidy retired over
// to the merged chunk that now holds the same records (see archive.Merge),
// and forgets the retired chunks. A merged chunk holds its sources'
// records byte for byte and in order, so record rec of a retired chunk is
// record First+rec of the merged one: nothing needs reading again. Only
// moves into into are done, or all of them when into is empty. It is a
// no-op until both chunks are known to the index, so it is safe to call
// at any time; the lines, their ids and so every search stay as they were.
// It reports whether it moved any.
func (ix *Index) repoint(moves []archive.Retirement, into string) (bool, error) {
	type move struct{ from, into, first int64 }
	var todo []move
	for _, m := range moves {
		if into != "" && m.Into != into {
			continue
		}
		var from, to int64
		if ix.db.QueryRow(`SELECT id FROM chunks WHERE path=?`, m.From).Scan(&from) != nil {
			continue
		}
		if ix.db.QueryRow(`SELECT id FROM chunks WHERE path=?`, m.Into).Scan(&to) != nil {
			continue
		}
		todo = append(todo, move{from, to, int64(m.First)})
	}
	if len(todo) == 0 {
		return false, nil
	}
	tx, err := ix.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	for start := 0; start < len(todo); start += repointBatch {
		part := todo[start:min(start+repointBatch, len(todo))]
		args := make([]any, 0, 3*len(part))
		rows := make([]string, 0, len(part))
		for _, m := range part {
			rows = append(rows, "(?,?,?)")
			args = append(args, m.from, m.into, m.first)
		}
		// One pass over the lines for the whole batch.
		if _, err := tx.Exec(`WITH m(from_id, into_id, first) AS (VALUES `+strings.Join(rows, ",")+`)
			UPDATE lines SET chunk = m.into_id, rec = lines.rec + m.first FROM m WHERE lines.chunk = m.from_id`, args...); err != nil {
			return false, err
		}
		for _, m := range part {
			if _, err := tx.Exec(`DELETE FROM chunks WHERE id=?`, m.from); err != nil {
				return false, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// Built reports whether MarkBuilt was called since the index was created.
// Until then the index is still being filled, and searches may miss lines.
func (ix *Index) Built() bool {
	var v string
	return ix.db.QueryRow(`SELECT value FROM meta WHERE key='built'`).Scan(&v) == nil
}

// MarkBuilt records that the index has been filled completely once. The app
// calls it when an update finishes without being stopped.
func (ix *Index) MarkBuilt() error {
	_, err := ix.db.Exec(`INSERT OR REPLACE INTO meta VALUES('built', '1')`)
	return err
}

// readLine is parser.Read; a test puts the reader before it here.
var readLine = parser.Read

// tickEvery is how many records applyChunk indexes between progress
// reports: a few hundredths of a second of work.
const tickEvery = 500

// applyChunk indexes one chunk in a single transaction, so a chunk is either
// fully indexed and marked read, or not at all. tick is told every
// tickEvery records how many of the chunk's records are done and how many
// new lines that added, and w where the time went.
func (ix *Index) applyChunk(dataDir string, c archive.Chunk, tick func(done, total, lines int), w *stopwatch) (int, error) {
	recs, err := archive.ReadRecords(dataDir, c)
	w.lap(PartRead)
	if err != nil {
		return 0, err
	}
	tx, err := ix.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	// New names are kept apart until the transaction commits, so a chunk
	// that fails half way cannot leave ids behind that were never saved.
	names := ix.names.begin()

	res, err := tx.Exec(`INSERT INTO chunks(path, size) VALUES (?, ?)`, c.Path, c.Size)
	if err != nil {
		return 0, err
	}
	chunkID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	w.lap(PartBegin)
	stmts, err := prepareInserts(tx)
	if err != nil {
		return 0, err
	}
	v := &versions{dataDir: dataDir, chunk: c.Path, recs: recs, stmts: stmts, read: map[string][]archive.Record{}}

	touched := map[int64]bool{} // IM chats whose talk rows are to be worked out again
	counted := map[int64]bool{} // conversations to be counted again
	grew := newGrowth(tx, chunkID)
	shown := &chunkNames{}
	added := 0
	linked := false            // a line links to a person (v0.99.14)
	var of *orderFinder        // settles dates like 03/04/2026 (v0.23.0), made when first needed
	for rec, r := range recs { // rec is the record's position in the chunk, counting every record
		if rec%tickEvery == 0 && rec > 0 {
			tick(rec, len(recs), added)
		}
		if !parser.Archived(r.Avatar, r.File) {
			// Viewer logs and Firestorm's own lists, archived by versions
			// before 0.5.1. They stay in the archive, which never loses
			// anything, but are not searchable and are not an avatar.
			continue
		}
		fp := fpBytes(r.FP)
		file, canon, err := names.file(stmts, r.Avatar, r.File)
		if err != nil {
			return 0, err
		}
		if _, err := stmts.source.Exec(fp, canon, r.Line, file); err != nil {
			return 0, err
		}
		if r.T != archive.TypeLine {
			continue
		}
		var n int
		if err := stmts.hasLine.QueryRow(fp, fp).Scan(&n); err == nil {
			continue // another computer archived the same line first, or a longer version replaced it
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		// Who said it and what, as people see it (v1.2.10). The archive's own
		// answer is frozen in the fingerprint and stays there.
		who, kind, said := readLine(r.Chat, parser.ChatType(r.ChatType), r.Speaker, parser.Kind(r.Kind), r.Text)
		r.Speaker, r.Kind, r.Text = who, string(kind), said
		if d, ok := readOrderDate(r.Stamp); ok {
			// A date whose reading needs the day/month order: the
			// archive left it without a date unless its file settled
			// it. A settled one may settle others (Redate after Sync).
			ix.WantRedate()
			if r.DateSource != string(parser.DateWritten) && d.Ambiguous() {
				if of == nil {
					of = newOrderFinder(tx, ix.dateReading())
				}
				o, _, err := of.order(canon, key(r.Avatar), r.Avatar)
				if err != nil {
					return 0, err
				}
				r.Date, r.DateSource = dateFor(d, o)
			}
		}
		keep, err := v.settle(r, fp, canon, touched, counted)
		if err != nil {
			return 0, err
		}
		if !keep {
			continue
		}
		chat, conv, err := names.chat(stmts, r.Avatar, r.Chat, r.ChatType)
		if err != nil {
			return 0, err
		}
		speaker, err := names.speaker(stmts, r.Speaker)
		if err != nil {
			return 0, err
		}
		text, link := ix.shownText(r)
		res, err := stmts.line.Exec(fp, chat, conv, file, r.Line, r.Lines, speaker,
			r.Stamp, r.Date, r.Time, r.DateSource, r.Kind, text, chunkID, rec)
		if err != nil {
			return 0, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		w.lap(PartLines)
		if _, err := stmts.fts.Exec(id, text); err != nil {
			return 0, err
		}
		w.lap(PartWords)
		if link != nil {
			if err := link.save(stmts, id); err != nil {
				return 0, err
			}
			linked = true
		}
		shown.line(id, conv, r.Speaker, r.Kind, r.Date, r.Time)
		if err := grew.line(id, chat, conv, r.ChatType == string(parser.TypeIM), touched, counted); err != nil {
			return 0, err
		}
		added++
	}
	tick(len(recs), len(recs), added)
	w.lap(PartLines)
	talked, err := grew.save(touched, counted)
	if err != nil {
		return 0, err
	}
	if err := markTalkDirty(tx, touched); err != nil {
		return 0, err
	}
	if err := markCounts(tx, counted, chunkID); err != nil {
		return 0, err
	}
	if err := shown.save(tx, chunkID, ix.keptNames); err != nil {
		return 0, err
	}
	w.lap(PartNumbers)
	err = tx.Commit()
	w.lap(PartCommit)
	if err != nil {
		return 0, err
	}
	ix.names.commit(names)
	ix.staleTalk(talked)
	if linked {
		ix.agents.stale = true
	}
	return added, nil
}

// versions recognises a line that was archived twice because it grew after
// it was first read.
//
// Keepsake waits until a log file has been quiet for a few seconds before it
// reads the newest line, but a file can stay unfinished for longer than that
// (Firestorm stalls, or a sync service delivers half a file). Then the
// unfinished line is archived as it is, so nothing is ever stuck, and once
// the rest arrives the finished line is archived as well. Both records stay
// in the archive, which never loses or changes anything; the index keeps
// only the finished one, so a search finds the line once, finished.
//
// Two records are versions of one line when they were read from the same
// place (the same log file and line number), carry the same date and
// timestamp, and one record's original bytes are the start of the other's.
// The longer one is the newer version, whichever is indexed first, so the
// result does not depend on the order chunks arrive in from other
// computers. A wrapped message whose second part came late is the same
// case: its first line is the start of the whole message.
//
// This leaves the archive format and fingerprints exactly as they were: the
// link between the versions is worked out from records already there.
type versions struct {
	dataDir string
	chunk   string           // path of the chunk being indexed
	recs    []archive.Record // its records
	stmts   *inserts
	read    map[string][]archive.Record // other chunks read for their raw lines
}

// settle compares a new line with any different line indexed earlier at
// the same place. It replaces an earlier version the new line grew from,
// and reports keep false when the new line is itself an earlier version of
// one already indexed.
//
// The chat of a line it replaces goes in touched and its conversation in
// counted, so their numbers are worked out again.
func (v *versions) settle(r archive.Record, fp []byte, canon int64, touched, counted map[int64]bool) (keep bool, err error) {
	rows, err := v.stmts.samePlace.Query(canon, r.Line, fp, r.Stamp, r.Date)
	if err != nil {
		return false, err
	}
	type other struct {
		id    int64
		chat  int64
		conv  int64
		fp    []byte
		text  string
		chunk string
		rec   int
		who   string // the name it shows (see lineName)
	}
	var others []other
	for rows.Next() {
		var o other
		var speaker, kind string
		if err := rows.Scan(&o.id, &o.chat, &o.conv, &o.fp, &o.text, &o.chunk, &o.rec, &speaker, &kind); err != nil {
			rows.Close()
			return false, err
		}
		o.who = lineName(speaker, kind)
		others = append(others, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, o := range others {
		raw, err := v.raw(o.chunk, o.rec)
		if err != nil {
			return false, err
		}
		switch {
		case len(r.Raw) > len(raw) && strings.HasPrefix(r.Raw, raw):
			// The new line is the finished version: it replaces the old.
			if _, err := v.stmts.ftsDelete.Exec(o.id, o.text); err != nil {
				return false, err
			}
			for _, st := range []*sql.Stmt{v.stmts.deleteLine, v.stmts.deleteLinked, v.stmts.deleteLinks} {
				if _, err := st.Exec(o.id); err != nil {
					return false, err
				}
			}
			if _, err := v.stmts.supersede.Exec(o.fp, fp); err != nil {
				return false, err
			}
			touched[o.chat], counted[o.conv] = true, true
			if o.who != "" && o.who != lineName(r.Speaker, r.Kind) {
				// It was cut off in the middle of the name.
				if _, err := v.stmts.namesOf.Exec(o.conv); err != nil {
					return false, err
				}
			}
		case len(raw) > len(r.Raw) && strings.HasPrefix(raw, r.Raw):
			// The finished version is indexed already.
			_, err := v.stmts.supersede.Exec(fp, o.fp)
			return false, err
		}
	}
	return true, nil
}

// raw returns the original bytes of record rec in a chunk. Earlier chunks
// are read only in the rare case that a line changed at the same place, and
// each at most once per chunk indexed.
func (v *versions) raw(chunk string, rec int) (string, error) {
	recs := v.recs
	if chunk != v.chunk {
		var ok bool
		if recs, ok = v.read[chunk]; !ok {
			var err error
			if recs, err = archive.ReadRecords(v.dataDir, archive.Chunk{Path: chunk}); err != nil {
				return "", err
			}
			v.read[chunk] = recs
		}
	}
	if rec < 0 || rec >= len(recs) {
		return "", fmt.Errorf("%s: record %d is missing", chunk, rec)
	}
	return recs[rec].Raw, nil
}

// inserts are the prepared statements applyChunk uses for every record.
type inserts struct {
	line, fts, source, hasLine, chat, speaker, file *sql.Stmt
	samePlace, ftsDelete, deleteLine, supersede     *sql.Stmt
	namesOf                                         *sql.Stmt
	linked, link, deleteLinked, deleteLinks         *sql.Stmt
}

func prepareInserts(tx *sql.Tx) (*inserts, error) {
	var s inserts
	for _, p := range []struct {
		stmt **sql.Stmt
		sql  string
	}{
		{&s.line, `INSERT INTO lines (fp, chat, conv, file, line, nlines, speaker, stamp, day, time, date_source, kind, text, chunk, rec)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`},
		{&s.fts, `INSERT INTO lines_fts(rowid, text) VALUES (?, ?)`},
		{&s.source, `INSERT OR IGNORE INTO sources (fp, canon, line, file) VALUES (?,?,?,?)`},
		{&s.hasLine, `SELECT 1 FROM lines WHERE fp=? UNION ALL SELECT 1 FROM superseded WHERE fp=? LIMIT 1`},
		// Other lines indexed from the same place with the same timestamp.
		// The sources index finds them; there is almost never one.
		{&s.samePlace, `SELECT l.id, l.chat, l.conv, l.fp, l.text, c.path, l.rec, p.name, l.kind
			FROM sources s JOIN lines l ON l.fp = s.fp JOIN chunks c ON c.id = l.chunk JOIN speakers p ON p.id = l.speaker
			WHERE s.canon = ? AND s.line = ? AND s.fp <> ? AND l.stamp = ? AND l.day = ?`},
		// The names of a chat whose line was replaced are read again.
		{&s.namesOf, `INSERT OR IGNORE INTO namedirty(conv) VALUES (?)`},
		{&s.ftsDelete, `INSERT INTO lines_fts(lines_fts, rowid, text) VALUES ('delete', ?, ?)`},
		{&s.deleteLine, `DELETE FROM lines WHERE id = ?`},
		{&s.linked, `INSERT INTO linked (line, raw, noname, offer) VALUES (?,?,?,?)`},
		{&s.link, `INSERT INTO agent_lines (line, agent) VALUES (?,?)`},
		{&s.deleteLinked, `DELETE FROM linked WHERE line = ?`},
		{&s.deleteLinks, `DELETE FROM agent_lines WHERE line = ?`},
		{&s.supersede, `INSERT OR IGNORE INTO superseded (fp, by) VALUES (?, ?)`},
		{&s.chat, `INSERT INTO chats (id, avatar, name, type, conv, avatar_key, chat_key, avatar_fold, chat_fold) VALUES (?,?,?,?,?,?,?,?,?)`},
		{&s.speaker, `INSERT INTO speakers (id, name, fold) VALUES (?,?,?)`},
		{&s.file, `INSERT INTO files (id, avatar, name, canon, avatar_key, file_key) VALUES (?,?,?,?,?,?)`},
	} {
		st, err := tx.Prepare(p.sql)
		if err != nil {
			return nil, err
		}
		*p.stmt = st
	}
	return &s, nil
}

// sortKey builds the text that orders lines in time: "YYYY-MM-DD HH:MM[:SS]".
// A month-only date gives "YYYY-MM HH:MM", which sorts before that month's
// dated lines. Lines with no date at all get "0000-00-00 ..." so they sort
// first instead of mixing with dated ones. The lines table works out the
// same value in SQL (its sortkey column); this copy is for range bounds.
func sortKey(date, clock string) string {
	if date == "" {
		date = "0000-00-00"
	}
	if clock == "" {
		return date
	}
	return date + " " + clock
}

// fpBytes stores a fingerprint, 32 hex characters, as its 16 bytes. Anything
// that is not hex (no version has written such a fingerprint) is kept as
// its text, so it still matches itself.
func fpBytes(fp string) []byte {
	if b, err := hex.DecodeString(fp); err == nil && len(b) == 16 {
		return b
	}
	return []byte(fp)
}

// fpText turns a stored fingerprint back into the text form.
func fpText(b []byte) string {
	if len(b) == 16 {
		return hex.EncodeToString(b)
	}
	return string(b)
}

// HasLine reports whether a line fingerprint is indexed, or was replaced by
// a finished version of the same line (see versions), so the update never
// archives it again.
func (ix *Index) HasLine(fp string) (bool, error) {
	var n int
	b := fpBytes(fp)
	err := ix.db.QueryRow(`SELECT 1 FROM lines WHERE fp=? UNION ALL SELECT 1 FROM superseded WHERE fp=? LIMIT 1`, b, b).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// HasSource reports whether the index knows this line was seen at file:line.
func (ix *Index) HasSource(fp, avatar, file string, line int) (bool, error) {
	var n int
	err := ix.db.QueryRow(`SELECT 1 FROM sources WHERE fp=? AND canon=(`+canonOf+`) AND line=?`,
		fpBytes(fp), key(avatar), key(file), line).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// canonOf is a subquery giving the canon id of a file from its avatar and
// file keys.
const canonOf = `SELECT canon FROM files WHERE avatar_key=? AND file_key=? LIMIT 1`
