package app

import (
	"maps"
	"strings"

	"keepsake/internal/index"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// Finding a row by its name (v0.99.9): the pills under the search box and
// the small box under the list tabs. Only names are looked at, never what
// was said.

// maxTyped is the most of what was typed that is looked for.
const maxTyped = 200

// nameForm is how a name and what was typed are compared: capitals and
// accents ignored, lookalike letters read as the plain ones (v1.2.9), and a
// user name's "." and "_" the same as a space.
func nameForm(s string) string { return spaced(textnorm.Plain(s)) }

func spaced(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == '_' || r == ' ' || r == '\u00a0' }), " ")
}

// FoundBy says how FindNames found a row, where its line in the list does
// not show that by itself.
type FoundBy struct {
	Name  string // the name that was found, for one the line does not show
	Plain string // its plain spelling, for one not found as it is written
}

// FindNames gives the rows of an avatar's lists ("" for all) one of whose
// names holds every word typed: the name shown, the log names (display name
// or username), the names on the friend's messages, rows merged into it and
// the "Also called…" names. by says how, for a row whose line in the list
// does not show why it was found. It works on what was kept of the rows
// (see keptrows.go), so a letter typed works nothing out again.
func (a *App) FindNames(avatar, typed string) (l Lists, by map[string]FoundBy, err error) {
	l, names, err := a.keptNames(avatar)
	if err != nil {
		return Lists{}, nil, err
	}
	rows := l.Rows
	l.Rows, l.Counts = nil, maps.Clone(l.Counts)
	if r := []rune(typed); len(r) > maxTyped {
		typed = string(r[:maxTyped])
	}
	words, asTyped := strings.Fields(nameForm(typed)), strings.Fields(spaced(textnorm.Key(typed)))
	if len(words) == 0 {
		return l, nil, nil
	}
	by = map[string]FoundBy{}
	for _, p := range rows {
		n, ok := bestName(names[p.Key], words, asTyped)
		if !ok {
			continue
		}
		l.Rows = append(l.Rows, p)
		var f FoundBy
		if !n.shown {
			f.Name = n.name
		}
		if !n.written(asTyped) {
			f.Plain = n.plain
		}
		if f != (FoundBy{}) {
			by[p.Key] = f
		}
	}
	return l, by, nil
}

// bestName is the name of a row that holds every word: one the row's line
// shows with the words as typed, if there is one, or else the first.
func bestName(names []nameToFind, words, asTyped []string) (best nameToFind, ok bool) {
	for _, n := range names {
		if !n.holds(words) {
			continue
		}
		if n.shown && n.written(asTyped) {
			return n, true
		}
		if !ok {
			best, ok = n, true
		}
	}
	return best, ok
}

// rowNames are the names a row itself knows, the ones its line shows first:
// shown says how many.
func rowNames(p index.Person) (names []string, shown int) {
	if p.Place == sorting.Conferences {
		// A conference's log name is only a code; the row shows the name
		// the user gave it, or who spoke.
		people := strings.Join(p.People, ", ")
		if p.Renamed {
			return []string{p.Name, people}, 1
		}
		return []string{people}, 1
	}
	out := []string{p.Name}
	if p.Display != "" {
		out = []string{p.Display, p.User, p.Name}
	}
	shown = len(out)
	for _, n := range p.Names {
		out = append(out, trimGroup(n.Name))
	}
	for _, n := range p.Raw {
		out = append(out, trimGroup(n))
	}
	for _, m := range p.Merged {
		out = append(out, m.Name)
	}
	return append(out, p.Nicknames...), shown
}

func trimGroup(name string) string {
	if t, ok := strings.CutSuffix(name, " (group)"); ok {
		return t
	}
	return name
}

// holds says whether a name holds every word.
func (n nameToFind) holds(words []string) bool { return holdsAll(n.form, words) }

// written says whether it holds the words with the letters they were typed
// in, not only by its plain spelling.
func (n nameToFind) written(asTyped []string) bool { return n.plain == "" || holdsAll(n.raw, asTyped) }

func holdsAll(s string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}
