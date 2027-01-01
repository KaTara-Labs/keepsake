package main

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// bigShape is how large -big's history is (v1.2.7). As it comes it is a
// real one's shape, as a debug report gave it in counts: about 7.7 million
// lines in 10,400 chats, in three avatar folders that hold the same history.
type bigShape struct {
	avatars, lines, friends int
}

const (
	bigConferences = 202
	bigGroups      = 235
	bigNearbyDays  = 120
)

// bigChat is one log file of the history.
type bigChat struct {
	name     string
	speakers []string // "" stands for the avatar whose folder it is
	lines    int
	from     time.Time
	seed     uint64
}

var lastTails = []string{"", "son", "field", "wick", "ley", "ton", "worth", "mere"}

// manyPeople is person for more people than there are first and last names.
func manyPeople(n int) string {
	return person(n) + lastTails[(n/(len(firstNames)*len(lastNames)))%len(lastTails)]
}

func (g *gen) big(out string, s bigShape) error {
	day := time.Date(2016, 1, 2, 9, 0, 0, 0, time.UTC)
	var chats []bigChat
	add := func(name string, speakers ...string) {
		chats = append(chats, bigChat{name: name, speakers: speakers, from: day.AddDate(0, 0, g.r.IntN(3600)), seed: g.r.Uint64()})
	}
	some := func(n int) []string {
		out := []string{""}
		for range n {
			p := manyPeople(g.r.IntN(s.friends))
			if g.r.IntN(3) == 0 { // some show a display name
				p = words[g.r.IntN(len(words))] + " (" + strings.ToLower(strings.ReplaceAll(p, " ", ".")) + ")"
			}
			out = append(out, p)
		}
		return out
	}
	for i := range s.friends {
		p := manyPeople(i)
		add(p+".txt", p, "")
	}
	for i := range bigConferences {
		add(fmt.Sprintf("Conference %08x.txt", uint32(i)*2654435761), some(4)...)
	}
	for i := range bigGroups {
		add(fmt.Sprintf("%s %d (group).txt", groupNames[i%len(groupNames)], i/len(groupNames)+1), some(12)...)
	}
	// A few chats hold most of the lines, as they do in life.
	g.r.Shuffle(len(chats), func(i, j int) { chats[i], chats[j] = chats[j], chats[i] })
	var sum float64
	weight := func(i int) float64 { return 1 / (float64(i) + 2.5) }
	for i := range chats {
		sum += weight(i)
	}
	nearby := s.lines / 20
	for i := range chats {
		chats[i].lines = max(3, int(weight(i)/sum*float64(s.lines-nearby)))
	}
	for i := range bigNearbyDays {
		d := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC).AddDate(0, 0, i)
		chats = append(chats, bigChat{name: d.Format("chat-2006-01-02.txt"), speakers: some(8), from: d, lines: nearby / bigNearbyDays, seed: g.r.Uint64()})
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	// scripts/checkspeed adds lines to logs, and only to logs with this mark.
	if err := os.WriteFile(filepath.Join(out, "made-up-logs"), []byte("Written by scripts/makestress. Nobody's chats.\n"), 0o644); err != nil {
		return err
	}
	old := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for a := range s.avatars {
		self := manyPeople(s.friends + 7 + a*11)
		dir := filepath.Join(out, strings.ToLower(strings.ReplaceAll(self, " ", "_")))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		for _, c := range chats {
			path := filepath.Join(dir, c.name)
			if err := g.bigLog(path, self, c); err != nil {
				return err
			}
			// Long quiet, or the newest message waits for the next check.
			if err := os.Chtimes(path, old, old); err != nil {
				return err
			}
		}
	}
	return nil
}

// bigLog writes one chat. Every avatar's copy is the same but for the
// avatar's own name.
func (g *gen) bigLog(path, self string, c bigChat) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	r := g.r
	g.r = rand.New(rand.NewPCG(c.seed, 7))
	defer func() { g.r = r }()
	end := time.Date(2026, 11, 28, 22, 0, 0, 0, time.UTC)
	if strings.HasPrefix(c.name, "chat-") {
		end = c.from.Add(13 * time.Hour)
	}
	step := int(end.Sub(c.from).Minutes()) / c.lines
	t := c.from
	for range c.lines {
		t = t.Add(time.Duration(g.r.IntN(2*step+1)) * time.Minute)
		if t.After(end) {
			t = end
		}
		who := c.speakers[g.r.IntN(len(c.speakers))]
		if who == "" {
			who = self
		}
		stamp := t.Format("[2006/01/02 15:04]")
		var line string
		switch roll := g.r.IntN(1000); {
		case roll < 30:
			line = fmt.Sprintf("%s  %s is Online\n", stamp, who)
		case roll < 80:
			line = fmt.Sprintf("%s  %s %s\n", stamp, who, emotes[g.r.IntN(len(emotes))])
		case roll < 82:
			line = fmt.Sprintf("%s  %s: %s\n", stamp, who, g.rezday(t))
		default:
			line = fmt.Sprintf("%s  %s: %s\n", stamp, who, g.sentence())
		}
		g.lines++
		g.written += int64(len(line))
		w.WriteString(line)
	}
	g.files++
	if err := w.Flush(); err != nil {
		return err
	}
	return f.Close()
}

// rezday is a message the Calendar's guesses look at; few name a date.
func (g *gen) rezday(t time.Time) string {
	switch g.r.IntN(10) {
	case 0:
		return "my rezday is " + t.Format("2 January")
	case 1, 2, 3:
		return "happy rezday " + g.sentence()
	}
	return "happy birthday " + g.sentence()
}
