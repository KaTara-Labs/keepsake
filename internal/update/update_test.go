package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/textnorm"
)

// memIndex is a stand-in for the search index: it learns every record in
// the data location's chunks.
type memIndex struct {
	lines   map[string]archive.Record
	sources map[string]bool
	all     []archive.Record
}

func loadMem(t *testing.T, dataDir string) *memIndex {
	t.Helper()
	m := &memIndex{lines: map[string]archive.Record{}, sources: map[string]bool{}}
	chunks, err := archive.ListChunks(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range chunks {
		err := archive.ReadChunk(dataDir, c, func(r archive.Record) error {
			if r.T == archive.TypeLine {
				if _, dup := m.lines[r.FP]; dup {
					t.Errorf("line %s archived twice", r.FP)
				}
				m.lines[r.FP] = r
			}
			m.sources[srcKey(r.FP, r.Avatar, r.File, r.Line)] = true
			m.all = append(m.all, r)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func srcKey(fp, avatar, file string, line int) string {
	return fmt.Sprint(fp, textnorm.Key(avatar), textnorm.Key(file), line)
}

func (m *memIndex) HasLine(fp string) (bool, error) { _, ok := m.lines[fp]; return ok, nil }
func (m *memIndex) HasSource(fp, avatar, file string, line int) (bool, error) {
	return m.sources[srcKey(fp, avatar, file, line)], nil
}

// rebuild puts a source file back together from the archive, the way "Open
// the whole raw log" does.
func (m *memIndex) rebuild(avatar, file string) string {
	type part struct {
		line int
		raw  string
	}
	var parts []part
	for _, r := range m.all {
		if textnorm.Key(r.Avatar) == textnorm.Key(avatar) && textnorm.Key(r.File) == textnorm.Key(file) {
			parts = append(parts, part{r.Line, m.lines[r.FP].Raw})
		}
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].line < parts[j].line })
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.raw)
	}
	return b.String()
}

// copyFixtures copies the made-up logs into a temporary folder the test may
// change.
func copyFixtures(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "logs")
	dst := filepath.Join(t.TempDir(), "logs")
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// TestMain puts the clock a day ahead, so the fixtures the tests have just
// copied count as quiet files rather than ones Firestorm is still writing.
// The tests about busy files move the clock themselves.
func TestMain(m *testing.M) {
	now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	os.Exit(m.Run())
}

type env struct {
	t        *testing.T
	logs     string
	data     string
	computer string
}

func (e env) run() (Result, *memIndex) {
	e.t.Helper()
	nb, err := archive.OpenNotebook(e.data, e.computer)
	if err != nil {
		e.t.Fatal(err)
	}
	ms, err := archive.LoadManifests(e.data, e.computer, e.computer)
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := Run(context.Background(), []string{e.logs}, nb, ms, loadMem(e.t, e.data), nil)
	if err != nil {
		e.t.Fatal(err)
	}
	if len(res.Problems) > 0 {
		e.t.Fatalf("problems: %v", res.Problems)
	}
	return res, loadMem(e.t, e.data)
}

func TestFindAvatars(t *testing.T) {
	avs, err := FindAvatars(filepath.Join("..", "..", "testdata", "logs"))
	if err != nil {
		t.Fatal(err)
	}
	if len(avs) != 2 || avs[0].Name != "orla_penhallow" || avs[1].Name != "wren_holloway" {
		t.Fatalf("unexpected avatars: %+v", avs)
	}
	one, _ := FindAvatars(avs[1].Dir)
	if len(one) != 1 || one[0].Name != "wren_holloway" {
		t.Fatalf("picking an avatar folder directly should give that avatar: %+v", one)
	}
}

func TestSelfNames(t *testing.T) {
	if got := SelfNames("wren_holloway"); got[0] != "Wren Holloway" {
		t.Errorf("got %v", got)
	}
}

func TestRunArchivesAndDedupes(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	res, idx := e.run()

	// 11 chat logs; the fixture's conversation.log is Firestorm's
	// conversation list, not a chat, and is not read.
	if res.Files != 11 || res.Changed != 11 {
		t.Errorf("first run should read every file: %+v", res)
	}
	// Conflict copy: two lines shared with the main November file collapse,
	// its one extra line is kept. Per-device copy of Zoë: two shared, one new.
	if res.SourcesAdded != 4 {
		t.Errorf("want 4 duplicate source references, got %d", res.SourcesAdded)
	}
	var extra, zoe int
	for _, r := range idx.lines {
		if strings.Contains(r.Text, "only in the conflict copy") {
			extra++
		}
		if r.Chat == "Zoë Ashgrove" {
			zoe++
		}
	}
	if extra != 1 || zoe != 3 {
		t.Errorf("want the conflict-only line once and 3 Zoë lines, got %d and %d", extra, zoe)
	}

	// Every source file rebuilds byte for byte from the archive.
	for _, av := range []string{"wren_holloway", "orla_penhallow"} {
		files, _ := os.ReadDir(filepath.Join(e.logs, av))
		for _, f := range files {
			if f.Name() == "conversation.log" {
				continue
			}
			want, _ := os.ReadFile(filepath.Join(e.logs, av, f.Name()))
			if got := idx.rebuild(av, f.Name()); got != string(want) {
				t.Errorf("%s/%s does not rebuild from the archive", av, f.Name())
			}
		}
	}

	// Nothing changed: nothing is opened.
	res2, _ := e.run()
	if res2.Changed != 0 || res2.LinesAdded != 0 {
		t.Errorf("second run should open nothing: %+v", res2)
	}
}

func TestRunNeverLosesLines(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	_, before := e.run()
	path := filepath.Join(e.logs, "wren_holloway", "Maple Fairweather-2026-10.txt")
	later := time.Now().Add(time.Hour)

	// Firestorm appends a line: only that line is new.
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("[2026/10/30 23:05]  Maple Fairweather: found it in the old landmarks\n")
	f.Close()
	os.Chtimes(path, later, later)
	res, _ := e.run()
	if res.Changed != 1 || res.LinesAdded != 1 {
		t.Errorf("append should add exactly one line: %+v", res)
	}

	// The file shrinks, then disappears: nothing is removed from the archive.
	os.WriteFile(path, []byte("[2026/10/30 23:00]  Maple Fairweather: remember the pier with the string lights?\n"), 0o644)
	os.Chtimes(path, later.Add(time.Hour), later.Add(time.Hour))
	e.run()
	os.Remove(path)
	_, after := e.run()
	if len(after.lines) != len(before.lines)+1 {
		t.Errorf("archive should only grow: had %d lines, now %d", len(before.lines), len(after.lines))
	}
}

func TestSecondComputerSkipsArchivedFiles(t *testing.T) {
	logs, data := copyFixtures(t), t.TempDir()
	env{t: t, logs: logs, data: data, computer: "studio-0001"}.run()

	// A second computer sees the same synced logs: they are already in the
	// first computer's notebook, so it opens nothing and writes nothing.
	res, _ := env{t: t, logs: logs, data: data, computer: "laptop-0002"}.run()
	if res.Changed != 0 || res.LinesAdded != 0 {
		t.Errorf("second computer should reuse the first one's work: %+v", res)
	}
	if n := archive.Count(data); n != 2 {
		t.Errorf("want 2 notebooks, got %d", n)
	}

	// The second computer has a log of its own: only it is read.
	os.WriteFile(filepath.Join(logs, "orla_penhallow", "Juniper Vale.txt"), []byte("[2026/11/18 12:00]  Juniper Vale: hello from the other desk\n"), 0o644)
	res, _ = env{t: t, logs: logs, data: data, computer: "laptop-0002"}.run()
	if res.Changed != 1 || res.LinesAdded != 1 {
		t.Errorf("only the new file should be read: %+v", res)
	}
}

// Stopping part way loses nothing: what was read is saved, and the next
// update reads the rest and ends with the same archive as one full run.
func TestStopLosesNothing(t *testing.T) {
	full, fullIdx := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}.run()

	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	nb, _ := archive.OpenNotebook(e.data, e.computer)
	ms, _ := archive.LoadManifests(e.data, e.computer, e.computer)
	ctx, stop := context.WithCancel(context.Background())
	res, err := Run(ctx, []string{e.logs}, nb, ms, loadMem(t, e.data), func(p Progress) {
		if p.Phase == "reading" && p.Done == 3 {
			stop() // as if Stop was pressed while the fourth file was due
		}
	})
	if err != nil || !res.Stopped || res.LinesAdded == 0 || res.LinesAdded >= full.LinesAdded {
		t.Fatalf("want a stopped run that saved some lines: %+v %v", res, err)
	}
	rest, idx := e.run()
	if res.LinesAdded+rest.LinesAdded != full.LinesAdded || len(idx.lines) != len(fullIdx.lines) {
		t.Errorf("stopped run plus the next = %d+%d lines, want %d", res.LinesAdded, rest.LinesAdded, full.LinesAdded)
	}
}
