package app

import (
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

// FindNames keeps the rows one of whose names holds every word typed:
// the name shown, the log names (display name or username), the names on
// the friend's messages, rows merged into it and the "Also called…" names.
// by says, for a row found by a name its line in the list does not show,
// which name that was.
func (a *App) FindNames(rows []index.Person, typed string) (found []index.Person, by map[string]string, err error) {
	if r := []rune(typed); len(r) > maxTyped {
		typed = string(r[:maxTyped])
	}
	words := strings.Fields(nameForm(typed))
	if len(words) == 0 {
		return nil, nil, nil
	}
	by = map[string]string{}
	ix := a.Index()
	for _, p := range rows {
		names := rowNames(p)
		ok, name := holdsWords(names, words)
		if !ok && p.Place != sorting.Conferences {
			shown, err := ix.ShownNames(p.Members)
			if err != nil {
				return nil, nil, err
			}
			for i := len(shown) - 1; i >= 0 && !ok; i-- { // the newest name first
				ok, name = holdsWords([]string{shown[i].Text}, words)
			}
		}
		if !ok {
			continue
		}
		found = append(found, p)
		if nameForm(name) != nameForm(names[0]) {
			by[p.Key] = name
		}
	}
	return found, by, nil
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

// holdsWords finds the first name that holds every word.
func holdsWords(names, words []string) (bool, string) {
next:
	for _, n := range names {
		form := nameForm(n)
		for _, w := range words {
			if !strings.Contains(form, w) {
				continue next
			}
		}
		return true, n
	}
	return false, ""
}
