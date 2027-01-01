package sorting

import (
	"errors"
	"maps"
	"sort"
	"strings"
)

// State is what the history adds up to now: for each row name, the tab the
// user chose, the row it was merged into and the name the user gave it.
// Each is the newest entry of that kind for that name that has not been
// undone, so undoing a decision brings back the one before it, or
// Keepsake's own guess if there was none.
type State struct {
	Place map[string]string // NameKey -> place; absent means automatic
	Merge map[string]string // NameKey -> NameKey of the final row it joins
	Names map[string]string // NameKey -> the user's own name for it
	// MergeName is how each merge target was shown when chosen, so a row
	// whose target has no logs for the avatar on screen still has a name.
	MergeName map[string]string
	// Computers are the user's "My other computers", as typed or as
	// learnt from a "Yes" to a copy-tail suggestion.
	Computers []string
	// NotTails are copy tails (Loose form) the user said are not copies
	// from another computer; NotPairs are pairs of rows (keys, smaller
	// first) the user said are different people. Neither is suggested
	// again.
	NotTails map[string]bool
	NotPairs map[[2]string]bool
	// Split holds the log names (NameKey) the user split off a row, each
	// with the ID of the entry that did it: such a name is a row of its
	// own, whatever would join it, unless the user merged it again later
	// (a merge entry newer than the split).
	Split map[string]int
	// Nicknames are each friend row's "Also called…" names (v0.11.4), in
	// the order they were added; NoFirst holds the rows whose first name
	// is not looked for.
	Nicknames map[string][]string
	NoFirst   map[string]bool
	// Agents are the names the user gave people whose name was not saved
	// (v0.99.14), by the id in the chats.
	Agents map[string]string
	// OwnNames are the "Also known as…" names of the user's own avatars
	// (v1.2.3), by the avatar's key, in the order they were added.
	OwnNames map[string][]string
	// Rules are the user's own rules (v0.13.0), top to bottom, with the
	// copy-tail rules among them; BuiltinOff holds the built-in rules the
	// user turned off, each with the entry that did it.
	Rules      []UserRule
	BuiltinOff map[string]int

	Undone map[int]bool  // entry ID -> undone now
	byID   map[int]Entry // every entry
	pos    map[int]int   // entry ID -> its place in the history (later is newer)
	latest map[aspectKey]int
}

type aspectKey struct{ aspect, key string }

func aspectOf(kind string) string {
	switch kind {
	case KindMove, KindHide:
		return "place"
	}
	return kind
}

// aspectKeyOf is what a decision is the newest of: each nickname of a row,
// and each old name of an avatar, stands on its own; every other kind has
// one per row.
func aspectKeyOf(e Entry) aspectKey {
	if e.Kind == KindNickname || e.Kind == KindOwnName {
		return aspectKey{e.Kind, NicknameAspect(e.Key, or(e.To, e.From))}
	}
	return aspectKey{aspectOf(e.Kind), e.Key}
}

