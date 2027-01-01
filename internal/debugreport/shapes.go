package debugreport

import "sort"

// Whose line of a private chat one is.
const (
	Yours   = "yours"
	Theirs  = "theirs"
	Neither = "neither" // somebody Keepsake cannot place
)

// Shape is one shape, with how many lines and how many files have it.
type Shape struct {
	Text  string
	Lines int
	Files int
	last  int // the last file it was seen in, from 1
}

// Shapes counts the shapes of chat log lines.
type Shapes struct {
	Files int
	Lines int
	all   map[string]*Shape
	names map[string]map[string]*Shape // whose line -> the shape of the name
}

// File starts the next file.
func (s *Shapes) File() { s.Files++ }

// Add counts one line's shape.
func (s *Shapes) Add(shape string) {
	s.Lines++
	if s.all == nil {
		s.all = map[string]*Shape{}
	}
	s.count(s.all, shape)
}

// Name counts the shape of the name on a line of a private chat, by whose
// line it is.
func (s *Shapes) Name(whose, speaker string) {
	if s.names == nil {
		s.names = map[string]map[string]*Shape{}
	}
	if s.names[whose] == nil {
		s.names[whose] = map[string]*Shape{}
	}
	w := Words(speaker)
	if len(w) > maxShape {
		w = w[:maxShape] + "..."
	}
	s.count(s.names[whose], w)
}

func (s *Shapes) count(in map[string]*Shape, text string) {
	c := in[text]
	if c == nil {
		c = &Shape{Text: text}
		in[text] = c
	}
	c.Lines++
	if c.last != s.Files {
		c.last = s.Files
		c.Files++
	}
}

// Top are the n commonest shapes, and how many others there are.
func (s *Shapes) Top(n int) (top []Shape, more int) { return most(s.all, n) }

// TopNames are the n commonest shapes of names on whose lines.
func (s *Shapes) TopNames(whose string, n int) (top []Shape, more int) {
	return most(s.names[whose], n)
}

func most(in map[string]*Shape, n int) ([]Shape, int) {
	out := make([]Shape, 0, len(in))
	for _, c := range in {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Lines != out[j].Lines {
			return out[i].Lines > out[j].Lines
		}
		return out[i].Text < out[j].Text
	})
	more := max(len(out)-n, 0)
	return out[:len(out)-more], more
}
