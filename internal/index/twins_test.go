package index

import (
	"context"
	"testing"
)

// Every kind of line that is, and is not, the same under another avatar.
func TestTwins(t *testing.T) {
	c := newCounts(t, map[string]string{
		"ivy_quillon/Zoe Etoile.txt": "[2026/10/03 10:00]  Zoe Etoile: one\n" + // the same
			"[2026/10/03 10:00]  Zoe Etoile: one\n" + // said twice, and the same
			"[2026/10/03 10:01]  Zoe Etoile: here only\n" +
			"[2026/10/03 10:02]  Zoe Etoile is Online\n", // a notice
		"wren_holloway/zoe etoile.txt": "[2026/10/03 10:00]  Zoe Etoile: one\n" +
			"[2026/10/03 10:01]  Zoe Etoile: there only\n" +
			"[2026/10/03 10:02]  Zoe Etoile is Online\n",
		"ivy_quillon/Dov Ashcombe.txt":           "[10:03]  Dov Ashcombe: no date\n", // nobody knows the day
		"wren_holloway/Dov Ashcombe.txt":         "[10:03]  Dov Ashcombe: no date\n",
		"ivy_quillon/Lantern Club (group).txt":   "[2026/10/04 10:00]  Dov Ashcombe: hello all\n[2026/10/04 10:01]  Dov Ashcombe: same minute\n",
		"wren_holloway/Lantern Club (group).txt": "[2026/10/04 10:00]  Dov Ashcombe: hello all\n[2026/10/04 10:02]  Dov Ashcombe: same minute\n",
		"ivy_quillon/Moss Fenn.txt":              "[2026/10/05 10:00]  Moss Fenn: twice\n[2026/10/05 10:00]  Moss Fenn: twice\n", // one avatar only
	})
	got, err := c.ix.Twins(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Twins{Avatars: 2, Lines: 5, Once: 2, Chats: 4, Private: 3, PrivateChats: 2, Named: 6, AllChats: 7}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	one := newCounts(t, map[string]string{"ivy_quillon/Moss Fenn.txt": "[2026/10/05 10:00]  Moss Fenn: alone\n"})
	if got, err := one.ix.Twins(context.Background()); err != nil || got != (Twins{Avatars: 1, AllChats: 1}) {
		t.Errorf("one avatar: %+v, %v", got, err)
	}
}
