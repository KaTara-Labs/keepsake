package sorting

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// "Same chat?" suggestions (v0.11.2). Keepsake looks over the rows of
// the Friends and Groups tabs for things that are probably one person (or
// one group) shown as several rows, and asks. It never merges anything it
// is unsure of by itself: nothing here writes anything, and nothing
// changes until the user answers a card (see app.Answer).
//
// Two kinds of card:
//
//   - A copy tail: the same "-X" (or " - X") on the end of the names of at
//     least MinTailBases rows whose name without it is a row of its own,
//     such as "Ada Quill-Studio9" next to "Ada Quill". That is what log
//     files copied from another computer look like. Yes makes X one of
//     "My other computers", a user rule, so every row with that tail joins
//     its plain row, now and in later months.
//   - People: a few rows that look like one person, written with one
//     extra "-..." on the end that is not a copy tail ("Alta - Computer1"
//     next to "Alta"), or with and without "Resident" ("Alta.resident"
//     next to "Alta"). Yes merges them into the row with the shortest name.
//
// Conferences are never suggested, and neither is a tail that is a known
// part of real group names (see notTails).

// MinTailBases is how many different plain rows a tail must be found on
// before it is suggested as a copy tail: real group names share a few
// endings (" - VIP"), but not on rows that also exist without them.
// Since v0.11.3 a tail on two plain rows is suggested too (a computer
// that was used only a little leaves few copies), but always as "Maybe",
// so "Yes to all" never covers it; from sureTailBases on it is as before.
const MinTailBases = 2

// sureTailBases is how many plain rows a tail must be on before its card
// can say anything but "Maybe" (v0.11.2's lower limit).
const sureTailBases = 3

// veryLikelyBases is how many plain rows a tail must be on, besides the
// dates fitting, for its card to say "Very likely".
const veryLikelyBases = 5

// The confidence of a suggestion, in the words the page shows.
const (
	VeryLikely = "Very likely"
	Maybe      = "Maybe"
)

// notTails are endings of real group names, in Loose form. They are never
// suggested, however many rows they are on.
var notTails = map[string]bool{"vip": true, "updategroup": true, "sos": true, "originalmesh": true, "updates": true}

// SuggestRow is one row of the lists, as the suggestions see it.
type SuggestRow struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Place string `json:"place"`
	Type  string `json:"type"`
	Lines int    `json:"lines"`
	First string `json:"first"` // oldest day, "" if unknown
	Last  string `json:"last"`  // newest day, "" if unknown
	// Base is, on a copy-tail card, the plain row this one would join
	// ("" if there is none: it then keeps its own row, shown without the tail).
	Base    string `json:"base,omitempty"`
	baseKey string
	// Names are the keys of every log name and row in this row, so a copy
	// of a name that was itself joined to another row is still matched with
	// that row (v0.99.7).
	Names []string `json:"-"`
}

// Suggestion is one card of the review box.
type Suggestion struct {
	ID    string       `json:"id"`   // "tail:<Loose form>" or "people:<keys>"
	Kind  string       `json:"kind"` // "tail" or "people"
	Sure  string       `json:"sure"` // VeryLikely or Maybe
	Tail  string       `json:"tail,omitempty"`
	Chats int          `json:"chats"`           // rows that end with the tail, or rows to merge
	Bases int          `json:"bases,omitempty"` // plain rows the tail was found next to
	Rows  []SuggestRow `json:"rows"`
	Into  *SuggestRow  `json:"into,omitempty"` // people: the row they would merge into
	// Also (people cards, v0.11.3): endings that joined these rows and are
	// on other chats too. After a Yes, the card asks whether to merge
	// those as well; a Yes there is a copy-tail rule, like a tail card.
	Also []Also `json:"also,omitempty"`

	fits    bool // most copies were written in the same months as the plain chat
	refused bool // a chat with this ending was said not to be a copy
}

// Also is one follow-up question of a people card.
type Also struct {
	ID    string       `json:"id"`   // "tail:<Loose form>", the answer's ID
	Tail  string       `json:"tail"` // as written most often
	Chats int          `json:"chats"`
	Rows  []SuggestRow `json:"rows"`
}

