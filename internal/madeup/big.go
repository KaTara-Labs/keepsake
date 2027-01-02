package madeup

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Shape is how large a history is (v1.2.7): that of each avatar, who all
// have the same chats, as somebody has who was renamed or moved viewer.
type Shape struct {
	Avatars, Lines, Friends, Conferences, Groups, NearbyDays int
	// Offers and DayFirst (v1.2.8) are further lines for each avatar, in
	// chats of their own: teleport offers, whose links to people need names,
	// and lines dated like 03/04/2026, whose order needs settling.
	Offers, DayFirst int
}

// Big is a real one's shape, as a debug report gave it in counts: about 7.7
// million lines in 10,400 chats, in three avatar folders that hold the same
// history.
var Big = Shape{Avatars: 3, Lines: 2_560_000, Friends: 3040, Conferences: 202, Groups: 235, NearbyDays: 120, Offers: 3000, DayFirst: 600}

// OfferLog and DayFirstLog are one of the chats with Shape's Offers and one
// of those with its DayFirst, in every avatar's folder.
const (
	OfferLog    = "Wren Hollowaystone.txt"
	DayFirstLog = "Wren Hollowaybrook.txt"
)

// Mark is a file in the folder History wrote: scripts/checkspeed and the
// speed guard add lines to logs, and only to logs with this mark.
const Mark = "made-up-logs"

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

// shownAs is a person as a viewer writes one with a display name, "Display
// Name (user.name)". The n-th word is the display name, every fourth in
// small capitals (v1.2.9).
func shownAs(n int, person string) string {
	n %= len(words)
	name := words[n]
	if n%4 == 0 {
		name = SmallCaps(name)
	}
	return name + " (" + strings.ToLower(strings.ReplaceAll(person, " ", ".")) + ")"
}

// SmallCaps writes a word in the small capitals people like in their display
// names.
func SmallCaps(s string) string { return smallCaps.Replace(strings.ToLower(s)) }

var smallCaps = strings.NewReplacer("a", "ᴀ", "b", "ʙ", "c", "ᴄ", "d", "ᴅ", "e", "ᴇ", "f", "ꜰ", "g", "ɢ", "h", "ʜ", "i", "ɪ",
	"j", "ᴊ", "k", "ᴋ", "l", "ʟ", "m", "ᴍ", "n", "ɴ", "o", "ᴏ", "p", "ᴘ", "r", "ʀ", "s", "ꜱ", "t", "ᴛ", "u", "ᴜ", "v", "ᴠ",
	"w", "ᴡ", "y", "ʏ", "z", "ᴢ")

// History writes one person's very long history.
func History(out string, seed uint64, s Shape) (Written, error) {
	g := &gen{r: rand.New(rand.NewPCG(seed, 42))}
	err := g.big(out, s)
	return g.done(), err
}

func (g *gen) big(out string, s Shape) error {
	day := time.Date(2016, 1, 2, 9, 0, 0, 0, time.UTC)
	var chats []bigChat
	add := func(name string, speakers ...string) {
		chats = append(chats, bigChat{name: name, speakers: speakers, from: day.AddDate(0, 0, g.r.IntN(3600)), seed: g.r.Uint64()})
	}
	some := func(n int) []string {
		out := []string{""}
		for range n {
			p := manyPeople(g.r.IntN(s.Friends))
			if g.r.IntN(3) == 0 { // some show a display name
				p = shownAs(g.r.IntN(len(words)), p)
			}
			out = append(out, p)
		}
		return out
	}
	for i := range s.Friends {
		p := manyPeople(i)
		switch {
		case i%9 == 0: // two display names (v1.2.9)
			add(p+".txt", shownAs(i, p), "", shownAs(i+5, p))
		case i%3 == 0:
			add(p+".txt", shownAs(i, p), "")
		default:
			add(p+".txt", p, "")
		}
	}
	for i := range s.Conferences {
		add(fmt.Sprintf("Conference %08x.txt", uint32(i)*2654435761), some(4)...)
	}
	for i := range s.Groups {
		add(fmt.Sprintf("%s %d (group).txt", groupNames[i%len(groupNames)], i/len(groupNames)+1), some(12)...)
	}
	// A few chats hold most of the lines, as they do in life.
	g.r.Shuffle(len(chats), func(i, j int) { chats[i], chats[j] = chats[j], chats[i] })
	var sum float64
	weight := func(i int) float64 { return 1 / (float64(i) + 2.5) }
	for i := range chats {
		sum += weight(i)
	}
	nearby := s.Lines / 20
	for i := range chats {
		chats[i].lines = max(3, int(weight(i)/sum*float64(s.Lines-nearby)))
	}
	for i := range s.NearbyDays {
		d := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC).AddDate(0, 0, i)
		chats = append(chats, bigChat{name: d.Format("chat-2006-01-02.txt"), speakers: some(8), from: d, lines: nearby / s.NearbyDays, seed: g.r.Uint64()})
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, Mark), []byte("Written by scripts/makestress. Nobody's chats.\n"), 0o644); err != nil {
		return err
	}
	old := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for a := range s.Avatars {
		self := manyPeople(s.Friends + 7 + a*11)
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
		for name, lines := range extras(self, s) {
			path := filepath.Join(dir, name)
			if err := g.write(path, strings.Join(lines, "")); err != nil {
				return err
			}
			g.lines += len(lines)
			if err := os.Chtimes(path, old, old); err != nil {
				return err
			}
		}
	}
	return nil
}

// extras are the chats with Shape's Offers and DayFirst, by file name.
func extras(self string, s Shape) map[string][]string {
	out := map[string][]string{}
	const each = 30 // lines in one chat
	day := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range s.Offers {
		n := i / each
		name := person(n) + "stone"
		out[name+".txt"] = append(out[name+".txt"], fmt.Sprintf("[%s]  Second Life: Teleport offer sent to secondlife:///app/agent/%08x-0000-4000-8000-%012x/about\n",
			day.Add(time.Duration(i)*time.Hour).Format("2006/01/02 15:04"), n+1, n+1))
	}
	for i := range s.DayFirst {
		// Days up to the 12th only, so no line settles the order.
		at := time.Date(2026, time.Month(1+i%11), 1+i%12, 12, i%60, 0, 0, time.UTC)
		name := person(i/each) + "brook"
		out[name+".txt"] = append(out[name+".txt"], fmt.Sprintf("[%s]  %s: day or month first, line %d\n", at.Format("02/01/2006 15:04"), self, i))
	}
	return out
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
