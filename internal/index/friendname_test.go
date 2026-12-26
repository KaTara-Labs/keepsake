package index

import (
	"strings"
	"testing"

	"keepsake/internal/textnorm"
)

// TestFriendName: the chat's title takes the display name of the friend's
// newest message that shows it, and never a guess or the user's own name.
// All names are made up.
func TestFriendName(t *testing.T) {
	at := func(day, who string) string { return "[2026/11/" + day + " 10:00]  " + who + ": hello\n" }
	fancy := strings.Repeat("\U0001D4DC", 20)
	ix := buildPeople(t, map[string]string{
		// The newest of the friend's two names, not the user's newer one.
		"wren_tester/marlow.finch.txt": at("01", "Old Moon (marlow.finch)") + at("02", "New Moon (away) (Marlow.Finch)") + at("03", "Birdie (wren.tester)"),
		// Log names of another kind for the same user name.
		"wren_tester/Pippa Vale.txt":   at("01", "~* Pip *~ (pippa.vale)"),
		"wren_tester/ivo Resident.txt": at("01", "Ivo the Bold (ivo)"),
		"wren_tester/hazel_lund.txt":   at("01", "Hazelnut (hazel.lund)"),
		// Newest message without brackets: the name known from before.
		"wren_tester/rory.cade.txt": at("01", "Rors (rory.cade)") + at("02", "Rory Cade"),
		// Nothing certain: no brackets, nobody's log, nothing to see, no name.
		"wren_tester/Dax Penn.txt":  at("01", "Daxie") + at("02", "Birdie (wren.tester)"),
		"wren_tester/Eli Fern.txt":  at("01", "Somebody (cleo.marsh)"),
		"wren_tester/gus.moor.txt":  at("01", "\u200b \u3164 (gus.moor)"),
		"wren_tester/nell.moor.txt": at("01", "(nell.moor)"),
		// The user's two avatars talking: never the one whose chat it is.
		"wren_tester/ivy_quillon.txt": at("01", "Vy (ivy.quillon)") + at("02", "Birdie (wren.tester)"),
		"ivy_quillon/wren_tester.txt": at("03", "Vy (ivy.quillon)") + at("04", "Birdie (wren.tester)"),
		// Names too long for the parser: fancy letters, and marks on letters.
		"wren_tester/cleo.marsh.txt": at("01", "Cleo (cleo.marsh)") + at("02", fancy+" (cleo.marsh)") + at("03", fancy+" (wren.tester)"),
		// A group is not a friend.
		"wren_tester/Kite Makers (group).txt": at("01", "Kite (kite.makers)"),
	})
	im := func(names ...string) (p Pick) {
		for _, n := range names {
			p = append(p, Who{Type: "im", Key: textnorm.Key(n)})
		}
		return p
	}
	for _, c := range []struct {
		pick         Pick
		avatar, want string
	}{
		{im("marlow.finch"), "", "New Moon (away)|Marlow.Finch"},
		{im("marlow.finch"), "wren_tester", "New Moon (away)|Marlow.Finch"},
		{im("marlow.finch"), "ivy_quillon", "|"},
		{im("Pippa Vale"), "", "~* Pip *~|pippa.vale"},
		{im("ivo Resident"), "", "Ivo the Bold|ivo"},
		{im("hazel_lund"), "", "Hazelnut|hazel.lund"},
		{im("rory.cade"), "", "Rors|rory.cade"},
		{im("cleo.marsh"), "", fancy + "|cleo.marsh"},
		{im("Dax Penn"), "", "|"},
		{im("Eli Fern"), "", "|"},
		{im("gus.moor"), "", "|"},
		{im("nell.moor"), "", "|"},
		{im("ivy_quillon"), "", "Vy|ivy.quillon"},
		{im("ivy_quillon", "wren_tester"), "wren_tester", "Vy|ivy.quillon"},
		{im("ivy_quillon", "wren_tester"), "ivy_quillon", "Birdie|wren.tester"},
		{Pick{{Type: "group", Key: textnorm.Key("Kite Makers")}}, "", "|"},
	} {
		n, err := ix.FriendName(c.pick, c.avatar, nil)
		if got := n.Name + "|" + n.User; err != nil || got != c.want {
			t.Errorf("%v on %q: %q, want %q (%v)", c.pick, c.avatar, got, c.want, err)
		}
	}
	if n, _ := ix.FriendName(im("marlow.finch"), "", []string{"wren_tester"}); n != (FriendName{}) {
		t.Errorf("a name from an avatar turned off: %+v", n)
	}
	if s := (strings.Repeat("(", 3)); visible(s) != true || visible("\u0301\u200b ") {
		t.Error("visible")
	}
}
