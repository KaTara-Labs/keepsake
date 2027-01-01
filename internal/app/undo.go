package app

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"keepsake/internal/index"
	"keepsake/internal/profiles"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
)

// What an Undo will do, told before it is done (v0.99.7). The lists are
// worked out twice, as they are and as they would be with the Undo added
// to the history, exactly as saving it would, and the difference is put in
// plain words. Nothing is saved.

// UndoPreview is the box an Undo opens first.
type UndoPreview struct {
	// Changes says what separates, returns or goes back; Stays what a row
	// that something leaves keeps, such as nicknames given to it since.
	Changes []string `json:"changes"`
	Stays   []string `json:"stays"`
	// Nothing is true when nothing on screen changes, with the reason as
	// the only line of Changes.
	Nothing bool `json:"nothing,omitempty"`
}

// maxUndoLines is the most lines one part of the box lists.
const maxUndoLines = 8

// UndoSorting works out what undoing sorting decision id would do.
func (a *App) UndoSorting(id int) (UndoPreview, error) {
	entries, _, err := a.sortingStore().Entries()
	if err != nil {
		return UndoPreview{}, err
	}
	st := sorting.Derive(entries)
	if err := st.CheckUndo(id); err != nil {
		return UndoPreview{}, &query.Error{Msg: err.Error()}
	}
	e, _ := st.Entry(id)
	after := append(slices.Clone(entries), sorting.Entry{ID: sorting.NextID(entries), Kind: sorting.KindUndo, Ref: id})
	was, err := a.Index().Rows("", a.rulesOf(entries))
	if err != nil {
		return UndoPreview{}, err
	}
	will, err := a.Index().Rows("", a.rulesOf(after))
	if err != nil {
		return UndoPreview{}, err
	}
	mine, _, err := a.profilesStore().Entries()
	if err != nil {
		return UndoPreview{}, err
	}
	// The lists show nicknames only in Friends; here they count wherever
	// the row is, since they are kept all the same.
	for _, side := range []struct {
		rows []index.Person
		st   sorting.State
	}{{was, st}, {will, sorting.Derive(after)}} {
		for i := range side.rows {
			side.rows[i].Nicknames, side.rows[i].NoFirst = index.RowNicknames(side.rows[i], side.st)
		}
	}
	pv := UndoPreview{Changes: []string{}, Stays: []string{}}
	if st.IsCurrent(e) {
		pv.Changes = append(pv.Changes, undoneRule(e)...)
	}
	changes, stays := rowsDiff(was, will, profiles.Derive(mine))
	pv.Changes = append(pv.Changes, capLines(changes)...)
	pv.Stays = append(pv.Stays, capLines(stays)...)
	if len(pv.Changes) == 0 {
		pv.Nothing = true
		why := "Nothing you see changes now."
		if !st.IsCurrent(e) {
			why = "Nothing you see changes now, because a later choice of yours counts instead. That later choice stays."
		}
		pv.Changes = append(pv.Changes, why)
	}
	return pv, nil
}

// undoneRule says what goes back that is not a row: a rule, a computer or
// an answer.
func undoneRule(e sorting.Entry) []string {
	name := quoteName(or(e.Name, e.Key))
	switch e.Kind {
	case sorting.KindComputer:
		return []string{"New copies from the computer " + quoteName(e.To) + " are no longer joined by themselves."}
	case sorting.KindNotSame:
		if strings.HasPrefix(e.Key, "tail:") {
			return []string{"Keepsake may ask again about chats ending in " + quoteName("-"+e.Name) + "."}
		}
		var names []string
		for _, f := range e.Files {
			names = append(names, quoteName(f))
		}
		return []string{"Keepsake may ask again whether " + joinWords(names) + " are the same chat."}
	case sorting.KindRule:
		switch {
		case e.Rule == nil:
			return []string{"The rule " + name + " comes back."}
		case e.Ref != 0:
			return []string{"The rule " + name + " goes back to what it said before."}
		}
		return []string{"The rule " + name + " goes away."}
	case sorting.KindRuleOff:
		if e.To == "off" {
			return []string{"The rule " + name + " is turned on again."}
		}
		return []string{"The rule " + name + " is turned off again."}
	case sorting.KindAgentName:
		return []string{"Lines that show " + quoteName(e.To) + " because you said who it was go back to what they showed before."}
	case sorting.KindOwnName:
		if e.To == "" {
			return []string{"Lines by " + quoteName(e.From) + " count as yours again."}
		}
		return []string{"Lines by " + quoteName(e.To) + " no longer count as yours."}
	case sorting.KindRuleOrder:
		return []string{"Your rules go back to the order they had before."}
	}
	return nil
}