// NicknameAspect is the key Current takes for one nickname of a row.
func NicknameAspect(row, nick string) string {
	return row + "\x00" + Loose(nick)
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Derive works out the State from a history, oldest entry first.
func Derive(entries []Entry) State {
	st := State{
		Place: map[string]string{}, Merge: map[string]string{}, Names: map[string]string{},
		MergeName: map[string]string{}, Undone: map[int]bool{}, byID: map[int]Entry{}, pos: map[int]int{}, latest: map[aspectKey]int{},
		NotTails: map[string]bool{}, NotPairs: map[[2]string]bool{}, Split: map[string]int{},
		Nicknames: map[string][]string{}, NoFirst: map[string]bool{}, Agents: map[string]string{},
		OwnNames: map[string][]string{},
	}
	for i, e := range entries {
		st.byID[e.ID], st.pos[e.ID] = e, i
		switch e.Kind {
		case KindUndo:
			st.Undone[e.Ref] = true
		case KindRedo:
			delete(st.Undone, e.Ref)
		}
	}
	// The newest live decision per name and aspect wins.
	ids := make([]int, 0, len(st.byID))
	for id := range st.byID {
		ids = append(ids, id)
	}
	st.sortIDs(ids)
	for _, id := range ids {
		e := st.byID[id]
		if !IsDecision(e.Kind) || st.Undone[id] || e.Key == "" {
			continue
		}
		st.latest[aspectKeyOf(e)] = id
	}
	direct := map[string]string{}
	for ak, id := range st.latest {
		e := st.byID[id]
		switch ak.aspect {
		case "place":
			if e.To != Automatic && IsPlace(e.To) {
				st.Place[ak.key] = e.To
			}
		case KindMerge:
			if e.To != "" && e.To != ak.key {
				direct[ak.key] = e.To
				st.MergeName[e.To] = e.ToName
			}
		case KindRename:
			if e.To != "" {
				st.Names[ak.key] = e.To
			}
		case KindComputer:
			if e.To != "" {
				st.Computers = append(st.Computers, e.To)
			}
		case KindSplit:
			st.Split[ak.key] = id
			if len(e.Keys) == 2 {
				st.NotPairs[Pair(e.Keys[0], e.Keys[1])] = true
			}
		case KindNoFirst:
			if e.To != "" {
				st.NoFirst[ak.key] = true
			}
		case KindAgentName:
			if e.To != "" {
				st.Agents[ak.key] = e.To
			}
		case KindNotSame:
			if t, ok := strings.CutPrefix(ak.key, "tail:"); ok {
				st.NotTails[t] = true
			}
			for i, a := range e.Keys {
				for _, b := range e.Keys[i+1:] {
					st.NotPairs[Pair(a, b)] = true
				}
			}
		}
	}
	sort.Strings(st.Computers)
	// Nicknames and old names keep the order they were added in.
	var nickIDs []int
	for ak, id := range st.latest {
		if (ak.aspect == KindNickname || ak.aspect == KindOwnName) && st.byID[id].To != "" {
			nickIDs = append(nickIDs, id)
		}
	}
	st.sortIDs(nickIDs)
	for _, id := range nickIDs {
		e := st.byID[id]
		if e.Kind == KindOwnName {
			st.OwnNames[e.Key] = append(st.OwnNames[e.Key], e.To)
			continue
		}
		st.Nicknames[e.Key] = append(st.Nicknames[e.Key], e.To)
	}
	// Merges are followed to the end, so merging into a row that is itself
	// merged lands on the final row. A loop (possible only after undoing
	// and redoing in an odd order) is broken by leaving that merge out.
	for k := range direct {
		if t, ok := follow(direct, k); ok {
			st.Merge[k] = t
		}
	}
	st.deriveRules()
	return st
}

// sortIDs puts entries in the order they were made. Their numbers do not
// say: another computer's are made up (see package joined).
func (st *State) sortIDs(ids []int) {
	sort.Slice(ids, func(i, j int) bool { return st.pos[ids[i]] < st.pos[ids[j]] })
}

// follow walks merges from k to the row it ends in. ok is false for a loop.
func follow(direct map[string]string, k string) (string, bool) {
	seen := map[string]bool{k: true}
	cur := k
	for {
		next, ok := direct[cur]
		if !ok {
			return cur, cur != k
		}
		if seen[next] {
			return "", false
		}
		seen[next] = true
		cur = next
	}
}

// Decided reports whether the user decided anything about row k: its
// tab, its name, a merge of it, or a merge into it.
func (st State) Decided(k string) bool {
	if _, ok := st.Place[k]; ok {
		return true
	}
	if _, ok := st.Names[k]; ok {
		return true
	}
	if _, ok := st.Merge[k]; ok {
		return true
	}
	for _, t := range st.Merge {
		if t == k {
			return true
		}
	}
	return false
}

// SplitOff reports whether the log name with NameKey k was split off its
// row and has not been merged again since.
func (st State) SplitOff(k string) bool {
	id, ok := st.Split[k]
	if !ok {
		return false
	}
	if m, ok := st.Current(KindMerge, k); ok && st.pos[m.ID] > st.pos[id] && m.To != "" {
		return false
	}
	return true
}

// Final is the row key k ends up in: k itself unless it was merged.
func (st State) Final(k string) string {
	if t, ok := st.Merge[k]; ok {
		return t
	}
	return k
}

// Spread gives each of keys what the user decided about the row from: its
// tab, its merge and its split. A key the user decided about itself keeps
// that. It is for nearby chat, which was one row for every avatar until
// v0.99.15 and is one row each since: a decision about the old row still
// holds for all of them, and the file is left as it is.
func (st State) Spread(from string, keys []string) State {
	place, placed := st.Place[from]
	into, merged := st.Merge[from]
	split, off := st.Split[from], st.SplitOff(from)
	if !placed && !merged && !off {
		return st
	}
	st.Place, st.Merge, st.Split = maps.Clone(st.Place), maps.Clone(st.Merge), maps.Clone(st.Split)
	for _, k := range keys {
		if _, own := st.Current("place", k); placed && !own {
			st.Place[k] = place
		}
		_, own := st.Current(KindMerge, k)
		_, ownSplit := st.Split[k]
		if own || ownSplit {
			continue
		}
		if merged && into != k {
			st.Merge[k] = into
		}
		if off {
			st.Split[k] = split
		}
	}
	return st
}

// Current returns the live decision of an aspect ("place", "merge",
// "rename") for a key, if any.
func (st State) Current(aspect, key string) (Entry, bool) {
	id, ok := st.latest[aspectKey{aspect, key}]
	if !ok {
		return Entry{}, false
	}
	return st.byID[id], true
}

// IsCurrent reports whether e is what its row does now: the newest live
// decision of its kind (for a nickname, of that nickname).
func (st State) IsCurrent(e Entry) bool {
	id, ok := st.latest[aspectKeyOf(e)]
	return ok && id == e.ID
}

// Entry returns the entry with the given ID.
func (st State) Entry(id int) (Entry, bool) {
	e, ok := st.byID[id]
	return e, ok
}

// Errors the page shows as they are.
var (
	ErrNoEntry   = errors.New("That decision is not in Change History.")
	ErrNotUndone = errors.New("That decision has not been undone, so there is nothing to redo.")
	ErrUndone    = errors.New("That decision is already undone.")
	ErrMergeLoop = errors.New("That would merge a row into itself.")
)

// CheckUndo refuses undoing an entry that is not a live decision.
func (st State) CheckUndo(id int) error {
	e, ok := st.byID[id]
	if !ok || !IsDecision(e.Kind) {
		return ErrNoEntry
	}
	if st.Undone[id] {
		return ErrUndone
	}
	return nil
}

// CheckRedo refuses redoing an entry that is not undone, or a merge that
// would now make a loop.
func (st State) CheckRedo(id int) error {
	e, ok := st.byID[id]
	if !ok || !IsDecision(e.Kind) {
		return ErrNoEntry
	}
	if !st.Undone[id] {
		return ErrNotUndone
	}
	if e.Kind == KindMerge && e.To != "" && st.Final(e.To) == e.Key {
		return ErrMergeLoop
	}
	return nil
}

// Pair is the map key for two rows, smaller key first.
func Pair(a, b string) [2]string {
	if b < a {
		a, b = b, a
	}
	return [2]string{a, b}
}
