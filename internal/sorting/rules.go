package sorting

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"keepsake/internal/textnorm"
)

// The tabs of the left panel, and the hidden rows. These strings are saved
// in sorting.json, so they must never change.
const (
	Friends     = "friends"
	Conferences = "conferences"
	Groups      = "groups"
	System      = "system" // notices from Second Life or the viewer (v0.99.7)
	Nearby      = "nearby" // each avatar's nearby chat (v0.99.15); never saved: see CanMoveTo
	Hidden      = "hidden" // only what the user hid (since v0.99.7)
	Automatic   = "auto"   // a Move to... back to the rules' own answer
)

// Places are the tabs, in the order the page shows, then the hidden rows.
var Places = []string{Friends, Conferences, Groups, System, Nearby, Hidden}

// CanMoveTo reports whether a row can be moved to p. Nearby holds only
// nearby chat, which the built-in rule puts there: a row moved out of it
// comes back with Automatic, so sorting.json never names a tab that an
// older Keepsake does not know.
func CanMoveTo(p string) bool { return p == Automatic || p != Nearby && IsPlace(p) }

// IsPlace reports whether p is a tab (or Hidden).
func IsPlace(p string) bool {
	for _, x := range Places {
		if x == p {
			return true
		}
	}
	return false
}

// NameKey is the form a row's name is saved under: folded the way the
// Friends list sorts names (accents, case and fancy letters, see
// textnorm.Fold), with spaces trimmed and runs of spaces made one, so a
// decision follows every past and future log of that name. Underscores
// are kept: "__Wren__" and "Wren" can be two people.
func NameKey(name string) string {
	return strings.Join(strings.Fields(textnorm.Fold(name)), " ")
}

// ---------- rules ----------
//
// Sorting is an ordered list of rules, each a condition, an action and
// where it came from. Keepsake's own rules (source "builtin") are listed in
// builtinRules; a later version adds the user's own rules in front of them.
// The order of precedence is fixed:
//
//  1. the user's decisions in sorting.json (Move to..., Hide, Merge into...,
//     a conference's name), applied after the rules (see index.Rows);
//  2. the user's own rules (none yet);
//  3. the built-in rules.
//
// Within a list, the first rule that fits wins for its action, except that
// tail rules are applied again and again from the end of the name until
// none fits.

// Source says where a rule came from.
type Source string

const (
	Builtin Source = "builtin"
	User    Source = "user" // the user's own rules; none until a later version
)

// The conditions a rule can test.
const (
	OpStartsWith = "starts"   // the name starts with Value
	OpEndsWith   = "ends"     // the name ends with Value
	OpContains   = "contains" // the name holds Value
	OpEquals     = "equals"   // the name is Value
	OpType       = "type"     // the chat type is one of Types
	OpNotType    = "nottype"  // the chat type is none of Types
	// Built-in only:
	OpPattern   = "pattern"   // Pattern finds a match in the name (a tail rule: at its end)
	OpComputer  = "computer"  // the name ends in "-" + the computer Value, perhaps then "-2" or "-3"
	OpNoLetters = "noletters" // the name has no letter or digit at all
	OpNotices   = "notices"   // every line in the chat is a notice (Holds.Notices)
)

// Holds is what a chat's lines hold, for the rules that go by them and not
// only by the name (v0.99.7). The zero value says nothing is known, so no
// such rule fits.
type Holds struct {
	// Notices: every line is a notice from Second Life or the viewer.
	Notices bool
	// OneSided: every line is a notice or was said by the chat's own name,
	// so nobody ever talked with it.
	OneSided bool
}

// noticeRules are the built-in rules that take a private chat for system
// notices by what it holds. A row they put in System goes back to Friends
// as soon as anybody's message is in it (see index.Rows).
var noticeRules = map[string]bool{"only-notices": true, "symbols-only": true, "code-name": true}

// codeName is one letter, three digits and one letter.
var codeName = regexp.MustCompile(`^\s*[A-Za-z]\d{3}[A-Za-z]\s*$`)

