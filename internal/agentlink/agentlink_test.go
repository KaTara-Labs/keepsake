package agentlink

import (
	"slices"
	"testing"
)

const (
	wren  = "0f3c1a2b-0000-4000-8000-00000000abcd"
	maple = "0f3c1a2b-0000-4000-8000-00000000beef"
)

func link(id, how string) string { return "secondlife:///app/agent/" + id + "/" + how }

func TestShow(t *testing.T) {
	names := map[string]string{wren: "Wren Holloway"}
	for _, c := range []struct {
		name, in, want string
		unknown        []string
	}{
		{"relayed, known", link(wren, "about") + ": hello there", "Wren Holloway: hello there", nil},
		{"relayed, unknown", link(maple, "about") + ": hello there", "Relayed: name not saved: hello there", []string{maple}},
		{"in an object's message", "Visitor: " + link(maple, "inspect") + " came in", "Visitor: Name not saved came in", []string{maple}},
		{"completename", "Paid by " + link(wren, "completename") + ".", "Paid by Wren Holloway.", nil},
		{"displayname", link(wren, "displayname") + " waves", "Wren Holloway waves", nil},
		{"username", "(" + link(wren, "username") + ")", "(Wren Holloway)", nil},
		{"unknown at the start, not a speaker", link(maple, "about") + " has left", "Name not saved has left", []string{maple}},
		{"two people", link(wren, "about") + " and " + link(maple, "about") + " and " + link(maple, "about"),
			"Wren Holloway and Name not saved and Name not saved", []string{maple}},
		{"capitals", "SecondLife:///app/agent/0F3C1A2B-0000-4000-8000-00000000ABCD/about: hi", "Wren Holloway: hi", nil},
		{"another kind of link", link(wren, "im") + " and secondlife:///app/group/" + wren + "/about", link(wren, "im") + " and secondlife:///app/group/" + wren + "/about", nil},
		{"a word that only starts the same", link(wren, "aboutness"), link(wren, "aboutness"), nil},
		{"no link", "Name not saved", "Name not saved", nil},
		{"second line", "hello\n" + link(maple, "about") + ": hi", "hello\nName not saved: hi", []string{maple}},
	} {
		got, unknown := Show(c.in, names)
		if got != c.want || !slices.Equal(unknown, c.unknown) {
			t.Errorf("%s: %q, %v; want %q, %v", c.name, got, unknown, c.want, c.unknown)
		}
		if Has(c.in) != (got != c.in) {
			t.Errorf("%s: Has is %v", c.name, Has(c.in))
		}
	}
}

// Only the exact place Second Life puts the link in teaches a name.
func TestOffer(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Teleport offer sent to " + link(wren, "about"), wren},
		{"A teleport offer sent to " + link(wren, "completename"), wren},
		{link(wren, "about") + " has offered to teleport you to their location (http://maps.secondlife.com/secondlife/Fern%20Hollow/1/2/3): come see " + link(maple, "about"), wren},
		{link(wren, "about") + " has offered you a teleport to Fern Hollow", wren},
		{"Teleport offer sent to nobody, ask " + link(wren, "about"), ""},
		{"See " + link(wren, "about") + " has offered to teleport you", ""},
		{link(wren, "about") + " waves\n" + link(maple, "about") + " has offered to teleport you", ""},
		{"Teleport offer sent to\n" + link(wren, "about"), ""},
		{link(wren, "about"), ""},
	} {
		id, ok := Offer(c.in)
		if id != c.want || ok != (c.want != "") {
			t.Errorf("Offer(%q) = %q, %v; want %q", c.in, id, ok, c.want)
		}
	}
}

func TestID(t *testing.T) {
	if ID(" 0F3C1A2B-0000-4000-8000-00000000ABCD ") != wren || ID("wren") != "" || ID(wren+"/about") != "" {
		t.Error("ID")
	}
	if got := IDs(link(wren, "about") + " " + link(maple, "about") + " " + link(wren, "inspect")); !slices.Equal(got, []string{wren, maple}) {
		t.Errorf("IDs = %v", got)
	}
}