func capLines(lines []string) []string {
	if len(lines) <= maxUndoLines {
		return lines
	}
	more := len(lines) - maxUndoLines + 1
	return append(slices.Clone(lines[:maxUndoLines-1]), "And "+num(more)+" more changes like these.")
}

// rowsDiff puts the difference between two sets of rows into words: what
// changes, and what each row that something leaves keeps.
func rowsDiff(was, will []index.Person, mine profiles.State) (changes, stays []string) {
	type at struct{ was, will int }
	names := map[string]*at{}
	raw := map[string]string{}
	var order []string
	for i, p := range was {
		for _, n := range p.Names {
			names[n.Key] = &at{was: i, will: -1}
			raw[n.Key] = n.Name
			order = append(order, n.Key)
		}
	}
	for i, p := range will {
		for _, n := range p.Names {
			if names[n.Key] == nil {
				names[n.Key] = &at{was: -1}
				raw[n.Key] = n.Name
				order = append(order, n.Key)
			}
			names[n.Key].will = i
		}
	}
	// Which row each row is afterwards: the one with its key, or else the
	// one that holds exactly the same names (joining two spellings of one
	// person can change which of them is the key).
	next := map[int]int{}
	prev := map[int]int{}
	keyAt := map[string]int{}
	for i, p := range will {
		keyAt[p.Key] = i
	}
	pair := func(i, j int) { next[i], prev[j] = j, i }
	for i, p := range was {
		if j, ok := keyAt[p.Key]; ok {
			pair(i, j)
		}
	}
	for i, p := range was {
		if _, ok := next[i]; ok || len(p.Names) == 0 {
			continue
		}
		j := names[p.Names[0].Key].will
		if j < 0 || len(will[j].Names) != len(p.Names) {
			continue
		}
		if _, taken := prev[j]; taken {
			continue
		}
		same := true
		for _, n := range p.Names {
			same = same && names[n.Key].will == j
		}
		if same {
			pair(i, j)
		}
	}

	// Names that change rows, together when they go to the same one.
	type move struct{ from, to int }
	moved := map[move][]string{}
	var moves []move
	left := map[int]bool{} // rows (as they are now) that something leaves
	for _, k := range order {
		n := names[k]
		if n.was < 0 || n.will < 0 {
			continue
		}
		if j, ok := next[n.was]; ok && j == n.will {
			continue
		}
		m := move{n.was, n.will}
		if moved[m] == nil {
			moves = append(moves, m)
		}
		moved[m] = append(moved[m], k)
		left[n.was] = true
	}
	for _, m := range moves {
		p := will[m.to]
		if _, had := prev[m.to]; had {
			var ns []string
			for _, k := range moved[m] {
				ns = append(ns, quoteName(raw[k]))
			}
			verb := " goes into "
			if len(ns) > 1 {
				verb = " go into "
			}
			changes = append(changes, joinWords(ns)+verb+rowName(p)+".")
			continue
		}
		line := rowName(p) + " becomes a row of its own again, in " + sorting.PlaceName(p.Place) + ", with its " + linesWord(p.Lines)
		var with []string
		for _, n := range p.Nicknames {
			with = append(with, "the nickname "+quoteName(n))
		}
		if hasNotes(p, mine) {
			with = append(with, "its own notes")
		}
		if hasPicture(p, mine) {
			with = append(with, "its own picture")
		}
		if len(with) > 0 {
			line += " and " + joinWords(with)
		}
		changes = append(changes, line+".")
	}

	// Rows that stay: what is different about each.
	idx := make([]int, 0, len(next))
	for i := range next {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		b, p := was[i], will[next[i]]
		if b.Place != p.Place {
			changes = append(changes, rowName(p)+" goes back to "+sorting.PlaceName(p.Place)+".")
		}
		if b.Name != p.Name || b.Renamed != p.Renamed {
			switch {
			case p.Renamed || p.Place != sorting.Conferences:
				changes = append(changes, rowName(b)+" is called "+quoteName(p.Name)+" again.")
			default:
				changes = append(changes, rowName(b)+" shows who was there again instead of the name you gave it.")
			}
		}
		if !left[i] { // a nickname that leaves with its own row is told above
			for _, n := range b.Nicknames {
				if !slices.Contains(p.Nicknames, n) {
					changes = append(changes, rowName(p)+" no longer has the nickname "+quoteName(n)+".")
				}
			}
			for _, n := range p.Nicknames {
				if !slices.Contains(b.Nicknames, n) {
					changes = append(changes, rowName(p)+" has the nickname "+quoteName(n)+" again.")
				}
			}
		}
		if b.NoFirst != p.NoFirst {
			if p.NoFirst {
				changes = append(changes, "Everywhere stops looking for the first name of "+rowName(p)+".")
			} else {
				changes = append(changes, "Everywhere looks for the first name of "+rowName(p)+" again.")
			}
		}
		if !left[i] || !holdsAny(p, b) {
			continue
		}
		stays = append(stays, rowKeeps(p, mine)...)
	}
	return changes, stays
}

