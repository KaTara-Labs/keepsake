package app

import (
	"errors"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
)

// Nicknames and the "Don't match first name" switch (v0.11.4) are the
// user's own decisions like Move to... or Split off: entries in the Inbox
// Archive (sorting.json) with Undo and Redo, kept by Reset settings and
// Delete search index, removed only by Delete everything. They are for
// Friends rows only.

var (
	errNickFriends = &query.Error{Msg: "Nicknames and first names are only for friends, not for groups or conferences."}
	errNickShort   = &query.Error{Msg: "Type a nickname of at least three letters. Shorter ones would match too many other words."}
	errNickHave    = &query.Error{Msg: "That nickname is already in the list."}
	errNickMissing = &query.Error{Msg: "That nickname is not in the list any more. Reload the list and try again."}
	errNickName    = &query.Error{Msg: "That is already their name, so Everywhere finds it anyway."}
)

const (
	errNickRecovered  = "Keepsake did not save that change, so nothing changed. Your sorting file had to be recovered from its last good copy: open Change History to check your earlier choices, then make one change from a row's ⋯ menu (or restore sorting.json from a backup) and try again."
	errNickUnwritable = "Keepsake could not save that change, so nothing changed. The sorting file in your archive folder could not be written:"
)

func (a *App) nickname(store *sorting.Store, row index.Person, d Decision, now time.Time) ([]sorting.Entry, error) {
	if row.Place != sorting.Friends {
		return nil, errNickFriends
	}
	base := sorting.Entry{Key: row.Key, Name: row.Name, Files: row.Raw}
	var add []sorting.Entry
	switch d.Action {
	case "nofirst":
		on := ""
		if d.To != "" && d.To != "off" {
			on = "on"
		}
		if on == "" && !row.NoFirst || on != "" && row.NoFirst {
			return nil, nil // already so: nothing to record
		}
		e := base
		e.Kind, e.To = sorting.KindNoFirst, on
		if on == "" {
			e.From = "on"
		}
		add = append(add, e)
	case "nickname":
		nick, ok := index.CleanNickname(d.To)
		if !ok {
			return nil, errNickShort
		}
		if len([]rune(nick)) > maxName {
			return nil, errLongName
		}
		l := sorting.Loose(nick)
		for _, n := range row.Nicknames {
			if sorting.Loose(n) != l {
				continue
			}
			if n == nick {
				return nil, errNickHave
			}
			// The same nickname with other capitals or accents (v0.12.0):
			// it is not added a second time, but it is shown as now typed.
			// Each key holding it gets the new spelling, so a merged row
			// does not keep the old one.
			return a.respell(store, row, nick, now)
		}
		if l == sorting.Loose(row.Name) {
			return nil, errNickName
		}
		e := base
		e.Kind, e.To = sorting.KindNickname, nick
		add = append(add, e)
	case "unnickname":
		// A nickname may have been given to a row that was merged into
		// this one later: remove it from every key that holds it.
		l := sorting.Loose(d.To)
		entries, _, err := store.Entries()
		if err != nil {
			return nil, err
		}
		st := sorting.Derive(entries)
		for _, k := range index.RowKeys(row) {
			for _, n := range st.Nicknames[k] {
				if sorting.Loose(n) == l {
					add = append(add, sorting.Entry{Kind: sorting.KindNickname, Key: k, Name: row.Name, Files: row.Raw, From: n})
				}
			}
		}
		if len(add) == 0 {
			return nil, errNickMissing
		}
	}
	return addNick(store, now, add)
}

// respell records nick, a new spelling of one of row's nicknames, on every
// key of the row that holds that nickname. Each entry replaces the old
// spelling (a nickname's aspect is its folded form) and keeps it in From,
// so undoing it in the Inbox Archive brings the old spelling back.
func (a *App) respell(store *sorting.Store, row index.Person, nick string, now time.Time) ([]sorting.Entry, error) {
	l := sorting.Loose(nick)
	entries, _, err := store.Entries()
	if err != nil {
		return nil, err
	}
	st := sorting.Derive(entries)
	var add []sorting.Entry
	for _, k := range index.RowKeys(row) {
		for _, n := range st.Nicknames[k] {
			if sorting.Loose(n) == l && n != nick {
				add = append(add, sorting.Entry{Kind: sorting.KindNickname, Key: k, Name: row.Name, Files: row.Raw, From: n, To: nick})
			}
		}
	}
	if len(add) == 0 {
		return nil, errNickHave
	}
	return addNick(store, now, add)
}

// addNick saves nickname entries, with the box's own wording for a
// sorting file that cannot be written.
func addNick(store *sorting.Store, now time.Time, add []sorting.Entry) ([]sorting.Entry, error) {
	added, err := store.AddStrict(now, nil, add...)
	var locked sorting.ErrLocked
	if errors.As(err, &locked) && locked.Why == sorting.ErrRecovered {
		return nil, sorting.ErrLocked{Why: errNickRecovered}
	}
	if errors.As(err, &locked) && locked.Why == sorting.ErrUnwritable {
		return nil, sorting.ErrLocked{Why: errNickUnwritable, Cause: locked.Cause}
	}
	return added, err
}

// errNoMentionRow means the row a search was for is gone (it was merged,
// split or moved since the page loaded).
var errNoMentionRow = &query.Error{Msg: "That friend is not in the lists any more. Reload the list and try again."}

// Mentions returns a row and its "maybe" groups for Everywhere: its
// nicknames and its first name (v0.11.4). Rows that are not friends have
// none.
func (a *App) Mentions(rowKey string) (index.Person, []index.MentionGroup, error) {
	lists, err := a.Lists("")
	if err != nil {
		return index.Person{}, nil, err
	}
	row, ok := findRow(lists.Rows, rowKey)
	if !ok {
		return index.Person{}, nil, errNoMentionRow
	}
	return row, index.MentionGroups(row, row.Nicknames, row.NoFirst), nil
}
