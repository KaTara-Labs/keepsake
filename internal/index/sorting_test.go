package index

import (
	"strings"
	"testing"

	"keepsake/internal/sorting"
)

// sortingLogs are made-up logs of one avatar, "wren_tester", with names in
// the shapes found in real archives (see the v0.11.1 brief): copies with
// computer, date and conflicted tails, a group whose copies were read as
// IMs, an orphan pair with no plain row, a near miss that must not merge,
// decorated names, system notices and both conference shapes.
var sortingLogs = map[string]string{
	"wren_tester/Ada Quill.txt":                                    "[2026/11/01 10:00]  Ada Quill: one\n[2026/11/02 10:00]  Ada Quill: two\n[2026/11/03 10:00]  Ada Quill: three\n",
	"wren_tester/Ada Quill-Wren’s Laptop.txt":                      "[2026/10/01 10:00]  Ada Quill: copy one\n[2026/10/02 10:00]  Ada Quill: copy two\n",
	"wren_tester/Ada Quill-2025-07 (conflicted).txt":               "[2025/07/04 10:00]  Ada Quill: old copy\n",
	"wren_tester/Lantern Club (group) (group)-2026-01-Studio9.txt": "[2026/01/05 10:00]  Juno Brightwell: lantern copy\n[2026/01/06 10:00]  Juno Brightwell: lantern copy two\n",
	"wren_tester/Lantern Club (group).txt":                         "[2026/11/05 10:00]  Juno Brightwell: lantern\n[2026/11/06 10:00]  Juno Brightwell: lantern two\n",
	"wren_tester/Moth Guild - VIP (group).txt":                     "[2026/11/07 10:00]  Juno Brightwell: vip\n",
	"wren_tester/Orphan Vale-Studio9.txt":                          "[2026/09/01 10:00]  Orphan Vale: from one computer\n",
	"wren_tester/Orphan Vale-Wren's Laptop.txt":                    "[2026/09/02 10:00]  Orphan Vale: from another\n",
	"wren_tester/Near Miss.txt":                                    "[2026/08/01 10:00]  Near Miss: me\n",
	"wren_tester/Near Miss-Unknownbox.txt":                         "[2026/08/02 10:00]  Near Miss: not merged\n",
	"wren_tester/___Wren___.txt":                                   "[2026/08/03 10:00]  ___Wren___: decorated person\n",
	"wren_tester/(___)_(___).txt":                                  "[2026/08/04 10:00]  (___)_(___): a notice\n",
	"wren_tester/Q123Z.txt":                                        "[2026/08/05 10:00]  Q123Z: code\n",
	"wren_tester/Bram Oakes Conference hash02ada434-79f3-4c11-9e2a-0000000000aa.txt": "" +
		"[2026/11/20 10:00]  Bram Oakes: hi all\n[2026/11/20 10:01]  Juno Brightwell: hey\n[2026/11/20 10:02]  Wren Tester: hello\n",
	"wren_tester/Bram Oakes Conference hash9f00e1aa-79f3-4c11-9e2a-0000000000bb.txt": "" +
		"[2026/11/20 11:00]  Bram Oakes: again\n[2026/11/20 11:01]  Juno Brightwell: hey again\n",
	"wren_tester/Fern-Moss chat hash1a2b3c4d-0000-4000-8000-0000000000cc.txt": "[2026/10/15 10:00]  Fern Moss: shop chat\n",
}

var testComputerNames = []string{"Wren’s Laptop", "Studio9"}

