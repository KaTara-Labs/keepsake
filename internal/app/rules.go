package app

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
)

// This file is the Rules page (v0.13.0): the user's own rules, Keepsake's
// built-in ones, the preview of a rule before it is saved, and "Why is
// this here?" for a row. Every change to a rule is an Inbox Archive entry
// (see sorting.KindRule), saved through Decide like every other decision.

var (
	errNoRule      = &query.Error{Msg: "That rule is not there any more. Reload the Rules page and try again."}
	errRuleOrder   = &query.Error{Msg: "The rules changed while you were dragging. Reload the Rules page and try again."}
	errRuleSame    = &query.Error{Msg: "That is what the rule already says, so nothing changed."}
	errRuleMissing = &query.Error{Msg: "Say what the rule does first."}
	errRuleInto    = &query.Error{Msg: "Pick the person or group the chats go into."}
	errRuleIntoCnf = &query.Error{Msg: "Conferences cannot be merged into: each one is its own set of people."}
	errRuleSwitch  = &query.Error{Msg: "Unknown switch: a rule is on or off."}
)

// ruleEntries are the entries a change to a rule would add to the history
// entries. Saving adds exactly these; the preview works out the lists
// with them added, so it shows exactly what saving does.
func (a *App) ruleEntries(d Decision, entries []sorting.Entry) ([]sorting.Entry, error) {
	st := sorting.Derive(entries)
	switch d.Action {
	case "rule":
		if d.Rule == nil {
			return nil, errRuleMissing
		}
		spec := d.Rule.Tidy()
		if err := spec.Check(); err != nil {
			return nil, &query.Error{Msg: err.Error()}
		}
		if spec.Do == sorting.DoMerge && spec.Into != "" {
			// A person picked from the lists, followed to the row it ends
			// in now, as Merge into... does.
			lists, err := a.Lists("")
			if err != nil {
				return nil, err
			}
			into, ok := findRow(lists.Rows, st.Final(spec.Into))
			if !ok {
				return nil, errRuleInto
			}
			if into.Place == sorting.Conferences {
				return nil, errRuleIntoCnf
			}
			spec.Into, spec.IntoName = into.Key, or(spec.IntoName, into.Name)
		}
		e := sorting.Entry{Kind: sorting.KindRule, Rule: &spec, Name: or(spec.Name, spec.Sentence())}
		if d.Key == "" {
			next := 1
			if n := len(entries); n > 0 {
				next = entries[n-1].ID + 1
			}
			e.Key = "rule:" + strconv.Itoa(next)
			if _, ok := st.Current(sorting.KindRule, e.Key); ok {
				return nil, errRuleOrder
			}
			return []sorting.Entry{e}, nil
		}
		u, n := st.RuleByID(d.Key)
		if n == 0 {
			return nil, errNoRule
		}
		if u.Spec == spec {
			return nil, errRuleSame
		}
		e.Key, e.Ref = u.ID, u.Entry
		return []sorting.Entry{e}, nil
	case "ruledelete":
		u, n := st.RuleByID(d.Key)
		if n == 0 {
			return nil, errNoRule
		}
		if u.Copy {
			// A copy-tail rule is a name in "My other computers": deleting it
			// is what Remove does there, an Undo of that entry, so Redo in
			// the Inbox Archive brings it back.
			return []sorting.Entry{{Kind: sorting.KindUndo, Ref: u.Computer}}, nil
		}
		return []sorting.Entry{{Kind: sorting.KindRule, Key: u.ID, Ref: u.Entry, Name: or(u.Spec.Name, u.Spec.Sentence())}}, nil
	case "ruleoff":
		if d.To != "off" && d.To != "" {
			return nil, errRuleSwitch
		}
		e := sorting.Entry{Kind: sorting.KindRuleOff, Key: d.Key, To: d.To}
		if id, ok := strings.CutPrefix(d.Key, "builtin:"); ok {
			r, found := a.builtinRule(st, id)
			if !found {
				return nil, errNoRule
			}
			e.Name = sorting.BuiltinWords(r).Sentence
			return []sorting.Entry{e}, nil
		}
		u, n := st.RuleByID(d.Key)
		if n == 0 {
			return nil, errNoRule
		}
		e.Name = or(u.Spec.Name, u.Spec.Sentence())
		return []sorting.Entry{e}, nil
	case "ruleorder":
		have := st.RuleIDs()
		if len(d.Keys) != len(have) {
			return nil, errRuleOrder
		}
		want := slices.Clone(d.Keys)
		sort.Strings(want)
		sorted := slices.Clone(have)
		sort.Strings(sorted)
		if !slices.Equal(want, sorted) {
			return nil, errRuleOrder
		}
		if slices.Equal(d.Keys, have) {
			return []sorting.Entry{}, nil
		}
		return []sorting.Entry{{Kind: sorting.KindRuleOrder, Key: sorting.OrderKey, Keys: slices.Clone(d.Keys)}}, nil
	}
	return nil, &query.Error{Msg: "Unknown action."}
}

