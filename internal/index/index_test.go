package index

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/parser"
	"keepsake/internal/query"
	"keepsake/internal/update"
)

const fixtures = "../../testdata/logs"

// TestMain reads every fixture in full: the tests do not simulate Firestorm
// still writing a file (the update package tests do that).
func TestMain(m *testing.M) {
	update.Grace = 0
	os.Exit(m.Run())
}

// build archives the made-up logs into a fresh data location and indexes
// them, the way the app does on launch.
func build(t *testing.T) (*Index, string) {
	t.Helper()
	data := t.TempDir()
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	nb, _ := archive.OpenNotebook(data, "studio-0001")
	ms, _ := archive.LoadManifests(data, "studio-0001", "Studio")
	res, err := update.Run(context.Background(), []string{fixtures}, nb, ms, ix, nil)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("update: %v %v", err, res.Problems)
	}
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	return ix, data
}

func TestSearch(t *testing.T) {
	ix, _ := build(t)
	tests := []struct {
		q            string
		f            Filters
		total, chats int
	}{
		{"lighthouse", Filters{}, 5, 4},
		{"LightHouse", Filters{}, 5, 4},
		{"lighthouse AND (boots OR coat) NOT bot", Filters{}, 2, 2},
		{`"new boots"`, Filters{}, 1, 1},
		{"cafe", Filters{}, 1, 1}, // accents ignored: finds "café"
		{"b?ots", Filters{}, 4, 3},
		{"light*", Filters{}, 6, 4}, // also "lights"
		{"boots NEAR/3 lighthouse", Filters{}, 1, 1},
		{"boots NEAR lighthouse", Filters{}, 2, 2},
		{"/b[o0]{2}ts/", Filters{}, 4, 3},
		{"from:Sable", Filters{}, 4, 2},
		{`from:"Juniper Vale" type:conference`, Filters{}, 1, 1},
		{"type:group", Filters{}, 5, 1},
		{"in:market coat", Filters{}, 2, 1},
		{"avatar:orla lighthouse", Filters{}, 2, 2},
		{"before:2026-11 lighthouse", Filters{}, 2, 2},
		{"after:2026-10 lighthouse", Filters{}, 3, 3},
		{"lol", Filters{}, 2, 1}, // the two identical lines are both kept
		{"conflict copy", Filters{}, 1, 1},
		{"9", Filters{}, 1, 1}, // too short for the trigram index: found via LIKE
		{"lighthouse", Filters{Avatar: "wren_holloway"}, 3, 2},
		{"lighthouse", Filters{Type: "im"}, 4, 3},
		{"", Filters{Person: "orla"}, 3, 2},
		// Typed names ignore accents both ways: "Zoe" finds "Zoë", and an
		// accented "Wrén" finds the plain "Wren".
		{"from:Zoe", Filters{}, 2, 1},
		{"from:Zoë", Filters{}, 2, 1},
		{"from:ZOE\u0308", Filters{}, 2, 1}, // typed as e plus a separate accent
		{`in:"zoe ashgrove"`, Filters{}, 3, 1},
		{"", Filters{Person: "Zoe"}, 2, 1},
		{"avatar:wrén lighthouse", Filters{}, 3, 2},
		{"from:Wrén lighthouse", Filters{}, 2, 2},
		{"lighthouse", Filters{Since: "2026-11-01", Until: "2026-11-14"}, 2, 2},
		{"", Filters{Regex: `^remember`}, 1, 1},
		{"Offline", Filters{}, 1, 1},
		{"Offline", Filters{HideSystem: true}, 0, 0},
		{"NOT lighthouse", Filters{Avatar: "orla_penhallow"}, 4, 2},
	}
	for _, tc := range tests {
		res, err := searchAll(ix, tc.q, tc.f)
		if err != nil {
			t.Errorf("Search(%q, %+v): %v", tc.q, tc.f, err)
			continue
		}
		if res.Total != tc.total || res.Chats != tc.chats {
			var got []string
			for _, l := range res.Lines {
				got = append(got, l.Chat+": "+l.Text)
			}
			t.Errorf("Search(%q, %+v) = %d in %d chats, want %d in %d\n  %s", tc.q, tc.f, res.Total, res.Chats, tc.total, tc.chats, strings.Join(got, "\n  "))
		}
	}
}

