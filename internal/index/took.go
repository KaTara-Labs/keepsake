package index

import (
	"os"
	"time"
)

// Where the time of a Sync goes (v1.2.8), for the debug report: on somebody
// else's computer that is the only way to see why adding a few lines to a
// very large index takes long. Times and counts only.

// SyncPart is one part of a Sync's work.
type SyncPart int

// The parts, in the order they come.
const (
	PartWait    SyncPart = iota // another job of Keepsake's was writing to the index
	PartLook                    // which of the archive's files are new
	PartCount                   // counting every chat once, in an index from before 1.2.7
	PartRead                    // reading the new archive files, and the names known so far
	PartBegin                   // the first write of each: here the database may have to wait
	PartLines                   // looking the lines up and adding them
	PartWords                   // adding their words to the word index
	PartNumbers                 // adding them to their chats' numbers
	PartCommit                  // committing each archive file's lines
	PartDates                   // dates whose day/month order is not settled
	PartNames                   // names for links to people
	PartOwn                     // whose lines are the user's own
	PartTalk                    // talk numbers of chats to be worked out again
	PartRecount                 // counts of chats to be counted again
	PartSave                    // moving all of it from the side file into the index file
	SyncParts                   // how many there are
)

// syncParts are the parts in words.
var syncParts = [SyncParts]string{
	PartWait:    "waiting for another job",
	PartLook:    "looking for new archive files",
	PartCount:   "counting every chat once after an update",
	PartRead:    "reading the new archive files",
	PartBegin:   "starting to write",
	PartLines:   "looking up and adding lines",
	PartWords:   "adding their words",
	PartNumbers: "adding to the chats' numbers",
	PartCommit:  "committing",
	PartDates:   "settling dates",
	PartNames:   "names for links",
	PartOwn:     "finding your own lines",
	PartTalk:    "working out talking days again",
	PartRecount: "counting changed chats again",
	PartSave:    "saving to the index file",
}

// String is the part in words, for the debug report.
func (p SyncPart) String() string { return syncParts[p] }

// SyncTook is how long each part took, and how much there was to do in the
// parts that could grow with the size of the index.
type SyncTook struct {
	Parts [SyncParts]time.Duration

	Files   int   // the archive's files looked through
	Counted int   // chats counted from their lines
	Dates   int   // lines whose date was looked at again
	Links   int   // teleport offers read again for the names in them
	Talked  int   // chats whose talk numbers were worked out from their lines
	Side    int64 // bytes in the side file before it was saved
	Kept    bool  // the side file could not be emptied: something was reading the index
}

// Add adds another Sync's, for a check that runs more than one.
func (t *SyncTook) Add(o SyncTook) {
	for i, d := range o.Parts {
		t.Parts[i] += d
	}
	t.Files = max(t.Files, o.Files)
	t.Counted += o.Counted
	t.Dates += o.Dates
	t.Links += o.Links
	t.Talked += o.Talked
	t.Side += o.Side
	t.Kept = t.Kept || o.Kept
}

// stopwatch gives the time since it was last asked to one part after
// another, so the parts add up to the whole.
type stopwatch struct {
	took *SyncTook
	last time.Time
}

func (w *stopwatch) lap(p SyncPart) {
	now := time.Now()
	w.took.Parts[p] += now.Sub(w.last)
	w.last = now
}

// sideSize is how many bytes are in SQLite's side file (the WAL).
func (ix *Index) sideSize() int64 {
	fi, err := os.Stat(ix.path + "-wal")
	if err != nil {
		return 0
	}
	return fi.Size()
}
