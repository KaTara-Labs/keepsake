package sorting

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"keepsake/internal/textnorm"
)

// The user's own rules (v0.13.0), made on the Rules page. A rule is a
// condition on a chat's name (contains, starts with, ends with or is
// exactly some text, case and accents folded), perhaps with a chat type,
// and one of three actions: move it to a tab, hide it, or merge it into a
// row (a person the user picked, or "the chat with the same name", which
// takes the text off). Rules run top to bottom, before Keepsake's own; the
// user's decisions from a row's menu beat them all (see Engine.Apply).
//
// Every rule, its order, its switch and every built-in rule the user
// turned off is an entry of the Inbox Archive, like every other decision,
// so each change can be undone and redone.

// RuleSpec is one rule as the user wrote it. It is saved in sorting.json,
// so its field names must not change.
type RuleSpec struct {
	Name     string `json:"name,omitempty"`     // a name of the user's own for the rule
	Match    string `json:"match,omitempty"`    // OpContains, OpStartsWith, OpEndsWith, OpEquals; "" for any name
	Text     string `json:"text,omitempty"`     // what the name holds
	Type     string `json:"type,omitempty"`     // "im", "group", "conference" or "nearby"; "" for any chat
	Do       string `json:"do"`                 // DoMove, DoHide or DoMerge
	Place    string `json:"place,omitempty"`    // for DoMove: Friends, Conferences, Groups or System
	Into     string `json:"into,omitempty"`     // for DoMerge: the key of the row it joins; "" for the chat with the same name
	IntoName string `json:"intoName,omitempty"` // that row's name as shown when the rule was saved
}

// RuleTypes are the chat types a rule can ask for, in the order the page
// lists them.
var RuleTypes = []string{"im", "group", "conference", "nearby"}

// Plain errors for a rule that cannot be saved; the page shows them as
// they are.
var (
	ErrRuleText     = errors.New("Type the text the name should hold.")
	ErrRuleNothing  = errors.New("Pick what the name holds, or a kind of chat, so the rule knows which chats it is for.")
	ErrRuleLong     = errors.New("That is too long (at most 100 characters).")
	ErrRuleType     = errors.New("Unknown kind of chat.")
	ErrRuleMatch    = errors.New("Unknown way to compare the name.")
	ErrRuleDo       = errors.New("Pick what the rule does: move, hide or merge.")
	ErrRulePlace    = errors.New("Pick the tab to move the chats to.")
	ErrRuleSameName = errors.New("“The chat with the same name” takes the text off the name, so the name must contain, start with or end with it.")
)

const maxRuleText = 100

// Tidy evens out the spaces of what the user typed.
func (s RuleSpec) Tidy() RuleSpec {
	even := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	s.Name, s.Text, s.IntoName = even(s.Name), strings.TrimSpace(s.Text), even(s.IntoName)
	if s.Match == "" {
		s.Text = ""
	}
	if s.Do != DoMove {
		s.Place = ""
	}
	if s.Do != DoMerge {
		s.Into, s.IntoName = "", ""
	}
	if s.Into == "" {
		s.IntoName = ""
	}
	return s
}

// Check refuses a rule that cannot work, in plain words.
func (s RuleSpec) Check() error {
	switch s.Match {
	case "":
		if s.Type == "" {
			return ErrRuleNothing
		}
	case OpContains, OpStartsWith, OpEndsWith, OpEquals:
		if MatchFold(s.Text) == "" {
			return ErrRuleText
		}
	default:
		return ErrRuleMatch
	}
	if len([]rune(s.Text)) > maxRuleText || len([]rune(s.Name)) > maxRuleText || len([]rune(s.IntoName)) > maxRuleText {
		return ErrRuleLong
	}
	if s.Type != "" && !typeIn(s.Type, RuleTypes) {
		return ErrRuleType
	}
	switch s.Do {
	case DoMove:
		if s.Place != Friends && s.Place != Conferences && s.Place != Groups && s.Place != System {
			return ErrRulePlace
		}
	case DoHide:
	case DoMerge:
		if s.Into == "" && s.Match != OpContains && s.Match != OpStartsWith && s.Match != OpEndsWith {
			return ErrRuleSameName
		}
	default:
		return ErrRuleDo
	}
	return nil
}

