package index

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"keepsake/internal/parser"
	"keepsake/internal/textnorm"
)

// The golden file records what v0.4.1 found for many searches over the
// made-up logs: every hit in order, the counts, and what the reading pane
// shows around every line. TestGolden proves later versions still find
// exactly the same, so changes to how the index is stored or queried can
// never quietly change results.
//
// Regenerate only on purpose, when a change to what searches find has been
// agreed:  go test ./internal/index -run TestGolden -update-golden
var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/golden/search.json from this version")

const goldenFile = "../../testdata/golden/search.json"

// goldenQueries mixes every query feature with the filter boxes, including
// searches that match nothing and searches that match everything.
var goldenQueries = []struct {
	Q string
	F Filters
}{
	{"", Filters{}},
	{"the", Filters{}},
	{"lighthouse", Filters{}},
	{"LightHouse", Filters{}},
	{"lighthouse AND (boots OR coat) NOT bot", Filters{}},
	{`"new boots"`, Filters{}},
	{"cafe", Filters{}},
	{"b?ots", Filters{}},
	{"light*", Filters{}},
	{"*o*", Filters{}},
	{"boots NEAR/3 lighthouse", Filters{}},
	{"boots NEAR lighthouse", Filters{}},
	{"/b[o0]{2}ts/", Filters{}},
	{"/./", Filters{}},
	{"from:Sable", Filters{}},
	{`from:"Juniper Vale" type:conference`, Filters{}},
	{"type:group", Filters{}},
	{"type:im", Filters{}},
	{"type:nearby", Filters{}},
	{"type:conversations", Filters{}},
	{"in:market coat", Filters{}},
	{"in:maple", Filters{}},
	{"avatar:orla lighthouse", Filters{}},
	{"avatar:wren", Filters{}},
	{"before:2026-11 lighthouse", Filters{}},
	{"after:2026-10 lighthouse", Filters{}},
	{"after:2026", Filters{}},
	{"before:2026-11-15", Filters{}},
	{"lol", Filters{}},
	{"conflict copy", Filters{}},
	{"9", Filters{}},
	{"a", Filters{}},
	{"lighthouse OR fog OR tea", Filters{}},
	{"NOT lighthouse", Filters{}},
	{"NOT from:wren", Filters{}},
	{"lighthouse", Filters{Avatar: "wren_holloway"}},
	{"lighthouse", Filters{Avatar: "WREN_HOLLOWAY"}},
	{"lighthouse", Filters{Type: "im"}},
	{"", Filters{Type: "group"}},
	{"", Filters{Person: "orla"}},
	{"from:Zoe", Filters{}},
	{"from:Zoë", Filters{}},
	{"from:ZOË", Filters{}},
	{`in:"zoe ashgrove"`, Filters{}},
	{"", Filters{Person: "Zoe"}},
	{"avatar:wrén lighthouse", Filters{}},
	{"from:Wrén lighthouse", Filters{}},
	{"lighthouse", Filters{Since: "2026-11-01", Until: "2026-11-14"}},
	{"", Filters{Since: "2026-11"}},
	{"", Filters{Until: "2026"}},
	{"", Filters{Regex: `^remember`}},
	{"the", Filters{Regex: `fog`}},
	{"Offline", Filters{}},
	{"Offline", Filters{HideSystem: true}},
	{"", Filters{HideSystem: true}},
	{"NOT lighthouse", Filters{Avatar: "orla_penhallow"}},
}

type goldenHit struct {
	FP, Avatar, Chat, ChatType, File string
	Line, Lines                      int
	Stamp, Day, Time, DateSource     string
	Speaker, Kind, Text              string
	Parts                            int // number of highlighted pieces
}

type goldenSearch struct {
	Q            string
	F            Filters
	Total, Chats int
	Hits         []goldenHit
}

type goldenPane struct {
	Before, After         []goldenHit
	MoreBefore, MoreAfter bool
	Day                   []goldenHit
	Sources               []Source
}

type golden struct {
	Searches []goldenSearch
	Panes    []goldenPane // one per line, in newest-first order
	Raw      map[string]string
	Stats    Stats
}

func toGolden(ls []Line) []goldenHit {
	out := []goldenHit{}
	for _, l := range ls {
		out = append(out, goldenHit{l.FP, l.Avatar, l.Chat, l.ChatType, l.File, l.Line, l.Lines,
			l.Stamp, l.Day, l.Time, l.DateSource, l.Speaker, l.Kind, l.Text, len(l.Parts)})
	}
	return out
}

