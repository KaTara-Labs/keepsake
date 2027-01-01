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
// accents ignored, and a user name's "." and "_" the same as a space.
func nameForm(s string) string {
	return strings.Join(strings.FieldsFunc(textnorm.Fold(s), func(r rune) bool { return r == '.' || r == '_' || r == ' ' || r == '\u00a0' }), " ")
}

// FindNames gives the rows of an avatar's lists ("" for all) one of whose
// names holds every word typed: the name shown, the log names (display name
// or username), the names on the friend's messages, rows merged into it and
// the "Also called…" names. by says, for a row found by a name its line in
// the list does not show, which name that was. It works on what was kept of
// the rows (see keptrows.go), so a letter typed works nothing out again.
func (a *App) FindNames(avatar, typed string) (l Lists, by map[string]string, err error) {
	l, names, err := a.keptNames(avatar)
	if err != nil {
		return Lists{}, nil, err
	}
	rows := l.Rows
	l.Rows, l.Counts = nil, maps.Clone(l.Counts)
	if r := []rune(typed); len(r) > maxTyped {
		typed = string(r[:maxTyped])
	}
	words := strings.Fields(nameForm(typed))
	if len(words) == 0 {
		return l, nil, nil
	}
	by = map[string]string{}
	for _, p := range rows {
		for _, n := range names[p.Key] {
			if !n.holds(words) {
				continue
			}
			l.Rows = append(l.Rows, p)
			if n.form != names[p.Key][0].form {
				by[p.Key] = n.name
			}
			break
		}
	}
	return l, by, nil
}

// rowNames are the names a row itself knows, the one shown first.
func rowNames(p index.Person) []string {
	if p.Place == sorting.Conferences {
		// A conference's log name is only a code; the row shows the name
		// the user gave it, or who spoke.
		people := strings.Join(p.People, ", ")
		if p.Renamed {
			return []string{p.Name, people}
		}
		return []string{people}
	}
	out := []string{p.Name}
	for _, n := range p.Names {
		out = append(out, trimGroup(n.Name))
	}
	for _, n := range p.Raw {
		out = append(out, trimGroup(n))
	}
	for _, m := range p.Merged {
		out = append(out, m.Name)
	}
	return append(out, p.Nicknames...)
}

func trimGroup(name string) string {
	if t, ok := strings.CutSuffix(name, " (group)"); ok {
		return t
	}
	return name
}

// holds says whether a name holds every word.
func (n nameToFind) holds(words []string) bool {
	for _, w := range words {
		if !strings.Contains(n.form, w) {
			return false
		}
	}
	return true
}
