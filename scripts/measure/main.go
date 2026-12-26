// Command measure times and sizes the archive and search index for a set of
// chat logs, and fingerprints every search result so two versions of the
// app can be proved to find exactly the same lines.
//
// It is safe to run on real logs: the logs are only read, the archive and
// index go into a new throwaway folder that is deleted afterwards, and the
// output holds counts, sizes, timings and SHA-256 digests only. No chat
// text, names, file names or paths are ever printed.
//
// Run from the repository root:
//
//	go run ./scripts/measure -logs /path/to/Firestorm > numbers.json
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/update"
)

// The searches the Windows real-log test ran, in the same order, so the
// numbers line up with that report. S11 uses a speaker taken from the
// results of S1, as the Windows script did; the name is never printed.
var searches = []struct{ label, q string }{
	{"S1 very common word", "the"},
	{"S2 rare word", "quokka"},
	{"S3 quoted phrase", `"thank you"`},
	{"S4 AND", "love AND you"},
	{"S5 OR", "hello OR hi"},
	{"S6 NOT", "the NOT you"},
	{"S7 wildcard", "th*ng"},
	{"S8 regex", "/th[ae]n/"},
	{"S9 date filter (after year)", "the after:2025"},
	{"S10 date filter (before month)", "the before:2026-06"},
}

type report struct {
	Files        int              `json:"files"`
	LogBytes     int64            `json:"logBytes"`
	Lines        int              `json:"lines"`
	Chats        int              `json:"chats"`
	FirstRunMs   int64            `json:"firstRunMs"`
	RelaunchMs   int64            `json:"relaunchMs"`
	RebuildMs    int64            `json:"rebuildMs"`
	RebuildStill stillness        `json:"rebuildStill"` // how long the rebuild's progress ever stood still
	NotebookB    int64            `json:"notebookBytes"`
	AfterFirst   sizes            `json:"afterFirstRun"`
	AfterRebuild sizes            `json:"afterRebuild"`
	Tables       map[string]int64 `json:"tableBytes"`
	Rows         map[string]int64 `json:"rows"`
	PeakBuildMB  int64            `json:"peakBuildMB"` // most memory used by first run, relaunch and rebuild
	PeakRSSMB    int64            `json:"peakRssMB"`   // including this tool's own checks, which hold every hit at once
	Searches     []searchResult   `json:"searches"`
	ReadingPane  string           `json:"readingPaneDigest"`
	RawFiles     rawCheck         `json:"rawFiles"`
}

// stillness is how the progress bar would move during a rebuild: the
// longest time with no change in lines or bytes done, where in the job it
// happened, and how many times it stood still for a second or more. The
// app's bar (and the Windows test, which polls the status) follows exactly
// these reports.
type stillness struct {
	LongestMs int64 `json:"longestMs"`
	AtPercent int   `json:"atPercent"`
	Over1s    int   `json:"pausesOver1s"`
	Reports   int   `json:"reports"`
}

// watchStill returns a progress function for index.Sync that records
// stillness, and a function to call when the job ends.
func watchStill(st *stillness) (func(index.SyncProgress), func()) {
	last := time.Now()
	var prev index.SyncProgress
	pct := 0
	note := func(now time.Time) {
		gap := now.Sub(last)
		if gap.Milliseconds() > st.LongestMs {
			st.LongestMs, st.AtPercent = gap.Milliseconds(), pct
		}
		if gap >= time.Second {
			st.Over1s++
		}
		last = now
	}
	return func(p index.SyncProgress) {
			if p.Lines == prev.Lines && p.Bytes == prev.Bytes && p.Saving == prev.Saving {
				return
			}
			st.Reports++
			note(time.Now())
			prev = p
			if p.BytesTotal > 0 {
				pct = int(p.Bytes * 100 / p.BytesTotal)
			}
		}, func() {
			note(time.Now())
		}
}

type sizes struct {
	DB   int64 `json:"db"`
	WAL  int64 `json:"wal"`
	SHM  int64 `json:"shm"`
	Free int64 `json:"freeBytes"`
}

type searchResult struct {
	Label   string `json:"label"`
	Hits    int    `json:"hits"`
	Chats   int    `json:"chats"`
	Ms      int64  `json:"ms"`      // first page of 50, as the page asks for it
	CountMs int64  `json:"countMs"` // the count that follows it
	Digest  string `json:"digest"`  // SHA-256 of every hit, in order
}

type rawCheck struct {
	Same, Different int
}

