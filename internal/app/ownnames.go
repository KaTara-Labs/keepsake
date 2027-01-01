package app

import (
	"log"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"keepsake/internal/index"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
	"keepsake/internal/viewers"
)

// Which lines are the user's own in an account named with a key (v1.2.3).
// Such a folder is always the user's, so the name they give the account
// (labels.go) is the answer: the rule itself is in index/self.go. Nothing
// here writes to the archive or the chat logs; the talk numbers in the
// search index are worked out again. Log lines say counts only.
//
// An avatar that was renamed also has its old names ("Also known as…" in
// Settings, Chats, Your avatars): each one added or taken off is the user's
// own decision, an entry in sorting.json like a friend's nickname, with
// Undo and Redo, so it is kept in the archive and travels with it.

// oldNames are the avatars' Also known as… names, by key. ok is false when
// the history could not be read.
func (a *App) oldNames() (also map[string][]string, ok bool) {
	entries, _, err := a.sortingStore().Entries()
	if err != nil {
		return nil, false
	}
	return sorting.Derive(entries).OwnNames, true
}

// ownNames are the names that say which lines are the user's.
func (a *App) ownNames() index.Names {
	also, _ := a.oldNames()
	return index.Names{Given: a.loadLabels(), Also: also}
}

// tellNames gives the index the names the user gave, before a Sync. If the
// old names cannot be read, what counts as the user's stays as it is.
func (a *App) tellNames(ix *index.Index) {
	also, ok := a.oldNames()
	if !ok {
		log.Print("own lines: your avatars' other names could not be read, so your lines are told as before")
		return
	}
	ix.SetOwnNames(index.Names{Given: a.loadLabels(), Also: also})
}

var (
	errOwnShort   = &query.Error{Msg: "Type a name of at least three letters. Shorter ones could be somebody else's."}
	errOwnHave    = &query.Error{Msg: "That name is already in the list."}
	errOwnSame    = &query.Error{Msg: "That is this avatar's name already, so its lines count as yours."}
	errOwnKey     = &query.Error{Msg: "Type a name, not a key."}
	errOwnPlain   = &query.Error{Msg: "A name is plain text: leave out < and >."}
	errOwnMissing = &query.Error{Msg: "That name is not in the list any more. Reload the page and try again."}
	errOwnAvatar  = &query.Error{Msg: "Keepsake does not know that avatar on this computer."}
)

// ownName adds a name to an avatar's Also known as… list, or takes one off.
// d.Key is the avatar as the page knows it.
func (a *App) ownName(store *sorting.Store, d Decision, now time.Time) ([]sorting.Entry, error) {
	avatar := a.resolveAvatar(d.Key)
	if avatar == "" {
		return nil, errOwnAvatar
	}
	k, l := textnorm.Key(avatar), a.labeler()
	name := strings.Join(strings.Fields(d.To), " ")
	same := index.OwnNameKey(name)
	e := sorting.Entry{Kind: sorting.KindOwnName, Key: k, Name: l.defaultAs(avatar, false)}
	if d.Action == "unownname" {
		also, _ := a.oldNames()
		for _, n := range also[k] {
			if index.OwnNameKey(n) == same {
				e.From = n
				return addNick(store, now, []sorting.Entry{e})
			}
		}
		return nil, errOwnMissing
	}
	switch {
	case viewers.IsAccount(name):
		return nil, errOwnKey
	case strings.ContainsAny(name, "<>") || strings.IndexFunc(name, unicode.IsControl) >= 0:
		return nil, errOwnPlain
	case utf8.RuneCountInString(same) < index.MinOwnName:
		return nil, errOwnShort
	case len([]rune(name)) > maxName:
		return nil, errLongName
	case same == index.OwnNameKey(avatar) || viewers.IsAccount(avatar) && same == index.OwnNameKey(l.own(avatar)):
		return nil, errOwnSame
	}
	also, ok := a.oldNames()
	if ok && slices.ContainsFunc(also[k], func(n string) bool { return index.OwnNameKey(n) == same }) {
		return nil, errOwnHave
	}
	e.To = name
	return addNick(store, now, []sorting.Entry{e})
}

// applyNames makes a name just given, changed or undone count at once.
// While a check for new chats runs, the numbers follow when it ends.
func (a *App) applyNames() { a.applyNamesIn(ownNamesWait) }

// ownNamesWait is how long a name just given waits for a running check
// before leaving the work to it.
const ownNamesWait = 2 * time.Second

func (a *App) applyNamesIn(wait time.Duration) {
	ix := a.Index()
	if ix == nil {
		return
	}
	a.tellNames(ix)
	if _, err := ix.ApplyOwnNames(wait); err != nil {
		log.Print("own lines: the talk numbers could not be worked out again; it is tried again with the next check")
	}
}

// OwnLine tests whether a line is by the log's own avatar under a name its
// folder does not show (see index.Self.OwnLine).
func (a *App) OwnLine() func(index.Line) bool {
	names := a.ownNames()
	selfs := map[string]index.Self{}
	return func(l index.Line) bool {
		s, ok := selfs[l.Avatar]
		if !ok {
			s = names.Self(l.Avatar)
			selfs[l.Avatar] = s
		}
		return s.OwnLine(l)
	}
}

// typedNames are the accounts (by key) whose name in effect was typed while
// adding them, in the setup guide or the list of folders to add.
func (a *App) typedNames() map[string]bool {
	f, _ := a.readLabels()
	st := a.withOthers(deriveLabels(f))
	out := map[string]bool{}
	for k := range st.cur {
		if e := st.byID[st.latest[k]]; viewers.IsAccount(k) && st.over[k].IsZero() && (e.Via == "guide" || e.Via == "picker") {
			out[k] = true
		}
	}
	return out
}