var (
	leadingDate = regexp.MustCompile(`^\d{4}-\d{2}(?:-\d{2})?-`)
	trailingNum = regexp.MustCompile(`-\d$`)
)

// TailKey is the form copy tails are compared in: Loose, so curly and
// straight apostrophes, spaces and dashes inside it do not count.
func TailKey(tail string) string { return Loose(tail) }

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// nameOf is the text a row's tails are read from: its name when that is
// what its key was made from, or else the key.
func nameOf(r SuggestRow) string {
	if NameKey(r.Name) == r.Key {
		return r.Name
	}
	return r.Key
}

// split is one way of reading a row's name as a plain name and a tail.
type split struct {
	tail, key string // the tail as written, and its TailKey
	base      string // NameKey of the plain name, cleaned by the rules
}

// splits reads every "-" in a name as the start of a possible tail. A
// date tag right after the dash, or a "-2" copy number at the end, is not
// part of the tail ("-2026-01-Studio9" is the tail "Studio9").
func splits(e Engine, r SuggestRow) []split {
	name := nameOf(r)
	var out []split
	for i := 1; i < len(name); i++ {
		if name[i] != '-' {
			continue
		}
		tail := strings.TrimSpace(name[i+1:])
		for {
			t := leadingDate.ReplaceAllString(tail, "")
			t = strings.TrimSpace(trailingNum.ReplaceAllString(t, ""))
			if t == tail {
				break
			}
			tail = t
		}
		k := TailKey(tail)
		if len(k) < 3 || !hasLetter(k) || notTails[k] {
			continue
		}
		base := strings.TrimSpace(name[:i])
		if base == "" {
			continue
		}
		bk := NameKey(e.Apply(r.Type, base).Clean)
		if bk == "" || bk == r.Key {
			continue
		}
		out = append(out, split{tail: tail, key: k, base: bk})
	}
	return out
}

// overlap reports whether two rows' dates overlap: copies from another
// computer were written in the same months as the plain log.
func overlap(a, b SuggestRow) (known, yes bool) {
	if a.First == "" || a.Last == "" || b.First == "" || b.Last == "" {
		return false, false
	}
	return true, a.First <= b.Last && b.First <= a.Last
}

// baseFinder finds the plain row of a name read as "plain name-tail": the
// row with that key; or else the row that name is in, joined to another
// spelling or merged by the user; or else the one person whose name is the
// same with dots and underscores read as spaces ("marlow_finch-Attic Box"
// next to "Marlow Finch"). Before v0.99.7 only the first was looked for, so
// such copies stayed friends of their own and were never asked about.
func baseFinder(list []SuggestRow, byKey map[string]SuggestRow) func(SuggestRow, split) (SuggestRow, bool) {
	holds := map[string]string{}
	persons := map[string][]string{}
	for _, r := range list {
		for _, n := range r.Names {
			if _, ok := holds[n]; !ok {
				holds[n] = r.Key
			}
		}
		if r.Type == "im" && r.Place == Friends {
			pk := PersonKey(r.Key)
			persons[pk] = append(persons[pk], r.Key)
		}
	}
	return func(r SuggestRow, s split) (SuggestRow, bool) {
		if b, ok := byKey[s.base]; ok {
			return b, true
		}
		if k, ok := holds[s.base]; ok && k != r.Key {
			return byKey[k], true
		}
		if ks := persons[PersonKey(s.base)]; r.Type == "im" && len(ks) == 1 && ks[0] != r.Key {
			return byKey[ks[0]], true
		}
		return SuggestRow{}, false
	}
}

