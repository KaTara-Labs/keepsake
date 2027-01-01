package app

import (
	"errors"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
)

// This file connects the Friends, Conferences and Groups tabs to the
// user's own sorting decisions (internal/sorting), kept in sorting.json in
// this computer's notebook folder. Every decision goes through Decide, so
// every one of them is an entry in the Inbox Archive. The decisions of the
// other computers in the archive count too (v1.2.0): the newest wins.

// sortingStore is this computer's sorting.json. The archive folder can be
// moved, so it is looked up each time.
func (a *App) sortingStore() *sorting.Store {
	cfg := a.Config()
	a.mu.Lock()
	defer a.mu.Unlock()
	path := sorting.Path(cfg.DataDir, a.Computer.ID)
	if a.sortStore == nil || path != a.sortPath {
		a.sortStore, a.sortPath = sorting.OpenAll(cfg.DataDir, a.Computer.ID), path
	}
	return a.sortStore
}

// Rules returns what the lists are sorted by now, and a warning for the
// user if sorting.json had to be recovered ("" if all is well).
func (a *App) Rules() (index.Rules, string, error) {
	entries, warn, err := a.sortingStore().Entries()
	if err != nil {
		return index.Rules{}, "", err
	}
	return a.rulesOf(entries), warn, nil
}

// rulesOf is what a history sorts the lists by: the user's own rules (the
// Rules page, copy-tail rules among them) in their order, then the
// built-in ones, with the ones the user turned off left out. The preview
// of a rule uses it on the history as it would be after saving, so it
// shows exactly what saving does.
func (a *App) rulesOf(entries []sorting.Entry) index.Rules {
	st := sorting.Derive(entries)
	e := sorting.NewEngine(st.UserRules(), a.computerNames()).TurnOff(st.BuiltinOffIDs())
	var l *labeler // read only when there is nearby chat to name
	label := func(avatar string) string {
		if l == nil {
			got := a.labeler()
			l = &got
		}
		return l.label(avatar)
	}
	return index.Rules{Engine: e, State: st, Hidden: a.HiddenAvatars(), Label: label}
}

// computerNames are the names sync copies may carry on the end that the
// archive knows by itself: every computer with a notebook in it (its
// friendly name, and its folder name without the random part). "My other
// computers" are the user's own rules (see Rules).
func (a *App) computerNames() []string {
	var names []string
	for _, c := range archive.ComputerNames(a.Config().DataDir) {
		names = append(names, c.Name)
		if i := strings.LastIndex(c.ID, "-"); i > 0 {
			names = append(names, c.ID[:i])
		}
	}
	return names
}

// NotebookComputers are the names of the computers with a notebook in
// this archive, for the "My other computers" box.
func (a *App) NotebookComputers() []string {
	var names []string
	for _, c := range archive.Computers(a.Config().DataDir) {
		names = append(names, c.Name)
	}
	sort.Strings(names)
	return names
}

// Lists is every row of every tab for one avatar ("" for all), and how
// many each tab holds.
type Lists struct {
	Rows   []index.Person `json:"-"`
	Counts map[string]int `json:"counts"`
	Warn   string         `json:"warn,omitempty"`
}

// Lists works out the tabs, or gives them as worked out before when nothing
// they depend on changed (see keptrows.go).
func (a *App) Lists(avatar string) (Lists, error) {
	k, err := a.keptLists(avatar)
	if err != nil {
		return Lists{}, err
	}
	l := k.lists
	l.Rows, l.Counts = slices.Clone(l.Rows), maps.Clone(l.Counts)
	return l, nil
}

func (a *App) makeLists(avatar string, r index.Rules, warn string) (Lists, error) {
	rows, err := a.Index().Rows(avatar, r)
	if err != nil {
		return Lists{}, err
	}
	l := Lists{Rows: rows, Counts: map[string]int{}, Warn: warn}
	for _, p := range sorting.Places {
		l.Counts[p] = 0
	}
	for _, p := range rows {
		l.Counts[p.Place]++
	}
	return l, nil
}

