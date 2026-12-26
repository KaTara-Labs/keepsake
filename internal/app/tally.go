package app

import (
	"encoding/json"
	"os"
	"sync"
	"time"

	"keepsake/internal/profiles"
	"keepsake/internal/sorting"
	"keepsake/internal/travel"
)

// The Change History button's number (v0.23.2): how many Change History
// entries were written since Keepsake was started this time, across every
// kind (tabs, rules, names, notes, pictures, Travel, avatars, dates).
//
// It is a tally, not an unread count: opening Change History does not
// clear it (T may later want it cleared on opening, like the bell; that
// would be the page's one decision, CHANGES_CLEAR_ON_OPEN in app.js).
// Every NEW entry counts, Undo and Redo too, as each is an entry written
// to a store: undoing a change and redoing it adds two.
//
// It counts by looking, not by every place that writes telling it: each
// Change History file's entries now, less how many it held the first time
// this run looked at it (at the start). A file read again only when its
// size or time changed. A file that shrank (Delete everything, a reset)
// starts counting again from what it holds now. It reads Keepsake's own
// files only, and keeps counts only.

// tallyStamp is one store file as last counted.
type tallyStamp struct {
	size  int64
	mod   time.Time
	count int
}

// tally keeps the first count and the last look of each store file.
type tally struct {
	mu   sync.Mutex
	base map[string]int
	last map[string]tallyStamp
}

// historyFiles are the files Change History is made of.
func (a *App) historyFiles() []string {
	// Together, under the lock: Delete everything changes both.
	a.mu.Lock()
	data, me := a.cfg.DataDir, a.Computer.ID
	a.mu.Unlock()
	return []string{
		sorting.Path(data, me),
		profiles.Path(data, me),
		travel.Path(data, me),
		a.avatarsPath(),
		a.dateOrderPath(),
		a.labelsPath(),
	}
}

// countEntries is how many entries a store file holds: 0 for a file that
// is not there or can't be read.
func countEntries(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var f struct {
		Entries []json.RawMessage `json:"entries"`
	}
	if json.Unmarshal(b, &f) != nil {
		return 0
	}
	return len(f.Entries)
}

// SessionChanges is the Change History entries written since Keepsake
// started this time. The first call (Open makes it) sets the start.
func (a *App) SessionChanges() int {
	t := &a.tally
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.base == nil {
		t.base, t.last = map[string]int{}, map[string]tallyStamp{}
	}
	n := 0
	for _, p := range a.historyFiles() {
		st := tallyStamp{}
		if info, err := os.Stat(p); err == nil {
			st.size, st.mod = info.Size(), info.ModTime()
		}
		if old, ok := t.last[p]; ok && old.size == st.size && old.mod.Equal(st.mod) {
			st.count = old.count
		} else if st.size > 0 {
			st.count = countEntries(p)
		}
		t.last[p] = st
		base, ok := t.base[p]
		if !ok || st.count < base {
			// The first look at this file (at the start, or after the
			// archive moved), or it shrank: count from here.
			base = st.count
			t.base[p] = base
		}
		n += st.count - base
	}
	return n
}