// Suggest works out the cards for the rows of every tab, with the engine
// the rows were made with and the user's decisions (answers already given
// are not asked again). It only reads.
func Suggest(rows []SuggestRow, e Engine, st State) []Suggestion {
	byKey := map[string]SuggestRow{}
	var list []SuggestRow
	for _, r := range rows {
		if r.Place != Friends && r.Place != Groups {
			continue // conferences are never suggested, hidden rows are not in the tabs
		}
		byKey[r.Key] = r
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
	base := baseFinder(list, byKey)

	// Copy tails.
	cands := map[string]*cand{}
	for _, r := range list {
		for _, s := range splits(e, r) {
			c := cands[s.key]
			if c == nil {
				c = &cand{spell: map[string]int{}, rows: map[string]string{}, bases: map[string]bool{}}
				cands[s.key] = c
			}
			c.spell[s.tail]++
			b, ok := base(r, s)
			if ok && st.NotPairs[Pair(r.Key, b.Key)] {
				// Split off by the user, or said to be different people:
				// that pair is no evidence, and it is never offered again.
				c.refused = true
				continue
			}
			if !ok {
				if _, seen := c.rows[r.Key]; !seen {
					c.rows[r.Key] = ""
				}
				continue
			}
			c.rows[r.Key] = b.Key
			c.bases[b.Key] = true
		}
	}
	known := map[string]bool{}
	for _, c := range st.Computers {
		known[TailKey(c)] = true
	}
	tailSeen := map[string]bool{} // every copy tail, answered or not
	var out []Suggestion
	for k, c := range cands {
		if len(c.bases) < MinTailBases {
			continue
		}
		tailSeen[k] = true
		if st.NotTails[k] || known[k] {
			continue
		}
		s := Suggestion{ID: "tail:" + k, Kind: "tail", Tail: mostUsed(c.spell), Chats: len(c.rows), Bases: len(c.bases), refused: c.refused}
		dated, fit := 0, 0
		for rk, bk := range c.rows {
			r := byKey[rk]
			if bk != "" {
				r.Base, r.baseKey = byKey[bk].Name, bk
				if kn, yes := overlap(r, byKey[bk]); kn {
					dated++
					if yes {
						fit++
					}
				}
			}
			s.Rows = append(s.Rows, r)
		}
		sort.Slice(s.Rows, func(i, j int) bool { return s.Rows[i].Key < s.Rows[j].Key })
		s.Sure, s.fits = Maybe, dated > 0 && fit*2 >= dated
		if len(c.bases) >= sureTailBases && len(c.bases) >= veryLikelyBases && s.fits {
			s.Sure = VeryLikely
		}
		out = append(out, s)
	}

	// People: one-off "-..." endings and "Resident" forms, in Friends only.
	parent := map[string]string{}
	var find func(string) string
	find = func(k string) string {
		if p, ok := parent[k]; ok && p != k {
			r := find(p)
			parent[k] = r
			return r
		}
		return k
	}
	link := func(a, b string) {
		if a == b || st.NotPairs[Pair(a, b)] {
			return
		}
		if _, ok := parent[a]; !ok {
			parent[a] = a
		}
		if _, ok := parent[b]; !ok {
			parent[b] = b
		}
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}
	plain := map[string][]string{} // name without "resident" -> row keys
	for _, r := range list {
		if r.Place != Friends || r.Type != "im" {
			continue
		}
		for _, s := range splits(e, r) {
			if tailSeen[s.key] || known[s.key] {
				continue
			}
			if b, ok := base(r, s); ok && b.Place == Friends && b.Type == "im" {
				link(r.Key, b.Key)
			}
		}
		pk := withoutResident(r.Key)
		plain[pk] = append(plain[pk], r.Key)
	}
	for _, keys := range plain {
		for _, k := range keys[1:] {
			link(keys[0], k)
		}
	}
	tails := cands2(cands)
	groups := map[string][]string{}
	for k := range parent {
		root := find(k)
		groups[root] = append(groups[root], k)
	}
	for _, keys := range groups {
		if len(keys) < 2 {
			continue
		}
		sort.Strings(keys)
		s := Suggestion{ID: "people:" + strings.Join(keys, "|"), Kind: "people", Sure: Maybe, Chats: len(keys)}
		for _, k := range keys {
			s.Rows = append(s.Rows, byKey[k])
		}
		into := s.Rows[0]
		for _, r := range s.Rows[1:] {
			if l, li := len([]rune(r.Name)), len([]rune(into.Name)); l < li || l == li && r.Lines > into.Lines {
				into = r
			}
		}
		s.Into = &into
		s.Also = alsoFor(e, s.Rows, tails, byKey, st, tailSeen, known, base)
		out = append(out, s)
	}

	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Sure != b.Sure {
			return a.Sure == VeryLikely
		}
		if a.Kind != b.Kind {
			return a.Kind == "tail"
		}
		if a.Chats != b.Chats {
			return a.Chats > b.Chats
		}
		return a.ID < b.ID
	})
	return out
}

