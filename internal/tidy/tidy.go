// Package tidy merges many small chunks of this computer's notebook into a
// few larger ones (Tidy archive, v0.9.0).
//
// Live updating writes a small chunk every few minutes while someone
// chats, and each one is a file a sync service, Check Archive Health and
// Backup have to handle on its own. A tidy puts a week's worth of small
// chunks into one. The rules that keep it safe:
//
//   - Only this computer's own notebook, and only chunks more than a week
//     old: nothing another computer writes, and nothing still settling.
//   - The records are copied byte for byte, in order, into a NEW chunk
//     with a new number. No chunk is ever edited, and none is deleted:
//     once the merged chunk has been read back and matched its sources
//     exactly, the small ones are moved, unchanged, into the
//     merged-originals folder next to them, until the user presses Clean
//     up in Settings (v0.23.6, see internal/app/setaside.go).
//   - Every step leaves a valid archive. Before the merged chunk exists,
//     merged.json already says it is coming (so a cut-short tidy is
//     recognised); until it is checked, the small chunks stay in use;
//     after that, the merged chunk stands in for them, whether or not they
//     have been moved yet. The next tidy finishes or forgets whatever an
//     earlier one left half done.
//   - A merged chunk sorts where its first source did (see
//     archive.ListChunks), so the archive's records are read in the same
//     order as before, and a rebuilt search index finds exactly the same.
package tidy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
)

// The tidy's limits.
const (
	// MinAge is how old a chunk must be before a tidy merges it.
	MinAge = 7 * 24 * time.Hour
	// SmallSize is the size below which a chunk counts as small. A chunk
	// from a big import is well over this; one from live chat is a few
	// kilobytes.
	SmallSize = 256 << 10
	// MaxBytes and MaxRecords cap a merged chunk: a few MB at most, and
	// no more records than an ordinary chunk holds.
	MaxBytes   = 4 << 20
	MaxRecords = archive.MaxChunkRecords
	// MinSaving is how many fewer files a tidy must leave for it to be
	// worth doing (and worth a reminder).
	MinSaving = 10
	// Every is the least time between two tidies.
	Every = 24 * time.Hour
	// RemindAfter is how long after the last tidy the status area reminds
	// the user, if there is enough to merge.
	RemindAfter = 30 * 24 * time.Hour
)

// Group is a run of small chunks that become one merged chunk.
type Group struct {
	Sources []string // chunk file names, in number order
	Records int
	Bytes   int64
}

// Plan is what a tidy would do now.
type Plan struct {
	Groups     []Group
	Small      int       // small chunks that would be merged
	Into       int       // merged chunks they would become
	Unfinished int       // steps an earlier tidy left undone
	LastTidy   time.Time // when a tidy last merged something; zero if never
}

// Worth reports whether merging would save enough files to bother.
func (p Plan) Worth() bool { return p.Small-p.Into >= MinSaving }

// Work reports whether a tidy would do anything now.
func (p Plan) Work() bool { return p.Worth() || p.Unfinished > 0 }

