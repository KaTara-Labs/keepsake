package index

import (
	"context"
	"strings"
	"testing"

	"keepsake/internal/sorting"
)

// TestNearbyRows (v0.99.15): nearby chat is one row per avatar in a tab of
// its own, dated files and all, and a picked row reads and searches that
// avatar's lines only.
func TestNearbyRows(t *testing.T) {
	ix := buildPeople(t, map[string]string{
		"basil_moorcroft/chat-2026-11-13.txt": "[2026/11/13 09:00]  Marlow Finch: over on this side\n",
		"basil_moorcroft/chat-2026-11-14.txt": "[2026/11/14 09:00]  Juno Brightwell: Marlow Finch was here yesterday\n",
	})
	rows, err := ix.People(sorting.Nearby, "", plainRules)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(rows), "Basil Moorcroft's nearby chat, Ivy Quillon's nearby chat"; got != want {
		t.Fatalf("nearby: %s", got)
	}
	basil, ivy := rows[0], rows[1]
	if basil.Lines != 2 || ivy.Lines != 3 || len(basil.Avatars) != 1 || basil.Avatars[0] != "basil_moorcroft" {
		t.Errorf("basil %+v, ivy %+v", basil, ivy)
	}
	if one, _ := ix.People(sorting.Nearby, "ivy_quillon", plainRules); names(one) != ivy.Name {
		t.Errorf("one avatar: %s", names(one))
	}

	// The pick goes to the page and back.
	var back Pick
	for _, w := range basil.Members {
		back = append(back, ParseWho(w.Type+":"+w.Avatar+"/"+w.Key))
	}
	if len(back) != 1 || back[0] != basil.Members[0] {
		t.Errorf("pick %+v came back as %+v", basil.Members, back)
	}
	page, err := ix.Conversation(back, "", "", 0, false, 50, nil)
	if err != nil || len(page.Lines) != 2 {
		t.Errorf("basil's nearby chat: %d lines, %v", len(page.Lines), err)
	}
	// A name finds the lines that mention it; with from: also those said by
	// them.
	for _, c := range []struct {
		row  Person
		q    string
		want int
	}{{basil, "marlow", 1}, {ivy, "marlow", 1}, {basil, "marlow OR from:marlow", 2}, {ivy, "marlow OR from:marlow", 2}} {
		page, _, err := ix.Search(context.Background(), c.q, Filters{With: c.row.Members}, 0, 50)
		lines := page.Lines
		if err != nil || len(lines) != c.want {
			t.Errorf("%s: %d lines, %v", c.row.Name, len(lines), err)
		}
		for _, l := range lines {
			if l.Avatar != c.row.Avatars[0] || l.ChatType != "nearby" || !c.row.Members.has(l) {
				t.Errorf("%s: a line of %s, %s", c.row.Name, l.Avatar, l.ChatType)
			}
		}
	}
	// "nearby:nearby chat", as an older page sent it, is still every avatar's.
	if all, err := ix.Conversation(Pick{ParseWho("nearby:nearby chat")}, "", "", 0, false, 50, nil); err != nil || len(all.Lines) != 5 {
		t.Errorf("every avatar: %d lines, %v", len(all.Lines), err)
	}

	r := plainRules
	r.Label = func(string) string { return "Aurora account 2" }
	if named, _ := ix.People(sorting.Nearby, "ivy_quillon", r); names(named) != "Aurora account 2's nearby chat" {
		t.Errorf("with a label: %s", names(named))
	}
}

// TestNearbyKeepsOldChoices (v0.99.15): what the user decided about nearby
// chat when it was one row, and rules of their own, still win.
func TestNearbyKeepsOldChoices(t *testing.T) {
	ix := buildPeople(t, map[string]string{"basil_moorcroft/chat.txt": "[2026/11/13 09:00]  Marlow Finch: over here\n"})
	basil, ivy := nearbyRow("basil_moorcroft"), nearbyRow("ivy_quillon")
	in := func(e sorting.Engine, entries ...sorting.Entry) string {
		t.Helper()
		for i := range entries {
			entries[i].ID = i + 1
		}
		rows, err := ix.Rows("", Rules{Engine: e, State: sorting.Derive(entries)})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range rows {
			for _, w := range p.Members {
				if w.Type == "nearby" {
					out = append(out, p.Name+" in "+p.Place)
				}
			}
		}
		return strings.Join(out, ", ")
	}
	move := func(k, to string) sorting.Entry { return sorting.Entry{Kind: sorting.KindMove, Key: k, To: to} }
	merge := func(k, to string) sorting.Entry { return sorting.Entry{Kind: sorting.KindMerge, Key: k, To: to} }
	const b, i = "Basil Moorcroft's nearby chat in ", ", Ivy Quillon's nearby chat in "
	for _, c := range []struct {
		what    string
		entries []sorting.Entry
		want    string
	}{
		{"nothing", nil, b + "nearby" + i + "nearby"},
		{"moved", []sorting.Entry{move(NearbyKey, sorting.Groups)}, b + "groups" + i + "groups"},
		{"hidden", []sorting.Entry{{Kind: sorting.KindHide, Key: NearbyKey, To: sorting.Hidden}}, b + "hidden" + i + "hidden"},
		{"hidden, one back", []sorting.Entry{{Kind: sorting.KindHide, Key: NearbyKey, To: sorting.Hidden}, move(basil, sorting.Automatic)}, b + "nearby" + i + "hidden"},
		{"one moved", []sorting.Entry{move(ivy, sorting.Friends)}, b + "nearby" + i + "friends"},
		{"merged into a friend", []sorting.Entry{merge(NearbyKey, "dov ashcombe")}, "Dov Ashcombe in friends, Dov Ashcombe in friends"},
		{"merged, one taken out", []sorting.Entry{merge(NearbyKey, "dov ashcombe"), merge(ivy, "")}, "Dov Ashcombe in friends" + i + "nearby"},
		{"a friend merged into it", []sorting.Entry{merge("dov ashcombe", NearbyKey)}, "Nearby chat in nearby"},
		{"a friend merged into one", []sorting.Entry{merge("dov ashcombe", ivy)}, b + "nearby" + i + "nearby"},
	} {
		if got := in(plainRules.Engine, c.entries...); got != c.want {
			t.Errorf("%s: %s", c.what, got)
		}
	}

	user := sorting.Derive([]sorting.Entry{{ID: 1, Kind: sorting.KindRule, Key: "rule:1",
		Rule: &sorting.RuleSpec{Type: "nearby", Do: sorting.DoHide}}}).UserRules()
	if got := in(sorting.NewEngine(user, nil)); got != b+"hidden"+i+"hidden" {
		t.Errorf("a rule that hides nearby chat: %s", got)
	}
	// Turning off the rule that was for System before keeps it off.
	if got := in(plainRules.Engine.TurnOff(map[string]bool{"not-a-chat": true})); got != b+"friends"+i+"friends" {
		t.Errorf("the built-in rule off: %s", got)
	}
}
