package index

import (
	"encoding/json"
	"flag"
	"os"
	"testing"

	"keepsake/internal/sorting"
)

// The rows golden file records what v0.12.1 showed in the Friends,
// Conferences and Groups tabs (and the hidden rows) for the made-up logs
// of these tests, with a history of decisions such as a real archive has:
// a copy tail learnt from a "Same chat?" Yes, a computer typed by hand,
// a manual merge, a Yes on a people card, a move, a hide, a split and a
// nickname. TestRowsGolden proves a later version shows exactly the same
// rows until the user adds or changes a rule of their own (v0.13.0). Since
// v0.99.7 the only difference is the agreed one: what Keepsake itself used
// to hide (the notices) is in the System tab, and since v0.99.15 each
// avatar's nearby chat is a row in the Nearby tab.
//
// Regenerate only on purpose, when a change to the rows has been agreed:
//
//	go test ./internal/index -run TestRowsGolden -update-rows-golden
var updateRowsGolden = flag.Bool("update-rows-golden", false, "rewrite testdata/golden/rows.json from this version")

const rowsGoldenFile = "../../testdata/golden/rows.json"

// goldenHistory is a made-up sorting.json history of the kinds v0.12.1
// knows.
func goldenHistory() []sorting.Entry {
	return []sorting.Entry{
		{ID: 1, Kind: sorting.KindComputer, Key: "studionine", To: "Studio Nine", Via: "suggestion"},
		{ID: 2, Kind: sorting.KindMerge, Key: "near miss-unknownbox", To: "near miss", ToName: "Near Miss"},
		{ID: 3, Kind: sorting.KindMerge, Key: "cleo marsh - attic box", To: "cleo marsh", ToName: "Cleo Marsh", Via: "suggestion"},
		{ID: 4, Kind: sorting.KindComputer, Key: "pixelbox", To: "pixelbox"},
		{ID: 5, Kind: sorting.KindMove, Key: "orphan vale", To: sorting.Groups},
		{ID: 6, Kind: sorting.KindHide, Key: "___wren___", To: sorting.Hidden},
		{ID: 7, Kind: sorting.KindNickname, Key: "ada quill", To: "Addy"},
		{ID: 8, Kind: sorting.KindSplit, Key: "ada quill-wren's laptop", From: "ada quill", Keys: []string{"ada quill-wren's laptop", "ada quill"}},
		{ID: 9, Kind: sorting.KindMove, Key: "bram oakes", To: sorting.Friends},
		{ID: 10, Kind: sorting.KindUndo, Ref: 9},
	}
}

// goldenRules are the rules v0.12.1 would make from goldenHistory: the
// app's own way (see app.Rules), copied here so the test stands alone.
func goldenRules(entries []sorting.Entry) Rules {
	st := sorting.Derive(entries)
	return Rules{Engine: sorting.NewEngine(sorting.ComputerRules(st.Computers), testComputerNames), State: st}
}

func TestRowsGolden(t *testing.T) {
	ix := buildPeople(t, withSplitLogs())
	got := map[string][]Person{}
	for name, r := range map[string]Rules{
		"no decisions": {Engine: sorting.NewEngine(nil, testComputerNames)},
		"decisions":    goldenRules(goldenHistory()),
	} {
		for _, avatar := range []string{"", "wren_tester"} {
			rows, err := ix.Rows(avatar, r)
			if err != nil {
				t.Fatal(err)
			}
			for i := range rows {
				rows[i].Plain = "" // since v1.2.9: how the name is typed, beside what the file has
			}
			got[name+" / "+avatar] = rows
		}
	}
	b, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if *updateRowsGolden {
		if err := os.WriteFile(rowsGoldenFile, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(rowsGoldenFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(b)+"\n" {
		t.Fatalf("the rows are not what v0.12.1 showed (%d bytes now, %d in %s)", len(b)+1, len(want), rowsGoldenFile)
	}
}