// NoticeShaped reports whether a name is in the shape the symbols-only and
// code-name rules look for, so whether anybody talked with it matters.
func NoticeShaped(name string) bool { return Loose(name) == "" || codeName.MatchString(name) }

// IsNoticeRule reports whether a rule is one of noticeRules.
func IsNoticeRule(id string) bool { return noticeRules[id] }

// The actions a rule can take.
const (
	DoMove      = "move"      // put the row in tab Place
	DoHide      = "hide"      // hide the row (a move to Hidden)
	DoStripTail = "striptail" // take the matched tail off the end of the name
	DoStripAll  = "stripall"  // take every match off, wherever it is
	DoMerge     = "merge"     // join the row whose NameKey is To
	DoShowAs    = "showas"    // show the row as To
	// The user's "merge it into the chat with the same name" (v0.13.0) for
	// names that start with or hold the text: it is taken off (every time
	// it appears, for "contains"). For "ends with" it is DoStripTail.
	DoStripHead = "striphead"
	DoStripText = "striptext"
)

// Rule is one sorting rule. Text conditions compare folded names (case,
// accents and fancy letters ignored, curly and straight apostrophes alike,
// see MatchFold). A rule may also require a chat type (Types).
type Rule struct {
	ID      string         `json:"id"`
	Source  Source         `json:"source"`
	Op      string         `json:"op"`
	Value   string         `json:"value,omitempty"`
	Types   []string       `json:"types,omitempty"`
	Pattern *regexp.Regexp `json:"-"`
	Do      string         `json:"do"`
	Place   string         `json:"place,omitempty"`  // for DoMove
	To      string         `json:"to,omitempty"`     // for DoMerge (a row's NameKey) and DoShowAs
	ToName  string         `json:"toName,omitempty"` // for DoMerge: the row's name as shown, which later rules see
	Note    string         `json:"note,omitempty"`   // what it is for, in plain words
	// OneSided: it fits only a chat nobody ever answered (Holds.OneSided),
	// so a name alone never decides (v0.99.7).
	OneSided bool `json:"-"`
	// Off is true for a rule the user switched off on the Rules page
	// (v0.13.0): it is listed but never fits.
	Off bool `json:"off,omitempty"`
}

// MatchFold is the form text conditions compare: folded, with curly
// apostrophes and quotes made straight and spaces evened out.
func MatchFold(s string) string {
	return strings.Join(strings.Fields(apostrophes.Replace(textnorm.Fold(s))), " ")
}

var apostrophes = strings.NewReplacer("’", "'", "‘", "'", "ʼ", "'", "“", `"`, "”", `"`)