// saveRule records a change to the rules.
func (a *App) saveRule(store *sorting.Store, d Decision, now time.Time) ([]sorting.Entry, error) {
	entries, _, err := store.Entries()
	if err != nil {
		return nil, err
	}
	add, err := a.ruleEntries(d, entries)
	if err != nil || len(add) == 0 {
		return add, err
	}
	return store.Add(now, func(st sorting.State) error {
		// The history must not have changed since the entries were worked
		// out (another window saving at the same moment).
		if n := len(entries); n > 0 {
			if _, ok := st.Entry(entries[n-1].ID + 1); ok {
				return errRuleOrder
			}
		}
		return nil
	}, add...)
}

// builtinRule finds one of Keepsake's own rules in this archive's engine.
func (a *App) builtinRule(st sorting.State, id string) (sorting.Rule, bool) {
	for _, r := range sorting.NewEngine(nil, a.computerNames()).BuiltinList() {
		if r.ID == id {
			return r, true
		}
	}
	return sorting.Rule{}, false
}

// RulesPage is what the Rules page shows.
type RulesPage struct {
	User    []RuleLine `json:"user"`
	Builtin []RuleLine `json:"builtin"`
	Warn    string     `json:"warn,omitempty"`
	// NextName is the plain name a new rule made on this page starts
	// with: "Rule 1", "Rule 2", the first number not already used by one
	// of the user's rules (v0.13.1). The user can change or clear it.
	NextName string `json:"nextName"`
}

// RuleLine is one rule on the page.
type RuleLine struct {
	ID       string            `json:"id"`
	N        int               `json:"n,omitempty"` // its number in Your rules (1 for the top one)
	Sentence string            `json:"sentence"`
	Name     string            `json:"name,omitempty"`
	On       bool              `json:"on"`
	Spec     *sorting.RuleSpec `json:"spec,omitempty"` // a rule of the user's, for Edit
	Copy     bool              `json:"copy,omitempty"` // a copy-tail rule
	Via      string            `json:"via,omitempty"`
	// Chats and Lines are what it catches now. Note is the small grey
	// note for a rule that catches nothing.
	Chats int    `json:"chats"`
	Lines int    `json:"lines"`
	Note  string `json:"note,omitempty"`
	// For a built-in rule: the rule of the user's that does exactly the
	// same, which "Copy it as my own rule" starts from; nil when no rule
	// of the user's can (v0.13.2), and the page offers no copy.
	CopySpec *sorting.RuleSpec `json:"copySpec,omitempty"`
}

