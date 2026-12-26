// Package progress keeps track of a long job so the page can show a bar
// that never looks frozen: which step it is on, how much is done, the
// percentage, the time so far and an estimate of the time left.
//
// It is shared by every long job (updates now; backups, export, restore and
// the stress tests later), so they all report the same way and the page
// needs only one progress display.
package progress

import (
	"sync"
	"time"
)

// Snapshot is a job's progress at one moment, ready to send to the page.
type Snapshot struct {
	Job      string `json:"job"`      // what is running, for example "update"
	Step     string `json:"step"`     // stable key of the current step, for example "reading"
	Label    string `json:"label"`    // the step in plain words: "Reading chats"
	StepNo   int    `json:"stepNo"`   // which step this is, from 1
	Steps    int    `json:"steps"`    // how many steps the job has
	Done     int64  `json:"done"`     // things done in this step
	Total    int64  `json:"total"`    // things to do in this step; 0 when not known
	Unit     string `json:"unit"`     // what is counted: "files" or "lines"
	Percent  int    `json:"percent"`  // 0 to 100, or -1 when there is no way to tell
	Elapsed  int    `json:"elapsed"`  // seconds since the job started
	Left     int    `json:"left"`     // estimated seconds left in this step, or -1 when too early to say
	Note     string `json:"note"`     // a sentence to show with the bar, such as why the job is running
	Stopping bool   `json:"stopping"` // Stop was pressed and the job is finishing what it was doing
}

// Tracker follows one job. It is safe to use from several goroutines: the
// job reports into it while the page reads snapshots.
type Tracker struct {
	mu        sync.Mutex
	s         Snapshot
	start     time.Time // job start
	stepStart time.Time
	work      float64 // share of this step's work done, 0 to 1, for the estimate
	now       func() time.Time
}

// New starts tracking a job with the given number of steps.
func New(job string, steps int, note string) *Tracker {
	t := &Tracker{now: time.Now}
	t.start = t.now()
	t.s = Snapshot{Job: job, Steps: steps, Note: note, Percent: -1, Left: -1}
	return t
}

// Step moves to a new step. total is how many units it has, or 0 when that
// is not known yet.
func (t *Tracker) Step(no int, key, label, unit string, total int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.s.StepNo, t.s.Step, t.s.Label, t.s.Unit = no, key, label, unit
	t.s.Steps = max(t.s.Steps, no) // a step can be added on the way, such as tidying up
	t.s.Done, t.s.Total, t.s.Percent, t.s.Left = 0, total, -1, -1
	t.stepStart, t.work = t.now(), 0
	if total > 0 {
		t.s.Percent = 0
	}
}

// Set reports progress in the current step: done units, and how much of the
// step's work that is (0 to 1). The two differ when units vary in size, for
// example files of very different lengths; the percentage and estimate use
// the share of work, which is what decides how long is left. A negative
// share means it is not known.
func (t *Tracker) Set(done int64, share float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.s.Done = done
	if share < 0 {
		return
	}
	t.work = min(share, 1)
	t.s.Percent = int(t.work * 100)
}

// Label renames the current step, for a part of it that would otherwise
// look stuck, such as saving at the end. Counts and timing carry on.
func (t *Tracker) Label(label string) {
	t.mu.Lock()
	t.s.Label = label
	t.mu.Unlock()
}

// SetNote changes the sentence shown with the bar.
func (t *Tracker) SetNote(note string) {
	t.mu.Lock()
	t.s.Note = note
	t.mu.Unlock()
}

// Stopping marks the job as stopping.
func (t *Tracker) Stopping() {
	t.mu.Lock()
	t.s.Stopping = true
	t.mu.Unlock()
}

// End marks the job as over, so a snapshot taken afterwards never shows
// the last step's label (such as "Saving the search index") as if it were
// still under way. A stopped job says "Stopped", a failed one "Did not
// finish", and one that went well "Finished". The counts, percentage and
// estimate of the last step are cleared too.
func (t *Tracker) End(stopped, failed bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	label := "Finished"
	switch {
	case stopped:
		label = "Stopped"
	case failed:
		label = "Did not finish"
	}
	t.s.Step, t.s.Label, t.s.Unit, t.s.Stopping = "ended", label, "", false
	t.s.Done, t.s.Total, t.s.Percent, t.s.Left = 0, 0, -1, -1
	t.work = 0
}

// Minimums before an estimate is shown: early guesses jump around too much
// to be useful.
const (
	estimateAfter = 2 * time.Second
	estimateShare = 0.02
)

// Snapshot returns the job's progress now.
func (t *Tracker) Snapshot() Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.s
	now := t.now()
	s.Elapsed = int(now.Sub(t.start).Seconds())
	s.Left = -1
	if ran := now.Sub(t.stepStart); t.work >= estimateShare && ran >= estimateAfter && t.work < 1 {
		// The average speed so far, applied to the work left. Simple, and
		// steady enough over a step of many similar files or chunks.
		s.Left = int(ran.Seconds()*(1-t.work)/t.work + 0.5)
	}
	return s
}