// Loose keeps only the letters and digits of a folded name, so a computer
// called "Wren’s Laptop" (curly apostrophe) matches "Wren's Laptop" and
// its host name "Wrens-Laptop".
func Loose(s string) string {
	var b strings.Builder
	for _, r := range textnorm.Fold(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func typeIn(t string, types []string) bool {
	for _, x := range types {
		if x == t {
			return true
		}
	}
	return false
}

// matches reports whether a rule's condition fits a whole name.
func (r Rule) matches(chatType, name string) bool { return r.matchesHolding(chatType, name, Holds{}) }

// matchesHolding is matches for a chat whose lines are known.
func (r Rule) matchesHolding(chatType, name string, h Holds) bool {
	if r.OneSided && !h.OneSided {
		return false
	}
	if len(r.Types) > 0 && r.Op != OpType && r.Op != OpNotType && !typeIn(chatType, r.Types) {
		return false
	}
	n, v := MatchFold(name), MatchFold(r.Value)
	switch r.Op {
	case OpStartsWith:
		return v != "" && strings.HasPrefix(n, v)
	case OpEndsWith:
		return v != "" && strings.HasSuffix(n, v)
	case OpContains:
		return v != "" && strings.Contains(n, v)
	case OpEquals:
		return n == v
	case OpType:
		return typeIn(chatType, r.Types)
	case OpNotType:
		return !typeIn(chatType, r.Types)
	case OpPattern:
		return r.Pattern != nil && r.Pattern.MatchString(name)
	case OpNoLetters:
		return Loose(name) == ""
	case OpComputer:
		return computerTail(name, r.Value) > 0
	case OpNotices:
		return h.Notices
	}
	return false
}

// tail returns where the rule's tail starts at the end of s, or -1.
func (r Rule) tail(s string) int {
	switch r.Op {
	case OpPattern:
		if r.Pattern == nil {
			return -1
		}
		if m := r.Pattern.FindStringIndex(s); m != nil && m[1] == len(s) && m[0] > 0 {
			return m[0]
		}
	case OpComputer:
		if i := computerTail(s, r.Value); i > 0 {
			return i
		}
	case OpEndsWith:
		// Folding can change lengths, so the text is found in the name one
		// folded letter at a time.
		v := MatchFold(r.Value)
		f := foldMap(s)
		if len(v) == 0 || len(v) > len(f.s) {
			return -1
		}
		if a, _, ok := f.span(v, len(f.s)-len(v), false); ok && a > 0 && strings.TrimSpace(s[:a]) != "" {
			return a
		}
	}
	return -1
}

var copyNumber = regexp.MustCompile(`-\d$`)

// computerTail returns where a "-<computer>" tail, perhaps followed by
// "-2" or "-3", starts in s, or 0. A computer name may itself hold dashes,
// so every dash is tried, from the first, so the longest tail wins.
func computerTail(s, computer string) int {
	want := Loose(strings.TrimSuffix(strings.TrimSpace(computer), ".local"))
	if len(want) < 3 {
		return 0
	}
	ends := []int{len(s)}
	if m := copyNumber.FindStringIndex(s); m != nil {
		ends = append(ends, m[0])
	}
	for _, end := range ends {
		for i := 1; i < end; i++ {
			if s[i] == '-' && Loose(s[i+1:end]) == want && strings.TrimSpace(s[:i]) != "" {
				return i
			}
		}
	}
	return 0
}

var (
	// groupToken is Firestorm's " (group)" marker. Copied files can carry
	// it more than once, with one or two spaces before it.
	groupToken = regexp.MustCompile(`(?i)\s*\(group\)`)
	// conferenceHash is an ad-hoc chat's log name. Two shapes are known:
	// "Ada Quill Conference hash02ada434-..." and "Word-Word chat
	// hash02ada434-...". Each hash is its own chat, so it is never taken off.
	conferenceHash = regexp.MustCompile(`(?i)\b(?:conference|chat)\s+hash[0-9a-f]`)
	hashTail       = regexp.MustCompile(`(?i)hash([0-9a-f]{6})`)
)

// builtinRules are Keepsake's own rules, in order. Changing what one does
// changes how existing archives look, so each has a test.
var builtinRules = []Rule{
	// Tails, taken off the end again and again. They are only how a row
	// is shown and matched: the log files are never renamed.
	{ID: "group-token", Op: OpPattern, Pattern: groupToken, Do: DoStripAll,
		Note: `Firestorm's " (group)" marker, however many times it appears`},
	{ID: "conflicted", Op: OpPattern, Do: DoStripTail,
		Pattern: regexp.MustCompile(`(?i)\s*(?:\((?:[^()]*\s)?conflicted(?:\s+copy[^()]*)?\)|\[(?:[^\[\]]*\s)?conflicted(?:\s+\d{1,3})?\])$`),
		Note:    `"(conflicted)", "[conflicted]", "[conflicted 2]" or "(... conflicted copy ...)" left by a sync service`},
	{ID: "date-tag", Op: OpPattern, Pattern: regexp.MustCompile(`-\d{4}-\d{2}(?:-\d{2})?$`), Do: DoStripTail,
		Note: `a "-2026-01" or "-2026-01-15" date tag`},
	// "-<computer>" tails come from Computers (see Engine), one rule each.

	// Tabs: the first that fits wins.
	// not-a-chat was one rule for both until v0.99.15. Nearby chat keeps the
	// ID, so a user who turned it off still has it off.
	{ID: "not-a-chat", Op: OpType, Types: []string{"nearby"}, Do: DoMove, Place: Nearby,
		Note: "nearby chat has a tab of its own"},
	{ID: "conversation-list", Op: OpNotType, Types: []string{"im", "group", "conference", "nearby"}, Do: DoMove, Place: System,
		Note: "Firestorm's conversation list: not a chat with anyone"},
	{ID: "group-name", Op: OpPattern, Pattern: groupToken, Do: DoMove, Place: Groups,
		Note: `a name with " (group)" in it is a group, whatever the type says`},
	{ID: "conference-type", Op: OpType, Types: []string{"conference"}, Do: DoMove, Place: Conferences},
	{ID: "conference-name", Op: OpPattern, Pattern: conferenceHash, Do: DoMove, Place: Conferences,
		Note: `"... Conference hash..." and "...-... chat hash..." names`},
	{ID: "group-type", Op: OpType, Types: []string{"group"}, Do: DoMove, Place: Groups},
	// System goes by what the chat holds, never by the name alone (v0.99.7).
	{ID: "only-notices", Op: OpNotices, Types: []string{"im"}, Do: DoMove, Place: System,
		Note: "a chat that holds only notices from Second Life or the viewer"},
	{ID: "symbols-only", Op: OpNoLetters, OneSided: true, Do: DoMove, Place: System,
		Note: "a name with no letter or digit that nobody ever talked with, such as an object's notice"},
	{ID: "code-name", Op: OpPattern, Pattern: codeName, OneSided: true, Do: DoMove, Place: System,
		Note: "one letter, three digits, one letter, and nobody ever talked with it: a notice's code"},
	{ID: "person", Op: OpType, Types: []string{"im"}, Do: DoMove, Place: Friends},
}

// BuiltinRules returns a copy of Keepsake's own rules, for tests and for
// a later Rules page.
func BuiltinRules() []Rule { return builtin.Rules() }

// ComputerRules are the user's own rules for "My other computers": one
// "-<computer>" tail rule each, source User. The names come from the
// user, typed or learnt from a "Yes" to a "Same chat?" card, so they go
// in front of the built-in rules (see NewEngine).
func ComputerRules(names []string) []Rule {
	var rules []Rule
	seen := map[string]bool{}
	for _, c := range names {
		l := Loose(strings.TrimSuffix(strings.TrimSpace(c), ".local"))
		if len(l) < 3 || seen[l] {
			continue
		}
		seen[l] = true
		rules = append(rules, Rule{ID: "computer:" + l, Source: User, Op: OpComputer, Value: c, Do: DoStripTail,
			Note: `copies from another computer: "-" and its name, perhaps then "-2" or "-3"`})
	}
	return rules
}

// Engine applies an ordered list of rules: the user's own, then the
// built-in ones.
type Engine struct {
	user    []Rule // the user's own rules, top to bottom as the Rules page lists them
	builtin []Rule // Keepsake's own, in their real order
}

// NewEngine makes the engine for this archive: the user's own rules first
// (the "My other computers" copy-tail rules since v0.11.2, see
// ComputerRules, and since v0.13.0 the rules of the Rules page, see
// UserRules), then the built-in ones, with one "-<computer>" tail rule for
// each computer that has a notebook in the archive. No computer names are
// written into Keepsake: they are the user's own.
func NewEngine(user []Rule, computers []string) Engine {
	var e Engine
	for _, r := range user {
		r.Source = User
		e.user = append(e.user, r)
	}
	seen := map[string]bool{}
	for _, r := range builtinRules {
		r.Source = Builtin
		e.builtin = append(e.builtin, r)
		if r.ID == "date-tag" {
			for _, c := range computers {
				l := Loose(strings.TrimSuffix(strings.TrimSpace(c), ".local"))
				if len(l) < 3 || seen[l] {
					continue
				}
				seen[l] = true
				e.builtin = append(e.builtin, Rule{ID: "computer:" + l, Source: Builtin, Op: OpComputer, Value: c, Do: DoStripTail,
					Note: `"-" and a computer's name, perhaps then "-2" or "-3"`})
			}
		}
	}
	return e
}

// TurnOff switches off the built-in rules whose IDs are in off: the user
// turned them off on the Rules page (v0.13.0).
func (e Engine) TurnOff(off map[string]bool) Engine {
	if len(off) == 0 {
		return e
	}
	out := Engine{user: e.user, builtin: make([]Rule, len(e.builtin))}
	for i, r := range e.builtin {
		r.Off = r.Off || off[r.ID]
		out.builtin[i] = r
	}
	return out
}

// Builtin is the engine without the user's own rules.
func (e Engine) Builtin() Engine { return Engine{builtin: e.builtin} }

// HasUser reports whether any of the user's own rules fitted.
func (e Engine) HasUser(res Result) bool {
	for _, id := range res.Fired {
		for _, r := range e.user {
			if r.ID == id {
				return true
			}
		}
	}
	return false
}

// Rules returns the engine's rules in order: the user's, then the
// built-in ones, switched-off ones included.
func (e Engine) Rules() []Rule {
	return append(append([]Rule(nil), e.user...), e.builtin...)
}

// UserList and BuiltinList are the two halves of Rules.
func (e Engine) UserList() []Rule    { return append([]Rule(nil), e.user...) }
func (e Engine) BuiltinList() []Rule { return append([]Rule(nil), e.builtin...) }

// Result is what the rules say about one chat.
type Result struct {
	Place  string   // the tab
	Clean  string   // the name with its tails taken off
	Tails  []string // the tails taken off, in the order found
	ShowAs string   // a name a rule gives it, "" for none
	Merge  string   // the NameKey of a row a rule joins it to, "" for none
	Fired  []string // IDs of the rules that fitted, for tests and a later preview
	// PlaceBy is the ID of the rule that gave the tab ("" when none did
	// and the chat went to Friends because nothing else fitted); JoinBy is
	// the first rule of the user's own (not a copy-tail rule) that changed
	// the name, so the chat joins another row. For "Why is this here?" and
	// "Names in this row".
	PlaceBy string
	JoinBy  string
}

// Apply runs the rules on one chat.
//
// The user's rules run first, top to bottom, each on what the rules above
// it left (v0.13.0): a rule that merges "Al" into "Allie" leaves the chat
// as "Allie", so a rule below it that looks for "Al" finds nothing. A rule
// fits the name as it is then, or that name with Keepsake's own tails
// taken off ("Ada Quill-Attic Box-2026-01" fits "ends with -Attic Box").
// The first rule that gives a tab wins.
//
// Rules that take an ending off ("ends with", "merge it into the chat with
// the same name", and the copy-tail rules from "Same chat?") work like
// Keepsake's own tail rules when they stand next to each other: together
// with the built-in tails, they are applied again and again from the end
// of the name until none fits, so their order among themselves does not
// matter. That is how v0.12.1 applied the copy-tail rules, so rows look
// the same as before until the user adds or changes a rule.
//
// Then the built-in rules: tails come off, and the first that gives a tab
// wins if no rule of the user's did. Built-in tab rules look at the log
// name itself, as before.
func (e Engine) Apply(chatType, name string) Result { return e.ApplyHolding(chatType, name, Holds{}) }

// ApplyHolding is Apply for a chat whose lines are known, so the rules
// that go by them can fit too.
func (e Engine) ApplyHolding(chatType, name string, h Holds) Result {
	var res Result
	cur := strings.Join(strings.Fields(name), " ")
	conf := chatType == "conference" || IsConferenceName(name)
	for i := 0; i < len(e.user); {
		r := e.user[i]
		if r.Do == DoStripTail {
			j := i
			for j < len(e.user) && e.user[j].Do == DoStripTail {
				j++
			}
			run := append(append([]Rule(nil), e.user[i:j]...), e.builtin...)
			var fired []string
			c, tails := cleanWith(run, chatType, cur, &fired)
			for _, id := range fired {
				if by := ruleIn(e.user[i:j], id); by != nil {
					cur = c
					res.Tails = append(res.Tails, tails...)
					res.Fired = append(res.Fired, fired...)
					res.Merge = ""
					for _, id := range fired {
						if u := ruleIn(e.user[i:j], id); u != nil && res.JoinBy == "" && !strings.HasPrefix(u.ID, "computer:") {
							res.JoinBy = u.ID
						}
					}
					break
				}
			}
			i = j
			continue
		}
		i++
		if r.Off {
			continue
		}
		switch r.Do {
		case DoMove, DoHide:
			if res.Place == "" && e.fits(r, chatType, cur) {
				res.Place, res.PlaceBy = r.Place, r.ID
				if r.Do == DoHide {
					res.Place = Hidden
				}
				res.Fired = append(res.Fired, r.ID)
			}
		case DoMerge:
			// Conferences are never merged: each is its own set of people.
			if !conf && r.To != "" && e.fits(r, chatType, cur) && NameKey(cur) != NameKey(r.To) {
				res.Merge, cur = NameKey(r.To), strings.Join(strings.Fields(or(r.ToName, r.To)), " ")
				res.Fired = append(res.Fired, r.ID)
				if res.JoinBy == "" {
					res.JoinBy = r.ID
				}
			}
		case DoStripHead, DoStripText:
			if conf {
				continue
			}
			if out, cut, ok := e.strip(r, chatType, cur); ok {
				cur, res.Merge = out, ""
				res.Tails = append(res.Tails, cut)
				res.Fired = append(res.Fired, r.ID)
				if res.JoinBy == "" {
					res.JoinBy = r.ID
				}
			}
		case DoShowAs:
			if res.ShowAs == "" && e.fits(r, chatType, cur) {
				res.ShowAs = r.To
				res.Fired = append(res.Fired, r.ID)
			}
		}
	}
	var tails []string
	res.Clean, tails = cleanWith(e.builtin, chatType, cur, &res.Fired)
	res.Tails = append(res.Tails, tails...)
	for _, r := range e.builtin {
		if r.Off {
			continue
		}
		switch r.Do {
		case DoMove, DoHide:
			if res.Place == "" && r.matchesHolding(chatType, name, h) {
				res.Place, res.PlaceBy = r.Place, r.ID
				if r.Do == DoHide {
					res.Place = Hidden
				}
				res.Fired = append(res.Fired, r.ID)
			}
		case DoShowAs:
			if res.ShowAs == "" && r.matches(chatType, name) {
				res.ShowAs = r.To
				res.Fired = append(res.Fired, r.ID)
			}
		case DoMerge:
			if res.Merge == "" && r.matches(chatType, name) {
				res.Merge = NameKey(r.To)
				res.Fired = append(res.Fired, r.ID)
			}
		}
	}
	if res.Place == "" || !IsPlace(res.Place) {
		res.Place, res.PlaceBy = Friends, ""
	}
	return res
}

func ruleIn(rules []Rule, id string) *Rule {
	for i := range rules {
		if rules[i].ID == id {
			return &rules[i]
		}
	}
	return nil
}

// plain is a name with Keepsake's own tails taken off.
func (e Engine) plain(chatType, s string) string {
	var fired []string
	c, _ := cleanWith(e.builtin, chatType, s, &fired)
	return c
}

// fits reports whether a rule of the user's fits a name as it is now, or
// that name with Keepsake's own tails taken off.
func (e Engine) fits(r Rule, chatType, cur string) bool {
	if r.matches(chatType, cur) {
		return true
	}
	p := e.plain(chatType, cur)
	return p != cur && r.matches(chatType, p)
}

// strip takes a rule's text off the start of a name (DoStripHead) or
// wherever it is (DoStripText), from the name as it is now or else with
// Keepsake's own tails taken off. Nothing is taken if no name would be
// left.
func (e Engine) strip(r Rule, chatType, cur string) (out, cut string, ok bool) {
	forms := []string{cur}
	if p := e.plain(chatType, cur); p != cur {
		forms = append(forms, p)
	}
	for _, s := range forms {
		if !r.matches(chatType, s) {
			continue
		}
		f := foldMap(s)
		v := MatchFold(r.Value)
		var spans [][2]int
		if r.Do == DoStripHead {
			if a, b, ok := f.span(v, 0, true); ok {
				spans = append(spans, [2]int{a, b})
			}
		} else {
			for from := 0; ; {
				a, b, ok := f.span(v, from, false)
				if !ok {
					break
				}
				spans = append(spans, [2]int{a, b})
				from = b
			}
		}
		if len(spans) == 0 {
			continue
		}
		var keep, took strings.Builder
		last := 0
		for _, sp := range spans {
			keep.WriteString(s[last:sp[0]])
			keep.WriteString(" ")
			took.WriteString(s[sp[0]:sp[1]])
			last = sp[1]
		}
		keep.WriteString(s[last:])
		if left := strings.Join(strings.Fields(keep.String()), " "); left != "" {
			return left, strings.TrimSpace(took.String()), true
		}
	}
	return "", "", false
}

// folded is a name folded one letter at a time, so a piece of the folded
// form can be found in the name as written.
type folded struct {
	s        string
	from, to []int // for each byte of s: where its letter starts and ends in the name
}

func foldMap(name string) folded {
	var f folded
	var b strings.Builder
	for i, r := range name {
		piece := apostrophes.Replace(textnorm.Fold(string(r)))
		if unicode.IsSpace(r) {
			piece = " "
		}
		for k := 0; k < len(piece); k++ {
			f.from = append(f.from, i)
			f.to = append(f.to, i+utf8.RuneLen(r))
		}
		b.WriteString(piece)
	}
	f.s = b.String()
	return f
}

// span finds v in the folded name from byte from on (at the very start
// only, if head), on whole letters, and returns where it is in the name.
func (f folded) span(v string, from int, head bool) (int, int, bool) {
	if v == "" {
		return 0, 0, false
	}
	for a := from; a+len(v) <= len(f.s); a++ {
		if head && a > 0 {
			break
		}
		if f.s[a:a+len(v)] != v {
			continue
		}
		b := a + len(v)
		if (a > 0 && f.from[a-1] == f.from[a]) || (b < len(f.s) && f.from[b] == f.from[b-1]) {
			continue // the match starts or ends inside one letter's fold
		}
		return f.from[a], f.to[b-1], true
	}
	return 0, 0, false
}

// cleanWith takes tails off with the given rules: every "strip all" match
// first, then tails from the end, again and again, until no tail rule
// fits. Spaces are evened out. Only what a rule is sure of goes: a name
// shown with an odd tail is better than two people shown as one.
func cleanWith(rules []Rule, chatType, name string, fired *[]string) (string, []string) {
	var tails []string
	s := strings.Join(strings.Fields(name), " ")
	for _, r := range rules {
		if r.Off || r.Do != DoStripAll || r.Pattern == nil {
			continue
		}
		if r.Pattern.MatchString(s) {
			if out := strings.Join(strings.Fields(r.Pattern.ReplaceAllString(s, "")), " "); out != "" {
				tails = append(tails, strings.TrimSpace(r.Pattern.FindString(s)))
				*fired = append(*fired, r.ID)
				s = out
			}
		}
	}
	for {
		cut := false
		for _, r := range rules {
			if r.Off || r.Do != DoStripTail || (len(r.Types) > 0 && !typeIn(chatType, r.Types)) {
				continue
			}
			if i := r.tail(s); i > 0 {
				tails = append(tails, strings.TrimSpace(s[i:]))
				*fired = append(*fired, r.ID)
				s = strings.TrimSpace(s[:i])
				cut = true
				break
			}
		}
		if !cut {
			return s, tails
		}
	}
}

// AutoPlace is the tab the built-in rules give a chat by its type and name.
func AutoPlace(chatType, name string) string {
	return builtin.Apply(chatType, name).Place
}

var builtin = NewEngine(nil, nil)

// HasGroupToken reports whether a chat name holds " (group)", which only
// Firestorm's group chat files do.
func HasGroupToken(name string) bool { return groupToken.MatchString(name) }

// IsConferenceName reports whether a chat name is a conference's.
func IsConferenceName(name string) bool { return conferenceHash.MatchString(name) }

// HashTail is the first six characters of a conference's hash, used to
// tell two conferences apart when everything else about them is the same.
func HashTail(name string) string {
	if m := hashTail.FindStringSubmatch(name); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}
