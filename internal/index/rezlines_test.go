package index

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// RezLines finds exactly the lines that asking Where about every line does.
func TestRezLinesFindTheSame(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	first := []string{"Cobalt", "Zoë", "Al", "Marlow", "Pip", "O"}
	last := []string{"Quill", "Étoile", "Finch", "Vale", "X"}
	name := func() string { return first[rnd.IntN(len(first))] + " " + last[rnd.IntN(len(last))] }
	said := []string{"my rezday is 4 March", "joined", "%s was born", "hi %s!", "%s", "", "%ss", "x%s", "\n%s\n"}
	var lines []Line
	for range 400 {
		text := said[rnd.IntN(len(said))]
		if strings.Contains(text, "%s") {
			n := name()
			if rnd.IntN(2) == 0 {
				n, _, _ = strings.Cut(n, " ")
			}
			text = fmt.Sprintf(text, n)
		}
		lines = append(lines, Line{Avatar: "wren_holloway", Chat: name(), ChatType: []string{"im", "group", "nearby"}[rnd.IntN(3)], Speaker: name(), Text: text})
	}
	r := NewRezLines(lines)
	any := 0
	for _, f := range first {
		for _, l := range last {
			p := Person{Name: f + " " + l, Place: sorting.Friends, Members: Pick{{Type: "im", Key: textnorm.Key(f + " " + l)}, {Type: "nearby", Key: textnorm.Key(f + " " + l), Avatar: "wren_holloway"}}}
			s := NewRezScope(p, MentionGroups(p, []string{"Old " + l, "Marlow"}, false))
			got, want := map[int]int{}, map[int]int{}
			last := -1
			r.Each(s, func(i, w int) {
				if i <= last {
					t.Fatalf("line %d after line %d", i, last)
				}
				got[i], last = w, i
			})
			for i, l := range lines {
				if w := s.Where(Fold(l)); w >= 0 {
					want[i] = w
				}
			}
			any += len(want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %d lines, want %d", p.Name, len(got), len(want))
			}
		}
	}
	if any == 0 {
		t.Error("nothing was there to find")
	}
}
