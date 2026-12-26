package index

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"keepsake/internal/sorting"
)

// copyLogs add names to the made-up logs that only some built-in rules
// care about: a "(group)" tag written in capitals, a group chat with no
// tag, nearby chat, a dated copy, a
// "[conflicted 2]" copy and a second copy from another computer ("-2").
var copyLogs = map[string]string{
	"wren_tester/Harbour Club (GROUP).txt":     "[2026/05/01 10:00]  Juno Brightwell: capitals\n",
	"wren_tester/Conference 3c4d5e6f.txt":      "[2026/05/02 10:00]  Bram Oakes: an ad-hoc chat\n",
	"wren_tester/chat.txt":                     "[2026/05/03 10:00]  Fern Moss: nearby\n",
	"wren_tester/Ada Quill-2026-01.txt":        "[2026/01/03 10:00]  Ada Quill: dated copy\n",
	"wren_tester/Ada Quill [conflicted 2].txt": "[2026/01/04 10:00]  Ada Quill: conflicted copy\n",
	"wren_tester/Bram Oakes-Studio9-2.txt":     "[2026/01/05 10:00]  Bram Oakes: second copy from a computer\n",
}

// rowsSeen is what the user sees of the rows: each log name with its
// row, the row's name and its tab, for every avatar.
func rowsSeen(t *testing.T, ix *Index, r Rules) []string {
	t.Helper()
	var out []string
	for _, avatar := range []string{"", "wren_tester", "ivy_quillon"} {
		rows, err := ix.Rows(avatar, r)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range rows {
			for _, n := range p.Names {
				out = append(out, fmt.Sprintf("%s | %s | %s | %s | %s", avatar, n.Name, p.Key, p.Name, p.Place))
			}
		}
	}
	sort.Strings(out)
	return out
}

// TestBuiltinCopiesAreExact (v0.13.2): every built-in rule the Rules page
// offers to copy gives exactly the same rows when it is turned off and
// its copy added as a rule of the user's; the others offer no copy.
func TestBuiltinCopiesAreExact(t *testing.T) {
	logs := withSplitLogs()
	for k, v := range copyLogs {
		logs[k] = v
	}
	ix := buildPeople(t, logs)
	base := sorting.NewEngine(nil, testComputerNames)
	want := rowsSeen(t, ix, Rules{Engine: base})
	copies := 0
	for _, b := range base.BuiltinList() {
		w := sorting.BuiltinWords(b)
		if w.Copy == nil {
			continue
		}
		copies++
		if err := w.Copy.Check(); err != nil {
			t.Errorf("%s: the copy cannot be saved: %v", b.ID, err)
			continue
		}
		e := sorting.NewEngine([]sorting.Rule{w.Copy.Rule("rule:1")}, testComputerNames).TurnOff(map[string]bool{b.ID: true})
		got := rowsSeen(t, ix, Rules{Engine: e})
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			for i := range want {
				if i >= len(got) || got[i] != want[i] {
					t.Errorf("%s: the copy changes the rows (first difference: %q)", b.ID, want[i])
					break
				}
			}
			if len(got) != len(want) {
				t.Errorf("%s: %d names, want %d", b.ID, len(got), len(want))
			}
		}
	}
	if copies == 0 {
		t.Error("no built-in rule offers a copy")
	}
}