// holdsAny reports whether a row still holds one of the names it had.
func holdsAny(p, before index.Person) bool {
	for _, n := range p.Names {
		if slices.ContainsFunc(before.Names, func(b index.LogName) bool { return b.Key == n.Key }) {
			return true
		}
	}
	return false
}

// rowKeeps says what a row has after something left it.
func rowKeeps(p index.Person, mine profiles.State) []string {
	name := rowName(p)
	out := []string{name + " stays in " + sorting.PlaceName(p.Place) + ", with its " + linesWord(p.Lines) + "."}
	if p.Renamed {
		out = append(out, name+" keeps the name you gave it.")
	}
	if len(p.Nicknames) > 0 {
		var ns []string
		for _, n := range p.Nicknames {
			ns = append(ns, quoteName(n))
		}
		word := "nickname "
		if len(ns) > 1 {
			word = "nicknames "
		}
		out = append(out, name+" keeps the "+word+joinWords(ns)+", also if you gave it while they were together.")
	}
	if len(p.Names) > 1 {
		var ns []string
		for _, n := range p.Names {
			if n.Reason != index.ReasonMain {
				ns = append(ns, quoteName(n.Name))
			}
		}
		if len(ns) > maxUndoLines {
			ns = append(ns[:maxUndoLines-1:maxUndoLines-1], num(len(ns)-maxUndoLines+1)+" more")
		}
		out = append(out, name+" still holds "+joinWords(ns)+".")
	}
	switch notes, pic := hasNotes(p, mine), hasPicture(p, mine); {
	case notes && pic:
		out = append(out, name+" keeps its notes and picture.")
	case notes:
		out = append(out, name+" keeps its notes.")
	case pic:
		out = append(out, name+" keeps its picture.")
	}
	return out
}

func hasNotes(p index.Person, mine profiles.State) bool {
	return slices.ContainsFunc(index.RowKeys(p), func(k string) bool { return !mine.Notes[k].Empty() })
}

func hasPicture(p index.Person, mine profiles.State) bool {
	return slices.ContainsFunc(index.RowKeys(p), func(k string) bool { return mine.Picture[k] != "" })
}

// rowName is a row in words. A conference with no name of the user's own
// is told by who was there, since its log's name says nothing.
func rowName(p index.Person) string {
	if p.Place != sorting.Conferences || p.Renamed || len(p.People) == 0 {
		return quoteName(p.Name)
	}
	who := strings.Join(p.People, ", ")
	if p.More > 0 {
		who += " and " + strconv.Itoa(p.More) + " more"
	}
	return "The conference with " + who
}

func linesWord(n int) string {
	if n == 1 {
		return "1 line"
	}
	return num(n) + " lines"
}
