package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixture reads one of the made-up logs in testdata/logs.
func fixture(t *testing.T, avatar, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "logs", avatar, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestClassifyFile(t *testing.T) {
	siblings := map[string]bool{"room.txt": true, "maple fairweather-2026-11.txt": true}
	tests := []struct {
		name string
		want FileInfo
	}{
		{"Maple Fairweather.txt", FileInfo{Chat: "Maple Fairweather", Type: TypeIM}},
		{"Maple Fairweather-2026-11.txt", FileInfo{Chat: "Maple Fairweather", Type: TypeIM, DateHint: "2026-11"}},
		{"chat-2026-11-20.txt", FileInfo{Chat: "Nearby chat", Type: TypeNearby, DateHint: "2026-11-20"}},
		{"chat.txt", FileInfo{Chat: "Nearby chat", Type: TypeNearby}},
		{"Midnight Market (group)-2026-11.txt", FileInfo{Chat: "Midnight Market", Type: TypeGroup, DateHint: "2026-11"}},
		{"Conference 4f1c9a2e.txt", FileInfo{Chat: "Conference 4f1c9a2e", Type: TypeConference}},
		{"conversation.log", FileInfo{Chat: "Conversation list", Type: TypeConversations}},
		{"Maple Fairweather-2026-11 (Wren Holloway's conflicted copy 2026-11-15).txt",
			FileInfo{Chat: "Maple Fairweather", Type: TypeIM, DateHint: "2026-11", Copy: "(Wren Holloway's conflicted copy 2026-11-15)"}},
		{"Maple Fairweather.sync-conflict-20261112-101010-ABC1234.txt",
			FileInfo{Chat: "Maple Fairweather", Type: TypeIM, Copy: ".sync-conflict-20261112-101010-ABC1234"}},
		{"Zoe\u0308 Ashgrove-DESKTOP-7Q2K9LM.txt", FileInfo{Chat: "Zoë Ashgrove", Type: TypeIM, Copy: "-DESKTOP-7Q2K9LM"}},
		// Ambiguous suffixes count as copies only next to the original.
		{"Room 2.txt", FileInfo{Chat: "Room", Type: TypeIM, Copy: "2"}},
		{"Lantern 2.txt", FileInfo{Chat: "Lantern 2", Type: TypeIM}},
		{"Maple Fairweather-2026-11-STUDIO.txt", FileInfo{Chat: "Maple Fairweather", Type: TypeIM, DateHint: "2026-11", Copy: "-STUDIO"}},
		{"Sky-Harbor.txt", FileInfo{Chat: "Sky-Harbor", Type: TypeIM}},
		// Firestorm's "Logs & Transcripts" choices. "Add date stamp to
		// transcript filenames" gives one nearby chat file per day and one
		// IM, group or conference file per month; without "Use legacy file
		// name format" a person's file is named by account name instead of
		// display name. Every combination is read.
		{"chat-2026-11-21.txt", FileInfo{Chat: "Nearby chat", Type: TypeNearby, DateHint: "2026-11-21"}},
		{"Conference 4f1c9a2e-2026-11.txt", FileInfo{Chat: "Conference 4f1c9a2e", Type: TypeConference, DateHint: "2026-11"}},
		{"maple_fairweather.txt", FileInfo{Chat: "maple_fairweather", Type: TypeIM}},
		{"maple.fairweather-2026-11.txt", FileInfo{Chat: "maple.fairweather", Type: TypeIM, DateHint: "2026-11"}},
	}
	for _, tc := range tests {
		if got := ClassifyFile(tc.name, siblings); got != tc.want {
			t.Errorf("ClassifyFile(%q)\n got  %+v\n want %+v", tc.name, got, tc.want)
		}
	}
}

func TestParseLineShapes(t *testing.T) {
	tests := []struct {
		name, line string
		want       Entry
	}{
		{"full stamp", "[2026/11/14 20:42]  Maple Fairweather: hello there\n",
			Entry{Stamp: "2026/11/14 20:42", Date: "2026-11-14", Time: "20:42", DateSource: DateWritten, Speaker: "Maple Fairweather", Kind: KindMessage, Text: "hello there"}},
		{"seconds", "[2026/11/09 14:10:05]  Juniper Vale: hi\n",
			Entry{Stamp: "2026/11/09 14:10:05", Date: "2026-11-09", Time: "14:10:05", DateSource: DateWritten, Speaker: "Juniper Vale", Kind: KindMessage, Text: "hi"}},
		{"12-hour", "[2026/09/12 8:05 PM]  Cobalt Quill: dance?\r\n",
			Entry{Stamp: "2026/09/12 8:05 PM", Date: "2026-09-12", Time: "20:05", DateSource: DateWritten, Speaker: "Cobalt Quill", Kind: KindMessage, Text: "dance?"}},
		{"midnight 12-hour", "[2026/09/12 12:15 AM]  Cobalt Quill: late\n",
			Entry{Stamp: "2026/09/12 12:15 AM", Date: "2026-09-12", Time: "00:15", DateSource: DateWritten, Speaker: "Cobalt Quill", Kind: KindMessage, Text: "late"}},
		{"time only", "[23:58]  Sable Rook: almost\n",
			Entry{Stamp: "23:58", Time: "23:58", DateSource: DateUnknown, Speaker: "Sable Rook", Kind: KindMessage, Text: "almost"}},
		{"colon in text", "[2026/11/14 20:46]  Maple Fairweather: note: ferry at 9\n",
			Entry{Stamp: "2026/11/14 20:46", Date: "2026-11-14", Time: "20:46", DateSource: DateWritten, Speaker: "Maple Fairweather", Kind: KindMessage, Text: "note: ferry at 9"}},
		{"empty message", "[2026/11/14 20:46]  Maple Fairweather:\n",
			Entry{Stamp: "2026/11/14 20:46", Date: "2026-11-14", Time: "20:46", DateSource: DateWritten, Speaker: "Maple Fairweather", Kind: KindMessage, Text: ""}},
		{"emote of chat partner", "[2026/11/14 20:43]  Maple Fairweather waves\n",
			Entry{Stamp: "2026/11/14 20:43", Date: "2026-11-14", Time: "20:43", DateSource: DateWritten, Speaker: "Maple Fairweather", Kind: KindEmote, Text: "Maple Fairweather waves"}},
		{"notice", "[2026/11/14 23:10]  Maple Fairweather is Offline\n",
			Entry{Stamp: "2026/11/14 23:10", Date: "2026-11-14", Time: "23:10", DateSource: DateWritten, Speaker: "Maple Fairweather", Kind: KindSystem, Text: "Maple Fairweather is Offline"}},
		{"unknown no-colon line", "[2026/11/14 23:11]  The region is restarting\n",
			Entry{Stamp: "2026/11/14 23:11", Date: "2026-11-14", Time: "23:11", DateSource: DateWritten, Kind: KindSystem, Text: "The region is restarting"}},
		{"bad date is not a stamp", "[2026/13/40 20:42]  Maple Fairweather: hi\n",
			Entry{Kind: KindRaw, DateSource: DateUnknown, Text: "[2026/13/40 20:42]  Maple Fairweather: hi"}},
	}
	info := FileInfo{Chat: "Maple Fairweather", Type: TypeIM}
	for _, tc := range tests {
		got := Parse([]byte(tc.line), info, nil)
		if len(got) != 1 {
			t.Fatalf("%s: got %d entries, want 1", tc.name, len(got))
		}
		tc.want.Line, tc.want.Lines, tc.want.Raw = 1, 1, tc.line
		if got[0] != tc.want {
			t.Errorf("%s:\n got  %+v\n want %+v", tc.name, got[0], tc.want)
		}
	}
}

// The archive rule depends on this: joining every entry's Raw must give back
// the original file exactly, for every fixture.
func TestParseKeepsEveryByte(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "logs")
	files, _ := filepath.Glob(filepath.Join(root, "*", "*"))
	if len(files) == 0 {
		t.Fatal("no fixtures found")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		lines := 0
		for _, e := range Parse(data, ClassifyFile(filepath.Base(f), nil), nil) {
			b.WriteString(e.Raw)
			lines += e.Lines
		}
		if b.String() != string(data) {
			t.Errorf("%s: rebuilt text differs from original", filepath.Base(f))
		}
		if want := strings.Count(string(data), "\n"); lines != want {
			t.Errorf("%s: entries cover %d lines, file has %d", filepath.Base(f), lines, want)
		}
	}
}