// Decision is one change the page asks for.
type Decision struct {
	Action string `json:"action"` // "move", "merge", "unmerge", "rename", "split", "nickname", "unnickname", "nofirst", "undo", "redo", "edit", "computer", "agentname" (v0.99.14, see agentnames.go), "ownname", "unownname" (v1.2.3, see ownnames.go), and (v0.13.0, see rules.go) "rule", "ruledelete", "ruleoff", "ruleorder"
	Key    string `json:"key"`    // the row's key, as the list gave it
	Name   string `json:"name"`   // the row's name as shown
	To     string `json:"to"`     // a place, a new name, a computer name, (merge, edit of a merge) a row key, (split) a log name's key, (nickname, unnickname) the nickname, or (nofirst) "on" or ""
	ToName string `json:"toName"` // a merge target as shown
	ID     int    `json:"id"`     // the entry, for undo, redo and edit
	// For the Rules page (v0.13.0): Key is the rule ("" for a new one, or
	// BuiltinKey of a built-in one for "ruleoff"), Rule what it says, Keys
	// the rules' new order.
	Rule *sorting.RuleSpec `json:"rule,omitempty"`
	Keys []string          `json:"keys,omitempty"`

	ref int // set by edit: the entry this one changes
}

// Plain errors the page shows as they are.
var (
	errNoRow        = &query.Error{Msg: "That row is not in the lists any more. Reload the list and try again."}
	errConfMerge    = &query.Error{Msg: "Conferences cannot be merged: each one is its own set of people."}
	errSelfMerge    = &query.Error{Msg: "A row cannot be merged into itself."}
	errNotMerged    = &query.Error{Msg: "Nothing was merged into that row by hand."}
	errBadPlace     = &query.Error{Msg: "Unknown tab."}
	errRenameConf   = &query.Error{Msg: "Only conferences can be given a name of your own."}
	errLongName     = &query.Error{Msg: "That name is too long (at most 100 characters)."}
	errComputerName = &query.Error{Msg: "Type a computer name of at least three letters or digits."}
	errNotEditable  = &query.Error{Msg: "That entry cannot be edited."}
	errNoName       = &query.Error{Msg: "That name is not in this row any more. Reload the list and try again."}
	errSplitMain    = &query.Error{Msg: "That is the row's own name, so it stays. Split off one of the other names instead."}
	errSplitLast    = &query.Error{Msg: "A row's last name cannot be split off."}
	errSplitConf    = &query.Error{Msg: "Conferences hold one chat each, so there is nothing to split off."}
)

const maxName = 100

// Decide records one decision in the Inbox Archive and returns the entries
// it added. Every manual sorting change goes through here, so nothing the
// user decides exists outside the history.
func (a *App) Decide(d Decision, now time.Time) ([]sorting.Entry, error) {
	added, err := a.decide(d, now)
	if len(added) > 0 {
		a.forgetCounts()
	}
	for _, e := range added {
		// An avatar's old name, or an undo or redo that may be of one.
		if e.Kind == sorting.KindOwnName || !sorting.IsDecision(e.Kind) {
			a.applyNames()
			break
		}
	}
	for _, e := range added {
		// An answer to "Who is this?", or an undo or redo that may be of one.
		if e.Kind == sorting.KindAgentName || !sorting.IsDecision(e.Kind) {
			a.nameAgents()
			break
		}
	}
	return added, err
}

// forgetCounts has the lines per chat counted again after a change of the
// user's to what is listed where (v1.2.5). The rows are worked out from
// those counts each time, so this is only to be safe: until v1.2.5 the next
// check for new chats did it.
func (a *App) forgetCounts() {
	if ix := a.Index(); ix != nil {
		ix.Forget()
	}
}