// collectGolden runs every golden query and reading-pane call.
func collectGolden(t *testing.T, ix *Index, data string) golden {
	t.Helper()
	var g golden
	for _, q := range goldenQueries {
		res, err := searchAll(ix, q.Q, q.F)
		if err != nil {
			t.Fatalf("%q %+v: %v", q.Q, q.F, err)
		}
		g.Searches = append(g.Searches, goldenSearch{q.Q, q.F, res.Total, res.Chats, toGolden(res.Lines)})
	}
	all, err := searchAll(ix, "", Filters{})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range all.Lines {
		var p goldenPane
		var b, a []Line
		if b, p.MoreBefore, err = ix.Neighbors(l.ID, true, 4); err != nil {
			t.Fatal(err)
		}
		if a, p.MoreAfter, err = ix.Neighbors(l.ID, false, 4); err != nil {
			t.Fatal(err)
		}
		d, err := ix.Day(l.ID)
		if err != nil {
			t.Fatal(err)
		}
		if p.Sources, err = ix.Sources(l); err != nil {
			t.Fatal(err)
		}
		p.Before, p.After, p.Day = toGolden(b), toGolden(a), toGolden(d)
		g.Panes = append(g.Panes, p)
	}
	g.Raw = map[string]string{}
	for _, av := range []string{"wren_holloway", "orla_penhallow"} {
		files, _ := os.ReadDir(filepath.Join(fixtures, av))
		for _, f := range files {
			if !parser.Archived(av, f.Name()) {
				continue // not a chat log, so not in the index (conversation.log)
			}
			raw, err := rawFile(ix, data, av, f.Name())
			if err != nil {
				t.Fatal(err)
			}
			g.Raw[av+"/"+f.Name()] = raw
		}
	}
	if g.Stats, err = ix.Stats(); err != nil {
		t.Fatal(err)
	}
	return g
}

// composedNames gives every file name in one Unicode form. The accented
// sample logs have composed names in a fresh git checkout and decomposed
// ones in some synced folders on a Mac; they are the same files.
func composedNames(raw map[string]string) map[string]string {
	out := make(map[string]string, len(raw))
	for name, text := range raw {
		out[textnorm.Compose(name)] = text
	}
	return out
}

func TestGolden(t *testing.T) {
	ix, data := build(t)
	got := collectGolden(t, ix, data)
	if *updateGolden {
		b, _ := json.MarshalIndent(got, "", " ")
		if err := os.MkdirAll(filepath.Dir(goldenFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenFile, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatal(err)
	}
	var want golden
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	for i := range want.Searches {
		if !reflect.DeepEqual(got.Searches[i], want.Searches[i]) {
			t.Errorf("search %q %+v differs from v0.4.1:\n got  %d in %d: %+v\n want %d in %d: %+v", want.Searches[i].Q, want.Searches[i].F,
				got.Searches[i].Total, got.Searches[i].Chats, got.Searches[i].Hits, want.Searches[i].Total, want.Searches[i].Chats, want.Searches[i].Hits)
		}
	}
	if !reflect.DeepEqual(got.Panes, want.Panes) {
		for i := range want.Panes {
			if i < len(got.Panes) && !reflect.DeepEqual(got.Panes[i], want.Panes[i]) {
				t.Errorf("reading pane for line %d differs:\n got  %+v\n want %+v", i, got.Panes[i], want.Panes[i])
				break
			}
		}
		t.Errorf("reading panes differ (%d vs %d)", len(got.Panes), len(want.Panes))
	}
	if !reflect.DeepEqual(composedNames(got.Raw), composedNames(want.Raw)) {
		t.Error("rebuilt raw files differ from v0.4.1")
	}
	if !reflect.DeepEqual(got.Stats, want.Stats) {
		t.Errorf("stats differ: %+v vs %+v", got.Stats, want.Stats)
	}
}

// TestEveryWayAgrees checks each way Search can find a page against the
// v0.4.1 results, for every golden query and several page sizes. Search
// races these against each other and takes whichever finishes first, so
// each one must give exactly the same lines on its own.
func TestEveryWayAgrees(t *testing.T) {
	ix, _ := build(t)
	b, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatal(err)
	}
	var want golden
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, g := range want.Searches {
		p, err := (&Index{}).compile(g.Q, g.F)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range [][2]int{{0, 1}, {0, 3}, {2, 5}, {4, 2}, {10, 4}, {0, 1000}} {
			offset, n := w[0], w[1]
			end := min(len(g.Hits), offset+n)
			exp := []goldenHit{}
			if offset < end {
				exp = g.Hits[offset:end]
			}
			check := func(way string, ls []Line, err error) {
				t.Helper()
				if errors.Is(err, errTryOther) {
					if offset+n <= len(g.Hits) {
						t.Errorf("%s gave up on %q %+v at %d+%d although there are %d hits", way, g.Q, g.F, offset, n, len(g.Hits))
					}
					return
				}
				if err != nil {
					t.Fatalf("%s %q: %v", way, g.Q, err)
				}
				for i := range ls {
					ls[i].Parts = p.highlighter().Parts(ls[i].Text)
				}
				if got := toGolden(ls); !reflect.DeepEqual(got, exp) {
					t.Errorf("%s %q %+v at %d+%d:\n got  %+v\n want %+v", way, g.Q, g.F, offset, n, got, exp)
				}
			}
			ls, err := ix.newestFirstScan(ctx, p, offset, n)
			check("newest-first walk", ls, err)
			light := *p
			light.heavy = false
			ls, err = ix.fullSearch(ctx, &light, offset, n)
			check("full search", ls, err)
			heavy := *p
			heavy.heavy = true
			ls, err = ix.fullSearch(ctx, &heavy, offset, n)
			check("parallel search", ls, err)
		}
		c, err := ix.Count(ctx, g.Q, g.F)
		if err != nil {
			t.Fatal(err)
		}
		heavy := *p
		heavy.heavy = true
		pc, err := ix.countParallel(ctx, &heavy)
		if err != nil {
			t.Fatal(err)
		}
		if c.Total != g.Total || c.Chats != g.Chats || pc != c {
			t.Errorf("count of %q %+v: %+v, parallel %+v, want %d in %d", g.Q, g.F, c, pc, g.Total, g.Chats)
		}
	}
}
