// Command makestress writes a large set of made-up Firestorm chat logs for
// speed and size tests.
//
// Every name and word is invented or common English, and the output is the
// same every time for the same flags, so timings from two runs (or two
// versions of the app) compare like for like. The logs include the messy
// shapes real logs have: monthly IM files, group and conference chats, nearby
// chat, seconds and AM/PM in stamps, time-only stamps, multi-line messages,
// emotes, online notices, Dropbox conflict copies and a decomposed (NFD)
// accented file name.
//
// Run from the repository root:
//
//	go run ./scripts/makestress -out /tmp/stress -mb 100
//
// With -big it writes one person's very long history instead (v1.2.7, see
// big.go): many friends, a few chats with over 100,000 lines, and the same
// history once per avatar, as somebody has who was renamed or moved viewer:
//
//	go run ./scripts/makestress -big -out /tmp/big
package main

import (
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

var (
	firstNames = []string{"Wren", "Maple", "Orla", "Rowan", "Juniper", "Sable", "Cobalt", "Ember", "Fennel", "Hazel",
		"Ivo", "Juno", "Kestrel", "Linden", "Moss", "Nyx", "Oakley", "Pip", "Quill", "Rue", "Sorrel", "Tansy",
		"Umber", "Vesper", "Willow", "Yarrow", "Zinnia", "Basil", "Clover", "Dune"}
	lastNames = []string{"Holloway", "Fairweather", "Penhallow", "Ellery", "Vale", "Ashgrove", "Brightwater",
		"Cinderby", "Dunmore", "Fallowfield", "Greystone", "Harrowgate", "Inglenook", "Larkspur", "Mirefield",
		"Northcott", "Oakhurst", "Quarrystone", "Rookwood", "Thistledown"}
	groupNames = []string{"Midnight Market", "Lantern Club", "Harbour Builders", "Fog Sim Friends", "Tea Garden",
		"Cottage Crafters", "Starlight Dancers", "Pier Fishing League"}
	// Common words first, so a Zipf-like pick makes "the" and "you" very
	// common and the tail words rare, as in real chat.
	words = strings.Fields(`the you i to a and it is that of in me for my so lol yes no oh what do
		be are have was not on just like with this but can we hug love thank good night hi hello hey
		okay ok sure see there here now well know think go going get got time back home sim land build
		dress hair shoes boots coat lantern tea coffee pier lighthouse fog cottage market dance music
		party friend friends group chat later tomorrow today again really very much little big new old
		pretty cute nice fun funny sorry please maybe always never something nothing everything things
		thing thinking thanks laugh smile waves sit stand teleport landmark notecard inventory region
		parcel mesh texture script prim island beach forest garden river bridge castle tower station`)
	emotes = []string{"waves", "smiles", "laughs softly", "hugs everyone", "sits down by the fire", "nods"}
)

func main() {
	out := flag.String("out", "", "folder to write the logs into (must not exist yet)")
	mb := flag.Int("mb", 100, "approximate total size in megabytes")
	avatars := flag.Int("avatars", 2, "number of avatar folders")
	seed := flag.Uint64("seed", 1, "random seed; the same seed gives the same logs")
	big := flag.Bool("big", false, "one very long history, the same for every avatar (-mb and -avatars do not count)")
	shape := bigShape{}
	flag.IntVar(&shape.avatars, "big-avatars", 3, "with -big: how many avatar folders hold the history")
	flag.IntVar(&shape.lines, "big-lines", 2_560_000, "with -big: lines in each avatar folder")
	flag.IntVar(&shape.friends, "big-friends", 3040, "with -big: friends")
	flag.Parse()
	if *out == "" {
		log.Fatal("-out is required")
	}
	if _, err := os.Stat(*out); err == nil {
		log.Fatalf("%s already exists; pick a new folder", *out)
	}
	g := &gen{r: rand.New(rand.NewPCG(*seed, 42)), budget: int64(*mb) << 20}
	if *big {
		if err := g.big(*out, shape); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("wrote %d files, %d lines, %.1f MB to %s\n", g.files, g.lines, float64(g.written)/(1<<20), *out)
		return
	}
	for a := 0; a < *avatars && g.written < g.budget; a++ {
		name := strings.ToLower(firstNames[a%len(firstNames)] + "_" + lastNames[(a*7)%len(lastNames)])
		if err := g.avatar(filepath.Join(*out, name), a, *avatars); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("wrote %d files, %d lines, %.1f MB to %s\n", g.files, g.lines, float64(g.written)/(1<<20), *out)
}

type gen struct {
	r       *rand.Rand
	budget  int64 // bytes still allowed in total
	written int64
	files   int
	lines   int
}

// person returns the n-th made-up resident name.
func person(n int) string {
	return firstNames[n%len(firstNames)] + " " + lastNames[(n/len(firstNames))%len(lastNames)]
}

// avatar writes one avatar's folder: its share of the size budget spread over
// IM, group, conference and nearby logs for the past few years.
func (g *gen) avatar(dir string, index, total int) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	self := person(index * 11)
	share := g.budget / int64(total)
	start := g.written
	for f := 0; g.written-start < share; f++ {
		kind := g.r.IntN(10)
		year, month := 2023+g.r.IntN(4), 1+g.r.IntN(12)
		var name string
		var speakers []string
		switch {
		case kind < 6: // monthly IM log with a friend
			friend := person(g.r.IntN(400))
			name = fmt.Sprintf("%s-%04d-%02d.txt", friend, year, month)
			speakers = []string{friend, self}
		case kind < 8: // group chat
			grp := groupNames[g.r.IntN(len(groupNames))]
			name = fmt.Sprintf("%s (group)-%04d-%02d.txt", grp, year, month)
			for i := 0; i < 8; i++ {
				speakers = append(speakers, person(g.r.IntN(400)))
			}
			speakers = append(speakers, self)
		case kind < 9: // ad-hoc conference
			name = fmt.Sprintf("Conference %08x.txt", g.r.Uint32())
			speakers = []string{person(g.r.IntN(400)), person(g.r.IntN(400)), self}
		default: // nearby chat for one day
			name = fmt.Sprintf("chat-%04d-%02d-%02d.txt", year, month, 1+g.r.IntN(28))
			for i := 0; i < 5; i++ {
				speakers = append(speakers, person(g.r.IntN(400)))
			}
		}
		body := g.log(speakers, year, month, 50+g.r.IntN(600), f%17 == 0)
		if err := g.write(filepath.Join(dir, name), body); err != nil {
			return err
		}
		// Now and then a sync service leaves a shorter conflict copy with
		// one extra line.
		if f%40 == 0 {
			cut := strings.SplitAfterN(body, "\n", 30)
			copyBody := strings.Join(cut[:len(cut)-1], "") +
				fmt.Sprintf("[%04d/%02d/28 23:59]  %s: only in the copy %d\n", year, month, self, f)
			ext := filepath.Ext(name)
			copyName := strings.TrimSuffix(name, ext) + " (" + self + "'s conflicted copy 2026-11-15)" + ext
			if err := g.write(filepath.Join(dir, copyName), copyBody); err != nil {
				return err
			}
		}
	}
	// One file whose name is stored decomposed, as macOS sometimes does.
	return g.write(filepath.Join(dir, "Zoe\u0308 Ashgrove.txt"), g.log([]string{"Zoë Ashgrove", self}, 2026, 11, 200, false))
}

// log builds one file's text in time order.
func (g *gen) log(speakers []string, year, month, n int, timeOnly bool) string {
	var b strings.Builder
	day, minute := 1+g.r.IntN(3), g.r.IntN(600)
	seconds := g.r.IntN(4) == 0
	ampm := g.r.IntN(15) == 0
	for i := 0; i < n; i++ {
		minute += g.r.IntN(4)
		if minute >= 24*60 {
			minute -= 24 * 60
			day++
		}
		if day > 28 {
			break
		}
		h, m := minute/60, minute%60
		clock := fmt.Sprintf("%02d:%02d", h, m)
		if seconds {
			clock += fmt.Sprintf(":%02d", g.r.IntN(60))
		}
		if ampm {
			hh, suf := h%12, "AM"
			if hh == 0 {
				hh = 12
			}
			if h >= 12 {
				suf = "PM"
			}
			clock = fmt.Sprintf("%d:%02d %s", hh, m, suf)
		}
		stamp := fmt.Sprintf("[%04d/%02d/%02d %s]", year, month, day, clock)
		if timeOnly {
			stamp = "[" + clock + "]"
		}
		who := speakers[g.r.IntN(len(speakers))]
		switch roll := g.r.IntN(100); {
		case roll < 3:
			fmt.Fprintf(&b, "%s  %s is Online\n", stamp, who)
		case roll < 8:
			fmt.Fprintf(&b, "%s  %s %s\n", stamp, who, emotes[g.r.IntN(len(emotes))])
		case roll < 10: // multi-line message
			fmt.Fprintf(&b, "%s  %s: %s:\n%s\n%s\n", stamp, who, g.sentence(), g.sentence(), g.sentence())
			g.lines += 2
		default:
			fmt.Fprintf(&b, "%s  %s: %s\n", stamp, who, g.sentence())
		}
		g.lines++
	}
	return b.String()
}

// sentence picks 4 to 43 words with a Zipf-like bias toward common ones.
func (g *gen) sentence() string {
	n := 4 + g.r.IntN(40)
	out := make([]string, n)
	for i := range out {
		// Cubing a uniform number favours small indexes: common words.
		u := g.r.Float64()
		out[i] = words[int(u*u*u*float64(len(words)))]
	}
	return strings.Join(out, " ")
}

func (g *gen) write(path, body string) error {
	g.files++
	g.written += int64(len(body))
	return os.WriteFile(path, []byte(body), 0o644)
}