// Make works out the plan for this computer's notebook. It reads only the
// folder listing, the checksum list and the tidy record.
func Make(nb *archive.Notebook, now time.Time) (Plan, error) {
	var p Plan
	entries, err := os.ReadDir(nb.Dir())
	if err != nil {
		return p, err
	}
	sums, _ := archive.LoadChecksums(nb.DataDir, nb.Computer)
	merged, err := archive.LoadMerged(nb.DataDir, nb.Computer)
	if err != nil {
		// A damaged record of earlier tidies: do nothing that relies on it.
		return p, fmt.Errorf("%w; Check archive health says more", err)
	}
	p.LastTidy = merged.LastTidy
	type chunk struct {
		name string
		n    int
		size int64
		mod  time.Time
	}
	var chunks []chunk
	top := map[string]bool{}
	for _, e := range entries {
		n, ok := archive.ChunkNumber(e.Name())
		if !ok {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		top[e.Name()] = true
		chunks = append(chunks, chunk{e.Name(), n, info.Size(), info.ModTime()})
	}
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].n < chunks[j].n })
	p.Unfinished = unfinished(merged, top)

	var g Group
	var week [2]int
	flush := func() {
		if len(g.Sources) >= 2 {
			p.Groups = append(p.Groups, g)
			p.Small += len(g.Sources)
			p.Into++
		}
		g = Group{}
	}
	for _, c := range chunks {
		if r, ok := merged.Retired[c.name]; ok && merged.Merges[r.Into].Done() && top[r.Into] {
			continue // retired already, only not moved yet; not in the archive's order
		}
		s, summed := sums.Chunks[c.name]
		_, target := merged.Merges[c.name]
		_, source := merged.Retired[c.name]
		eligible := summed && s.Size == c.size && s.Records > 0 && !target && !source &&
			c.size < SmallSize && now.Sub(c.mod) >= MinAge
		if !eligible {
			// Only chunks next to each other in the archive's order are
			// merged, so the merged chunk can take their place in it.
			flush()
			continue
		}
		y, w := c.mod.ISOWeek()
		if len(g.Sources) > 0 && ([2]int{y, w} != week || g.Records+s.Records > MaxRecords || g.Bytes+c.size > MaxBytes) {
			flush()
		}
		week = [2]int{y, w}
		g.Sources = append(g.Sources, c.name)
		g.Records += s.Records
		g.Bytes += c.size
	}
	flush()
	return p, nil
}

// unfinished counts what an earlier tidy left undone: merges not yet
// checked, and retired chunks still to be moved aside.
func unfinished(m *archive.Merged, top map[string]bool) int {
	n := 0
	for _, mg := range m.Merges {
		if !mg.Done() {
			n++
		}
	}
	for name, r := range m.Retired {
		if top[name] && top[r.Into] && m.Merges[r.Into].Done() {
			n++
		}
	}
	return n
}

// Progress is reported as a tidy runs: small files done and to do.
type Progress struct {
	Files, FilesTotal int
	Bytes, BytesTotal int64
}

// Result is what a tidy did.
type Result struct {
	Merged    int      `json:"merged"`              // small files merged
	Into      int      `json:"into"`                // merged files written
	Moved     int      `json:"moved"`               // small files moved into merged-originals
	Kept      int      `json:"kept,omitempty"`      // retired files left where they were (see Result.Problems)
	Finished  int      `json:"finished,omitempty"`  // steps an earlier tidy left undone, now done
	Forgotten int      `json:"forgotten,omitempty"` // merges an earlier tidy started but could not have finished; nothing was lost
	Problems  []string `json:"problems,omitempty"`
	Stopped   bool     `json:"stopped,omitempty"`
	Seconds   float64  `json:"seconds"`
}

// crash lets the tests stop a tidy dead at each point where a power cut
// or a killed program could, with no clean-up of any kind. It is nil
// outside tests.
var crash func(point string) bool

// errCrash is the error a simulated crash returns.
var errCrash = errors.New("simulated crash")

func crashed(point string) bool { return crash != nil && crash(point) }

// Run tidies this computer's notebook: it first finishes or forgets what
// an earlier tidy left undone, then merges the groups Make finds now. It
// stops between groups when ctx ends; everything done so far stays done
// and valid. The caller must make sure nothing else writes to the
// notebook meanwhile (the app runs a tidy as a job of its own).
func Run(ctx context.Context, nb *archive.Notebook, now time.Time, report func(Progress)) (Result, error) {
	start := time.Now()
	var res Result
	if report == nil {
		report = func(Progress) {}
	}
	finish := func(err error) (Result, error) {
		res.Seconds = time.Since(start).Seconds()
		return res, err
	}
	if err := resume(nb, now, &res); err != nil {
		return finish(err)
	}
	plan, err := Make(nb, now)
	if err != nil {
		return finish(err)
	}
	var p Progress
	for _, g := range plan.Groups {
		p.FilesTotal += len(g.Sources)
		p.BytesTotal += g.Bytes
	}
	report(p)
	for _, g := range plan.Groups {
		if ctx.Err() != nil {
			res.Stopped = true
			break
		}
		if err := merge(nb, g, now, &res); err != nil {
			return finish(err)
		}
		p.Files += len(g.Sources)
		p.Bytes += g.Bytes
		report(p)
	}
	return finish(nil)
}

