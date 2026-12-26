package app

import (
	"sync"

	"keepsake/internal/importer"
	"keepsake/internal/runfrom"
)

// What a new user sees in the first hour (v0.99.3): the box that says
// Keepsake runs from the Downloads folder or from inside its zip, the
// first copy of their chats told as such, and a real count while a folder
// they picked is being read.

// The first copy, as Status.FirstCopy says it.
const (
	firstCopyRunning = "running" // the empty archive is being filled now
	firstCopyDone    = "done"    // it ended well: "All your chats are in", until hidden
	firstCopyStopped = "stopped" // Stop was pressed, or it failed: the next check is still the first copy
)

// Things the page can hide for the rest of this run (HideNotice).
const (
	HideRunFrom   = "runfrom"
	HideFirstCopy = "firstcopy"
)

// HideNotice puts away one of the boxes above. Nothing is saved: the
// Downloads box comes back at the next start while it is still true.
func (a *App) HideNotice(what string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch what {
	case HideRunFrom:
		a.runFromHidden = true
	case HideFirstCopy:
		if a.firstCopy == firstCopyDone {
			a.firstCopy = ""
		}
	default:
		return false
	}
	return true
}

// runFromNow is what the box says now. a.mu must be held.
func (a *App) runFromNow() string {
	if a.runFromHidden || !runfrom.Valid(a.cfg.RunFrom) {
		return runfrom.OK
	}
	return a.cfg.RunFrom
}

// firstCopyStarts notes, as an update that reads the chat logs starts,
// whether it is the first copy: nothing is in the archive yet, or an
// earlier first copy was cut short. a.mu must be held; used is
// archiveUsed, asked before.
func (a *App) firstCopyStarts(used bool) {
	switch {
	case len(a.cfg.LogRoots) == 0:
	case !used || a.firstCopy == firstCopyStopped:
		a.firstCopy = firstCopyRunning
	}
}

// firstCopyEnds notes how a first copy ended. a.mu must be held. One that
// found no chats at all has nothing to say: the empty page explains that.
func (a *App) firstCopyEnds(sum Summary) {
	if a.firstCopy != firstCopyRunning {
		return
	}
	switch {
	case sum.Stopped || sum.Error != "":
		a.firstCopy = firstCopyStopped
	case sum.LinesAdded > 0:
		a.firstCopy = firstCopyDone
	default:
		a.firstCopy = ""
	}
}

// LookProgress is how far a folder being read for the user has got: chat
// files read so far, of those in the folder. Both are real counts; Total
// is 0 until the folder's files are listed.
type LookProgress struct {
	Files int `json:"files"`
	Total int `json:"total"`
}

// looks are the folders being read now, by the id the page gave each.
type looks struct {
	mu sync.Mutex
	m  map[string]LookProgress
}

// WatchLook starts counting a look for the page and returns what to report
// to, and what to call when it ends. With no id nothing is kept.
func (a *App) WatchLook(id string) (report func(importer.Progress), done func()) {
	if id == "" {
		return nil, func() {}
	}
	set := func(p LookProgress) {
		a.looks.mu.Lock()
		defer a.looks.mu.Unlock()
		if a.looks.m == nil {
			a.looks.m = map[string]LookProgress{}
		}
		a.looks.m[id] = p
	}
	set(LookProgress{})
	return func(p importer.Progress) { set(LookProgress{Files: p.Files, Total: p.FilesTotal}) },
		func() {
			a.looks.mu.Lock()
			defer a.looks.mu.Unlock()
			delete(a.looks.m, id)
		}
}

// Looking is how far one look has got; zero for one not known (not begun,
// or over).
func (a *App) Looking(id string) LookProgress {
	a.looks.mu.Lock()
	defer a.looks.mu.Unlock()
	return a.looks.m[id]
}
