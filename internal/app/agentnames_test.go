package app

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/index"
	"keepsake/internal/sorting"
)

// TestWhoIsThis (v0.99.14): one answer names every line of that person, is
// kept when the search index is rebuilt, can be undone and redone from
// Change History, and never touches the chat logs. All made up.
func TestWhoIsThis(t *testing.T) {
	const id = "0f3c1a2b-0000-4000-8000-00000000cafe"
	const link = "secondlife:///app/agent/" + id + "/about"
	logs := t.TempDir()
	dir := filepath.Join(logs, "ivy_quillon")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{
		"chat.txt":         "[2026/11/03 09:01]  " + link + ": what a lovely lantern\n[2026/11/03 09:02]  Tip Jar: thank you " + link + "\n",
		"Cobalt Quill.txt": "[2026/11/03 09:05]  Cobalt Quill: who is " + link + "?\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	before := tree(t, logs)

	count := func(q string) int {
		t.Helper()
		n, err := a.Index().Count(context.Background(), q, index.Filters{})
		if err != nil {
			t.Fatal(err)
		}
		return n.Total
	}
	expect := func(when string, named, not int) {
		t.Helper()
		if n, m := count(`"Juniper Vale"`), count(`"name not saved"`); n != named || m != not {
			t.Errorf("%s: %d lines with the name, %d without; want %d and %d", when, n, m, named, not)
		}
	}
	expect("at first", 0, 3)

	for _, bad := range []Decision{{Action: "agentname", Key: "Juniper", To: "Juniper"}, {Action: "agentname", Key: id, To: "  "},
		{Action: "agentname", Key: id, To: strings.Repeat("a", maxName+1)}} {
		if _, err := a.Decide(bad, now); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	added, err := a.Decide(Decision{Action: "agentname", Key: strings.ToUpper(id), To: " Juniper   Vale "}, now)
	if err != nil || len(added) != 1 {
		t.Fatalf("%v, %v", added, err)
	}
	expect("named", 3, 0)

	h, err := a.SortingHistory()
	if err != nil || len(h.Entries) != 1 || h.Entries[0].Kind != sorting.KindAgentName || h.Entries[0].Name != "Juniper Vale" || !h.Entries[0].Current {
		t.Fatalf("history: %+v, %v", h.Entries, err)
	}
	if pv := previewUndo(t, a, added[0].ID); pv.Nothing || len(pv.Changes) != 1 || !strings.Contains(pv.Changes[0], "Juniper Vale") {
		t.Errorf("undo box: %+v", pv)
	}
	if err := a.StartRebuild(); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	expect("after a rebuild", 3, 0)

	mustDecide(t, a, Decision{Action: "undo", ID: added[0].ID})
	expect("undone", 0, 3)
	mustDecide(t, a, Decision{Action: "redo", ID: added[0].ID})
	expect("redone", 3, 0)

	b, err := os.ReadFile(sorting.Path(a.Config().DataDir, a.Computer.ID))
	if err != nil || !strings.Contains(string(b), `"version": 7`) {
		t.Errorf("an older Keepsake could rewrite the file: %v", err)
	}
	if after := tree(t, logs); !maps.Equal(before, after) {
		t.Error("the chat logs changed")
	}
}
