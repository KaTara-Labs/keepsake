package index

import (
	"strings"
	"testing"

	"keepsake/internal/sorting"
)

// TestSystemTab (v0.99.7): a private chat is in System by itself only
// while it holds nothing but notices. Its log file's name never decides,
// a line about a person ("is Online") is not a notice, and a row with a
// person's message in any of its chats is in Friends.
func TestSystemTab(t *testing.T) {
	const day = "[2026/11/01 10:00]  "
	logs := map[string]string{
		// Only notices, whatever the name says.
		"wren_tester/Second Life.txt":              day + "Second Life: Your object has been returned\n" + day + "Second Life: Welcome back\n",
		"wren_tester/Message from Second Life.txt": day + "Message from Second Life: the region restarts soon\n",
		"wren_tester/Dax Penn.txt":                 day + "Second Life: User not online, the message will be delivered later\n",
		"wren_tester/Eli Fern.txt":                 day + "You have offered friendship\n",
		// A notice's name with a person's message in it.
		"ivy_quillon/Firestorm.txt": day + "Firestorm: Tip of the day\n" + day + "Ivy Quillon: is anybody there?\n",
		"ivy_quillon/(o)_(o).txt":   day + "(o)_(o): hello\n" + day + "Ivy Quillon: hello yourself\n",
		"ivy_quillon/(-)_(-).txt":   day + "(-)_(-): your parcel is here\n",
		// About a person, so with the people.
		"wren_tester/Gwen Moor.txt":  day + "Gwen Moor is Online\n" + day + "Gwen Moor is Offline\n",
		"wren_tester/hazel_lund.txt": day + "Hazel Lund is online.\n",
		// A person whose name is too long for the parser.
		"wren_tester/ivo.marsh.txt": day + strings.Repeat("\U0001D4DC", 20) + " (ivo.marsh): hello\n",
		// Two logs of one person: one holds only a notice.
		"wren_tester/pippa.vale.txt": day + "Pippa Vale: hi\n",
		"wren_tester/Pippa Vale.txt": day + "Second Life: User not online\n",
		// The same chat of two avatars: a person wrote in one of them.
		"wren_tester/Rory Cade.txt": day + "Second Life: User not online\n",
		"ivy_quillon/Rory Cade.txt": day + "Rory Cade: hi Ivy\n",
		// A group's notices stay in Groups.
		"wren_tester/Kite Makers (group).txt": day + "Second Life: You are not allowed to speak\n",
	}
	ix := buildPeople(t, logs)
	place := func(r Rules) map[string]string {
		rows, err := ix.Rows("", r)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, p := range rows {
			m[p.Name] = p.Place
			if p.Place != sorting.Hidden && p.Auto != p.Place && !p.Chosen {
				t.Errorf("%s: automatic tab %s, shown in %s", p.Name, p.Auto, p.Place)
			}
		}
		return m
	}
	got := place(plainRules)
	for name, want := range map[string]string{
		"Second Life": sorting.System, "Message from Second Life": sorting.System, "Dax Penn": sorting.System, "Eli Fern": sorting.System,
		"(-)_(-)":   sorting.System,
		"Firestorm": sorting.Friends, "(o)_(o)": sorting.Friends, "Gwen Moor": sorting.Friends, "Hazel Lund": sorting.Friends, "ivo.marsh": sorting.Friends,
		"Pippa Vale": sorting.Friends, "Rory Cade": sorting.Friends, "Kite Makers": sorting.Groups,
	} {
		if got[name] != want {
			t.Errorf("%s is in %q, want %q", name, got[name], want)
		}
	}
	// With the avatar a person wrote to turned off, only the notice counts.
	if p := place(Rules{Engine: plainRules.Engine, Hidden: []string{"ivy_quillon"}})["Rory Cade"]; p != sorting.System {
		t.Errorf("with the other avatar off: %s", p)
	}
	// The user's choice comes first, both ways; a notice row merged into a
	// person, or the other way round, is with the people.
	st := sorting.Derive([]sorting.Entry{
		{ID: 1, Kind: sorting.KindMove, Key: "second life", To: sorting.Friends},
		{ID: 2, Kind: sorting.KindMove, Key: "gwen moor", To: sorting.System},
		{ID: 3, Kind: sorting.KindMerge, Key: "firestorm", To: "dax penn", ToName: "Dax Penn"},
		{ID: 4, Kind: sorting.KindMerge, Key: "(-)_(-)", To: "eli fern", ToName: "Eli Fern"},
	})
	got = place(Rules{Engine: plainRules.Engine, State: st})
	if got["Second Life"] != sorting.Friends || got["Gwen Moor"] != sorting.System || got["Dax Penn"] != sorting.Friends || got["Eli Fern"] != sorting.System {
		t.Errorf("after decisions: %v", got)
	}
}