func TestParseMultiLineAndRepeats(t *testing.T) {
	name := "Maple Fairweather-2026-11.txt"
	entries := Parse(fixture(t, "wren_holloway", name), ClassifyFile(name, nil), []string{"Wren Holloway"})

	var list *Entry
	var lols []Entry
	for i, e := range entries {
		if strings.HasPrefix(e.Text, "packing list:") {
			list = &entries[i]
		}
		if e.Text == "lol" {
			lols = append(lols, e)
		}
	}
	if list == nil || list.Lines != 5 || list.Line != 7 || list.Text != "packing list:\nwarm coat\nlantern\n\nthe good boots" {
		t.Errorf("multi-line message not joined: %+v", list)
	}
	if len(lols) != 2 || lols[0].Occurrence != 0 || lols[1].Occurrence != 1 {
		t.Errorf("repeated lines should both be kept with occurrence 0 and 1: %+v", lols)
	}
}

func TestParseTimeOnlyDates(t *testing.T) {
	name := "chat-2026-11-20.txt"
	entries := Parse(fixture(t, "wren_holloway", name), ClassifyFile(name, nil), nil)
	want := []struct {
		kind Kind
		date string
		src  DateSource
	}{
		{KindRaw, "", DateUnknown},                // "Logging started", BOM stripped from Text
		{KindMessage, "2026-11-20", DateInferred}, // date from file name
		{KindMessage, "2026-11-20", DateInferred},
		{KindMessage, "2026-11-21", DateInferred}, // clock went back: midnight passed
	}
	if len(entries) != len(want) {
		t.Fatalf("got %d entries, want %d", len(entries), len(want))
	}
	for i, w := range want {
		e := entries[i]
		if e.Kind != w.kind || e.Date != w.date || e.DateSource != w.src {
			t.Errorf("entry %d: got kind %s date %q (%s), want %s %q (%s)", i, e.Kind, e.Date, e.DateSource, w.kind, w.date, w.src)
		}
	}
	if entries[0].Text != "Logging started" || !strings.HasPrefix(entries[0].Raw, "\uFEFF") {
		t.Errorf("byte-order mark should be kept in Raw and dropped from Text: %+v", entries[0])
	}
}

