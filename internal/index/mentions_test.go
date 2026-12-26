package index

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

func TestFirstName(t *testing.T) {
	for in, want := range map[string]string{
		"Marlow Finch":      "Marlow",
		"marlow.finch":      "marlow",
		"Mira Resident":     "Mira",
		"__Moonpetal__":     "Moonpetal",
		"Élise Thorne":      "Élise",
		"Al Brightwell":     "", // shorter than three letters
		"jo.vance":          "",
		"___ ___":           "",
		"Lia-Rose Holloway": "Lia-Rose",
	} {
		if got := FirstName(in); got != want {
			t.Errorf("FirstName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHasWord(t *testing.T) {
	for _, c := range []struct {
		text, word string
		want       bool
	}{
		{"is Mira coming?", "mira", true},
		{"MIRA!", "mira", true},
		{"Mira's hat", "mira", true},
		{"Mira’s hat", "mira", true},
		{"(mira)", "mira", true},
		{"ask mìra", "mira", true},
		{"a Miracle", "mira", false},
		{"Samira said", "mira", false},
		{"mira2 is a bot", "mira", false},
		{"amira mira", "mira", true}, // the second one counts
		{"miracle mira", "mira", true},
		{"hello mari bear!", "mari bear", true},
		{"hello mari bearing", "mari bear", false},
		{"", "mira", false},
	} {
		if got := HasWord(c.text, c.word); got != c.want {
			t.Errorf("HasWord(%q, %q) = %v", c.text, c.word, got)
		}
	}
}

// mentionLogs: Marlow Finch's friends call him "Marlow" and "Lowie" in
// group and nearby chat; a "Marlowe" and a "Marlowski" must not count.
var mentionLogs = map[string]string{
	"ivy_quillon/Bay Watchers (group).txt": "" +
		"[2026/11/13 12:00]  Juno Brightwell: Marlow said he would bring snacks\n" +
		"[2026/11/13 12:01]  Juno Brightwell: MARLOW's snacks were great\n" +
		"[2026/11/13 12:02]  Juno Brightwell: Marlowe is a different person\n" +
		"[2026/11/13 12:03]  Juno Brightwell: ask Lowie about the boat\n" +
		"[2026/11/13 12:04]  Juno Brightwell: Lowie and Marlow are one and the same\n" +
		"[2026/11/13 12:05]  Juno Brightwell: Marlowski won the race\n",
	"ivy_quillon/Dov Ashcombe.txt": "[2026/11/03 10:00]  Dov Ashcombe: hi there\n" +
		"[2026/11/14 10:00]  Dov Ashcombe: Marlow Finch owes me a camera\n",
}

func TestMentionGroups(t *testing.T) {
	ix := buildPeople(t, mentionLogs)
	rows, err := ix.Rows("", plainRules)
	if err != nil {
		t.Fatal(err)
	}
	var marlow, club Person
	for _, p := range rows {
		switch p.Name {
		case "Marlow Finch":
			marlow = p
		case "Harbour Club":
			club = p
		}
	}
	if marlow.FirstName != "Marlow" || club.FirstName != "" {
		t.Fatalf("first names: %q %q", marlow.FirstName, club.FirstName)
	}
	count := func(f Filters) []Line {
		t.Helper()
		page, _, err := ix.Search(context.Background(), "", f, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		c, err := ix.Count(context.Background(), "", f)
		if err != nil || c.Total != len(page.Lines) {
			t.Fatalf("count %v %v for %d lines", c, err, len(page.Lines))
		}
		return page.Lines
	}
	sure := count(Filters{With: marlow.Members, Everywhere: true})
	sureIDs := map[int64]bool{}
	for _, l := range sure {
		sureIDs[l.ID] = true
	}

	// First name only: the two Marlow lines and the Lowie-and-Marlow line;
	// never Marlowe, Marlowski, or the full-name lines already sure.
	gs := MentionGroups(marlow, nil, false)
	if len(gs) != 1 || gs[0].Kind != MentionFirst || gs[0].Fold != "marlow" {
		t.Fatalf("groups: %+v", gs)
	}
	first := count(Filters{With: marlow.Members, Everywhere: true, Mention: &Mention{Fold: gs[0].Fold, Skip: gs[0].Skip}})
	if len(first) != 3 {
		t.Errorf("first name: %s", lineSummary(first))
	}
	for _, l := range first {
		if sureIDs[l.ID] || strings.Contains(l.Text, "Marlowe") || strings.Contains(l.Text, "Marlowski") {
			t.Errorf("wrong first-name line %q", l.Text)
		}
	}

	// With a nickname: "Lowie" comes first, and its lines leave the
	// first-name group, so no line is in two groups.
	gs = MentionGroups(marlow, []string{"Lowie"}, false)
	if len(gs) != 2 || gs[0].Kind != MentionNickname || gs[0].Word != "Lowie" || gs[1].Kind != MentionFirst ||
		!reflect.DeepEqual(gs[1].Skip, []string{"lowie"}) {
		t.Fatalf("groups with a nickname: %+v", gs)
	}
	nick := count(Filters{With: marlow.Members, Everywhere: true, Mention: &Mention{Fold: gs[0].Fold, Skip: gs[0].Skip}})
	first = count(Filters{With: marlow.Members, Everywhere: true, Mention: &Mention{Fold: gs[1].Fold, Skip: gs[1].Skip}})
	if len(nick) != 2 || len(first) != 2 {
		t.Errorf("nickname %d, first %d", len(nick), len(first))
	}

	// The switch leaves the first name out; nicknames stay.
	if gs := MentionGroups(marlow, []string{"Lowie"}, true); len(gs) != 1 || gs[0].Kind != MentionNickname {
		t.Errorf("no first name: %+v", gs)
	}
	// A nickname too short, the same as the first name, or a full name
	// form is not a group of its own.
	if gs := MentionGroups(marlow, []string{"Lo", "MARLOW", "marlow finch"}, false); len(gs) != 1 || gs[0].Kind != MentionNickname || gs[0].Fold != "marlow" {
		t.Errorf("duplicates: %+v", gs)
	}
	// Groups, conferences and hidden rows never get these groups.
	if gs := MentionGroups(club, []string{"Harbour"}, false); gs != nil {
		t.Errorf("a group got name groups: %+v", gs)
	}
	hidden := marlow
	hidden.Place = sorting.Hidden
	if gs := MentionGroups(hidden, nil, false); gs != nil {
		t.Errorf("a hidden row got name groups: %+v", gs)
	}

	// The avatar picker still applies.
	if got := count(Filters{With: marlow.Members, Everywhere: true, Avatar: "basil_moorcroft",
		Mention: &Mention{Fold: "marlow"}}); len(got) != 0 {
		t.Errorf("basil sees %d first-name lines", len(got))
	}
}

// TestNicknamesOnRows: nicknames and the switch come from the decisions,
// for friends only, and follow a merge.
func TestNicknamesOnRows(t *testing.T) {
	ix := buildPeople(t, nil)
	marlowKey := textnorm.Key("Marlow Finch")
	st := sorting.Derive([]sorting.Entry{
		{ID: 1, Kind: sorting.KindNickname, Key: PersonKey(marlowKey), To: "Lowie"},
		{ID: 2, Kind: sorting.KindNickname, Key: PersonKey(textnorm.Key("Harbour Club")), To: "Harbour"},
		{ID: 3, Kind: sorting.KindNoFirst, Key: PersonKey(marlowKey), To: "on"},
	})
	rows, err := ix.Rows("", Rules{Engine: sorting.NewEngine(nil, nil), State: st})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range rows {
		switch p.Name {
		case "Marlow Finch":
			if !reflect.DeepEqual(p.Nicknames, []string{"Lowie"}) || !p.NoFirst {
				t.Errorf("marlow: %v %v (key %q)", p.Nicknames, p.NoFirst, p.Key)
			}
		case "Harbour Club":
			if p.Nicknames != nil {
				t.Errorf("a group has nicknames: %v", p.Nicknames)
			}
		}
	}
}
