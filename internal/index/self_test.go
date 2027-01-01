package index

import "testing"

// All names and keys are made up.
const selfKey = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

func TestSelfInIM(t *testing.T) {
	account := NewSelf(selfKey, "Wren Ashdown")
	account.others = []string{"ivolark"}
	for _, c := range []struct {
		self             Self
		speaker, partner string
		want             string
	}{
		{account, "Wren Ashdown", "Tamsin Reed", selfGiven},
		{account, "wren.ashdown", "Tamsin Reed", selfGiven},
		{account, "Starlight (wren.ashdown)", "Tamsin Reed", selfGiven},
		{account, "Wren Ashdown (somebody)", "Tamsin Reed", selfGiven},
		{account, "You", "Tamsin Reed", selfWord},
		{account, "Ivo Lark", "Tamsin Reed", selfFolder}, // another avatar of the user's
		{account, "Ivo Lark", "Ivo Lark", ""},            // but not when the chat is with it
		{account, "Tamsin Reed", "Tamsin Reed", ""},
		{account, "Tamsin (tamsin.reed)", "Tamsin Reed", ""},
		{account, "Wren", "Tamsin Reed", ""},
		{account, "", "Tamsin Reed", ""},
		// The friend's name typed by mistake never makes them the user.
		{NewSelf(selfKey, "Tamsin Reed"), "Tamsin Reed", "Tamsin Reed", ""},
		{NewSelf(selfKey, "Tamsin Reed"), "Wren Ashdown", "Tamsin Reed", ""},
		// No name given: nobody is guessed.
		{NewSelf(selfKey, ""), "Wren Ashdown", "Tamsin Reed", ""},
		// A name_resident folder, and names that only hold it.
		{NewSelf("ann_resident", ""), "Ann", "Tamsin Reed", selfFolder},
		{NewSelf("ann_resident", ""), "Ann Resident", "Tamsin Reed", selfFolder},
		{NewSelf("ann_resident", ""), "Sunny Day (ann)", "Tamsin Reed", selfFolder},
		{NewSelf("ann_resident", ""), "Joanna", "Joanna", ""},
		{NewSelf("ann_resident", ""), "Ann (bob.reed)", "Bob Reed", ""},
		{NewSelf("ann_resident", ""), "Ann", "Ann", ""},
		// Every other folder, as it always was; the user's name for it is
		// only what the page shows.
		{NewSelf("ivo_lark", "Tamsin"), "Ivo Lark", "Tamsin", selfFolder},
		{NewSelf("ivo_lark", "Tamsin"), "Sunny (ivo.lark)", "Tamsin", selfFolder},
		{NewSelf("ivo_lark", "Sunny"), "Sunny", "Tamsin Reed", ""},
	} {
		if got := c.self.InIM(c.speaker, c.partner); got != c.want {
			t.Errorf("%q in a chat with %q = %q, want %q", c.speaker, c.partner, got, c.want)
		}
	}
}

// Outside a private chat a display name before a user name is not enough:
// anyone can choose one.
func TestSelfIs(t *testing.T) {
	s := NewSelf(selfKey, "Starlight")
	for speaker, want := range map[string]bool{
		"Starlight": true, "Nova (starlight)": true, "You": true,
		"Starlight (somebody.else)": false, "Starlight Express": false, "": false,
	} {
		if s.Is(speaker) != want {
			t.Errorf("Is(%q) = %v", speaker, !want)
		}
	}
	if !NewSelf("wren_holloway", "").Is("Wren Holloway (wren.holloway)") {
		t.Error("the folder's name does not count any more")
	}
}

// The names an avatar had before (Also known as…) are the user's in its own
// folders, whole or as part of "Display Name (user.name)", but never the
// person a chat is with. A folder with the old name knows the new one too.
func TestSelfAlso(t *testing.T) {
	n := Names{Given: map[string]string{key(selfKey): "Wren Ashdown"}, Also: map[string][]string{
		key("corin_ashlark"): {"Córin Vesper", "Sunny (old.corin)"},
		key(selfKey):         {"Ivo Lark"},
	}}
	for _, c := range []struct{ avatar, speaker, partner, want string }{
		{"corin_ashlark", "Corin Vesper", "Tamsin Reed", selfAlso},
		{"corin_ashlark", "corin.vesper", "Tamsin Reed", selfAlso},
		{"corin_ashlark", "Corin Vesper Resident", "Tamsin Reed", selfAlso},
		{"corin_ashlark", "Moon (corin.vesper)", "Tamsin Reed", selfAlso},
		{"corin_ashlark", "Sunny", "Tamsin Reed", selfAlso},
		{"corin_ashlark", "old.corin", "Tamsin Reed", selfAlso},
		{"corin_ashlark", "Corin Ashlark", "Tamsin Reed", selfFolder},
		{"corin_ashlark", "Corin", "Tamsin Reed", ""},
		{"corin_ashlark", "Corin Vesper", "Corin Vesper", ""},
		{"corin_ashlark", "Tamsin Reed", "Tamsin Reed", ""},
		// The older folder.
		{"corin_vesper", "Corin Ashlark", "Tamsin Reed", selfAlso},
		{"corin_vesper", "Corin Vesper", "Tamsin Reed", selfFolder},
		{"corin_vesper", "Sunny", "Tamsin Reed", selfAlso},
		{"ivo_lark", "Wren Ashdown", "Tamsin Reed", selfAlso},
		// Nobody else's folder.
		{"orla_penhallow", "Corin Vesper", "Tamsin Reed", ""},
		{"orla_penhallow", "Wren Ashdown", "Tamsin Reed", ""},
	} {
		if got := n.Self(c.avatar).InIM(c.speaker, c.partner); got != c.want {
			t.Errorf("in %s, %q in a chat with %q = %q, want %q", c.avatar, c.speaker, c.partner, got, c.want)
		}
	}
	s := n.Self("corin_ashlark")
	if !s.Is("Corin Vesper") || !s.Is("Moon (corin.vesper)") || s.Is("Corin Vesper (somebody.else)") || s.Is("Corin Vesperine") {
		t.Error("outside a private chat")
	}
}