// RulesList lists the user's rules and the built-in ones in their real order,
// each with what it catches now.
func (a *App) RulesList() (RulesPage, error) {
	entries, warn, err := a.sortingStore().Entries()
	if err != nil {
		return RulesPage{}, err
	}
	r := a.rulesOf(entries)
	chats, err := a.Index().ChatNames(a.HiddenAvatars())
	if err != nil {
		return RulesPage{}, err
	}
	type caught struct{ chats, lines int }
	got := map[string]*caught{}
	fired := make([][]string, len(chats))
	for i, c := range chats {
		res := r.Engine.ApplyHolding(c.Type, c.Name, c.Holds)
		fired[i] = res.Fired
		seen := map[string]bool{}
		for _, id := range res.Fired {
			if seen[id] {
				continue
			}
			seen[id] = true
			if got[id] == nil {
				got[id] = &caught{}
			}
			got[id].chats++
			got[id].lines += c.Lines
		}
	}
	page := RulesPage{User: []RuleLine{}, Builtin: []RuleLine{}, Warn: warn}
	user := r.Engine.UserList()
	for i, u := range r.State.Rules {
		spec := u.Spec
		l := RuleLine{ID: u.ID, N: i + 1, Sentence: spec.Sentence(), Name: spec.Name, On: u.On, Spec: &spec, Copy: u.Copy, Via: u.Via}
		if c := got[u.ID]; c != nil {
			l.Chats, l.Lines = c.chats, c.lines
		}
		switch {
		case !u.On:
			l.Note = "Switched off."
		case l.Chats == 0:
			l.Note = a.takenBy(r, user, i, chats, fired)
		}
		page.User = append(page.User, l)
	}
	for _, b := range r.Engine.BuiltinList() {
		w := sorting.BuiltinWords(b)
		l := RuleLine{ID: sorting.BuiltinKey(b.ID), Sentence: w.Sentence, On: !b.Off, CopySpec: w.Copy}
		if c := got[b.ID]; c != nil && !b.Off {
			l.Chats, l.Lines = c.chats, c.lines
		}
		page.Builtin = append(page.Builtin, l)
	}
	names := make([]string, 0, len(r.State.Rules))
	for _, u := range r.State.Rules {
		names = append(names, u.Spec.Name)
	}
	page.NextName = sorting.NextRuleName(names)
	return page, nil
}

// takenBy is the note for rule i of the user's that catches nothing: if
// the rules above it took everything it would have caught on its own,
// which ones.
func (a *App) takenBy(r index.Rules, user []sorting.Rule, i int, chats []index.ChatName, fired [][]string) string {
	alone := sorting.NewEngine([]sorting.Rule{user[i]}, a.computerNames()).TurnOff(r.State.BuiltinOffIDs())
	took := map[int]bool{}
	would := 0
	for k, c := range chats {
		if !slices.Contains(alone.ApplyHolding(c.Type, c.Name, c.Holds).Fired, user[i].ID) {
			continue
		}
		would++
		for j := 0; j < i; j++ {
			if slices.Contains(fired[k], user[j].ID) {
				took[j+1] = true
			}
		}
	}
	if would == 0 {
		return "Catches nothing: no chat fits it now."
	}
	var ns []int
	for n := range took {
		ns = append(ns, n)
	}
	sort.Ints(ns)
	switch len(ns) {
	case 0:
		return "Catches nothing now."
	case 1:
		return "Catches nothing: rule " + strconv.Itoa(ns[0]) + " already took these."
	}
	words := make([]string, len(ns))
	for k, n := range ns {
		words[k] = strconv.Itoa(n)
	}
	return "Catches nothing: rules " + strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1] + " already took these."
}

// RulePreview is what a rule would do if it were saved: "This rule would
// move 14 chats" and which.
type RulePreview struct {
	Sentence string        `json:"sentence"` // the rule in words, as the page will list it
	Chats    int           `json:"chats"`
	Verb     string        `json:"verb"` // "move", "hide", "merge" or "change"
	Items    []PreviewItem `json:"items"`
	More     int           `json:"more,omitempty"` // items left out of the list
	Note     string        `json:"note,omitempty"` // why it would change nothing
}

