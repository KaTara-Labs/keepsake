package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests follow Firestorm writing while Keepsake updates: lines that
// arrive in pieces, files that stay unfinished, and files rewritten in place.
// All names and lines are made up.

// clock sets the update clock to a fixed time for one test.
func clock(t *testing.T, at time.Time) {
	t.Helper()
	old := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = old })
}

// appendAt appends text to a file and sets its modification time.
func appendAt(t *testing.T, path, text string, at time.Time) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// writeAt replaces a file's content and sets its modification time.
func writeAt(t *testing.T, path, text string, at time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// count says how many archived lines contain s.
func (m *memIndex) count(s string) int {
	n := 0
	for _, r := range m.lines {
		if strings.Contains(r.Text, s) {
			n++
		}
	}
	return n
}

// A line Firestorm has only half written is not archived, and once it is
// finished it is archived exactly once (bug F1 in the v0.5.0 Windows test).
func TestHalfWrittenLineArchivedOnce(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	e.run()
	path := filepath.Join(e.logs, "wren_holloway", "Cobalt Quill.txt")
	t0 := time.Now().Add(48 * time.Hour)

	appendAt(t, path, "[2026/11/21 19:00]  Cobalt Quill: marker-half-0001 the first half of", t0)
	clock(t, t0.Add(time.Second)) // update lands while the line is unfinished
	res, idx := e.run()
	if res.LinesAdded != 0 || res.Held != 1 || idx.count("marker-half-0001") != 0 {
		t.Fatalf("a half-written line must wait: %+v, %d archived", res, idx.count("marker-half-0001"))
	}

	appendAt(t, path, " a long sentence\n", t0.Add(2*time.Second))
	clock(t, t0.Add(3*time.Second)) // finished, but the file is still busy
	res, idx = e.run()
	if res.LinesAdded != 0 || idx.count("marker-half-0001") != 0 {
		t.Fatalf("the newest message of a busy file must wait: %+v", res)
	}

	clock(t, t0.Add(2*time.Second+Grace+time.Second)) // quiet now
	res, idx = e.run()
	if res.LinesAdded != 1 || res.Held != 0 {
		t.Errorf("the finished line should be archived once it is quiet: %+v", res)
	}
	if n := idx.count("marker-half-0001"); n != 1 {
		t.Errorf("the line is archived %d times, want exactly 1", n)
	}
	var got string
	for _, r := range idx.lines {
		if strings.Contains(r.Text, "marker-half-0001") {
			got = r.Text
		}
	}
	if got != "marker-half-0001 the first half of a long sentence" {
		t.Errorf("archived text %q is not the finished line", got)
	}

	// Nothing changed since: nothing is read, nothing added.
	res, _ = e.run()
	if res.Changed != 0 || res.LinesAdded != 0 {
		t.Errorf("a quiet file read once should not be read again: %+v", res)
	}
}

// The automated Windows test (T11) step by step: five lines arrive, the last
// without its newline, then the rest of it. Every line ends up archived
// exactly once, however the updates fall.
func TestSimulatedSessionEachLineOnce(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	e.run()
	path := filepath.Join(e.logs, "orla_penhallow", "Wren Holloway-2026-11.txt")
	t0 := time.Now().Add(48 * time.Hour)
	line := func(n int) string {
		return "[2026/11/21 20:0" + string(rune('0'+n)) + "]  Wren Holloway: marker-live-" + string(rune('0'+n)) + " says hello\n"
	}

	appendAt(t, path, line(1)+line(2)+line(3)+line(4)+strings.TrimSuffix(line(5), " says hello\n"), t0)
	clock(t, t0.Add(time.Second))
	res, _ := e.run()
	if res.LinesAdded != 3 {
		t.Errorf("with the file busy, lines 1 to 3 are safe, 4 may still wrap and 5 is unfinished: %+v", res)
	}
	appendAt(t, path, " says hello\n", t0.Add(4*time.Second))
	clock(t, t0.Add(5*time.Second))
	e.run()
	clock(t, t0.Add(4*time.Second+Grace+time.Second))
	e.run()
	_, idx := e.run()
	for n := 1; n <= 5; n++ {
		if c := idx.count("marker-live-" + string(rune('0'+n))); c != 1 {
			t.Errorf("line %d archived %d times, want 1", n, c)
		}
	}
}

// A long message wraps onto extra lines with no timestamp. If those arrive
// in a second write, the message is still archived once, whole.
func TestWrappedMessageInTwoWrites(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	e.run()
	path := filepath.Join(e.logs, "wren_holloway", "Cobalt Quill.txt")
	t0 := time.Now().Add(48 * time.Hour)

	appendAt(t, path, "[2026/11/21 19:10]  Cobalt Quill: marker-wrap-0001 first part\n", t0)
	clock(t, t0.Add(time.Second))
	if res, _ := e.run(); res.LinesAdded != 0 {
		t.Fatalf("the first part must wait while the file is busy: %+v", res)
	}
	appendAt(t, path, "and the wrapped rest\n", t0.Add(2*time.Second))
	clock(t, t0.Add(2*time.Second+Grace+time.Second))
	res, idx := e.run()
	if res.LinesAdded != 1 || idx.count("marker-wrap-0001") != 1 {
		t.Fatalf("want the message once: %+v, %d", res, idx.count("marker-wrap-0001"))
	}
	for _, r := range idx.lines {
		if strings.Contains(r.Text, "marker-wrap-0001") && (r.Text != "marker-wrap-0001 first part\nand the wrapped rest" || r.Lines != 2) {
			t.Errorf("the message should hold both lines: %q (%d lines)", r.Text, r.Lines)
		}
	}
}

// A file that never gets its last newline is still read in full once it
// has been quiet for a while.
func TestUnfinishedFileReadWhenQuiet(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	e.run()
	path := filepath.Join(e.logs, "wren_holloway", "Cobalt Quill.txt")
	t0 := time.Now().Add(48 * time.Hour)
	appendAt(t, path, "[2026/11/21 19:20]  Cobalt Quill: marker-end-0001 no newline ever", t0)

	clock(t, t0.Add(time.Second))
	if res, _ := e.run(); res.LinesAdded != 0 || res.Held != 1 {
		t.Fatalf("busy: the line must wait: %+v", res)
	}
	clock(t, t0.Add(Grace+time.Second))
	res, idx := e.run()
	if res.LinesAdded != 1 || res.Held != 0 || idx.count("marker-end-0001") != 1 {
		t.Errorf("quiet: the unfinished line should be archived once: %+v", res)
	}
	if res, _ := e.run(); res.Changed != 0 {
		t.Errorf("and then left alone: %+v", res)
	}
}

// A computer whose clock is far ahead of the file's time must not hold the
// file back for ever, and neither must a file dated in the future.
func TestOddClocksDoNotHoldForever(t *testing.T) {
	for _, skew := range []time.Duration{-time.Hour, time.Hour} {
		if recent(time.Now().Add(skew)) {
			t.Errorf("a file %v away from the clock should count as quiet", skew)
		}
	}
	if !recent(now().Add(-time.Second)) {
		t.Error("a file changed a second ago is busy")
	}
}

// A file whose already archived lines keep changing (flag FL1: a list that
// Firestorm rewrites in place) does not add a new line on every update.
// Lines added at its end are still archived.
func TestRewrittenInPlaceAddsNoLinePerRewrite(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	dir := filepath.Join(e.logs, "wren_holloway")
	path := filepath.Join(dir, "Notice Board.txt")
	board := func(n int, extra string) string {
		return "[2026/11/21 10:00]  Notice Board: line one\n" +
			"[2026/11/21 10:01]  Notice Board: line two\n" +
			"[2026/11/21 10:02]  Notice Board: line three\n" +
			"[2026/11/21 10:03]  Notice Board: line four\n" +
			"[2026/11/21 10:04]  Notice Board: marker-rw counter " + string(rune('a'+n)) + "\n" + extra
	}
	t0 := time.Now().Add(-time.Hour)
	writeAt(t, path, board(0, ""), t0)
	first, _ := e.run()

	total := 0
	for n := 1; n <= 6; n++ {
		writeAt(t, path, board(n, ""), t0.Add(time.Duration(n)*time.Minute))
		res, _ := e.run()
		total += res.LinesAdded
		if n >= 2 && len(res.Rewritten) != 1 {
			t.Errorf("rewrite %d should be reported: %+v", n, res.Rewritten)
		}
	}
	_, idx := e.run()
	if total > 1 || idx.count("marker-rw") > 2 {
		t.Errorf("6 rewrites added %d lines (%d versions archived); want at most the first rewrite's one", total, idx.count("marker-rw"))
	}

	// It keeps being rewritten, but now also gains a line at the end:
	// that line is new and is archived.
	writeAt(t, path, board(7, "[2026/11/21 10:05]  Notice Board: marker-tail added at the end\n"), t0.Add(10*time.Minute))
	res, idx := e.run()
	if res.LinesAdded != 1 || idx.count("marker-tail") != 1 {
		t.Errorf("a line past the old end should be archived: %+v", res)
	}

	// Back to plain appends: the guard lifts. The appended line is archived,
	// and so is the file's last version of the rewritten line, now that it
	// has stopped changing: once per run of rewrites, never once per rewrite.
	appendAt(t, path, "[2026/11/21 10:06]  Notice Board: marker-after appended\n", t0.Add(11*time.Minute))
	res, idx = e.run()
	if res.LinesAdded != 2 || len(res.Rewritten) != 0 || idx.count("marker-after") != 1 || idx.count("marker-rw") != 3 {
		t.Errorf("an append after the rewrites should be archived normally: %+v, %d versions", res, idx.count("marker-rw"))
	}
	if first.LinesAdded == 0 {
		t.Error("the first read should archive the file")
	}
}

// A chat log the user cleared in Firestorm and that then started again is
// archived in full: one change to the archived part is never treated as a
// list being rewritten.
func TestClearedLogStartingAgainIsArchived(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	_, before := e.run()
	path := filepath.Join(e.logs, "wren_holloway", "Cobalt Quill.txt")
	t0 := time.Now().Add(-time.Hour)
	var b strings.Builder
	for n := 0; n < 40; n++ { // longer than the old file
		b.WriteString("[2026/11/22 09:" + string(rune('0'+n/10)) + string(rune('0'+n%10)) + "]  Cobalt Quill: marker-again new chat after clearing\n")
	}
	writeAt(t, path, b.String(), t0)
	res, idx := e.run()
	if res.LinesAdded != 40 || len(res.Rewritten) != 0 {
		t.Errorf("all 40 new lines should be archived: %+v", res)
	}
	if len(idx.lines) != len(before.lines)+40 {
		t.Errorf("archive should keep the old lines and add the new: %d then %d", len(before.lines), len(idx.lines))
	}
}

// Firestorm's home folder holds its debug logs, settings and per-avatar
// lists next to the chat folders. Only real chat logs are read (the v0.5.0
// Windows finding: the "logs" folder was archived as an avatar).
func TestOnlyChatLogsAreRead(t *testing.T) {
	logs := copyFixtures(t)
	old := time.Now().Add(-time.Hour)
	put := func(rel, text string) {
		p := filepath.Join(logs, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		writeAt(t, p, text, old)
	}
	put("logs/static_debug_info.log", "<?xml version=\"1.0\" ?>\n<llsd><map></map></llsd>\n")
	put("logs/Firestorm.log", "2026-11-21T10:00:00Z INFO: viewer started\n")
	put("logs/chat.txt", "[2026/11/21 10:00]  Not A Chat: inside the viewer log folder\n")
	put("user_settings/settings_firestorm.xml", "<llsd></llsd>\n")
	put("user_settings/notes.txt", "[2026/11/21 10:00]  Not A Chat: inside the settings folder\n")
	put("quill_stranger/teleport_history.txt", "{'date':d'2026-11-21T10:00:00Z','title':'Somewhere'}\n")
	put("quill_stranger/settings_per_account.xml", "<llsd></llsd>\n")
	put("wren_holloway/Region List.txt", "<?xml version=\"1.0\" ?>\n<llsd><array/></llsd>\n")

	avs, err := FindAvatars(logs)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range avs {
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "orla_penhallow,wren_holloway" {
		t.Errorf("only the two real avatar folders are avatars, got %v", names)
	}

	e := env{t: t, logs: logs, data: t.TempDir(), computer: "studio-0001"}
	res, idx := e.run()
	if res.Files != 12 { // the 11 fixture chat logs plus "Region List.txt", whose content is not a chat
		t.Errorf("want 12 candidate files, got %d", res.Files)
	}
	for _, r := range idx.lines {
		if r.Speaker == "Not A Chat" || r.ChatType == "conversations" || r.File == "Region List.txt" || strings.Contains(r.Text, "llsd") {
			t.Errorf("a non-chat line was archived: %+v", r)
		}
	}
	if res, _ := e.run(); res.Changed != 0 {
		t.Errorf("a non-chat file read once should not be read again: %+v", res)
	}
}