func (a *App) decide(d Decision, now time.Time) ([]sorting.Entry, error) {
	store := a.sortingStore()
	switch d.Action {
	case "undo", "redo":
		kind := sorting.KindUndo
		if d.Action == "redo" {
			kind = sorting.KindRedo
		}
		return store.Add(now, func(st sorting.State) error {
			if kind == sorting.KindUndo {
				return plainErr(st.CheckUndo(d.ID))
			}
			return plainErr(st.CheckRedo(d.ID))
		}, sorting.Entry{Kind: kind, Ref: d.ID})
	case "computer":
		name := strings.Join(strings.Fields(d.To), " ")
		if len(sorting.Loose(name)) < 3 {
			return nil, errComputerName
		}
		if len([]rune(name)) > maxName {
			return nil, errLongName
		}
		k := sorting.Loose(name)
		return store.Add(now, func(st sorting.State) error {
			if _, ok := st.Current(sorting.KindComputer, k); ok {
				return &query.Error{Msg: "That computer is already in the list."}
			}
			return nil
		}, sorting.Entry{Kind: sorting.KindComputer, Key: k, Name: name, To: name})
	case "edit":
		return a.edit(store, d, now)
	case "rule", "ruledelete", "ruleoff", "ruleorder":
		return a.saveRule(store, d, now)
	case "agentname":
		return a.nameAgent(store, d, now)
	case "ownname", "unownname":
		return a.ownName(store, d, now)
	}

	lists, err := a.Lists("")
	if err != nil {
		return nil, err
	}
	row, ok := findRow(lists.Rows, d.Key)
	if !ok && d.Key == index.NearbyKey && d.ref != 0 {
		// Editing a decision about nearby chat from before v0.99.15, when it
		// was one row: it still holds for every avatar's (sorting.State.Spread).
		row, ok = index.Person{Key: d.Key, Name: d.Name, Place: sorting.Nearby, Raw: []string{"Nearby chat"}}, true
	}
	if !ok {
		return nil, errNoRow
	}
	e := sorting.Entry{Key: row.Key, Name: or(d.Name, row.Name), Files: row.Raw, Ref: d.ref}
	switch d.Action {
	case "move":
		if !sorting.CanMoveTo(d.To) {
			return nil, errBadPlace
		}
		e.Kind, e.To = sorting.KindMove, d.To
		if d.To == sorting.Hidden {
			e.Kind = sorting.KindHide
		}
		return store.Add(now, func(st sorting.State) error {
			e.From = st.Place[row.Key]
			return nil
		}, e)
	case "merge":
		into, ok := findRow(lists.Rows, d.To)
		if !ok {
			return nil, errNoRow
		}
		if row.Place == sorting.Conferences || into.Place == sorting.Conferences {
			return nil, errConfMerge
		}
		e.Kind, e.To, e.ToName = sorting.KindMerge, into.Key, or(d.ToName, into.Name)
		return store.Add(now, func(st sorting.State) error {
			e.To = st.Final(e.To)
			if e.To == row.Key {
				return errSelfMerge
			}
			if cur, ok := st.Current(sorting.KindMerge, row.Key); ok {
				e.From = cur.To
			}
			return nil
		}, e)
	case "unmerge":
		// Unmerge takes every row merged into this one by hand back out:
		// one entry each, so each can be redone on its own.
		if len(row.Merged) == 0 {
			return nil, errNotMerged
		}
		var add []sorting.Entry
		for _, j := range row.Merged {
			add = append(add, sorting.Entry{Kind: sorting.KindMerge, Key: j.Key, Name: j.Name, From: row.Key, ToName: row.Name})
		}
		return store.Add(now, nil, add...)
	case "rename":
		if row.Place != sorting.Conferences {
			return nil, errRenameConf
		}
		name := strings.Join(strings.Fields(d.To), " ")
		if len([]rune(name)) > maxName {
			return nil, errLongName
		}
		e.Kind, e.To = sorting.KindRename, name
		return store.Add(now, func(st sorting.State) error {
			e.From = st.Names[row.Key]
			return nil
		}, e)
	case "split":
		return a.splitOff(store, row, d.To, now)
	case "nickname", "unnickname", "nofirst":
		return a.nickname(store, row, d, now)
	}
	return nil, &query.Error{Msg: "Unknown action."}
}

