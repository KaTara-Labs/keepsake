package index

import (
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"keepsake/internal/query"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// This file serves the Friends and Groups view: a list of the people and
// groups in the archive, and one person's (or group's) whole conversation
// paged a month at a time. It only reads the index.
//
// "Friends" means the people an avatar has instant-messaged: Keepsake reads
// chat logs, not Second Life's friends list. Nearby chat is in neither list.

// Who names one chat across every avatar: the chat type and the chat's
// exact-match key (see textnorm.Key), the same key that makes two
// spellings of one log file name the same conversation.
type Who struct {
	Type string `json:"type"` // "im", "group", "conference", ...
	Key  string `json:"key"`  // textnorm.Key of the chat name
	// Avatar is set for nearby chat only (v0.99.15): its name is the same
	// for every avatar, so a row holds one avatar's (textnorm.Key of the
	// folder name). "" is every avatar.
	Avatar string `json:"avatar,omitempty"`
}

// ParseWho reads a chat as the page sends it back: "type:key", or for one
// avatar's nearby chat "nearby:avatar/key". A folder name holds no "/".
func ParseWho(s string) Who {
	t, k, _ := strings.Cut(s, ":")
	w := Who{Type: t, Key: k}
	if t == "nearby" {
		if av, name, ok := strings.Cut(k, "/"); ok {
			w.Avatar, w.Key = av, name
		}
	}
	return w
}

// NearbyKey is the key every avatar's nearby chat was sorted under until
// v0.99.15, when it was one row. nearbyRow is an avatar's own row's key
// since: no log file's name holds a "/", so it is never another chat's.
var NearbyKey = sorting.NameKey("Nearby chat")

func nearbyRow(avatar string) string { return NearbyKey + "/" + sorting.NameKey(avatar) }

// joinsNearby reports whether the user merged a row into the nearby chat
// of every avatar, by hand or with a rule. Nearby chat then stays the one
// row it was, or that merge would come undone.
func (r Rules) joinsNearby() bool {
	for _, t := range r.State.Merge {
		if t == NearbyKey {
			return true
		}
	}
	for _, u := range r.Engine.UserList() {
		if !u.Off && u.Do == sorting.DoMerge && sorting.NameKey(u.To) == NearbyKey {
			return true
		}
	}
	return false
}

// nearbyName is how an avatar's nearby chat is named in the lists.
func (r Rules) nearbyName(avatar string) string {
	name := avatar
	if r.Label != nil {
		name = r.Label(avatar)
	}
	return OfficialName(name) + "'s nearby chat"
}

// Pick is the chats behind one row of the lists: usually one, more when
// copies of a log file or rows the user merged were joined into it.
type Pick []Who

// Rules are what sorts chats into rows and tabs besides the chats
// themselves: the rules engine (built-in rules, with this archive's
// computer names) and the user's own decisions, which beat every rule
// (see internal/sorting).
type Rules struct {
	Engine sorting.Engine
	State  sorting.State
	// Hidden are the avatars turned off in Settings, Avatars (v0.21.0),
	// by folder name: their chats count in no row, so a friend only they
	// talked to is not listed. Nothing is removed from the index.
	Hidden []string
	// Label is an avatar's name as the page shows it, for its nearby chat;
	// nil shows the folder name.
	Label func(avatar string) string
}

// Person is one row of the Friends, Conferences or Groups tab, or of the
// hidden rows.
type Person struct {
	Place string `json:"place"` // the tab it is in (sorting.Friends, ...)
	Auto  string `json:"auto"`  // the tab Keepsake would put it in by itself
	Key   string `json:"key"`   // the row's name key, which decisions are saved under
	Type  string `json:"type"`  // chat type of the row's main chat
	Name  string `json:"name"`  // as shown: cleaned, or the user's own name
	Fold  string `json:"fold"`  // plain form the list is sorted on
	// For friends, in Friends or hidden (v1.2.9): the display name their newest message shows,
	// with the account as written beside it, and how a name in other
	// letters is typed plainly (textnorm.Spelling). A name the user gave
	// the row wins, and a log name split off shows as itself: both have
	// none. Name stays what decisions are saved with.
	Display string `json:"display,omitempty"`
	User    string `json:"user,omitempty"`
	Plain   string `json:"plain,omitempty"`
	// NoPlain is true for a friend whose name has no plain spelling that
	// Keepsake can work out, and no plain name from "Also called…" yet
	// (v1.2.10): the page offers to add one. Once there is one, Plain is it.
	NoPlain bool     `json:"noPlain,omitempty"`
	Raw     []string `json:"raw"`     // the chat names in the row, as written in the logs
	Members Pick     `json:"members"` // the chats in the row
	Avatars []string `json:"avatars"` // avatars that had this chat, by folder name
	First   string   `json:"first"`   // oldest day with a line ("" if no line has a date)
	Last    string   `json:"last"`    // newest day with a line ("" if no line has a date)
	Lines   int      `json:"lines"`

	Chosen  bool     `json:"chosen,omitempty"`  // the user chose its tab
	Renamed bool     `json:"renamed,omitempty"` // the user named it
	Copies  int      `json:"copies,omitempty"`  // other spellings joined in automatically
	Merged  []Joined `json:"merged,omitempty"`  // rows the user merged into it
	// Names are the log names in the row, one per name (NameKey), with
	// why each is there, for "Names in this row" (v0.11.3). Only names
	// with lines for the avatar on screen are listed; a row with more than
	// one shows a badge.
	Names []LogName `json:"names"`

	// For friends (v0.11.4): the first name Everywhere looks for ("" when
	// it is too short), the "Also called…" names and whether the user
	// switched first-name matching off.
	FirstName string   `json:"firstName,omitempty"`
	Nicknames []string `json:"nicknames,omitempty"`
	NoFirst   bool     `json:"noFirst,omitempty"`

	// For conferences: who spoke, by first name, most lines first (at
	// most three, More counts the rest), and a short piece of the hash
	// when two conferences would otherwise look the same.
	People []string `json:"people,omitempty"`
	More   int      `json:"more,omitempty"`
	Tail   string   `json:"tail,omitempty"`

	// By is the ID of the rule that put the row in its tab ("" when
	// nothing fitted and it went to Friends), for "Why is this here?"
	// (v0.13.0). It is not sent to the page.
	By string `json:"-"`
}

// LogName is one log name in a row, for "Names in this row".
type LogName struct {
	Name  string `json:"name"` // as written in the log file's name
	Key   string `json:"key"`  // its NameKey, which Split off is saved under
	Lines int    `json:"lines"`
	First string `json:"first"`
	Last  string `json:"last"`
	// Reason says why the name is in the row (see the Reason constants).
	Reason string `json:"reason"`
	// Learnt is true for a copy tail the user said Yes to (a rule of
	// theirs), false for one Keepsake knows by itself.
	Learnt bool `json:"learnt,omitempty"`
	// Split is true when Split off is offered: never for the row's main
	// name (so the last name can never be split off), nor in a conference.
	Split bool `json:"split,omitempty"`
	// Rule is the ID of the user's rule that joined it (Reason "rule"),
	// RuleN its number on the Rules page.
	Rule  string `json:"rule,omitempty"`
	RuleN int    `json:"ruleN,omitempty"`
}

// Why a log name is in a row. The page puts them in words.
const (
	ReasonMain     = "main"     // the row's own name
	ReasonNames    = "names"    // the same person written two ways (user name and legacy name)
	ReasonCopy     = "copy"     // a copy from another computer (a tail rule took its ending off)
	ReasonSame     = "same"     // the same name written another way (" (group)", spacing, chat type)
	ReasonMerged   = "merged"   // the user merged it, from a row's menu
	ReasonAnswered = "answered" // the user said Yes to a "Same chat?" card
	ReasonRule     = "rule"     // one of the user's own rules joined it (v0.13.0)
)

// Joined is a row the user merged into another.
type Joined struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// listTypes are the chat types the lists are made from. Nearby chat and
// the conversation list are not chats with anyone: see sorting's built-in
// rules for their tabs.
var listTypes = map[string]bool{"im": true, "group": true, "conference": true, "nearby": true, "conversations": true}

// chatTotal is one chat row's line count and newest line, worked out once
// and kept until the index changes.
type chatTotal struct {
	avatar, avatarKey, name, typ, key string
	id                                int64
	lines                             int
	first                             string // oldest dated sortkey, "" if none
	last                              string // newest sortkey
	holds                             sorting.Holds
}

// unit is one chat (Who) with its pieces per avatar.
type unit struct {
	who      Who
	raw      string // first spelling
	auto     string
	clean    string
	groupy   bool // a "(group)" name or a group chat: its row goes in Groups
	identity string
	chats    []chatTotal

	nameKey string   // NameKey of raw: what Split off is saved under
	split   bool     // the user split this name off: a row of its own
	tails   []string // rule IDs that took a tail off its name
	learnt  bool     // one of those is the user's own rule
	named   bool     // joined to another spelling by joinUserNames
	placeBy string   // the rule that gave its tab
	talked  bool     // a private chat with a person's message in it
	joinBy  string   // the user's own rule that joined it to another row
	given   bool     // a rule of the user's gave its name
	stem    string   // NameKey of its name without a copy's tail
}

// People lists the rows of one tab (one of sorting.Places) for one avatar, or every avatar when avatar is "".
func (ix *Index) People(list, avatar string, r Rules) ([]Person, error) {
	if !sorting.IsPlace(list) {
		return nil, &query.Error{Msg: "Unknown list."}
	}
	rows, err := ix.Rows(avatar, r)
	if err != nil {
		return nil, err
	}
	out := []Person{}
	for _, p := range rows {
		if p.Place == list {
			out = append(out, p)
		}
	}
	return out, nil
}

// Rows works out every row of every tab for one avatar, or for every avatar
// when avatar is "". It only reads the index.
//
// How chats become rows, in order:
//
//  1. Each chat gets Keepsake's own tab (sorting.AutoPlace) and a cleaned
//     name (sorting.Cleaner.Clean): copies of one log file with sync or
//     computer tails clean to the same name.
//  2. Chats whose cleaned names are the same are one row, even if one was
//     typed as an IM and another as a group. Conferences are never joined:
//     each one is its own set of people.
//  3. Rows the user merged join the row they were merged into, unless one
//     of the two is a conference.
//  4. A row goes in the tab the user chose for it, or else in Groups if any
//     of its chats is a group, or else in its main chat's tab.
//     System (v0.99.7) goes by what a chat holds: a row is there by itself
//     only while every private chat in it holds nothing but notices.
//  5. A log name the user split off (v0.11.3) skips 1 to 3: it is a row of
//     its own under its log name, unless the user merged it again since.
//     Its tab still follows step 4.
//  6. Nearby chat (v0.99.15) is one row per avatar, since its log has the
//     same name for all of them. What the user decided about the one row it
//     was before holds for each (sorting.State.Spread), and a row merged
//     into that one keeps it whole (joinsNearby).
//
// Rows are joined across avatars before the avatar filter, so a row is
// the same whichever avatar is on screen.
func (ix *Index) Rows(avatar string, r Rules) ([]Person, error) {
	totals, err := ix.chatTotals()
	if err != nil {
		return nil, err
	}
	st := r.State
	builtinOnly := r.Engine.Builtin()
	ruleN := map[string]int{} // each rule of the user's, by its number on the Rules page
	for i, ur := range r.Engine.UserList() {
		ruleN[ur.ID] = i + 1
	}
	hidden := keySet(r.Hidden)
	holds := holdsOf(totals, hidden)
	perAvatar := !r.joinsNearby()
	if perAvatar {
		var own []string
		for _, c := range totals {
			if c.typ == "nearby" {
				own = append(own, nearbyRow(c.avatar))
			}
		}
		st = st.Spread(NearbyKey, own)
	}
	byWho := map[Who]*unit{}
	var units []*unit
	for _, c := range totals { // in chat id order, so raw is the first spelling
		if !listTypes[c.typ] {
			continue
		}
		w := Who{Type: c.typ, Key: c.key}
		nearby := c.typ == "nearby" && perAvatar
		if nearby {
			w.Avatar = c.avatarKey
		}
		u := byWho[w]
		if u == nil {
			res := r.Engine.ApplyHolding(c.typ, c.name, holds[w])
			u = &unit{who: w, raw: c.name, auto: res.Place, clean: or(res.ShowAs, res.Clean), placeBy: res.PlaceBy}
			if c.typ == "im" && res.ShowAs == "" {
				u.clean = OfficialName(u.clean) // "marlow_finch" shows as "Marlow Finch"
			}
			// A row that holds a group chat, or a name with " (group)" in
			// it, goes in Groups even if its main chat is typed as an IM.
			u.groupy = res.Place == sorting.Groups
			switch {
			case u.auto == sorting.Conferences || !(c.typ == "im" || c.typ == "group" || c.typ == "conference"):
				u.identity = sorting.NameKey(c.name) // never joined with anything
			case res.Merge != "":
				u.identity = res.Merge
			default:
				u.identity = sorting.NameKey(res.Clean)
			}
			// The user's decisions beat the user's rules: a row the user
			// sorted by hand before one of their rules (such as a copy
			// tail learnt from a "Same chat?" answer) would join it to
			// another row keeps its own row and its decision.
			if r.Engine.HasUser(res) {
				b := builtinOnly.ApplyHolding(c.typ, c.name, holds[w])
				if own := sorting.NameKey(b.Clean); own != u.identity && st.Decided(own) {
					u.identity, u.clean = own, or(b.ShowAs, b.Clean)
					res = b
				}
			}
			u.given, u.stem = res.ShowAs != "", u.identity
			if res.Merge != "" {
				u.stem = sorting.NameKey(res.Clean)
			}
			_, any := holds[w]
			u.talked = any && c.typ == "im" && u.auto == sorting.Friends
			u.nameKey = sorting.NameKey(c.name)
			if nearby {
				u.identity, u.nameKey, u.clean = nearbyRow(c.avatar), nearbyRow(c.avatar), r.nearbyName(c.avatar)
			}
			u.tails, u.learnt = tailRules(r.Engine, res)
			u.joinBy = res.JoinBy
			// Split off beats every rule and the automatic joins: the name
			// is a row of its own, shown as its log name. Its tab still
			// follows the type rules (a "(group)" copy stays in Groups).
			if st.SplitOff(u.nameKey) {
				u.split, u.identity, u.clean = true, u.nameKey, strings.Join(strings.Fields(c.name), " ")
				if nearby {
					u.clean = r.nearbyName(c.avatar)
				}
				u.tails, u.learnt, u.joinBy = nil, false, ""
			}
			byWho[w] = u
			units = append(units, u)
		}
		u.chats = append(u.chats, c)
	}

	joinUserNames(units, st)
	shown, err := ix.latestNames(avatar, hidden)
	if err != nil {
		return nil, err
	}

	// The row each identity would be in before the user's merges, and its
	// tab, so merges into or out of a conference can be refused.
	heads := map[string]*unit{}
	groupy := map[string]bool{}
	groupyBy := map[string]string{} // the rule that made the first group chat of each identity a group
	for _, u := range units {
		h := heads[u.identity]
		if h == nil || (u.nameKey == u.identity && h.nameKey != u.identity) {
			heads[u.identity] = u
		}
		if u.groupy && !groupy[u.identity] {
			groupyBy[u.identity] = u.placeBy
		}
		groupy[u.identity] = groupy[u.identity] || u.groupy
	}
	placeOf := func(id string) string {
		if p, ok := st.Place[id]; ok {
			return p
		}
		h := heads[id]
		if h == nil {
			return sorting.Friends
		}
		if groupy[id] && h.auto != sorting.Conferences {
			return sorting.Groups
		}
		return h.auto
	}

	type row struct {
		key   string
		units []*unit
	}
	byKey := map[string]*row{}
	var order []*row
	for _, u := range units {
		k := u.identity
		// A split name keeps out of the row its identity was merged into,
		// unless the user merged it again after splitting it off (then
		// SplitOff is false and u.split was never set).
		if t := st.Final(k); t != k && !u.split && placeOf(k) != sorting.Conferences && placeOf(t) != sorting.Conferences {
			k = t
		}
		rw := byKey[k]
		if rw == nil {
			rw = &row{key: k}
			byKey[k] = rw
			order = append(order, rw)
		}
		rw.units = append(rw.units, u)
	}

	ak := key(avatar)
	var out []Person
	var confs []*Person
	for _, rw := range order {
		p := Person{Key: rw.key, Place: placeOf(rw.key), Avatars: []string{}, Raw: []string{}, Members: Pick{}}
		head := heads[rw.key]
		if head == nil {
			head = rw.units[0]
		}
		p.Type = head.who.Type
		p.Auto, p.By = head.auto, head.placeBy
		if groupy[rw.key] && head.auto != sorting.Conferences {
			if head.auto != sorting.Groups {
				p.By = groupyBy[rw.key]
			}
			p.Auto = sorting.Groups
		}
		_, p.Chosen = st.Place[rw.key]
		if p.Auto == sorting.System && sorting.IsNoticeRule(p.By) {
			// Its main chat holds only notices, but a person wrote in
			// another one of its chats: the row belongs in Friends.
			for _, u := range rw.units {
				if u.talked {
					p.Auto, p.By = sorting.Friends, u.placeBy
					if !p.Chosen {
						p.Place = sorting.Friends
					}
					break
				}
			}
		}
		p.Name = head.clean
		if head.identity != rw.key {
			p.Name = or(st.MergeName[rw.key], head.clean)
		}
		if n, ok := st.Names[rw.key]; ok {
			p.Name, p.Renamed = n, true
		}
		joined := map[string]bool{}
		var confChats []int64
		names := map[string]*LogName{}
		var nameOrder []string
		for _, u := range rw.units {
			p.Members = append(p.Members, u.who)
			p.Raw = append(p.Raw, u.raw)
			if u.identity != rw.key && !joined[u.identity] {
				joined[u.identity] = true
				p.Merged = append(p.Merged, Joined{Key: u.identity, Name: heads[u.identity].clean})
			} else if u.identity == rw.key && u != head {
				p.Copies++
			}
			for _, c := range u.chats {
				if avatar != "" && c.avatarKey != ak || c.lines == 0 || hidden[c.avatarKey] {
					continue
				}
				if !containsKey(p.Avatars, c.avatarKey) {
					p.Avatars = append(p.Avatars, c.avatar)
				}
				p.Lines += c.lines
				if c.last > p.Last {
					p.Last = c.last
				}
				if c.first != "" && (p.First == "" || c.first < p.First) {
					p.First = c.first
				}
				confChats = append(confChats, c.id)
				n := names[u.nameKey]
				if n == nil {
					n = &LogName{Name: u.raw, Key: u.nameKey}
					if u.who.Avatar != "" {
						n.Name = u.clean // the log's own name is the same for every avatar
					}
					names[u.nameKey] = n
					nameOrder = append(nameOrder, u.nameKey)
				}
				if reason, learnt := reasonFor(u, head, rw.key, st); n.Reason == "" || reason == ReasonMain {
					n.Reason, n.Learnt, n.Rule = reason, learnt, ""
					if reason == ReasonRule {
						n.Rule, n.RuleN = u.joinBy, ruleN[u.joinBy]
					}
				}
				n.Lines += c.lines
				if c.last > n.Last {
					n.Last = c.last
				}
				if c.first != "" && (n.First == "" || c.first < n.First) {
					n.First = c.first
				}
			}
		}
		p.Names = []LogName{}
		for _, k := range nameOrder {
			n := names[k]
			n.First, n.Last = dayOf(n.First), dayOf(n.Last)
			n.Split = n.Reason != ReasonMain && k != rw.key && p.Place != sorting.Conferences && len(nameOrder) > 1
			p.Names = append(p.Names, *n)
		}
		// The main name first, then the most lines.
		sort.SliceStable(p.Names, func(i, j int) bool {
			a, b := p.Names[i], p.Names[j]
			if (a.Reason == ReasonMain) != (b.Reason == ReasonMain) {
				return a.Reason == ReasonMain
			}
			return a.Lines > b.Lines
		})
		if p.Lines == 0 {
			continue
		}
		sort.Strings(p.Avatars)
		p.Last = dayOf(p.Last)
		p.First = dayOf(p.First)
		p.Fold = textnorm.Fold(p.Name)
		if (p.Place == sorting.Friends || p.Place == sorting.Hidden) && head.identity == rw.key && head.who.Type == "im" && head.auto == sorting.Friends &&
			!head.split && !head.given && !p.Renamed {
			if n := shown(head.nameKey, head.stem); n.Name != "" {
				p.Display, p.User, p.Fold = n.Name, n.User, titleFold(n.Name)
			}
			p.Plain = textnorm.Spelling(or(p.Display, p.Name))
			p.NoPlain = p.Place == sorting.Friends && !textnorm.Typable(or(p.Display, p.Name))
		}
		if p.Place == sorting.Conferences {
			if err := ix.confPeople(&p, confChats); err != nil {
				return nil, err
			}
		}
		out = append(out, p)
	}
	for i := range out {
		if out[i].Place == sorting.Conferences {
			confs = append(confs, &out[i])
		}
	}
	tellApart(confs)
	for i := range out {
		if out[i].Place == sorting.Friends {
			out[i].FirstName = FirstName(out[i].Name)
			out[i].Nicknames, out[i].NoFirst = RowNicknames(out[i], st)
			if out[i].NoPlain {
				if j := slices.IndexFunc(out[i].Nicknames, textnorm.Typable); j >= 0 {
					out[i].Plain, out[i].NoPlain = out[i].Nicknames[j], false
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Place == sorting.Conferences && b.Place == sorting.Conferences {
			// Newest first: conference names are nearly all alike, and the
			// date is what people remember.
			if a.Last != b.Last {
				return a.Last > b.Last
			}
			return a.Key < b.Key
		}
		if a.Fold != b.Fold {
			return a.Fold < b.Fold
		}
		return a.Key < b.Key
	})
	return out, nil
}

// PersonKey is a person's row key with dots read as spaces (see
// sorting.PersonKey).
func PersonKey(k string) string { return sorting.PersonKey(k) }

// officialIM is how the official Second Life viewer names an IM log:
// the legacy name in lower case with an underscore, "marlow_finch".
var officialIM = regexp.MustCompile(`^[a-z0-9]+_[a-z0-9]+$`)

// OfficialName is the name a row shows for an IM log the official Second
// Life viewer named "marlow_finch": "Marlow Finch" (v0.22.5). Any other
// name is returned as it is. Display only: the log's name in the archive,
// its key and its lines' fingerprints are unchanged.
func OfficialName(name string) string {
	if !officialIM.MatchString(name) {
		return name
	}
	parts := strings.Split(name, "_")
	for i, w := range parts {
		parts[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(parts, " ")
}

// joinUserNames joins the people whose row names are the same once dots
// are read as spaces (with case and accents already folded): one log
// named "marlow.finch" and another "Marlow Finch" are one person, so this
// is done without asking (v0.11.2). Only IMs in Friends are joined, never
// a name with the word "resident" in it (those are only suggested, see
// sorting.Suggest), and never a conference or group.
//
// The row keeps the key that already has a decision of the user's (a
// move, a name, or a merge into or out of it), so no decision is lost;
// with none, the spaced (legacy) name's key, then the smaller key.
func joinUserNames(units []*unit, st sorting.State) {
	byPerson := map[string][]string{}
	for _, u := range units {
		if !joinable(u) {
			continue
		}
		pk := PersonKey(u.identity)
		if !containsString(byPerson[pk], u.identity) {
			byPerson[pk] = append(byPerson[pk], u.identity)
		}
	}
	decided := st.Decided
	headOf := map[string]string{}
	for _, ids := range byPerson {
		if len(ids) < 2 {
			continue
		}
		sort.Slice(ids, func(i, j int) bool {
			a, b := ids[i], ids[j]
			if decided(a) != decided(b) {
				return decided(a)
			}
			if sa, sb := !strings.ContainsAny(a, "._"), !strings.ContainsAny(b, "._"); sa != sb {
				return sa
			}
			return a < b
		})
		for _, id := range ids[1:] {
			headOf[id] = ids[0]
		}
	}
	for _, u := range units {
		if h, ok := headOf[u.identity]; ok && joinable(u) {
			u.identity, u.named = h, true
		}
	}
}

// tailRules are the IDs of the tail rules that fitted a chat's name, and
// whether one of them is the user's own.
func tailRules(e sorting.Engine, res sorting.Result) ([]string, bool) {
	var ids []string
	learnt := false
	for _, id := range res.Fired {
		for _, r := range e.Rules() {
			if r.ID == id && (r.Do == sorting.DoStripTail || r.Do == sorting.DoStripAll) {
				ids = append(ids, id)
				learnt = learnt || r.Source == sorting.User
			}
		}
	}
	return ids, learnt
}

// reasonFor says why unit u is in the row with key row and main unit head.
func reasonFor(u, head *unit, row string, st sorting.State) (string, bool) {
	switch {
	case u == head:
		return ReasonMain, false
	case u.identity != row:
		// Joined by a merge of the user's: from a row's menu, or a Yes.
		if m, ok := st.Current(sorting.KindMerge, u.identity); ok && m.Via == "suggestion" {
			return ReasonAnswered, false
		}
		return ReasonMerged, false
	}
	if u.joinBy != "" {
		return ReasonRule, false
	}
	copied := false
	for _, id := range u.tails {
		if id != "group-token" {
			copied = true
		}
	}
	switch {
	case copied:
		return ReasonCopy, u.learnt
	case u.named:
		return ReasonNames, false
	}
	return ReasonSame, false
}

func joinable(u *unit) bool {
	if u.split {
		return false
	}
	// A person's second log can hold only notices, so a private chat the
	// notice rules put in System is joined like one in Friends (v0.99.7).
	if u.who.Type != "im" || u.auto != sorting.Friends && !sorting.IsNoticeRule(u.placeBy) || u.groupy {
		return false
	}
	for _, w := range strings.Fields(PersonKey(u.identity)) {
		if w == "resident" {
			return false
		}
	}
	return true
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// tellApart adds a short piece of the hash to conferences that would
// otherwise show the same people on the same day.
func tellApart(confs []*Person) {
	seen := map[string]int{}
	label := func(p *Person) string {
		return strings.Join(p.People, ",") + "\n" + p.Last
	}
	for _, p := range confs {
		if !p.Renamed {
			seen[label(p)]++
		}
	}
	for _, p := range confs {
		if !p.Renamed && seen[label(p)] > 1 && len(p.Raw) > 0 {
			p.Tail = sorting.HashTail(p.Raw[0])
		}
	}
}

func containsKey(names []string, k string) bool {
	for _, n := range names {
		if key(n) == k {
			return true
		}
	}
	return false
}

// speakerCount is how many lines one speaker has in one chat.
type speakerCount struct {
	name  string
	lines int
}

// confPeople fills in who spoke in a conference row, by first name, most
// lines first. The avatar's own lines are left out: the row is about the
// others. Nothing worked out here is stored anywhere but in memory.
func (ix *Index) confPeople(p *Person, chats []int64) error {
	spk, err := ix.confSpeakers()
	if err != nil {
		return err
	}
	var self []Self
	for _, a := range p.Avatars {
		self = append(self, ix.Self(a))
	}
	count := map[string]int{}
	for _, id := range chats {
		for _, s := range spk[id] {
			if sorting.Loose(s.name) == "" || slices.ContainsFunc(self, func(a Self) bool { return a.Is(s.name) }) {
				continue
			}
			first := strings.Fields(s.name)[0]
			count[first] += s.lines
		}
	}
	names := make([]string, 0, len(count))
	for n := range count {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if count[names[i]] != count[names[j]] {
			return count[names[i]] > count[names[j]]
		}
		return names[i] < names[j]
	})
	if len(names) > 3 {
		p.More = len(names) - 3
		names = names[:3]
	}
	p.People = names
	return nil
}

// isSelf reports whether a speaker's name (in Loose form) holds one of the
// avatar folder names, as "Wren Ashdown (wren.ashdown)" does.
func isSelf(l string, self map[string]bool) bool {
	for a := range self {
		if len(a) >= 3 && strings.Contains(l, a) {
			return true
		}
	}
	return false
}

// confSpeakers counts lines per speaker for every conference-shaped chat,
// once per change of the index, like chatTotals. Conferences are short,
// so this reads few lines.
func (ix *Index) confSpeakers() (map[int64][]speakerCount, error) {
	ix.statsMu.Lock()
	if ix.confSpk != nil && ix.confGen == ix.gen {
		m := ix.confSpk
		ix.statsMu.Unlock()
		return m, nil
	}
	gen := ix.gen
	ix.statsMu.Unlock()
	totals, err := ix.chatTotals()
	if err != nil {
		return nil, err
	}
	ix.statsMu.Lock()
	if ix.confSpk != nil && ix.confGen == gen { // came with the totals
		m := ix.confSpk
		ix.statsMu.Unlock()
		return m, nil
	}
	ix.statsMu.Unlock()
	m := map[int64][]speakerCount{}
	for _, c := range totals {
		if sorting.AutoPlace(c.typ, c.name) != sorting.Conferences {
			continue
		}
		rows, err := ix.db.Query(`SELECT s.name, COUNT(*) FROM lines l JOIN speakers s ON s.id = l.speaker
			WHERE l.conv = (SELECT conv FROM chats WHERE id = ?) AND l.chat = ? GROUP BY s.name`, c.id, c.id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var sc speakerCount
			if err := rows.Scan(&sc.name, &sc.lines); err != nil {
				rows.Close()
				return nil, err
			}
			if strings.TrimSpace(sc.name) != "" {
				m[c.id] = append(m[c.id], sc)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	ix.statsMu.Lock()
	ix.confSpk, ix.confGen = m, gen
	ix.statsMu.Unlock()
	return m, nil
}

// dayOf turns a sortkey into the day it names: "" for lines with no date.
func dayOf(sortkey string) string {
	d, _, _ := strings.Cut(sortkey, " ")
	if strings.HasPrefix(d, "0000") {
		return ""
	}
	return d
}

// chatTotals gives the line counts per chat row, from the counts kept in
// the index (see counts.go). A conversation is one avatar and chat key, so in
// the rare case that one holds chats of two types (an IM and a group with
// the same name) its lines are counted per chat. The result is kept until
// the index changes, and recounted at most once a second while it does,
// like Stats.
func (ix *Index) chatTotals() ([]chatTotal, error) {
	ix.statsMu.Lock()
	if ix.totals != nil && (ix.totalsGen == ix.gen || ix.totalsGen >= ix.settledGen && time.Since(ix.totalsAt) < statsEvery) {
		t := ix.totals
		ix.statsMu.Unlock()
		return t, nil
	}
	gen := ix.gen
	ix.statsMu.Unlock()
	if c, ok, err := ix.loadCounts(); err != nil {
		return nil, err
	} else if ok {
		t := c.totals()
		ix.statsMu.Lock()
		ix.totals, ix.totalsAt, ix.totalsGen = t, time.Now(), gen
		ix.confSpk, ix.confGen = c.conf, gen
		ix.statsMu.Unlock()
		return t, nil
	}
	return ix.countTotals(gen)
}

// countTotals is chatTotals counted from every line, for an index whose
// counts were never written down (see counts.go). Counting walks the
// conversation index (conv, sortkey), which holds everything needed, so it
// never reads the lines table itself.
func (ix *Index) countTotals(gen int64) ([]chatTotal, error) {
	rows, err := ix.db.Query(`SELECT id, avatar, avatar_key, name, type, chat_key, conv FROM chats ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var chats []chatTotal
	convOf := map[int64]int64{}    // chat id -> conv
	typesIn := map[int64][]int64{} // conv -> chat ids
	mixed := map[int64]bool{}      // convs holding more than one chat type
	typeOf := map[int64]string{}
	for rows.Next() {
		var c chatTotal
		var conv int64
		if err := rows.Scan(&c.id, &c.avatar, &c.avatarKey, &c.name, &c.typ, &c.key, &conv); err != nil {
			rows.Close()
			return nil, err
		}
		for _, other := range typesIn[conv] {
			if typeOf[other] != c.typ {
				mixed[conv] = true
			}
		}
		convOf[c.id], typeOf[c.id] = conv, c.typ
		typesIn[conv] = append(typesIn[conv], c.id)
		chats = append(chats, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	type total struct {
		lines       int
		first, last string
	}
	// Lines with no known date sort first with a "0000" sortkey, so the
	// oldest date only counts sortkeys from year 1 on.
	perConv := map[int64]total{}
	rows, err = ix.db.Query(`SELECT conv, COUNT(*), MIN(CASE WHEN sortkey >= '0001' THEN sortkey END), MAX(sortkey) FROM lines INDEXED BY lines_conversation GROUP BY conv`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var conv int64
		var t total
		var first sql.NullString
		if err := rows.Scan(&conv, &t.lines, &first, &t.last); err != nil {
			rows.Close()
			return nil, err
		}
		t.first = first.String
		perConv[conv] = t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	perChat := map[int64]total{}
	for conv := range mixed {
		rows, err := ix.db.Query(`SELECT chat, COUNT(*), MIN(CASE WHEN sortkey >= '0001' THEN sortkey END), MAX(sortkey) FROM lines WHERE conv = ? GROUP BY chat`, conv)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var t total
			var first sql.NullString
			if err := rows.Scan(&id, &t.lines, &first, &t.last); err != nil {
				rows.Close()
				return nil, err
			}
			t.first = first.String
			perChat[id] = t
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	// Spellings of one conversation share its count, so it goes to the
	// first chat row of the conversation only (perChat aside).
	counted := map[int64]bool{}
	for i := range chats {
		c := &chats[i]
		conv := convOf[c.id]
		if mixed[conv] {
			t := perChat[c.id]
			c.lines, c.first, c.last = t.lines, t.first, t.last
			continue
		}
		if counted[conv] {
			continue
		}
		counted[conv] = true
		t := perConv[conv]
		c.lines, c.first, c.last = t.lines, t.first, t.last
	}

	if err := ix.fillHolds(chats, convOf); err != nil {
		return nil, err
	}

	ix.statsMu.Lock()
	ix.totals, ix.totalsAt, ix.totalsGen = chats, time.Now(), gen
	ix.statsMu.Unlock()
	return chats, nil
}

// whoScope is the SQL condition for lines in one row's chats, for one
// avatar or all. The conv test lets SQLite use the conversation index; the
// chat test keeps the chat type exact.
func whoScope(p Pick, avatar string) (string, []any) {
	var parts []string
	var args []any
	for _, w := range p {
		sub := "SELECT %s FROM chats WHERE type = ? AND chat_key = ?"
		a := []any{w.Type, w.Key}
		if avatar != "" {
			sub += " AND avatar_key = ?"
			a = append(a, key(avatar))
		}
		if w.Avatar != "" {
			sub += " AND avatar_key = ?"
			a = append(a, w.Avatar)
		}
		parts = append(parts, "(l.conv IN ("+strings.Replace(sub, "%s", "conv", 1)+") AND l.chat IN ("+strings.Replace(sub, "%s", "id", 1)+"))")
		args = append(append(args, a...), a...)
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

// hiddenScope is the SQL condition that leaves out the lines of the
// avatars turned off in Settings, Avatars (v0.21.0), or "" when none is.
func hiddenScope(hidden []string) (string, []any) {
	if len(hidden) == 0 {
		return "", nil
	}
	marks := make([]string, len(hidden))
	args := make([]any, len(hidden))
	for i, h := range hidden {
		marks[i], args[i] = "?", key(h)
	}
	return "l.chat NOT IN (SELECT id FROM chats WHERE avatar_key IN (" + strings.Join(marks, ", ") + "))", args
}

// withHidden adds hiddenScope to a condition.
func withHidden(cond string, args []any, hidden []string) (string, []any) {
	h, ha := hiddenScope(hidden)
	if h == "" {
		return cond, args
	}
	return "(" + cond + " AND " + h + ")", append(append([]any{}, args...), ha...)
}

// keySet is a set of avatars' keys.
func keySet(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[key(n)] = true
	}
	return out
}

// MaxPick caps how many chats one row may name in a request.
const MaxPick = 200

// checkPick refuses a pick the lists never give out.
func checkPick(p Pick) error {
	if len(p) == 0 {
		return &query.Error{Msg: "No chat picked."}
	}
	if len(p) > MaxPick {
		return &query.Error{Msg: "Too many chats picked at once."}
	}
	for _, w := range p {
		if !listTypes[w.Type] {
			return &query.Error{Msg: "Unknown chat type."}
		}
		if w.Key == "" {
			return &query.Error{Msg: "No chat picked."}
		}
	}
	return nil
}

// has reports whether a line belongs to one of the pick's chats.
func (p Pick) has(l Line) bool {
	k := key(l.Chat)
	for _, w := range p {
		if l.ChatType == w.Type && k == w.Key && (w.Avatar == "" || key(l.Avatar) == w.Avatar) {
			return true
		}
	}
	return false
}

// Month is one month of a conversation with its line count. "0000-00"
// holds the lines with no known date.
type Month struct {
	Month string `json:"month"`
	Lines int    `json:"lines"`
}

// Months lists the months of a conversation, oldest first, for "Jump to
// date". It reads only the conversation index.
//
// hidden are avatars turned off in Settings, Avatars (v0.21.0), left out.
func (ix *Index) Months(w Pick, avatar string, hidden []string) ([]Month, error) {
	if err := checkPick(w); err != nil {
		return nil, err
	}
	cond, args := whoScope(w, avatar)
	cond, args = withHidden(cond, args, hidden)
	rows, err := ix.db.Query(`SELECT substr(l.sortkey, 1, 7) AS m, COUNT(*) FROM lines l WHERE `+cond+` GROUP BY m ORDER BY m`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Month{}
	for rows.Next() {
		var m Month
		if err := rows.Scan(&m.Month, &m.Lines); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ConvPage is one piece of a conversation, in reading order (oldest first).
type ConvPage struct {
	Lines []Line `json:"lines"`
	Older bool   `json:"older"` // there are lines before the first
	Newer bool   `json:"newer"` // there are lines after the last
}

// MaxConvPage caps one piece of a conversation, so even a 100,000-line
// chat is only ever loaded a little at a time.
const MaxConvPage = 2000

// Conversation returns up to n lines of a person's or group's chat, never
// more than one month of it, so the view pages by month:
//
//   - from 0 and month "": the newest lines (the end of the newest month).
//   - from 0 and a month: the start of that month, or of the first month
//     after it that has lines ("Jump to date").
//   - from a line id: the lines just before it (newer false) or just after
//     it (newer true), up to the edge of the month they are in.
//
// With every avatar ("" avatar) the chats of all avatars with this person
// are woven together by time, except those of the avatars in hidden
// (turned off in Settings, Avatars; v0.21.0).
func (ix *Index) Conversation(w Pick, avatar, month string, from int64, newer bool, n int, hidden []string) (ConvPage, error) {
	if err := checkPick(w); err != nil {
		return ConvPage{}, err
	}
	n = min(max(n, 1), MaxConvPage)
	cond, args := whoScope(w, avatar)
	cond, args = withHidden(cond, args, hidden)
	base := `SELECT ` + lineCols + ` FROM ` + lineFrom + ` WHERE ` + cond
	var q string
	var qargs []any
	desc := false
	switch {
	case from != 0:
		edge, err := ix.Get(from)
		if err != nil {
			return ConvPage{}, err
		}
		if newer {
			q = base + ` AND l.sortkey >= ? AND (l.sortkey, f.name, l.line, l.id) > (?, ?, ?, ?) ORDER BY ` + convOrder + ` LIMIT ?`
		} else {
			q = base + ` AND l.sortkey <= ? AND (l.sortkey, f.name, l.line, l.id) < (?, ?, ?, ?) ORDER BY ` + convOrderDesc + ` LIMIT ?`
			desc = true
		}
		qargs = append(append([]any{}, args...), edge.sortkey, edge.sortkey, edge.File, edge.Line, edge.ID, n)
	case month != "":
		if !validMonth(month) {
			return ConvPage{}, &query.Error{Msg: "The month should look like 2026-11."}
		}
		q = base + ` AND l.sortkey >= ? ORDER BY ` + convOrder + ` LIMIT ?`
		qargs = append(append([]any{}, args...), month, n)
	default:
		q = base + ` ORDER BY ` + convOrderDesc + ` LIMIT ?`
		qargs = append(append([]any{}, args...), n)
		desc = true
	}
	rows, err := ix.db.Query(q, qargs...)
	if err != nil {
		return ConvPage{}, err
	}
	lines, err := scanLines(rows)
	if err != nil {
		return ConvPage{}, err
	}
	// Keep only the month of the first line found: the next request
	// carries on into the month beyond.
	if len(lines) > 0 {
		m := monthOf(lines[0].sortkey)
		for i, l := range lines {
			if monthOf(l.sortkey) != m {
				lines = lines[:i]
				break
			}
		}
	}
	if desc {
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
	}
	page := ConvPage{Lines: lines}
	if page.Lines == nil {
		page.Lines = []Line{}
	}
	if len(lines) > 0 {
		if page.Older, err = ix.beyond(cond, args, lines[0], false); err != nil {
			return ConvPage{}, err
		}
		if page.Newer, err = ix.beyond(cond, args, lines[len(lines)-1], true); err != nil {
			return ConvPage{}, err
		}
	}
	return page, nil
}

// beyond reports whether the conversation has a line after (or before) l.
func (ix *Index) beyond(cond string, args []any, l Line, after bool) (bool, error) {
	cmp, bound := "<", "<="
	if after {
		cmp, bound = ">", ">="
	}
	var one int
	err := ix.db.QueryRow(`SELECT 1 FROM `+lineFrom+` WHERE `+cond+` AND l.sortkey `+bound+` ? AND (l.sortkey, f.name, l.line, l.id) `+cmp+` (?, ?, ?, ?) LIMIT 1`,
		append(append([]any{}, args...), l.sortkey, l.sortkey, l.File, l.Line, l.ID)...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// monthOf is the month part of a sortkey: "2026-11", or "0000-00" for a
// line with no date.
func monthOf(sortkey string) string {
	if len(sortkey) < 7 {
		return sortkey
	}
	return sortkey[:7]
}

func validMonth(m string) bool {
	if len(m) != 7 || m[4] != '-' {
		return false
	}
	for i, r := range m {
		if i != 4 && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// NameForms are the spellings of a person's name looked for by
// "Everywhere", in folded form. A log file is named after the person's
// legacy name ("Marlow Finch") or user name ("marlow.finch"), and Firestorm
// writes either of those, or a display name with the user name in
// brackets, before each line, so both the spaced and the dotted forms are
// tried. A "Resident" last name is left out, as Second Life shows it.
func NameForms(chatKey string) []string {
	f := strings.TrimSpace(textnorm.Fold(chatKey))
	if base, ok := strings.CutSuffix(f, " resident"); ok && base != "" {
		f = base
	}
	forms := []string{f}
	for _, alt := range []string{strings.ReplaceAll(f, ".", " "), strings.ReplaceAll(f, " ", ".")} {
		if alt != "" && !containsString(forms, alt) {
			forms = append(forms, alt)
		}
	}
	return forms
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// pickForms are the name forms of every person in a row: a row can hold
// several spellings of one person (merged copies, or a user name and a
// legacy name merged by hand). Tails left by sync copies are taken off
// first, so "Ada Quill-2025-07 (conflicted)" is looked for as "ada quill".
func pickForms(p Pick) []string {
	plain := sorting.NewEngine(nil, nil)
	var forms []string
	for _, w := range p {
		c := plain.Apply(w.Type, w.Key).Clean
		for _, k := range []string{w.Key, c} {
			for _, f := range NameForms(k) {
				if f != "" && !containsString(forms, f) {
					forms = append(forms, f)
				}
			}
		}
	}
	return forms
}

// everywhereScope is "Everywhere" for a person: their chat, any line said
// by a speaker whose name holds one of their name forms (in groups, nearby
// chat or anywhere else), and any line whose text names them in full.
func everywhereScope(p Pick, avatar string) (string, []any) {
	chat, args := whoScope(p, avatar)
	forms := pickForms(p)
	var likes, words []string
	for _, f := range forms {
		likes = append(likes, `fold LIKE ? ESCAPE '\'`)
		args = append(args, likeContains(f))
	}
	parts := []string{chat, "l.speaker IN (SELECT id FROM speakers WHERE " + strings.Join(likes, " OR ") + ")"}
	for _, f := range forms {
		if len([]rune(f)) >= 3 { // the trigram index needs three characters
			words = append(words, ftsString(f))
		}
	}
	if len(words) > 0 {
		parts = append(parts, ftsMatch)
		args = append(args, strings.Join(words, " OR "))
	}
	if avatar != "" {
		// Lines from other avatars' chats stay out, as everywhere else.
		return "((" + strings.Join(parts, " OR ") + ") AND l.chat IN (SELECT id FROM chats WHERE avatar_key = ?))", append(args, key(avatar))
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

// Where says why an "Everywhere" result was found, for its label: "chat"
// for a line of the row's own chats, "said" for a line they said
// elsewhere, "mention" for a line that names them.
func Where(l Line, p Pick) string {
	if p.has(l) {
		return "chat"
	}
	sp := textnorm.Fold(l.Speaker)
	for _, f := range pickForms(p) {
		if strings.Contains(sp, f) {
			return "said"
		}
	}
	return "mention"
}

// ChatName is one chat of the lists with its lines in every avatar, for
// the Rules page's counts (v0.13.0).
type ChatName struct {
	Type  string
	Name  string // the first spelling, as in the log file's name
	Lines int
	Holds sorting.Holds // what its lines hold, for Engine.ApplyHolding
}

// ChatNames lists every chat the lists are made from, once each. hidden
// are the avatars turned off in Settings, as in Rules.
func (ix *Index) ChatNames(hidden []string) ([]ChatName, error) {
	totals, err := ix.chatTotals()
	if err != nil {
		return nil, err
	}
	holds := holdsOf(totals, keySet(hidden))
	at := map[Who]int{}
	var out []ChatName
	for _, c := range totals {
		if !listTypes[c.typ] {
			continue
		}
		w := Who{Type: c.typ, Key: c.key}
		i, ok := at[w]
		if !ok {
			i = len(out)
			at[w] = i
			out = append(out, ChatName{Type: c.typ, Name: c.name, Holds: holds[w]})
		}
		out[i].Lines += c.lines
	}
	return out, nil
}