// PreviewItem is one chat a rule would change.
type PreviewItem struct {
	Name  string `json:"name"` // the log name
	Lines int    `json:"lines"`
	From  string `json:"from"`           // the tab it is in now
	To    string `json:"to"`             // the tab it would be in
	Into  string `json:"into,omitempty"` // the row it would go into, when it joins another one
	Own   bool   `json:"own,omitempty"`  // it would be a row of its own again
}

// maxPreview caps the list; the count still counts them all.
const maxPreview = 500

// Preview works out what a new or changed rule would do: the lists with
// every rule as it would be after saving, top to bottom, against the
// lists now. Nothing is saved.
func (a *App) Preview(d Decision) (RulePreview, error) {
	if d.Action != "rule" {
		return RulePreview{}, &query.Error{Msg: "Only a new or changed rule has a preview."}
	}
	entries, _, err := a.sortingStore().Entries()
	if err != nil {
		return RulePreview{}, err
	}
	add, err := a.ruleEntries(d, entries)
	if err != nil {
		return RulePreview{}, err
	}
	after := slices.Clone(entries)
	next := 1
	if n := len(entries); n > 0 {
		next = entries[n-1].ID + 1
	}
	for _, e := range add {
		e.ID = next
		next++
		after = append(after, e)
	}
	before, err := a.Index().Rows("", a.rulesOf(entries))
	if err != nil {
		return RulePreview{}, err
	}
	rafter := a.rulesOf(after)
	now, err := a.Index().Rows("", rafter)
	if err != nil {
		return RulePreview{}, err
	}
	type where struct {
		row, name, place string
		lines            int
	}
	at := func(rows []index.Person) map[string]where {
		m := map[string]where{}
		for _, p := range rows {
			for _, n := range p.Names {
				m[n.Key] = where{row: p.Key, name: p.Name, place: p.Place, lines: n.Lines}
			}
		}
		return m
	}
	was, will := at(before), at(now)
	raw := map[string]string{}
	for _, p := range now {
		for _, n := range p.Names {
			raw[n.Key] = n.Name
		}
	}
	keys := make([]string, 0, len(will))
	for k := range will {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if will[keys[i]].lines != will[keys[j]].lines {
			return will[keys[i]].lines > will[keys[j]].lines
		}
		return keys[i] < keys[j]
	})
	pv := RulePreview{Items: []PreviewItem{}, Verb: "change", Sentence: d.Rule.Tidy().Sentence()}
	if add[0].Rule != nil {
		pv.Sentence = add[0].Rule.Sentence() // with the picked person's name
	}
	switch d.Rule.Do {
	case sorting.DoMove:
		pv.Verb = "move"
	case sorting.DoHide:
		pv.Verb = "hide"
	case sorting.DoMerge:
		pv.Verb = "merge"
	}
	for _, k := range keys {
		b, ok := was[k]
		w := will[k]
		if !ok || (b.row == w.row && b.place == w.place) {
			continue
		}
		it := PreviewItem{Name: raw[k], Lines: w.lines, From: b.place, To: w.place}
		if b.row != w.row {
			if w.row != k {
				it.Into = w.name
			} else {
				it.Own = true
			}
		}
		pv.Chats++
		if len(pv.Items) < maxPreview {
			pv.Items = append(pv.Items, it)
		} else {
			pv.More++
		}
	}
	if pv.Chats == 0 && len(add) == 1 && add[0].Key != "" {
		// Why nothing changes: no chat fits, or the rules above it take them.
		user := rafter.Engine.UserList()
		for i, r := range user {
			if r.ID != add[0].Key {
				continue
			}
			chats, err := a.Index().ChatNames(a.HiddenAvatars())
			if err != nil {
				return RulePreview{}, err
			}
			fired := make([][]string, len(chats))
			hit := false
			for k, c := range chats {
				fired[k] = rafter.Engine.ApplyHolding(c.Type, c.Name, c.Holds).Fired
				hit = hit || slices.Contains(fired[k], r.ID)
			}
			if hit {
				pv.Note = "The chats it fits are already where it would put them."
			} else {
				pv.Note = strings.Replace(a.takenBy(rafter, user, i, chats, fired), "Catches nothing", "It would catch nothing", 1)
			}
		}
	}
	return pv, nil
}