func TestSearchOrderAndHighlight(t *testing.T) {
	ix, _ := build(t)
	res, _, err := ix.Search(context.Background(), "lighthouse", Filters{}, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 2 || res.Lines[0].Day != "2026-11-16" || res.Lines[1].Day != "2026-11-14" {
		t.Fatalf("want newest first, paged to 2: %+v", res.Lines)
	}
	hit := false
	for _, p := range res.Lines[0].Parts {
		hit = hit || (p.Hit && p.Text == "lighthouse")
	}
	if !hit {
		t.Errorf("match should be highlighted: %+v", res.Lines[0].Parts)
	}
	next, _, _ := ix.Search(context.Background(), "lighthouse", Filters{}, 2, 2)
	if next.Lines[0].ID == res.Lines[1].ID {
		t.Error("second page should continue after the first")
	}
}

func TestSearchUserErrors(t *testing.T) {
	ix, _ := build(t)
	for _, q := range []string{"(boots", "/[unclosed/"} {
		_, _, err := ix.Search(context.Background(), q, Filters{}, 0, 10)
		var qe *query.Error
		if !errors.As(err, &qe) {
			t.Errorf("Search(%q) should give a user-facing error, got %v", q, err)
		}
	}
}

func TestReadingPane(t *testing.T) {
	ix, _ := build(t)
	res, _, _ := ix.Search(context.Background(), `"meet at the lighthouse"`, Filters{}, 0, 1)
	anchor := res.Lines[0]

	before, more, err := ix.Neighbors(anchor.ID, true, 3)
	if err != nil || !more || len(before) != 3 {
		t.Fatalf("want 3 earlier lines and more beyond: %v %v %d", err, more, len(before))
	}
	// The line that only survives in the conflict copy sits in time order.
	if before[2].Text != "only in the conflict copy: bring tea" || before[1].Time != "20:40" {
		t.Errorf("unexpected earlier lines: %+v", before)
	}
	// Going far enough back crosses into the October log of the same chat.
	all, _, _ := ix.Neighbors(anchor.ID, true, 100)
	if all[0].Day != "2026-10-30" || len(all) != 7 {
		t.Errorf("conversation should span both monthly files: first %+v, %d lines", all[0], len(all))
	}
	after, more, _ := ix.Neighbors(anchor.ID, false, 100)
	if more || len(after) != 7 || after[len(after)-1].Kind != "system" {
		t.Errorf("unexpected later lines: %d %v", len(after), more)
	}
	day, _ := ix.Day(anchor.ID)
	if len(day) != 12 { // 11 entries in the main log plus the conflict-copy line
		t.Errorf("whole day should have 12 lines, got %d", len(day))
	}

	src, _ := ix.Sources(before[0]) // "did you see the new sim": also in the conflict copy
	if len(src) != 2 || src[0].File != "Maple Fairweather-2026-11.txt" || !strings.Contains(src[1].File, "conflicted copy") {
		t.Errorf("want both copies listed, main file first: %+v", src)
	}
}

func TestRawFileRebuildsOriginals(t *testing.T) {
	ix, data := build(t)
	for _, av := range []string{"wren_holloway", "orla_penhallow"} {
		files, _ := os.ReadDir(filepath.Join(fixtures, av))
		for _, f := range files {
			if !parser.Archived(av, f.Name()) {
				continue // conversation.log is not a chat log and is not read
			}
			want, _ := os.ReadFile(filepath.Join(fixtures, av, f.Name()))
			got, err := ix.RawFile(data, av, f.Name())
			if err != nil || got != string(want) {
				t.Errorf("%s/%s does not rebuild byte for byte (%v)", av, f.Name(), err)
			}
		}
	}
}

func TestRebuildGivesSameIndex(t *testing.T) {
	ix, data := build(t)
	before, _ := ix.Stats()
	if err := ix.Rebuild(); err != nil {
		t.Fatal(err)
	}
	if s, _ := ix.Stats(); s.Lines != 0 {
		t.Fatal("rebuild should start empty")
	}
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	after, _ := ix.Stats()
	if after.Lines != before.Lines || after.Chats != before.Chats || len(after.Avatars) != 2 {
		t.Errorf("rebuilt index differs: %+v vs %+v", after, before)
	}
}

// A search the page has given up on stops instead of running on.
func TestSearchCancelled(t *testing.T) {
	ix, _ := build(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := ix.Search(ctx, "the", Filters{}, 0, 50); err == nil {
		t.Error("a cancelled search should stop with an error")
	}
	if _, err := ix.Count(ctx, "/th[ae]n/", Filters{}); err == nil {
		t.Error("a cancelled count should stop with an error")
	}
}

// An index made by an earlier version is replaced, and the app is told why.
func TestOpenUpgradesOldIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	old, err := open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec(`CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL); INSERT INTO meta VALUES('schema', '2')`); err != nil {
		t.Fatal(err)
	}
	old.db.Close()
	ix, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	if !ix.Created || !ix.Upgraded || ix.Built() {
		t.Errorf("old index should be rebuilt and flagged: created=%v upgraded=%v built=%v", ix.Created, ix.Upgraded, ix.Built())
	}
	again, err := Open(filepath.Join(t.TempDir(), "new.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if !again.Created || again.Upgraded {
		t.Error("a brand new index is created, not upgraded")
	}
}

// The regex literal that narrows a search must be text every match
// contains, and never letters the trigram index may fold differently.
func TestRegexLiteral(t *testing.T) {
	for p, want := range map[string]string{
		"(?i)remember":       "remember",
		"(?i)^remember the":  "remember the",
		"(?i)th[ae]n":        "",
		"(?i)lighthouse|fog": "",
		"(?i)(light)?house":  "hou", // "house" is always there; s is left out
		"(?i)a+bcd":          "bcd",
		"(?i)bricks":         "bric", // k and s are left out
		"(?i)café au":        "caf",
		"(?i)ab":             "",
		"(?i)x{3}":           "",
	} {
		// Case-insensitive letters come back in upper case, which the
		// index matches the same way.
		if got := strings.ToLower(regexLiteral(p)); got != want {
			t.Errorf("regexLiteral(%q) = %q, want %q", p, got, want)
		}
	}
}

// Versions before 0.5.1 also archived Firestorm's viewer logs (the "logs"
// folder, counted as an avatar) and its conversation list. Those lines stay
// in the archive but are left out of search and the avatar list.
func TestOldNonChatLinesHidden(t *testing.T) {
	ix, data := build(t)
	before, _ := ix.Stats()
	nb, _ := archive.OpenNotebook(data, "studio-0001")
	w, _ := nb.NewWriter()
	old := []struct{ avatar, file, chat, typ, text string }{
		{"logs", "static_debug_info.log", "static_debug_info.log", "im", "junkmarker viewer debug line"},
		{"logs", "chat.txt", "Nearby chat", "nearby", "junkmarker in the logs folder"},
		{"wren_holloway", "conversation.log", "Conversation list", "conversations", "junkmarker conversation row"},
		{"wren_holloway", "teleport_history.txt", "teleport_history", "im", "junkmarker teleport list"},
	}
	for i, o := range old {
		info := parser.FileInfo{Chat: o.chat, Type: parser.ChatType(o.typ)}
		e := parser.Entry{Line: 1, Lines: 1, Raw: o.text + "\n", Kind: parser.KindRaw, Text: o.text, DateSource: parser.DateUnknown, Occurrence: i}
		if err := w.Add(archive.LineRecord(o.avatar, o.file, info, e)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	after, _ := ix.Stats()
	if after.Lines != before.Lines || len(after.Avatars) != 2 {
		t.Errorf("old non-chat lines should not be indexed: %d lines and %v, had %d", after.Lines, after.Avatars, before.Lines)
	}
	if c, _ := ix.Count(context.Background(), "junkmarker", Filters{}); c.Total != 0 {
		t.Errorf("old non-chat lines are searchable: %+v", c)
	}
	// They are still in the archive.
	n := 0
	chunks, _ := archive.ListChunks(data)
	for _, c := range chunks {
		archive.ReadChunk(data, c, func(r archive.Record) error {
			if strings.Contains(r.Text, "junkmarker") {
				n++
			}
			return nil
		})
	}
	if n != len(old) {
		t.Errorf("the archive should still hold all %d old lines, has %d", len(old), n)
	}
}
