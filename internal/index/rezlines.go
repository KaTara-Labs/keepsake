package index

import (
	"slices"
	"sort"
	"strings"
)

// RezLines are the lines the Calendar looks through for every friend
// (v1.2.7). A long history has tens of thousands of them and thousands of
// friends, far too many to ask RezScope.Where about each pair, so Where is
// asked only about the lines that hold one of the friend's names somewhere
// or are in their chats.
type RezLines struct {
	lines          []FoldedLine
	byChat         map[Who][]int
	text, speakers joinedText
}

func NewRezLines(lines []Line) *RezLines {
	r := &RezLines{lines: make([]FoldedLine, len(lines)), byChat: map[Who][]int{}}
	for i, l := range lines {
		f := Fold(l)
		r.lines[i] = f
		w := Who{Type: l.ChatType, Key: key(l.Chat)}
		r.byChat[w] = append(r.byChat[w], i)
		r.text.add(f.text)
		r.speakers.add(f.speaker)
	}
	return r
}

// Each calls f for the lines one of the scope's searches would find, in
// order, with the number Where gives.
func (r *RezLines) Each(s RezScope, f func(i, where int)) {
	var at []int
	for _, w := range s.pick {
		at = append(at, r.byChat[Who{Type: w.Type, Key: w.Key}]...)
	}
	for i, form := range s.forms {
		at = r.speakers.find(at, form)
		if s.text[i] {
			at = r.text.find(at, form)
		}
	}
	for _, g := range s.groups {
		at = r.text.find(at, g.Fold)
	}
	slices.Sort(at)
	for _, i := range slices.Compact(at) {
		if w := s.Where(r.lines[i]); w >= 0 {
			f(i, w)
		}
	}
}

// joinedText is many short texts in one string, which is searched much
// faster than each of them.
type joinedText struct {
	b    strings.Builder
	ends []int // where each text ends
}

func (j *joinedText) add(s string) {
	j.b.WriteString(s)
	j.ends = append(j.ends, j.b.Len())
	j.b.WriteByte(0) // in no name, so none is found across two texts
}

// find adds the numbers of the texts holding word to at.
func (j *joinedText) find(at []int, word string) []int {
	if word == "" {
		return at
	}
	all := j.b.String()
	for from, n := 0, 0; n < len(j.ends); n++ {
		i := strings.Index(all[from:], word)
		if i < 0 {
			break
		}
		n += sort.SearchInts(j.ends[n:], from+i)
		at = append(at, n)
		from = j.ends[n] + 1
	}
	return at
}
