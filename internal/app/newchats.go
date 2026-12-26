package app

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// New chats found (v0.99.9): the last few checks that added lines to the
// archive, for the status pill and Settings. Counts and times only, never
// a name. It is kept in the settings folder, not in the archive.

// newChatsName is its file.
const newChatsName = "new-chats.json"

// keepNewChats is how many checks are kept.
const keepNewChats = 5

// NewChats is one check that added lines.
type NewChats struct {
	At    time.Time `json:"at"`
	Lines int       `json:"lines"`
	Chats int       `json:"chats"`
}

// newChatsFile is what the file holds.
type newChatsFile struct {
	Checks []NewChats `json:"checks,omitempty"` // newest first
	// Waiting are checks whose lines are in the archive but not yet
	// searchable (Stop was pressed, or Keepsake was closed or failed in
	// between). They join Checks once the index has them.
	Waiting []NewChats `json:"waiting,omitempty"`
	// Filling is a first copy not finished yet, perhaps in an earlier
	// run: what it adds is no news.
	Filling bool `json:"filling,omitempty"`
}

type newChats struct {
	mu   sync.Mutex
	path string
	f    newChatsFile
}

// load reads the file; one that is missing or damaged starts empty.
func (n *newChats) load(stateDir string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.path, n.f = filepath.Join(stateDir, newChatsName), newChatsFile{}
	b, err := os.ReadFile(n.path)
	if err != nil {
		return
	}
	var f newChatsFile
	if json.Unmarshal(b, &f) != nil {
		return
	}
	bad := func(c NewChats) bool { return c.Lines < 1 || c.Chats < 1 || c.At.IsZero() }
	f.Checks, f.Waiting = slices.DeleteFunc(f.Checks, bad), slices.DeleteFunc(f.Waiting, bad)
	f.Checks = f.Checks[:min(len(f.Checks), keepNewChats)]
	n.f = f
}

// save writes the file. n.mu must be held. Failing to only loses news.
func (n *newChats) save() {
	b, err := json.MarshalIndent(n.f, "", "  ")
	if err == nil {
		tmp := n.path + ".tmp"
		if err = os.WriteFile(tmp, append(b, '\n'), 0o600); err == nil {
			err = os.Rename(tmp, n.path)
		}
	}
	if err != nil {
		log.Print("could not save the list of new chats found: ", err)
	}
}

// fills notes that a first copy is starting.
func (n *newChats) fills() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.f.Filling {
		n.f.Filling = true
		n.save()
	}
}

// archived notes a check that has just written lines to the archive.
func (n *newChats) archived(at time.Time, lines, chats int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if lines < 1 || n.f.Filling {
		return
	}
	n.f.Waiting = append(n.f.Waiting, NewChats{At: at, Lines: lines, Chats: chats})
	n.save()
}

// searchable notes that everything in the archive can be searched now.
// complete is also everything the chat logs held having been read, which
// ends a first copy.
func (n *newChats) searchable(complete bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	filled := complete && n.f.Filling
	if len(n.f.Waiting) == 0 && !filled {
		return
	}
	for _, c := range n.f.Waiting {
		n.f.Checks = append([]NewChats{c}, n.f.Checks...)
	}
	n.f.Checks = n.f.Checks[:min(len(n.f.Checks), keepNewChats)]
	n.f.Waiting = nil
	if filled {
		n.f.Filling = false
	}
	n.save()
}

// list is the checks, newest first.
func (n *newChats) list() []NewChats {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.f.Checks)
}
