package app

import (
	"keepsake/internal/index"
	"keepsake/internal/sorting"
)

// The name on a chat line, clicked (v1.2.9): whose it is, for the small
// menu under it.

// Who is what is known of a name as a line shows it.
type Who struct {
	// Row is the one Friends row the name is for certain, or nil.
	Row *index.Person `json:"row"`
	// From is what from: finds the person's lines by: the account, which
	// does not change, or the name itself where the line shows no account.
	From string `json:"from"`
}

// WhoIs finds the row in Friends of a name in one avatar's chats ("" for
// every avatar). It matches the way "Who was really with me?" does (see
// nearby.go): the account in the brackets, or a name without brackets as a
// whole, and only if that is one row's and nobody else's. A name without
// brackets that is also somebody's display name could be either, so it is
// no one's.
func (a *App) WhoIs(name, avatar string) (Who, error) {
	display, user := index.SplitSpeaker(name)
	w := Who{From: or(user, display)}
	a.rows.mu.Lock()
	defer a.rows.mu.Unlock()
	k, err := a.keptListsLocked(avatar)
	if err != nil {
		return Who{}, err
	}
	if k.accounts == nil {
		k.accounts = map[string][]int{}
		for i, p := range k.lists.Rows {
			if p.Place == sorting.Groups || p.Place == sorting.Conferences {
				continue
			}
			for _, key := range index.Accounts(p.Members) {
				k.accounts[key] = append(k.accounts[key], i)
			}
		}
	}
	at := k.accounts[speakerKey(name)]
	if len(at) != 1 || k.lists.Rows[at[0]].Place != sorting.Friends {
		return w, nil
	}
	if user == "" {
		if shared, err := a.Index().SharedName(name); err != nil || shared {
			return w, err
		}
	}
	row := k.lists.Rows[at[0]]
	w.Row = &row
	return w, nil
}