// Rule is what the engine runs for the spec.
func (s RuleSpec) Rule(id string) Rule {
	r := Rule{ID: id, Source: User, Op: s.Match, Value: s.Text, Note: s.Sentence()}
	if s.Type != "" {
		r.Types = []string{s.Type}
	}
	if s.Match == "" {
		r.Op = OpType
	}
	switch s.Do {
	case DoMove:
		r.Do, r.Place = DoMove, s.Place
	case DoHide:
		r.Do = DoHide
	case DoMerge:
		switch {
		case s.Into != "":
			r.Do, r.To, r.ToName = DoMerge, s.Into, s.IntoName
		case s.Match == OpEndsWith:
			r.Do = DoStripTail
		case s.Match == OpStartsWith:
			r.Do = DoStripHead
		default:
			r.Do = DoStripText
		}
	}
	return r
}

// typeWords are the chat types in words: "it is ..." and "... chats".
var typeWords = map[string][2]string{
	"im":         {"an IM", "IMs"},
	"group":      {"a group chat", "group chats"},
	"conference": {"a conference", "conferences"},
	"nearby":     {"nearby chat", "nearby chat"},
}

func quote(s string) string { return "“" + s + "”" }

// Sentence is the rule in plain words, as the Rules page lists it: "If
// the name ends with “-Attic Box”, merge it into the chat with the same
// name".
func (s RuleSpec) Sentence() string {
	var b strings.Builder
	b.WriteString("If ")
	switch s.Match {
	case OpContains:
		b.WriteString("the name contains " + quote(s.Text))
	case OpStartsWith:
		b.WriteString("the name starts with " + quote(s.Text))
	case OpEndsWith:
		b.WriteString("the name ends with " + quote(s.Text))
	case OpEquals:
		b.WriteString("the name is exactly " + quote(s.Text))
	}
	if s.Type != "" {
		if s.Match != "" {
			b.WriteString(" and ")
		}
		b.WriteString("it is " + typeWords[s.Type][0])
	}
	b.WriteString(", ")
	b.WriteString(s.Action())
	return b.String()
}

// Action is what the rule does, in words: "move it to Groups".
func (s RuleSpec) Action() string {
	switch s.Do {
	case DoMove:
		return "move it to " + PlaceName(s.Place)
	case DoHide:
		return "hide it"
	case DoMerge:
		if s.Into == "" {
			return "merge it into the chat with the same name"
		}
		return "merge it into " + quote(or(s.IntoName, s.Into))
	}
	return ""
}

// What says which chats the rule is for, for "Why is this here?":
// "names ending with “(group)”", "group chats".
func (s RuleSpec) What() string {
	var w string
	switch s.Match {
	case OpContains:
		w = "names containing " + quote(s.Text)
	case OpStartsWith:
		w = "names starting with " + quote(s.Text)
	case OpEndsWith:
		w = "names ending with " + quote(s.Text)
	case OpEquals:
		w = "the name " + quote(s.Text)
	}
	if s.Type == "" {
		return w
	}
	if w == "" {
		return typeWords[s.Type][1]
	}
	return w + " in " + typeWords[s.Type][1]
}

// PlaceName is a tab's name as the page shows it.
func PlaceName(p string) string {
	switch p {
	case Friends:
		return "Friends"
	case Conferences:
		return "Conferences"
	case Groups:
		return "Groups"
	case System:
		return "System"
	case Nearby:
		return "Nearby"
	case Hidden:
		return "Hidden"
	}
	return p
}

// CopySpec is what a copy-tail rule (a "Yes" to a "Same chat?" card, or
// a name typed into "My other computers") says, as a rule of the Rules
// page.
func CopySpec(computer string) RuleSpec {
	return RuleSpec{Match: OpEndsWith, Text: "-" + strings.TrimSpace(computer), Do: DoMerge}
}