// splitOff makes one log name of a row a row of its own again (v0.11.3),
// whatever joined it. The row is looked up in every avatar's view, so its
// main name is always there to stay behind.
func (a *App) splitOff(store *sorting.Store, row index.Person, nameKey string, now time.Time) ([]sorting.Entry, error) {
	if row.Place == sorting.Conferences {
		return nil, errSplitConf
	}
	var name *index.LogName
	for i := range row.Names {
		if row.Names[i].Key == nameKey {
			name = &row.Names[i]
		}
	}
	switch {
	case name == nil:
		return nil, errNoName
	case len(row.Names) < 2:
		return nil, errSplitLast
	case name.Reason == index.ReasonMain || name.Key == row.Key || !name.Split:
		return nil, errSplitMain
	}
	e := sorting.Entry{Kind: sorting.KindSplit, Key: name.Key, Name: name.Name, Files: []string{name.Name},
		From: row.Key, ToName: row.Name, Keys: []string{name.Key, row.Key}}
	// Like an answer to a "Same chat?" card, a split is refused while
	// sorting.json had to be recovered, so it never lands on a history the
	// user has not seen put right.
	added, err := store.AddStrict(now, nil, e)
	var locked sorting.ErrLocked
	if errors.As(err, &locked) && locked.Why == sorting.ErrRecovered {
		return nil, sorting.ErrLocked{Why: errSplitRecovered}
	}
	if errors.As(err, &locked) && locked.Why == sorting.ErrUnwritable {
		return nil, sorting.ErrLocked{Why: errSplitUnwritable, Cause: locked.Cause}
	}
	return added, err
}

const (
	errSplitRecovered  = "Keepsake did not split that name off, so nothing changed. Your sorting file had to be recovered from its last good copy: open Change History to check your earlier choices, then make one change from a row's ⋯ menu (or restore sorting.json from a backup) and try again."
	errSplitUnwritable = "Keepsake could not split that name off, so nothing changed. The sorting file in your archive folder could not be written:"
)

// edit changes where a decision points: it adds a new entry of the same
// kind for the same row (Ref names the one it changes), so the old one is
// kept as it was and Undo on the new one brings it back.
func (a *App) edit(store *sorting.Store, d Decision, now time.Time) ([]sorting.Entry, error) {
	entries, _, err := store.Entries()
	if err != nil {
		return nil, err
	}
	old, ok := sorting.Derive(entries).Entry(d.ID)
	if !ok {
		return nil, plainErr(sorting.ErrNoEntry)
	}
	switch old.Kind {
	case sorting.KindMove, sorting.KindHide:
		return a.Decide(Decision{Action: "move", Key: old.Key, Name: old.Name, To: d.To, ref: old.ID}, now)
	case sorting.KindMerge:
		if old.To == "" {
			return nil, errNotEditable
		}
		return a.Decide(Decision{Action: "merge", Key: old.Key, Name: old.Name, To: d.To, ToName: d.ToName, ref: old.ID}, now)
	case sorting.KindRename:
		return a.Decide(Decision{Action: "rename", Key: old.Key, Name: old.Name, To: d.To, ref: old.ID}, now)
	}
	return nil, errNotEditable
}

func findRow(rows []index.Person, k string) (index.Person, bool) {
	for _, p := range rows {
		if p.Key == k {
			return p, true
		}
	}
	return index.Person{}, false
}

func plainErr(err error) error {
	if err == nil {
		return nil
	}
	var locked sorting.ErrLocked
	if errors.As(err, &locked) {
		return err
	}
	return &query.Error{Msg: err.Error()}
}

// History is the Inbox Archive page: every decision, newest first.
type History struct {
	Entries   []HistoryEntry `json:"entries"`
	Computers []Computer     `json:"computers"` // "My other computers"
	Notebooks []string       `json:"notebooks"` // computers with a notebook here, known without asking
	Warn      string         `json:"warn,omitempty"`
	// Changes is the Change History button's tally (v0.23.2), as in
	// Status, so the button follows an Undo or Redo made in the window.
	Changes int `json:"changes"`
}

