package index

import (
	"slices"
	"strings"
	"testing"

	"keepsake/internal/textnorm"
)

// TestShownNames: every display name a friend's messages ever showed, also
// one too long for the parser, and nobody else's. All names are made up.
func TestShownNames(t *testing.T) {
	at := func(day, who string) string { return "[2026/11/" + day + " 10:00]  " + who + ": hello\n" }
	fancy := strings.Repeat("\U0001D4DC", 20)
	ix := buildPeople(t, map[string]string{
		"wren_tester/marlow.finch.txt": at("01", "Old Moon (marlow.finch)") + at("02", "New Moon (away) (Marlow.Finch)") + at("03", "Birdie (wren.tester)"),
		"wren_tester/ivo Resident.txt": at("01", "Ivo the Bold (ivo)"),
		"wren_tester/cleo.marsh.txt":   at("01", fancy+" (cleo.marsh)") + at("02", "It was (I think): nice"),
	})
	for name, want := range map[string][]string{
		"marlow.finch": {"New Moon (away) (Marlow.Finch)", "Old Moon (marlow.finch)"},
		"Marlow Finch": {"New Moon (away) (Marlow.Finch)", "Old Moon (marlow.finch)"},
		"ivo Resident": {"Ivo the Bold (ivo)"},
		"cleo.marsh":   {fancy + " (cleo.marsh)"},
		"Dov Ashcombe": nil,
	} {
		for range 2 { // the second look reads nothing again
			got, err := ix.ShownNames(Pick{{Type: "im", Key: textnorm.Key(name)}})
			var texts []string
			for _, n := range got {
				texts = append(texts, n.Text)
			}
			slices.Sort(texts)
			if err != nil || !slices.Equal(texts, want) {
				t.Errorf("%s: %q, want %q (%v)", name, texts, want, err)
			}
		}
	}
	if got, _ := ix.ShownNames(Pick{{Type: "group", Key: textnorm.Key("marlow.finch")}}); got != nil {
		t.Error("a group has a friend's names")
	}
}