// NextRuleName is the plain name a new rule starts with on the Rules
// page: "Rule 1", "Rule 2" and so on, the first number that none of the
// user's rules (names) is already called, ignoring case, accents and
// spaces. Copy-tail rules from a "Same chat?" Yes have no name of
// their own, so they take no number.
func NextRuleName(names []string) string {
	used := map[string]bool{}
	for _, n := range names {
		used[textnorm.Fold(strings.Join(strings.Fields(n), " "))] = true
	}
	for i := 1; ; i++ {
		name := "Rule " + strconv.Itoa(i)
		if !used[textnorm.Fold(name)] {
			return name
		}
	}
}

// UserRule is one of the user's own rules as the Rules page lists it.
type UserRule struct {
	ID   string   `json:"id"`   // "rule:<n>", or "computer:<name>" for a copy-tail rule
	Spec RuleSpec `json:"spec"` // what it says
	On   bool     `json:"on"`   // switched on
	// Copy is true for a copy-tail rule: Computer is the "My other
	// computers" entry behind it (Delete undoes it, as Remove there does),
	// Edited is true once the user changed it here.
	Copy     bool   `json:"copy,omitempty"`
	Computer int    `json:"computer,omitempty"`
	Edited   bool   `json:"edited,omitempty"`
	Via      string `json:"via,omitempty"` // "suggestion" for a Yes to a "Same chat?" card
	Entry    int    `json:"entry"`         // the entry that made it what it is now
	created  int    // the place in the history of the first entry that made it, for the order
	computer string // a copy-tail rule's computer, as written
}

// Engine is what the engine runs for this rule.
func (u UserRule) Engine() Rule {
	var r Rule
	if u.Copy && !u.Edited {
		// As ComputerRules makes it, so copy tails work exactly as before.
		r = Rule{ID: u.ID, Source: User, Op: OpComputer, Value: u.computer, Do: DoStripTail,
			Note: `copies from another computer: "-" and its name, perhaps then "-2" or "-3"`}
	} else {
		r = u.Spec.Rule(u.ID)
	}
	r.Off = !u.On
	return r
}

// UserRules are the rules the engine runs for the user's own rules, in
// order, switched-off ones included (they never fit).
func (st State) UserRules() []Rule {
	var out []Rule
	for _, u := range st.Rules {
		out = append(out, u.Engine())
	}
	return out
}

// BuiltinOffIDs are the built-in rules the user turned off.
func (st State) BuiltinOffIDs() map[string]bool {
	m := map[string]bool{}
	for id := range st.BuiltinOff {
		m[id] = true
	}
	return m
}

// BuiltinKey is the key a built-in rule's switch is saved under, so it
// never mixes with a rule of the user's that has the same ID (a copy-tail
// rule for a computer that also has a notebook in the archive).
func BuiltinKey(id string) string { return "builtin:" + id }

// OrderKey is the key of the order of the user's rules.
const OrderKey = "order"

