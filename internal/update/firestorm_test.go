package update

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Firestorm's "Add date stamp to transcript filenames" writes one nearby
// chat file per day ("chat-2026-11-20.txt") and one file per month for each
// IM, group and conference. Every day's file is read, they all count as the
// one nearby chat, and time-only lines take their date from the file name.
// All names and lines are made up.
func TestDateStampedFileNames(t *testing.T) {
	logs := filepath.Join(t.TempDir(), "logs")
	dir := filepath.Join(logs, "ivy_marchetti")
	os.MkdirAll(dir, 0o755)
	files := map[string]string{
		"chat-2026-11-20.txt":                 "[21:00]  Ivy Marchetti: marker-day-one evening\n",
		"chat-2026-11-21.txt":                 "[09:15]  Rowan Ellery: marker-day-two morning\n",
		"Rowan Ellery-2026-11.txt":            "[2026/11/21 09:20]  Rowan Ellery: marker-month-im hello\n",
		"Midnight Market (group)-2026-11.txt": "[2026/11/21 09:30]  Cobalt Quill: marker-month-group stalls open\n",
	}
	for name, text := range files {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	e := env{t: t, logs: logs, data: t.TempDir(), computer: "studio-0001"}
	res, idx := e.run()
	if res.LinesAdded != 4 {
		t.Fatalf("want all 4 lines, got %+v", res)
	}
	for _, r := range idx.lines {
		switch r.Text {
		case "marker-day-one evening":
			if r.Chat != "Nearby chat" || r.ChatType != "nearby" || r.Date != "2026-11-20" {
				t.Errorf("day one: %+v", r)
			}
		case "marker-day-two morning":
			if r.Chat != "Nearby chat" || r.ChatType != "nearby" || r.Date != "2026-11-21" {
				t.Errorf("day two: %+v", r)
			}
		case "marker-month-im hello":
			if r.Chat != "Rowan Ellery" || r.ChatType != "im" {
				t.Errorf("monthly IM: %+v", r)
			}
		}
	}
	if len(res.Activity) != 1 || res.Activity[0].Nearby != 2 || res.Activity[0].IMs != 2 {
		t.Errorf("activity: %+v", res.Activity)
	}
}

// The local chat warning: only for an avatar in use whose nearby chat is
// missing or stopped long before its IMs did.
func TestNearbyMissing(t *testing.T) {
	now := time.Date(2026, 11, 22, 16, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	tests := []struct {
		name string
		a    Activity
		want bool
	}{
		{"IMs today, no nearby chat file", Activity{IMs: 3, NewestIM: now.Add(-time.Hour)}, true},
		{"IMs today, nearby chat today", Activity{IMs: 3, NewestIM: now, Nearby: 1, NewestNearby: now.Add(-time.Hour)}, false},
		{"IMs today, nearby chat a month old", Activity{IMs: 3, NewestIM: now, Nearby: 1, NewestNearby: now.Add(-30 * day)}, true},
		{"IMs today, nearby chat three days old", Activity{IMs: 3, NewestIM: now, Nearby: 1, NewestNearby: now.Add(-3 * day)}, false},
		{"avatar not used for months", Activity{IMs: 3, NewestIM: now.Add(-90 * day)}, false},
		{"nothing at all", Activity{}, false},
		{"only nearby chat", Activity{Nearby: 1, NewestNearby: now}, false},
	}
	for _, tc := range tests {
		if got := NearbyMissing(tc.a, now); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