func rowsOf(t *testing.T, ix *Index, list string, r Rules) []Person {
	t.Helper()
	ps, err := ix.People(list, "wren_tester", r)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func rowNamed(ps []Person, name string) (Person, bool) {
	for _, p := range ps {
		if p.Name == name {
			return p, true
		}
	}
	return Person{}, false
}

func TestSortingRows(t *testing.T) {
	ix := buildPeople(t, sortingLogs)
	r := Rules{Engine: sorting.NewEngine(nil, testComputerNames)}

	friends := rowsOf(t, ix, "friends", r)
	if got, want := names(friends), "___Wren___, Ada Quill, Near Miss, Near Miss-Unknownbox, Orphan Vale"; got != want {
		t.Errorf("friends:\n got %s\nwant %s", got, want)
	}
	ada, _ := rowNamed(friends, "Ada Quill")
	if ada.Lines != 6 || ada.Copies != 2 || len(ada.Raw) != 3 || len(ada.Members) != 3 || ada.Last != "2026-11-03" {
		t.Errorf("Ada's copies were not joined: %+v", ada)
	}
	if orphan, _ := rowNamed(friends, "Orphan Vale"); orphan.Lines != 2 || len(orphan.Raw) != 2 {
		t.Errorf("orphan pair: %+v", orphan)
	}

	groups := rowsOf(t, ix, "groups", r)
	if got, want := names(groups), "Lantern Club, Moth Guild - VIP"; got != want {
		t.Errorf("groups: %s", got)
	}
	if lantern, _ := rowNamed(groups, "Lantern Club"); lantern.Lines != 4 || lantern.Auto != sorting.Groups {
		t.Errorf("lantern: %+v", lantern)
	}

	confs := rowsOf(t, ix, "conferences", r)
	if len(confs) != 3 {
		t.Fatalf("conferences: %s", names(confs))
	}
	// Newest first; never joined; who was there, without the avatar itself.
	if confs[0].Last != "2026-11-20" || confs[2].Last != "2026-10-15" {
		t.Errorf("order: %s %s %s", confs[0].Last, confs[1].Last, confs[2].Last)
	}
	if got := strings.Join(confs[0].People, ","); got != "Bram,Juno" {
		t.Errorf("people: %s", got)
	}
	if confs[0].Tail == "" || confs[1].Tail == "" || confs[0].Tail == confs[1].Tail || confs[2].Tail != "" {
		t.Errorf("tails: %q %q %q", confs[0].Tail, confs[1].Tail, confs[2].Tail)
	}

	system := rowsOf(t, ix, "system", r)
	if got, want := names(system), "(___)_(___), Q123Z"; got != want {
		t.Errorf("system: %s", got)
	}
	if hidden := rowsOf(t, ix, "hidden", r); len(hidden) != 0 {
		t.Errorf("hidden by Keepsake itself: %s", names(hidden))
	}

	// Without the computer names, copies with computer tails are left
	// apart, never guessed.
	plain := rowsOf(t, ix, "friends", plainRules)
	if _, ok := rowNamed(plain, "Ada Quill-Wren’s Laptop"); !ok {
		t.Errorf("a computer tail was stripped without knowing the computer: %s", names(plain))
	}
}

func TestSortingDecisions(t *testing.T) {
	ix := buildPeople(t, sortingLogs)
	e := sorting.NewEngine(nil, testComputerNames)
	conf := rowsOf(t, ix, "conferences", Rules{Engine: e})[2]
	st := sorting.Derive([]sorting.Entry{
		{ID: 1, Kind: sorting.KindMove, Key: "ada quill", To: sorting.Groups},
		{ID: 2, Kind: sorting.KindMerge, Key: "near miss-unknownbox", To: "near miss", ToName: "Near Miss"},
		{ID: 3, Kind: sorting.KindHide, Key: "orphan vale", To: sorting.Hidden},
		{ID: 4, Kind: sorting.KindRename, Key: conf.Key, To: "Market day"},
		// Merges with conferences are refused even if the file says so.
		{ID: 5, Kind: sorting.KindMerge, Key: "___wren___", To: conf.Key},
		{ID: 6, Kind: sorting.KindMove, Key: "q123z", To: sorting.Friends},
	})
	r := Rules{Engine: e, State: st}

	groups := rowsOf(t, ix, "groups", r)
	if ada, ok := rowNamed(groups, "Ada Quill"); !ok || !ada.Chosen || ada.Auto != sorting.Friends {
		t.Errorf("move to Groups: %s / %+v", names(groups), ada)
	}
	friends := rowsOf(t, ix, "friends", r)
	if got, want := names(friends), "___Wren___, Near Miss, Q123Z"; got != want {
		t.Errorf("friends after decisions: %s", got)
	}
	nm, _ := rowNamed(friends, "Near Miss")
	if nm.Lines != 2 || len(nm.Merged) != 1 || nm.Merged[0].Key != "near miss-unknownbox" {
		t.Errorf("manual merge: %+v", nm)
	}
	if _, ok := rowNamed(rowsOf(t, ix, "hidden", r), "Orphan Vale"); !ok {
		t.Error("hide")
	}
	confs := rowsOf(t, ix, "conferences", r)
	if _, ok := rowNamed(confs, "Market day"); !ok || len(confs) != 3 {
		t.Errorf("rename: %s", names(confs))
	}

	// A merged row's conversation weaves both chats by date, each line
	// keeping the chat it came from.
	page, err := ix.Conversation(nm.Members, "", "2026-08", 0, false, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	var chats []string
	for _, l := range page.Lines {
		chats = append(chats, l.Chat)
	}
	if got := strings.Join(chats, "|"); got != "Near Miss|Near Miss-Unknownbox" {
		t.Errorf("merged conversation: %s", got)
	}
	// Everywhere for a merged row and labels.
	res, _, err := ix.Search(t.Context(), "", Filters{With: nm.Members}, 0, 50)
	if err != nil || len(res.Lines) != 2 {
		t.Fatalf("our chat: %d %v", len(res.Lines), err)
	}
	for _, l := range res.Lines {
		if Where(l, nm.Members) != "chat" {
			t.Errorf("where: %s", Where(l, nm.Members))
		}
	}
}

// TestUserNameJoinsLegacyName (v0.11.2): a log named by user name and one
// named by legacy name are one row without asking; "Resident" forms are
// left apart (they are only suggested); a decision saved on either key is
// kept.
func TestUserNameJoinsLegacyName(t *testing.T) {
	logs := map[string]string{
		"wren_tester/marlow.finch.txt": "[2026/04/01 10:00]  Marlow Finch: dotted\n",
		"wren_tester/Marlow Finch.txt": "[2026/04/02 10:00]  Marlow Finch: spaced\n",
		"wren_tester/Ivo.txt":          "[2026/05/01 10:00]  Ivo: hi\n",
		"wren_tester/ivo.resident.txt": "[2026/05/02 10:00]  Ivo: hi again\n",
	}
	ix := buildPeople(t, logs)
	friends := rowsOf(t, ix, "friends", plainRules)
	m, ok := rowNamed(friends, "Marlow Finch")
	if !ok || m.Lines != 2 || len(m.Raw) != 2 || m.Copies != 1 || m.Key != "marlow finch" {
		t.Errorf("not joined: %+v", m)
	}
	if _, ok := rowNamed(friends, "marlow.finch"); ok {
		t.Error("the dotted row is still there")
	}
	if _, ok := rowNamed(friends, "ivo.resident"); !ok {
		t.Error("a Resident form was joined without asking")
	}
	// A move saved on the dotted key keeps that key as the row's.
	st := sorting.Derive([]sorting.Entry{{ID: 1, Kind: sorting.KindMove, Key: "marlow.finch", To: sorting.Groups}})
	g, ok := rowNamed(rowsOf(t, ix, "groups", Rules{Engine: plainRules.Engine, State: st}), "marlow.finch")
	if !ok || g.Lines != 2 || !g.Chosen {
		t.Errorf("decision on the dotted key: %+v", g)
	}
}

// TestOfficialViewerIMName (v0.22.5): the official Second Life viewer
// names an IM log "marlow_finch.txt". Alone it shows as "Marlow Finch";
// beside Firestorm's "Marlow Finch.txt" the two are one row, without
// asking. Other underscores are kept apart ("__Wren__" and "Wren"), and
// the log's own name is still listed under the row.
func TestOfficialViewerIMName(t *testing.T) {
	logs := map[string]string{
		"wren_tester/marlow_finch.txt":    "[2026/12/01  2:18 PM]  Marlow Finch: official\r\n",
		"wren_tester/Marlow Finch.txt":    "[2026/12/02 10:00]  Marlow Finch: firestorm\n",
		"wren_tester/juno_brightwell.txt": "[2026/12/03  9:05 AM]  Juno Brightwell: alone\r\n",
		"wren_tester/__Wren__.txt":        "[2026/12/04 10:00]  __Wren__: hi\n",
		"wren_tester/Wren.txt":            "[2026/12/04 11:00]  Wren: hi\n",
	}
	ix := buildPeople(t, logs)
	friends := rowsOf(t, ix, "friends", plainRules)
	m, ok := rowNamed(friends, "Marlow Finch")
	if !ok || m.Lines != 2 || len(m.Raw) != 2 || m.Key != "marlow finch" {
		t.Errorf("not joined: %+v", m)
	}
	if !containsString(m.Raw, "marlow_finch") {
		t.Errorf("the log's own name is not kept under the row: %v", m.Raw)
	}
	if _, ok := rowNamed(friends, "marlow_finch"); ok {
		t.Error("the underscore row is still there")
	}
	j, ok := rowNamed(friends, "Juno Brightwell")
	if !ok || j.Lines != 1 || j.FirstName != "Juno" {
		t.Errorf("alone: %+v", j)
	}
	if _, ok := rowNamed(friends, "__Wren__"); !ok {
		t.Error("__Wren__ was joined with Wren")
	}
	for in, want := range map[string]string{"marlow_finch": "Marlow Finch", "Marlow Finch": "Marlow Finch", "__wren__": "__wren__", "a_b_c": "a_b_c", "Marlow_Finch": "Marlow_Finch"} {
		if got := OfficialName(in); got != want {
			t.Errorf("OfficialName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"marlow_finch": "marlow finch", "marlow.finch": "marlow finch", "__wren__": "__wren__", "a_b_c": "a b c"} {
		if got := PersonKey(in); got != want {
			t.Errorf("PersonKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestConversationListNeverListed answers the v0.11.1 Windows test's
// question (3 hidden rows where 4 were expected): Firestorm's
// conversation.log is not read since v0.5.1, and lines older versions
// archived from it are kept in the archive but never indexed, so
// "Conversation list" is in no tab, Hidden included. A
// symbol-only name and a code-like name nobody ever answered are in System.
func TestConversationListNeverListed(t *testing.T) {
	logs := map[string]string{
		"wren_tester/chat.txt":          "[2026/11/01 10:00]  Juno Brightwell: nearby hello\n",
		"wren_tester/conversation.log":  "[2026/11/01 10:00]  Juno Brightwell\n",
		"wren_tester/(___)_(___).txt":   "[2026/08/04 10:00]  (___)_(___): a notice\n",
		"wren_tester/R456T-2025-06.txt": "[2025/06/05 10:00]  R456T: code\n",
	}
	ix := buildPeople(t, logs)
	var types []string
	for _, p := range rowsOf(t, ix, "system", plainRules) {
		if p.Name == "Conversation list" {
			t.Error("the conversation list reached the lists")
		}
		types = append(types, p.Name+"/"+p.Type)
	}
	if got, want := strings.Join(types, ", "), "(___)_(___)/im, R456T/im"; got != want {
		t.Errorf("system: %s", got)
	}
}