// deriveRules works out the user's rules from the newest live decisions.
func (st *State) deriveRules() {
	type comp struct {
		to, via string
		id      int
	}
	var comps []comp
	created := map[string]int{}
	for _, e := range st.byID {
		if e.Kind == KindRule && e.Key != "" {
			if c, ok := created[e.Key]; !ok || st.pos[e.ID] < c {
				created[e.Key] = st.pos[e.ID]
			}
		}
	}
	byID := map[string]*UserRule{}
	var copies, own []*UserRule
	for ak, id := range st.latest {
		e := st.byID[id]
		switch ak.aspect {
		case KindComputer:
			if e.To != "" {
				comps = append(comps, comp{to: e.To, via: e.Via, id: id})
			}
		case KindRule:
			if e.Rule != nil && !strings.HasPrefix(ak.key, "computer:") {
				u := &UserRule{ID: ak.key, Spec: *e.Rule, On: true, Entry: id, created: created[ak.key]}
				own = append(own, u)
			}
		}
	}
	// The copy-tail rules, the way ComputerRules makes them: sorted by
	// name, one per computer.
	sort.Slice(comps, func(i, j int) bool {
		if comps[i].to != comps[j].to {
			return comps[i].to < comps[j].to
		}
		return st.pos[comps[i].id] < st.pos[comps[j].id]
	})
	for _, c := range comps {
		l := Loose(strings.TrimSuffix(strings.TrimSpace(c.to), ".local"))
		id := "computer:" + l
		if len(l) < 3 || byID[id] != nil {
			continue
		}
		u := &UserRule{ID: id, Spec: CopySpec(c.to), On: true, Copy: true, Computer: c.id, Via: c.via, Entry: c.id, created: st.pos[c.id], computer: c.to}
		if ed, ok := st.Current(KindRule, id); ok && ed.Rule != nil {
			u.Spec, u.Edited, u.Entry = *ed.Rule, true, ed.ID
		}
		byID[id] = u
		copies = append(copies, u)
	}
	sort.Slice(own, func(i, j int) bool { return own[i].created < own[j].created })
	for _, u := range own {
		byID[u.ID] = u
	}
	// The order the user dragged them into, with any rule made since at
	// the bottom; with none, copy-tail rules first (as in v0.12.1), then
	// the others as they were made.
	var order []*UserRule
	placed := map[string]bool{}
	if e, ok := st.Current(KindRuleOrder, OrderKey); ok {
		for _, id := range e.Keys {
			if u := byID[id]; u != nil && !placed[id] {
				order = append(order, u)
				placed[id] = true
			}
		}
	}
	for _, u := range append(copies, own...) {
		if !placed[u.ID] {
			order = append(order, u)
			placed[u.ID] = true
		}
	}
	st.BuiltinOff = map[string]int{}
	for ak, id := range st.latest {
		if ak.aspect != KindRuleOff || st.byID[id].To != "off" {
			continue
		}
		if b, ok := strings.CutPrefix(ak.key, "builtin:"); ok {
			st.BuiltinOff[b] = id
		} else if u := byID[ak.key]; u != nil {
			u.On = false
		}
	}
	st.Rules = nil
	for _, u := range order {
		st.Rules = append(st.Rules, *u)
	}
}

// RuleByID finds one of the user's rules and its place in the list (1 for
// the top one), or 0.
func (st State) RuleByID(id string) (UserRule, int) {
	for i, u := range st.Rules {
		if u.ID == id {
			return u, i + 1
		}
	}
	return UserRule{}, 0
}

// RuleIDs are the IDs of the user's rules, top to bottom.
func (st State) RuleIDs() []string {
	var ids []string
	for _, u := range st.Rules {
		ids = append(ids, u.ID)
	}
	return ids
}

// BuiltinText is a built-in rule in plain words for the Rules page:
// Sentence lists it, Why says it for "Why is this here?" ("names with
// “(group)” are groups"), and Copy is the rule of the user's that does
// exactly the same thing, for "Copy it as my own rule".
//
// Copy is nil when no rule of the user's can do the same (v0.13.2): some
// built-in rules look for shapes a rule of the user's cannot write (any
// date, any "conflicted" spelling, no letters at all), take text off a
// name without merging, or must run below other built-in rules to be
// right. A copy that only looks the same would sort chats differently, so
// none is offered. TestBuiltinCopiesAreExact (internal/index) checks every
// copy offered: with the built-in turned off and the copy added, the rows
// are the same.
type BuiltinText struct {
	Sentence string    `json:"sentence"`
	Why      string    `json:"why"`
	Copy     *RuleSpec `json:"copy,omitempty"`
}

