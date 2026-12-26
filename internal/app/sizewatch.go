package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"keepsake/internal/places"
)

// SizeWatch is the archive's size and whether it is getting big (spec 5e).
// Big files in a cloud-synced folder can slow syncing and the computer, so
// the levels apply to synced folders; a local folder only gets a soft
// disk-space note. Only the archive counts: the search index is kept apart
// and never syncs.
type SizeWatch struct {
	Bytes  int64   `json:"bytes"`
	Cloud  string  `json:"cloud,omitempty"` // the sync service holding the archive, if any
	Level  string  `json:"level,omitempty"` // "", "notice", "warning", or "disk" for a big local folder
	Notice int64   `json:"notice"`
	Warn   int64   `json:"warn"`
	Growth *Growth `json:"growth,omitempty"`
}

// Growth is how much the archive grew over the last Days days.
type Growth struct {
	Bytes int64 `json:"bytes"`
	Days  int   `json:"days"`
}

// historyName keeps one archive size per day on this computer, for growth.
const historyName = "size-history.json"

type sizePoint struct {
	Day   string `json:"day"` // YYYY-MM-DD
	Bytes int64  `json:"bytes"`
}

// keepDays is how much size history is kept.
const keepDays = 400

// checkSize measures the archive, records today's size and works out the
// level and growth. It never fails: a size that cannot be measured simply
// gives no warning.
func (a *App) checkSize(cfg Config) *SizeWatch {
	size, err := places.Size(cfg.DataDir)
	if err != nil {
		return nil
	}
	w := &SizeWatch{Bytes: size, Notice: cfg.Settings.Notice(), Warn: cfg.Settings.Warn()}
	w.Cloud, _ = places.Cloud(cfg.DataDir)
	switch {
	case w.Cloud != "" && size >= w.Warn:
		w.Level = "warning"
	case w.Cloud != "" && size >= w.Notice:
		w.Level = "notice"
	case w.Cloud == "" && size >= w.Warn:
		w.Level = "disk"
	}
	w.Growth = recordSize(cfg.StateDir, size, time.Now())
	return w
}

// recordSize adds today's size to the history and returns the growth since
// about a month ago, or since the oldest day known if that is more recent.
func recordSize(home string, size int64, now time.Time) *Growth {
	path := filepath.Join(home, historyName)
	var hist []sizePoint
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &hist)
	}
	today := now.Format(time.DateOnly)
	n := len(hist)
	same := n > 0 && hist[n-1].Day == today && hist[n-1].Bytes == size
	if n > 0 && hist[n-1].Day == today {
		hist[n-1].Bytes = size
	} else {
		hist = append(hist, sizePoint{today, size})
	}
	if len(hist) > keepDays {
		hist = hist[len(hist)-keepDays:]
	}
	// Updates run every half a minute while the app is open; most change
	// nothing, and then the file is not written again.
	if b, err := json.Marshal(hist); err == nil && !same {
		tmp := path + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			os.Rename(tmp, path)
		}
	}
	monthAgo := now.AddDate(0, 0, -30).Format(time.DateOnly)
	var from *sizePoint
	for i := range hist {
		if hist[i].Day <= monthAgo || from == nil {
			from = &hist[i]
		}
	}
	if from == nil || from.Day == today {
		return nil
	}
	then, err := time.Parse(time.DateOnly, from.Day)
	if err != nil {
		return nil
	}
	day, _ := time.Parse(time.DateOnly, today)
	return &Growth{Bytes: size - from.Bytes, Days: int(day.Sub(then).Hours()/24 + 0.5)}
}