// alsoFor finds the endings that link a people card's rows ("Alta" and
// "Alta-Studio9" share the ending "Studio9") and that other chats in
// Friends or Groups end with too.
func alsoFor(e Engine, rows []SuggestRow, cands map[string]tailRows, byKey map[string]SuggestRow, st State, tailSeen, known map[string]bool, base func(SuggestRow, split) (SuggestRow, bool)) []Also {
	in := map[string]bool{}
	for _, r := range rows {
		in[r.Key] = true
	}
	var out []Also
	done := map[string]bool{}
	for _, r := range rows {
		for _, s := range splits(e, r) {
			if b, ok := base(r, s); !ok || !in[b.Key] || done[s.key] || tailSeen[s.key] || known[s.key] || st.NotTails[s.key] {
				continue
			}
			done[s.key] = true
			c := cands[s.key]
			a := Also{ID: "tail:" + s.key, Tail: mostUsed(c.spell)}
			for _, k := range c.keys {
				if !in[k] {
					a.Rows = append(a.Rows, byKey[k])
				}
			}
			if len(a.Rows) == 0 {
				continue
			}
			a.Chats = len(a.Rows)
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// tailRows is every row of Friends and Groups that ends with one tail.
type tailRows struct {
	spell map[string]int
	keys  []string // sorted
}

// Ending is a follow-up question asked again when it is answered, after
// the people card it came from has gone: the ending's usual spelling and
// the rows of Friends and Groups that end with it now. ok is false when it
// is no longer a question (no row ends with it, or it was answered).
func Ending(rows []SuggestRow, e Engine, st State, key string) (tail string, out []SuggestRow, ok bool) {
	known := map[string]bool{}
	for _, c := range st.Computers {
		known[TailKey(c)] = true
	}
	if known[key] || st.NotTails[key] || notTails[key] {
		return "", nil, false
	}
	spell := map[string]int{}
	for _, r := range rows {
		if r.Place != Friends && r.Place != Groups {
			continue
		}
		for _, s := range splits(e, r) {
			if s.key == key {
				spell[s.tail]++
				out = append(out, r)
				break
			}
		}
	}
	if len(out) == 0 {
		return "", nil, false
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return mostUsed(spell), out, true
}

// cand is one possible copy tail while Suggest works.
type cand struct {
	spell map[string]int
	rows  map[string]string // row key -> its plain row's key ("" if none)
	bases map[string]bool
	// refused: the user said of a chat with this ending that it is not a
	// copy, so the ending is never made a rule for all of them.
	refused bool
}

// cands2 lists the rows of each possible tail, sorted.
func cands2(cands map[string]*cand) map[string]tailRows {
	out := map[string]tailRows{}
	for k, c := range cands {
		t := tailRows{spell: c.spell}
		for rk := range c.rows {
			t.keys = append(t.keys, rk)
		}
		sort.Strings(t.keys)
		out[k] = t
	}
	return out
}

// withoutResident is a row key with dots read as spaces and a last word
// "resident" taken off: "alta.resident" and "alta" give "alta".
func withoutResident(k string) string {
	f := strings.Fields(strings.ReplaceAll(k, ".", " "))
	if len(f) > 1 && f[len(f)-1] == "resident" {
		f = f[:len(f)-1]
	}
	return strings.Join(f, " ")
}

// mostUsed is the spelling written most often, the first in order on a tie.
func mostUsed(spell map[string]int) string {
	best, n := "", -1
	for s, c := range spell {
		if c > n || c == n && s < best {
			best, n = s, c
		}
	}
	return best
}