func TestParseMonthHintOnly(t *testing.T) {
	entries := Parse([]byte("[20:42]  Maple Fairweather: hi\n"), FileInfo{Chat: "Maple Fairweather", Type: TypeIM, DateHint: "2026-11"}, nil)
	if entries[0].Date != "2026-11" || entries[0].DateSource != DateInferred {
		t.Errorf("month-only hint should give a month-only date: %+v", entries[0])
	}
}

func TestParseConversationLog(t *testing.T) {
	entries := Parse(fixture(t, "wren_holloway", "conversation.log"), ClassifyFile("conversation.log", nil), nil)
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	for _, e := range entries {
		if e.Kind != KindSystem || e.Speaker != "" || e.Date == "" {
			t.Errorf("conversation.log rows should be dated system entries: %+v", e)
		}
	}
}

func TestParseUnstampedTopLines(t *testing.T) {
	entries := Parse([]byte("first\nsecond\n[2026/11/14 20:42]  A B: hi\nmore\n"), FileInfo{Chat: "A B", Type: TypeIM}, nil)
	if len(entries) != 3 || entries[0].Text != "first" || entries[1].Text != "second" || entries[2].Text != "hi\nmore" {
		t.Errorf("unexpected entries: %+v", entries)
	}
}

func TestParseNoTrailingNewline(t *testing.T) {
	data := "[2026/11/14 20:42]  A B: hi\n[2026/11/14 20:43]  A B: still typing"
	entries := Parse([]byte(data), FileInfo{Chat: "A B", Type: TypeIM}, nil)
	if len(entries) != 2 || entries[1].Raw != "[2026/11/14 20:43]  A B: still typing" {
		t.Errorf("last line without newline should be kept as is: %+v", entries)
	}
}