// HistoryEntry is one decision with what became of it.
type HistoryEntry struct {
	sorting.Entry
	// Store is "profiles" for a picture or notes save (v0.15.0), whose ID
	// is profiles.json's own, "travel" for a trip change (v0.19.0), whose
	// ID is travel.json's own, "avatars" for an avatar turned on or off
	// (v0.21.0), whose ID is avatars.json's own, "dates" for a day/month
	// answer (v0.23.0), whose ID is dateorder.json's own, "names" for an
	// account's name given, changed or cleared (v0.23.1), whose ID is
	// avatar-labels.json's own; "" for a sorting decision.
	Store   string `json:"store,omitempty"`
	Undone  bool   `json:"undone"`            // undone now (Redo brings it back)
	Current bool   `json:"current"`           // it is what the row does now
	Edited  int    `json:"edited,omitempty"`  // a later entry that edited it
	FromTxt string `json:"fromTxt,omitempty"` // From in words (a merge target's name)

	// For a trip's details (v0.21.0): the people this change added to
	// or took off who was with you, and whether it changed anything else
	// too (the name, notes, tags or where it started). People's names
	// are listed; the notes themselves never are. For a "not with" change
	// (v0.24.1) they are who was said not to be there, and who Keepsake may
	// guess about again.
	WithAdded   []string `json:"withAdded,omitempty"`
	WithRemoved []string `json:"withRemoved,omitempty"`
	OtherToo    bool     `json:"otherToo,omitempty"`
}

// Computer is one name in "My other computers", with the entry that added
// it (removing it is Undo of that entry).
type Computer struct {
	Name string `json:"name"`
	ID   int    `json:"id"`
	Via  string `json:"via,omitempty"` // "suggestion" when it came from a Yes in the Review box
}

// SortingHistory lists the Inbox Archive.
func (a *App) SortingHistory() (History, error) {
	entries, warn, err := a.sortingStore().Entries()
	if err != nil {
		return History{}, err
	}
	st := sorting.Derive(entries)
	h := History{Entries: []HistoryEntry{}, Computers: []Computer{}, Notebooks: a.NotebookComputers(), Warn: warn}
	edited := map[int]int{}
	for _, e := range entries {
		if e.Ref != 0 && sorting.IsDecision(e.Kind) {
			edited[e.Ref] = e.ID
		}
	}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if !sorting.IsDecision(e.Kind) {
			continue
		}
		he := HistoryEntry{Entry: e, Undone: st.Undone[e.ID], Edited: edited[e.ID]}
		he.Current = st.IsCurrent(e)
		if e.Kind == sorting.KindOwnName {
			// The page never gets a whole key.
			he.Key, he.Name = "", or(e.Name, a.labeler().defaultAs(e.Key, false))
		}
		if e.Kind == sorting.KindComputer && he.Current {
			h.Computers = append(h.Computers, Computer{Name: e.To, ID: e.ID, Via: e.Via})
		}
		h.Entries = append(h.Entries, he)
	}
	sort.Slice(h.Computers, func(i, j int) bool { return h.Computers[i].Name < h.Computers[j].Name })
	// Picture and notes saves (v0.15.0) join the list by time, newest
	// first, like every other change the user made.
	mine, pwarn, err := a.profileHistory()
	if err != nil {
		return History{}, err
	}
	// Trip changes (v0.19.0) join the same way.
	trips, twarn, err := a.travelHistory()
	if err != nil {
		return History{}, err
	}
	mine = append(mine, trips...)
	// Avatar switches (v0.21.0) too.
	avs, awarn := a.avatarHistory()
	mine = append(mine, avs...)
	if awarn != "" {
		twarn = strings.TrimSpace(twarn + " " + awarn)
	}
	// Account names (v0.23.1) too.
	mine = append(mine, a.labelHistory()...)
	// Day/month answers (v0.23.0) too.
	dos, dwarn := a.dateOrderHistory()
	mine = append(mine, dos...)
	if dwarn != "" {
		twarn = strings.TrimSpace(twarn + " " + dwarn)
	}
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].At.Before(mine[j].At) })
	if twarn != "" {
		pwarn = strings.TrimSpace(pwarn + " " + twarn)
	}
	if len(mine) > 0 {
		for i, j := 0, len(mine)-1; i < j; i, j = i+1, j-1 {
			mine[i], mine[j] = mine[j], mine[i]
		}
		h.Entries = append(h.Entries, mine...)
		sort.SliceStable(h.Entries, func(i, j int) bool { return h.Entries[i].At.After(h.Entries[j].At) })
	}
	if pwarn != "" {
		h.Warn = strings.TrimSpace(h.Warn + " " + pwarn)
	}
	h.Changes = a.SessionChanges()
	return h, nil
}