// merge turns one group into one merged chunk, in the order that keeps
// the archive valid at every step.
func merge(nb *archive.Notebook, g Group, now time.Time, res *Result) error {
	sums, err := archive.LoadChecksums(nb.DataDir, nb.Computer)
	if err != nil {
		return err
	}
	// Read every source in full and check it against its checksum: the
	// health check just did, but this is the copy that gets merged.
	var plain bytes.Buffer
	counts := make([]int, len(g.Sources))
	for i, name := range g.Sources {
		file, raw, n, err := nb.Raw(name)
		if err != nil {
			return fmt.Errorf("an archive file could not be read, so the tidy stopped there: %w", err)
		}
		s := sums.Chunks[name]
		if int64(len(file)) != s.Size || archive.SumBytes(file) != s.SHA256 || n != s.Records {
			return errors.New("an archive file no longer matches its checksum, so the tidy stopped there. Run Check archive health")
		}
		counts[i] = n
		plain.Write(raw)
	}
	next, err := nb.NextNumber()
	if err != nil {
		return err
	}
	into := archive.ChunkFile(next)

	// 1. Write down what is about to happen, before anything exists.
	merged, err := archive.LoadMerged(nb.DataDir, nb.Computer)
	if err != nil {
		return err
	}
	first := 0
	for i, name := range g.Sources {
		merged.Retired[name] = archive.Retired{Into: into, First: first, Records: counts[i]}
		first += counts[i]
	}
	merged.Merges[into] = archive.Merge{Sources: g.Sources, Records: first, Started: now.UTC()}
	if err := merged.Save(nb.DataDir); err != nil {
		return err
	}
	if crashed("planned") {
		return errCrash
	}

	// 2. Write the merged chunk under a temporary name, which no reader
	// takes for a chunk.
	tmp, sum, err := nb.WriteTemp(plain.Bytes())
	if err != nil {
		return err
	}
	if crashed("written") {
		return errCrash
	}

	// 3. Read it back: the same records, byte for byte, the same count,
	// and the checksum just worked out. Only then does it get its name.
	if err := verify(nb, tmp, plain.Bytes(), sum); err != nil {
		os.Remove(tmp) // never part of the archive
		return fmt.Errorf("the merged file did not match its sources when read back, so it was not used and the small files stay as they are: %w", err)
	}
	if err := nb.Place(tmp, into); err != nil {
		os.Remove(tmp)
		return err
	}
	if crashed("placed") {
		return errCrash
	}
	return complete(nb, into, sum, now, res, len(g.Sources))
}

// complete records a checked merged chunk and moves its sources aside.
func complete(nb *archive.Notebook, into string, sum archive.ChunkSum, now time.Time, res *Result, merging int) error {
	// 4. Its checksum, for the health check and the backup.
	// A damaged list is never replaced by one holding only this chunk:
	// the tidy stops, and the merge stays unchecked until a later tidy,
	// after an update has written the list again.
	sums, err := archive.LoadChecksums(nb.DataDir, nb.Computer)
	if err != nil {
		return err
	}
	sums.Chunks[into] = sum
	if err := sums.Save(nb.DataDir); err != nil {
		return err
	}
	if crashed("summed") {
		return errCrash
	}

	// 5. From here on the merged chunk stands in for its sources.
	merged, err := archive.LoadMerged(nb.DataDir, nb.Computer)
	if err != nil {
		return err
	}
	mg := merged.Merges[into]
	mg.Size, mg.SHA256, mg.Verified = sum.Size, sum.SHA256, now.UTC()
	merged.Merges[into] = mg
	merged.LastTidy = now.UTC()
	if err := merged.Save(nb.DataDir); err != nil {
		return err
	}
	if merging > 0 {
		res.Merged += merging
		res.Into++
	} else {
		res.Finished++
	}
	if crashed("recorded") {
		return errCrash
	}

	// 6. Move the sources aside. Moving is a rename within the notebook
	// folder: the file is never copied, changed or deleted.
	for i, name := range mg.Sources {
		if err := setAside(nb, name, res); err != nil {
			return err
		}
		if i == 0 && crashed("moving") {
			return errCrash
		}
	}
	return nil
}

