package index

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/update"
)

// A long log that grew is not looked up line by line again (v1.2.7, see
// update/checked.go). What is archived must be exactly what looking up
// every line archives.

// lineByLine is an index as the update saw it before 1.2.7.
type lineByLine struct{ ix *Index }

func (l lineByLine) HasLine(fp string) (bool, error) { return l.ix.HasLine(fp) }
func (l lineByLine) HasSource(fp, avatar, file string, line int) (bool, error) {
	return l.ix.HasSource(fp, avatar, file, line)
}

// asking counts the lines looked up one at a time.
type asking struct {
	*Index
	lines int
}

func (a *asking) HasLine(fp string) (bool, error) { a.lines++; return a.Index.HasLine(fp) }

// keeper is an archive and index of its own.
type keeper struct {
	t    *testing.T
	ix   *Index
	data string
}

func newKeeper(t *testing.T) *keeper {
	t.Helper()
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	return &keeper{t, ix, t.TempDir()}
}

func (k *keeper) check(logs string, known update.Known) update.Result {
	k.t.Helper()
	nb, err := archive.OpenNotebook(k.data, "studio-0001")
	if err != nil {
		k.t.Fatal(err)
	}
	ms, err := archive.LoadManifests(k.data, "studio-0001", "Studio")
	if err != nil {
		k.t.Fatal(err)
	}
	res, err := update.Run(context.Background(), []string{logs}, nb, ms, known, nil)
	if err != nil || len(res.Problems) > 0 {
		k.t.Fatalf("update: %v %v", err, res.Problems)
	}
	if _, err := k.ix.Sync(context.Background(), k.data, nil); err != nil {
		k.t.Fatal(err)
	}
	return res
}

// records is every record in the archive, in order.
func (k *keeper) records() []string {
	k.t.Helper()
	chunks, err := archive.ListChunks(k.data)
	if err != nil {
		k.t.Fatal(err)
	}
	var out []string
	for _, c := range chunks {
		recs, err := archive.ReadRecords(k.data, c)
		if err != nil {
			k.t.Fatal(err)
		}
		for _, r := range recs {
			out = append(out, fmt.Sprintf("%+v", r))
		}
	}
	slices.Sort(out)
	return out
}

func longLog(from, n int) string {
	var b strings.Builder
	for i := from; i < from+n; i++ {
		fmt.Fprintf(&b, "[2026/11/%02d %02d:%02d]  Cobalt Quill: line %d\n", 1+i/1440%28, i/60%24, i%60, i/3)
	}
	return b.String()
}

func TestLongLogIsNotLookedUpAgain(t *testing.T) {
	logs := t.TempDir()
	path := filepath.Join(logs, "wren_holloway", "Cobalt Quill.txt")
	os.MkdirAll(filepath.Dir(path), 0o755)
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	k := newKeeper(t)
	text := longLog(0, 5000)
	write(text)
	if r := k.check(logs, k.ix); r.LinesAdded != 5000 {
		t.Fatalf("%+v", r)
	}
	for i, want := range []int{7, 7, 7} {
		text += longLog(5000+7*i, 7)
		write(text)
		a := &asking{Index: k.ix}
		if r := k.check(logs, a); r.LinesAdded != want || r.LinesRead != 5007+7*i {
			t.Errorf("check %d: %+v", i, r)
		}
		if a.lines > 30 { // the new ones, and those of the checks before
			t.Errorf("check %d: %d lines looked up one at a time", i, a.lines)
		}
	}
	n, _, err := k.ix.Checked(archive.ReadKey(path))
	if err != nil || n < 4990 {
		t.Errorf("noted as found: %d lines, %v", n, err)
	}
	// A cleared log starts over, and nothing is archived twice.
	write(longLog(9000, 300))
	if r := k.check(logs, k.ix); r.LinesAdded != 300 {
		t.Errorf("a cleared log: %+v", r)
	}
	write(text)
	if r := k.check(logs, k.ix); r.LinesAdded != 0 {
		t.Errorf("the old log back: %+v", r)
	}
}

// Whatever happens to the logs, the archive ends up record for record as
// with every line looked up.
func TestCheckedArchivesTheSame(t *testing.T) {
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewPCG(seed, 7))
			logs := t.TempDir()
			dir := filepath.Join(logs, "wren_holloway")
			os.MkdirAll(dir, 0o755)
			names := []string{"Cobalt Quill.txt", "Cobalt Quill (conflicted copy 2026-11-02).txt", "Dax Penn.txt"}
			text := map[string]string{names[0]: longLog(0, 700), names[2]: longLog(100, 150)}
			next := 10000
			fast, slow := newKeeper(t), newKeeper(t)
			for step := range 14 {
				n := names[rnd.IntN(len(names))]
				s := text[n]
				switch rnd.IntN(8) {
				case 0, 1, 2: // a few lines more
					add := 1 + rnd.IntN(9)
					s += longLog(next, add)
					next += add
				case 3: // many
					s += longLog(next, 400)
					next += 400
				case 4: // the last message goes on, on a line of its own or not
					s = strings.TrimSuffix(s, "\n") + []string{" and more\n", "\nand a second line\n"}[rnd.IntN(2)]
				case 5: // cut short
					s = s[:rnd.IntN(len(s)+1)]
				case 6: // a copy of another log
					s = text[names[rnd.IntN(len(names))]]
				case 7: // changed in the middle
					if i := strings.Index(s, "line 1"); i > 0 {
						s = s[:i] + "other" + s[i:]
					}
				}
				text[n] = s
				for n, s := range text {
					if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				a, b := fast.check(logs, fast.ix), slow.check(logs, lineByLine{slow.ix})
				if a.LinesAdded != b.LinesAdded || a.SourcesAdded != b.SourcesAdded || !reflect.DeepEqual(a.Rewritten, b.Rewritten) {
					t.Fatalf("step %d: %d lines and %d places, looked up one at a time %d and %d; %v, %v",
						step, a.LinesAdded, a.SourcesAdded, b.LinesAdded, b.SourcesAdded, a.Rewritten, b.Rewritten)
				}
			}
			if !reflect.DeepEqual(fast.records(), slow.records()) {
				t.Error("the archives differ")
			}
		})
	}
}