func main() {
	var roots []string
	flag.Func("logs", "Firestorm chat log folder (repeat for more than one)", func(s string) error {
		roots = append(roots, s)
		return nil
	})
	work := flag.String("work", "", "keep the archive and index in this new folder instead of deleting them (made-up logs only)")
	flag.Parse()
	if len(roots) == 0 {
		log.Fatal("give at least one -logs folder")
	}
	tmp := *work
	if tmp == "" {
		var err error
		if tmp, err = os.MkdirTemp("", "keepsake-measure-"); err != nil {
			log.Fatal(err)
		}
		defer os.RemoveAll(tmp)
	}
	data, dbPath := filepath.Join(tmp, "data"), filepath.Join(tmp, "state", "index.db")

	ctx := context.Background()
	var r report
	r.Files, r.LogBytes = countLogs(roots)

	// First run, the way the app does it: index other computers' chunks,
	// archive the logs, index the new chunks.
	start := time.Now()
	ix := must(index.Open(dbPath))
	nb := must(archive.OpenNotebook(data, "measure-0001"))
	must(ix.Sync(ctx, data, nil))
	must(update.Run(ctx, roots, nb, must(archive.LoadManifests(data, "measure-0001", "Measure")), ix, nil))
	must(ix.Sync(ctx, data, nil))
	r.FirstRunMs = time.Since(start).Milliseconds()
	r.AfterFirst = fileSizes(dbPath)
	r.NotebookB = dirSize(filepath.Join(data, "notebooks"))
	st := must(ix.Stats())
	r.Lines, r.Chats = st.Lines, st.Chats
	ix.Close()

	// Relaunch with nothing changed.
	start = time.Now()
	ix = must(index.Open(dbPath))
	must(ix.Sync(ctx, data, nil))
	must(update.Run(ctx, roots, nb, must(archive.LoadManifests(data, "measure-0001", "Measure")), ix, nil))
	must(ix.Sync(ctx, data, nil))
	r.RelaunchMs = time.Since(start).Milliseconds()

	// Rebuild from the notebooks only.
	start = time.Now()
	if err := ix.Rebuild(); err != nil {
		log.Fatal(err)
	}
	report, end := watchStill(&r.RebuildStill)
	must(ix.Sync(ctx, data, report))
	end()
	r.RebuildMs = time.Since(start).Milliseconds()
	r.AfterRebuild = fileSizes(dbPath)
	r.Tables, r.Rows = tableSizes(dbPath)
	r.PeakBuildMB = peakRSS()

	r.Searches = runSearches(ix)
	r.ReadingPane = readingPane(ix)
	r.RawFiles = checkRaw(ix, data, roots)
	r.PeakRSSMB = peakRSS()
	ix.Close()

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(r)
}

func runSearches(ix *index.Index) []searchResult {
	var out []searchResult
	run := func(label, q string) []index.Line {
		ctx := context.Background()
		start := time.Now()
		first, _, err := ix.Search(ctx, q, index.Filters{}, 0, 50)
		ms := time.Since(start).Milliseconds()
		if err != nil {
			log.Fatalf("%s: %v", label, err)
		}
		start = time.Now()
		n, err := ix.Count(ctx, q, index.Filters{})
		countMs := time.Since(start).Milliseconds()
		if err != nil {
			log.Fatalf("%s: %v", label, err)
		}
		all, _, err := ix.Search(ctx, q, index.Filters{}, 0, 1<<30)
		if err != nil {
			log.Fatalf("%s: %v", label, err)
		}
		out = append(out, searchResult{Label: label, Hits: n.Total, Chats: n.Chats, Ms: ms, CountMs: countMs, Digest: digestLines(all.Lines)})
		return first.Lines
	}
	var firstPage []index.Line
	for i, s := range searches {
		ls := run(s.label, s.q)
		if i == 0 {
			firstPage = ls
		}
	}
	for _, l := range firstPage {
		if l.Speaker != "" {
			run("S11 from: filter", `the from:"`+strings.ReplaceAll(l.Speaker, `"`, ``)+`"`)
			break
		}
	}
	// Paging through a big result, 200 lines a page, as the Windows test did.
	for off := 0; off < 1000; off += 200 {
		start := time.Now()
		page, _, err := ix.Search(context.Background(), "the", index.Filters{}, off, 200)
		if err != nil {
			log.Fatal(err)
		}
		out = append(out, searchResult{Label: fmt.Sprintf("Paging offset %d", off), Hits: len(page.Lines),
			Ms: time.Since(start).Milliseconds(), Digest: digestLines(page.Lines)})
	}
	return out
}