// setAside moves one retired chunk into the merged-originals folder. A
// file of that name already there (from a backup restored by hand, say)
// is never replaced: the chunk then stays where it is, which is harmless,
// because the merged chunk stands in for it.
func setAside(nb *archive.Notebook, name string, res *Result) error {
	from := filepath.Join(nb.Dir(), name)
	if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	dir := filepath.Join(nb.Dir(), archive.SetAsideDir)
	if err := fsretry.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	to := filepath.Join(dir, name)
	if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
		res.Kept++
		res.Problems = append(res.Problems, "a file already in merged-originals has the same name as one being moved there, so it was left where it was")
		return nil
	}
	if err := fsretry.Rename(from, to); err != nil {
		// On Windows a file another program has open (a sync service or a
		// virus scanner) cannot be moved. It stays where it is; the next
		// tidy moves it.
		res.Kept++
		res.Problems = append(res.Problems, "a small file could not be moved now (another program may have it open); the next tidy moves it")
		return nil
	}
	res.Moved++
	return nil
}

// verify reads the merged chunk back from disk and compares it with what
// was meant to be written.
func verify(nb *archive.Notebook, path string, want []byte, sum archive.ChunkSum) error {
	file, plain, n, err := nb.ReadFile(path)
	if err != nil {
		return err
	}
	switch {
	case int64(len(file)) != sum.Size || archive.SumBytes(file) != sum.SHA256:
		return errors.New("its checksum differs")
	case !bytes.Equal(plain, want):
		return errors.New("its records differ")
	case n != sum.Records:
		return errors.New("its record count differs")
	}
	return nil
}

// resume finishes or forgets what an earlier tidy left undone. A merge
// that was written down but not checked is checked now if its chunk is
// there and its sources still are; otherwise it is forgotten (the merged
// chunk, if any, then stays as an ordinary chunk: its lines are
// duplicates, which the index counts once). A checked merge whose sources
// were not all moved aside gets them moved.
func resume(nb *archive.Notebook, now time.Time, res *Result) error {
	merged, err := archive.LoadMerged(nb.DataDir, nb.Computer)
	if err != nil {
		return fmt.Errorf("%w; Check archive health says more", err)
	}
	names := make([]string, 0, len(merged.Merges))
	for name := range merged.Merges {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, into := range names {
		mg := merged.Merges[into]
		if mg.Done() {
			continue
		}
		sum, ok := recheck(nb, mg, into)
		if !ok {
			forget(merged, into)
			if err := merged.Save(nb.DataDir); err != nil {
				return err
			}
			res.Forgotten++
			continue
		}
		if err := complete(nb, into, sum, now, res, 0); err != nil {
			return err
		}
		merged, err = archive.LoadMerged(nb.DataDir, nb.Computer)
		if err != nil {
			return err
		}
	}
	for _, into := range names {
		mg := merged.Merges[into]
		if !mg.Done() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(nb.Dir(), into)); err != nil {
			continue // the merged chunk is missing: its sources must stay where they are
		}
		for _, name := range mg.Sources {
			if _, err := os.Lstat(filepath.Join(nb.Dir(), name)); err != nil {
				continue
			}
			before := res.Moved
			if err := setAside(nb, name, res); err != nil {
				return err
			}
			res.Finished += res.Moved - before
		}
	}
	return nil
}

// recheck tells whether an unchecked merge's chunk is exactly its sources,
// and returns its checksum if so.
func recheck(nb *archive.Notebook, mg archive.Merge, into string) (archive.ChunkSum, bool) {
	file, plain, n, err := nb.Raw(into)
	if err != nil || n != mg.Records {
		return archive.ChunkSum{}, false
	}
	var want bytes.Buffer
	for _, name := range mg.Sources {
		_, raw, _, err := nb.Raw(name)
		if err != nil {
			return archive.ChunkSum{}, false
		}
		want.Write(raw)
	}
	if !bytes.Equal(plain, want.Bytes()) {
		return archive.ChunkSum{}, false
	}
	return archive.ChunkSum{Size: int64(len(file)), SHA256: archive.SumBytes(file), Records: n}, true
}

// forget drops an unchecked merge from the record.
func forget(m *archive.Merged, into string) {
	for _, name := range m.Merges[into].Sources {
		if m.Retired[name].Into == into {
			delete(m.Retired, name)
		}
	}
	delete(m.Merges, into)
}