// BuiltinWords puts a built-in rule into words.
func BuiltinWords(r Rule) BuiltinText {
	switch r.ID {
	case "group-token":
		// Not copied: it only takes the tag off the name. "Merge it into
		// the chat with the same name" looks like it, but a rule of the
		// user's never touches conferences and counts as a merge.
		return BuiltinText{Sentence: "If the name contains “(group)”, take it off: Firestorm adds it to group chat files, however many times",
			Why: "names with “(group)” are group chat files"}
	case "conflicted":
		// Not copied: a rule of the user's looks for one spelling only.
		return BuiltinText{Sentence: "If the name ends with “(conflicted)”, “[conflicted]” or “(… conflicted copy …)”, merge it into the chat with the same name: a sync service kept a second copy",
			Why: "a sync service's “conflicted” copy"}
	case "date-tag":
		// Not copied: a rule of the user's cannot look for any date.
		return BuiltinText{Sentence: "If the name ends with a date such as “-2026-01” or “-2026-01-15”, merge it into the chat with the same name",
			Why: "names ending with a date"}
	case "not-a-chat":
		// Not copied: only this rule puts chats in Nearby (see CanMoveTo).
		return BuiltinText{Sentence: "If it is nearby chat, move it to Nearby, one row for each of your avatars",
			Why: "nearby chat has its own tab, one row for each of your avatars"}
	case "conversation-list":
		// Not copied: a rule of the user's has no such kind of chat.
		return BuiltinText{Sentence: "If it is Firestorm's conversation list, move it to System: it is not a chat with anyone",
			Why: "the conversation list is not a chat with anyone"}
	case "group-name":
		return BuiltinText{Sentence: "If the name contains “(group)”, move it to Groups, whatever the chat type says",
			Why: "names with “(group)” are groups", Copy: &RuleSpec{Match: OpContains, Text: "(group)", Do: DoMove, Place: Groups}}
	case "conference-type":
		return BuiltinText{Sentence: "If it is a conference, move it to Conferences",
			Why: "conference chats are conferences", Copy: &RuleSpec{Type: "conference", Do: DoMove, Place: Conferences}}
	case "conference-name":
		// Not copied: a rule of the user's finds one of the two shapes.
		return BuiltinText{Sentence: "If the name contains “Conference hash” or “chat hash”, move it to Conferences",
			Why: "names with “Conference hash” or “chat hash” are conferences"}
	case "group-type":
		return BuiltinText{Sentence: "If it is a group chat, move it to Groups",
			Why: "group chats are groups", Copy: &RuleSpec{Type: "group", Do: DoMove, Place: Groups}}
	case "only-notices":
		// Not copied: a rule of the user's goes by the name and the kind of
		// chat, not by what the chat holds.
		return BuiltinText{Sentence: "If it is an IM that holds only notices from Second Life or your viewer, move it to System. A message from a person brings it back to Friends",
			Why: "it holds only notices from Second Life or your viewer"}
	case "symbols-only":
		// Not copied: a rule of the user's looks for set text.
		return BuiltinText{Sentence: "If the name has no letter or digit at all and nobody ever talked with it, move it to System",
			Why: "its name has no letter or digit, and nobody ever talked with it"}
	case "code-name":
		// Not copied: a rule of the user's looks for set text.
		return BuiltinText{Sentence: "If the name is one letter, three digits and one letter, a notice's code, and nobody ever talked with it, move it to System",
			Why: "its name is a notice's code, and nobody ever talked with it"}
	case "person":
		// Not copied: a rule of the user's runs before every built-in
		// rule, so "IMs go to Friends" would also take the system notices
		// the three rules above this one move to System.
		return BuiltinText{Sentence: "If it is an IM, move it to Friends",
			Why: "IMs are friends"}
	}
	if r.Op == OpComputer {
		// Not copied: "ends with" does not know the "-2" or "-3" after the
		// computer's name, nor its other spellings.
		v := strings.TrimSuffix(strings.TrimSpace(r.Value), ".local")
		return BuiltinText{Sentence: "If the name ends with “-" + v + "”, perhaps then “-2” or “-3”, merge it into the chat with the same name: " + v + " has a notebook in this archive",
			Why: "a copy from " + v + ", a computer of this archive"}
	}
	return BuiltinText{Sentence: r.Note, Why: r.Note}
}