// Why says, in one plain sentence, what put a row in its tab, and how
// the other log names in it joined it ("Why is this here?").
type Why struct {
	Tab    string   `json:"tab"`
	Joined []string `json:"joined,omitempty"`
}

// WhyHere answers "Why is this here?" for one row.
func (a *App) WhyHere(key, avatar string) (Why, error) {
	entries, _, err := a.sortingStore().Entries()
	if err != nil {
		return Why{}, err
	}
	r := a.rulesOf(entries)
	rows, err := a.Index().Rows(avatar, r)
	if err != nil {
		return Why{}, err
	}
	p, ok := findRow(rows, key)
	if !ok {
		return Why{}, errNoRow
	}
	var w Why
	ruleWords := func(id string) (string, bool) {
		if u, n := r.State.RuleByID(id); n > 0 {
			return "Your rule " + strconv.Itoa(n) + ": " + u.Spec.What(), true
		}
		for _, b := range r.Engine.BuiltinList() {
			if b.ID == id {
				return "Built-in: " + sorting.BuiltinWords(b).Why, true
			}
		}
		return "", false
	}
	switch {
	case p.Chosen && p.Place == sorting.Hidden:
		w.Tab = "You hid it from the lists."
	case p.Chosen:
		w.Tab = "You moved it here."
	default:
		if s, ok := ruleWords(p.By); ok {
			w.Tab = s + "."
		} else {
			w.Tab = "Keepsake puts a chat it has no rule for in Friends."
		}
	}
	byReason := map[string][]string{}
	var order []string
	rules := map[string][]string{}
	var ruleOrder []string
	var main string
	for _, n := range p.Names {
		if n.Reason == index.ReasonMain {
			main = n.Name
			continue
		}
		if n.Reason == index.ReasonRule {
			if rules[n.Rule] == nil {
				ruleOrder = append(ruleOrder, n.Rule)
			}
			rules[n.Rule] = append(rules[n.Rule], quoteName(n.Name))
			continue
		}
		reason := n.Reason
		if reason == index.ReasonCopy && n.Learnt {
			reason = "learnt"
		}
		if byReason[reason] == nil {
			order = append(order, reason)
		}
		byReason[reason] = append(byReason[reason], quoteName(n.Name))
	}
	for _, reason := range order {
		names := joinWords(byReason[reason])
		switch reason {
		case index.ReasonMerged:
			w.Joined = append(w.Joined, "Merged by you: "+names+".")
		case index.ReasonAnswered:
			w.Joined = append(w.Joined, "Merged by you, with a Yes to a “Same chat?” question: "+names+".")
		case index.ReasonNames:
			w.Joined = append(w.Joined, "Joined automatically: "+names+" and "+quoteName(main)+" are the same friend.")
		case index.ReasonCopy:
			w.Joined = append(w.Joined, "Joined automatically: "+names+" "+isAre(byReason[reason])+" a copy from another computer.")
		case "learnt":
			w.Joined = append(w.Joined, "Joined by your copy-tail rule (a Yes, or My other computers): "+names+".")
		case index.ReasonSame:
			w.Joined = append(w.Joined, "Joined automatically: "+names+" "+isAre(byReason[reason])+" the same name written another way.")
		}
	}
	for _, id := range ruleOrder {
		if _, n := r.State.RuleByID(id); n > 0 {
			w.Joined = append(w.Joined, "Your rule "+strconv.Itoa(n)+" merged "+joinWords(rules[id])+" into it.")
		}
	}
	return w, nil
}

func quoteName(s string) string { return "“" + s + "”" }

func isAre(names []string) string {
	if len(names) == 1 {
		return "is"
	}
	return "are"
}

// joinWords lists names in words: "A", "A and B", "A, B and C".
func joinWords(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