func TestIsChatLog(t *testing.T) {
	for name, want := range map[string]bool{
		"chat.txt":                            true,
		"Maple Fairweather-2026-11.txt":       true,
		"Midnight Market (group)-2026-11.txt": true,
		"Conference 4f1c9a2e.txt":             true,
		"Zoë Ashgrove.TXT":                    true,
		"conversation.log":                    false, // Firestorm's conversation list, rewritten in place
		"Conversation.LOG":                    false,
		"static_debug_info.log":               false, // viewer log
		"Firestorm.log":                       false,
		"teleport_history.txt":                false,
		"typed_locations.txt":                 false,
		"search_history.txt":                  false,
		"settings_per_account.xml":            false,
		".hidden.txt":                         false,
		"notes":                               false,
	} {
		if got := IsChatLog(name); got != want {
			t.Errorf("IsChatLog(%q) = %v, want %v", name, got, want)
		}
	}
	for name, want := range map[string]bool{
		"wren_holloway": true, "logs": false, "Logs": false, "user_settings": false,
		"browser_profile": false, ".cache": false,
	} {
		if got := IsAvatarFolderName(name); got != want {
			t.Errorf("IsAvatarFolderName(%q) = %v, want %v", name, got, want)
		}
	}
	if Archived("logs", "chat.txt") || Archived("wren_holloway", "conversation.log") || !Archived("wren_holloway", "chat.txt") {
		t.Error("Archived should follow the folder and file rules")
	}
}

func TestLooksLikeChat(t *testing.T) {
	for in, want := range map[string]bool{
		"[2026/11/14 20:42]  A B: hi\n":      true,
		"\uFEFF[20:42]  A B: hi\n":           true,
		"A B: timestamps switched off\n":     true,
		"":                                   true,
		"<?xml version=\"1.0\" ?>\n<llsd>":   false,
		"\uFEFF  <llsd><array>":              false,
		"{'date':d'2026-11-14T20:42:00Z'}\n": false,
		"\n\n{\"region\":\"somewhere\"}\n":   false,
	} {
		if got := LooksLikeChat([]byte(in)); got != want {
			t.Errorf("LooksLikeChat(%q) = %v, want %v", in, got, want)
		}
	}
}

// Holding back the end of a file that is still being written relies on
// this: parsing only the first entries of a file gives exactly those
// entries, fingerprints and all, so reading the rest later adds the held
// entries and changes nothing that was already archived.
func TestParsePrefixGivesSameEntries(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "logs")
	avatars, _ := os.ReadDir(dir)
	for _, av := range avatars {
		files, _ := os.ReadDir(filepath.Join(dir, av.Name()))
		for _, f := range files {
			data := fixture(t, av.Name(), f.Name())
			info := ClassifyFile(f.Name(), nil)
			full := Parse(data, info, []string{"Wren Holloway"})
			cut := 0
			for n := 0; n < len(full); n++ {
				part := Parse(data[:cut], info, []string{"Wren Holloway"})
				if len(part) != n {
					t.Fatalf("%s: prefix of %d entries parsed as %d", f.Name(), n, len(part))
				}
				for i := range part {
					if part[i] != full[i] {
						t.Errorf("%s: entry %d differs when the file is cut after %d entries:\n %+v\n %+v", f.Name(), i, n, part[i], full[i])
					}
				}
				cut += len(full[n].Raw)
			}
		}
	}
}