// digestLines fingerprints everything a person sees about each hit, in
// order. IDs are left out: they are internal and may differ between
// versions without changing what is shown.
func digestLines(ls []index.Line) string {
	h := sha256.New()
	for _, l := range ls {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%d\x00%d\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x01",
			l.FP, l.Avatar, l.Chat, l.ChatType, l.File, l.Line, l.Lines, l.Stamp, l.Day, l.Time, l.DateSource,
			l.Speaker, l.Kind, l.Text)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// readingPane fingerprints what the reading pane shows for the first 30
// hits of the common-word search: 20 lines either side, the whole day and
// every source.
func readingPane(ix *index.Index) string {
	res, _, err := ix.Search(context.Background(), "the", index.Filters{}, 0, 30)
	if err != nil {
		log.Fatal(err)
	}
	h := sha256.New()
	for _, l := range res.Lines {
		before, mb := must2(ix.Neighbors(l.ID, true, 20))
		after, ma := must2(ix.Neighbors(l.ID, false, 20))
		day := must(ix.Day(l.ID))
		fmt.Fprintf(h, "%s|%s|%s|%v|%v|", digestLines(before), digestLines(after), digestLines(day), mb, ma)
		for _, s := range must(ix.Sources(l)) {
			fmt.Fprintf(h, "%s\x00%s\x00%d\x01", s.Avatar, s.File, s.Line)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// checkRaw rebuilds every log file from the archive and compares it with
// the original, byte for byte.
func checkRaw(ix *index.Index, data string, roots []string) rawCheck {
	var c rawCheck
	for _, root := range roots {
		for _, av := range must(update.FindAvatars(root)) {
			entries := must(os.ReadDir(av.Dir))
			for _, e := range entries {
				if e.IsDir() || !(strings.HasSuffix(strings.ToLower(e.Name()), ".txt") || strings.HasSuffix(strings.ToLower(e.Name()), ".log")) {
					continue
				}
				want, err := os.ReadFile(filepath.Join(av.Dir, e.Name()))
				if err != nil {
					continue
				}
				got, err := ix.RawFile(data, av.Name, e.Name())
				if errors.Is(err, index.ErrNotFound) && len(want) == 0 {
					err = nil // an empty log has no lines to rebuild
				}
				if err == nil && got == string(want) {
					c.Same++
				} else {
					c.Different++
				}
			}
		}
	}
	return c
}

func countLogs(roots []string) (files int, bytes int64) {
	for _, root := range roots {
		for _, av := range must(update.FindAvatars(root)) {
			for _, e := range must(os.ReadDir(av.Dir)) {
				n := strings.ToLower(e.Name())
				if info, err := e.Info(); err == nil && !e.IsDir() && (strings.HasSuffix(n, ".txt") || strings.HasSuffix(n, ".log")) {
					files++
					bytes += info.Size()
				}
			}
		}
	}
	return files, bytes
}

func fileSizes(db string) sizes {
	size := func(p string) int64 {
		if fi, err := os.Stat(p); err == nil {
			return fi.Size()
		}
		return 0
	}
	s := sizes{DB: size(db), WAL: size(db + "-wal"), SHM: size(db + "-shm")}
	conn := must(sql.Open("sqlite", "file:"+filepath.ToSlash(db)+"?mode=ro"))
	defer conn.Close()
	var free, page int64
	conn.QueryRow(`PRAGMA freelist_count`).Scan(&free)
	conn.QueryRow(`PRAGMA page_size`).Scan(&page)
	s.Free = free * page
	return s
}

// tableSizes reports the bytes each table and index takes, from SQLite's
// dbstat view, and the row counts of the main tables.
func tableSizes(db string) (map[string]int64, map[string]int64) {
	conn := must(sql.Open("sqlite", "file:"+filepath.ToSlash(db)+"?mode=ro"))
	defer conn.Close()
	tables := map[string]int64{}
	rows, err := conn.Query(`SELECT name, SUM(pgsize) FROM dbstat GROUP BY name`)
	if err != nil {
		log.Fatalf("dbstat: %v", err)
	}
	for rows.Next() {
		var name string
		var n int64
		rows.Scan(&name, &n)
		tables[name] = n
	}
	rows.Close()
	counts := map[string]int64{}
	var names []string
	rows = must(conn.Query(`SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'lines_fts_%'`))
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	rows.Close()
	sort.Strings(names)
	for _, n := range names {
		var c int64
		if conn.QueryRow(`SELECT COUNT(*) FROM "`+n+`"`).Scan(&c) == nil {
			counts[n] = c
		}
	}
	return tables, counts
}

func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func must2[T, U any](a T, b U, err error) (T, U) {
	if err != nil {
		log.Fatal(err)
	}
	return a, b
}
