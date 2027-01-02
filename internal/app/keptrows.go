package app

import (
	"strings"
	"sync"

	"keepsake/internal/index"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// The rows of the lists, kept until something they depend on changes
// (v1.2.7). Working them out takes a good part of a second with ten
// thousand chats, and finding a name asks for them at every letter. With
// them are kept the forms of their names that FindNames compares.

// keptRows holds them per avatar on screen ("" for all).
type keptRows struct {
	mu sync.Mutex
	by map[string]*keptList
}

// rowsFrom is everything the rows are worked out from, other than the
// avatars' labels (see keptList.labels).
type rowsFrom struct {
	gen     int64  // the index: lines, chats, own names, and what Forget drops
	sorting int64  // the sorting decisions and rules, this computer's and the others'
	names   string // the computers with a notebook, for copies' tails
	hidden  string // the avatars turned off
}

type keptList struct {
	from   rowsFrom
	labels map[string]string // the label of each avatar whose nearby chat has a row
	lists  Lists

	// The names each row is found by, in the order they are tried, made
	// at the first letter typed.
	forms map[string][]nameToFind // by the row's key

	// The rows each account's private chats are in, by index.FriendKey,
	// made at the first name clicked (see whois.go).
	accounts map[string][]int
}

// nameToFind is one of a row's names.
type nameToFind struct {
	name, form string // as written, and nameForm of it
	shown      bool   // the row's line in the list shows it

	// For a name that is not in plain letters (v1.2.9): how it is typed
	// plainly, and the form of it with its letters as they are.
	plain, raw string
}

// keptLists gives the lists of an avatar, working them out only when
// something changed. What it returns is shared: nobody may change it.
func (a *App) keptLists(avatar string) (*keptList, error) {
	a.rows.mu.Lock()
	defer a.rows.mu.Unlock()
	return a.keptListsLocked(avatar)
}

func (a *App) keptListsLocked(avatar string) (*keptList, error) {
	// Read before the rows are worked out: a change meanwhile makes the
	// next look work them out again.
	ver, err := a.sortingStore().Version()
	if err != nil {
		return nil, err
	}
	from := rowsFrom{gen: a.Index().Gen(), sorting: ver,
		names: strings.Join(a.computerNames(), "\x00"), hidden: strings.Join(a.HiddenAvatars(), "\x00")}
	if k := a.rows.by[avatar]; k != nil && k.from == from && a.sameLabels(k.labels) {
		return k, nil
	}
	r, warn, err := a.Rules()
	if err != nil {
		return nil, err
	}
	k := &keptList{from: from, labels: map[string]string{}}
	label := r.Label
	r.Label = func(avatar string) string {
		l := label(avatar)
		k.labels[avatar] = l
		return l
	}
	if k.lists, err = a.makeLists(avatar, r, warn); err != nil {
		return nil, err
	}
	if a.rows.by == nil {
		a.rows.by = map[string]*keptList{}
	}
	for av, o := range a.rows.by {
		if o.from != from {
			delete(a.rows.by, av)
		}
	}
	a.rows.by[avatar] = k
	return k, nil
}

func (a *App) sameLabels(was map[string]string) bool {
	if len(was) == 0 {
		return true
	}
	l := a.labeler()
	for av, label := range was {
		if l.label(av) != label {
			return false
		}
	}
	return true
}

// keptNames gives the lists of an avatar and the names each row is found
// by.
func (a *App) keptNames(avatar string) (Lists, map[string][]nameToFind, error) {
	a.rows.mu.Lock()
	defer a.rows.mu.Unlock()
	k, err := a.keptListsLocked(avatar)
	if err != nil {
		return Lists{}, nil, err
	}
	if k.forms == nil {
		forms := make(map[string][]nameToFind, len(k.lists.Rows))
		for _, p := range k.lists.Rows {
			if forms[p.Key], err = namesToFind(a.Index(), p); err != nil {
				return Lists{}, nil, err
			}
		}
		k.forms = forms
	}
	return k.lists, k.forms, nil
}

// namesToFind are the names a row is found by: those it knows itself, then
// the ones its friend's messages show, the newest first.
func namesToFind(ix *index.Index, p index.Person) ([]nameToFind, error) {
	names, line := rowNames(p)
	if p.Place != sorting.Conferences {
		shown, err := ix.ShownNames(p.Members)
		if err != nil {
			return nil, err
		}
		names = append(names, shown...)
	}
	out := make([]nameToFind, len(names))
	for i, n := range names {
		out[i] = nameToFind{name: n, form: nameForm(n), shown: i < line}
		display, _ := index.SplitSpeaker(n)
		if out[i].plain = textnorm.Spelling(display); out[i].plain != "" {
			out[i].raw = spaced(textnorm.Key(n))
		}
	}
	return out, nil
}
