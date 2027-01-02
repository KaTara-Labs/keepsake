package parser

import (
	"strings"
	"testing"
)

const fancy = "𝓜𝓪𝓻𝓲𝓰𝓸𝓵𝓭 𝓡𝓪𝓿𝓮𝓷𝓼𝓬𝓻𝓸𝓯𝓽 𝓔𝓿𝓮𝓻𝓶𝓸𝓻𝓮 (marigold.evermore)"

// What people see of a line the frozen rule found no name on.
func TestReadFindsNames(t *testing.T) {
	zalgo := strings.Repeat("Z\u0335\u0321\u0322o\u0336\u0327e\u0337", 5) + " (zoe.ashgrove)"
	japanese := "夜の図書館で本を読む静かな猫たちと月明かりの下の古い橋 (lune.hale)"
	for _, c := range []struct{ chat, text, who, said string }{
		{"marigold.evermore", fancy + ": hello", fancy, "hello"},
		{"marigold.evermore", fancy + ": look: two colons\nand more: here", fancy, "look: two colons\nand more: here"},
		{"marigold.evermore", fancy + ":", fancy, ""},
		{"cleo.marsh", "[Cleo] ~ Night Shift ~ (cleo.marsh): so", "[Cleo] ~ Night Shift ~ (cleo.marsh)", "so"},
		{"cleo.marsh", "]|[ Cleo ]|[ (cleo.marsh): so", "]|[ Cleo ]|[ (cleo.marsh)", "so"},
		{"x", zalgo + ": boo", zalgo, "boo"},
		{"x", japanese + ": hi", japanese, "hi"},
		{"x", strings.Repeat("W", 31) + " (" + strings.Repeat("a", 31) + "." + strings.Repeat("b", 31) + "): longest there is",
			strings.Repeat("W", 31) + " (" + strings.Repeat("a", 31) + "." + strings.Repeat("b", 31) + ")", "longest there is"},
		// No account after it: short enough in letters, and brackets are fine.
		{"x", "𝓜𝓪𝓻𝓲𝓰𝓸𝓵𝓭 𝓡𝓪𝓿𝓮𝓷𝓼𝓬𝓻𝓸𝓯𝓽: hello", "𝓜𝓪𝓻𝓲𝓰𝓸𝓵𝓭 𝓡𝓪𝓿𝓮𝓷𝓼𝓬𝓻𝓸𝓯𝓽", "hello"},
		{"chat", "[Lumen] Lamp 2.1: on", "[Lumen] Lamp 2.1", "on"},
	} {
		who, kind, said := Read(c.chat, TypeIM, "", KindSystem, c.text)
		if who != c.who || kind != KindMessage || said != c.said {
			t.Errorf("%q\n got %q %s %q\nwant %q message %q", c.text, who, kind, said, c.who, c.said)
		}
	}
}

// Actions of people with such names are theirs; the text stays whole, as it
// does for every other emote.
func TestReadFindsEmotes(t *testing.T) {
	away := "𝓜𝓪𝓻𝓲𝓰𝓸𝓵𝓭 (away) 𝓡𝓪𝓿𝓮𝓷𝓼𝓬𝓻𝓸𝓯𝓽 (marigold.evermore)"
	for _, c := range []struct{ chat, text, who string }{
		{"marigold.evermore", fancy + " waves", fancy},
		{"Lantern Makers", fancy + "'s lamp goes out", fancy},
		{"Lantern Makers", fancy + " says: boo", fancy},
		{"cleo.marsh", "[Cleo] ~ Night Shift ~ (cleo.marsh) grins", "[Cleo] ~ Night Shift ~ (cleo.marsh)"},
		{"cleo", "[Cleo] (cleo) grins", "[Cleo] (cleo)"},
		{"x", away + " waves", away},
	} {
		who, kind, said := Read(c.chat, TypeGroup, "", KindSystem, c.text)
		if who != c.who || kind != KindEmote || said != c.text {
			t.Errorf("%q\n got %q %s %q\nwant %q emote", c.text, who, kind, said, c.who)
		}
	}
}

// A notice about such a person names them, as it does for everybody else, and
// stays a notice.
func TestReadNamesNotices(t *testing.T) {
	for _, text := range []string{fancy + " is Online", fancy + " is Offline", "[Cleo] (cleo.marsh) is Online"} {
		who, kind, said := Read("cleo.marsh", TypeIM, "", KindSystem, text)
		if who != text[:strings.Index(text, " is ")] || kind != KindSystem || said != text {
			t.Errorf("%q became %q %s %q", text, who, kind, said)
		}
	}
}

// Lines that only look as if somebody said them stay as they are.
func TestReadLeavesTheRest(t *testing.T) {
	for _, text := range []string{
		"The region is restarting",
		"Connecting to in-world voice chat...",
		"[2026/10/07 21:04]  Zoë Ashgrove (zoe.ashgrove): pasted from another log",
		"[21:04] Zoë Ashgrove (zoe.ashgrove): pasted from another log",
		"[2026/10/07 21:04:09] [Cleo] (cleo.marsh): pasted",
		"[07.10.2026 21:04] [Cleo] (cleo.marsh): pasted",
		"[9.04 PM] [Cleo]: pasted",
		"From 21:04 on [Cleo] is there: come",
		"Remember everybody that the lantern walk starts at the old bridge tonight: bring a light",
		"This is a sentence that only happens to have a name in it, Cleo (cleo.marsh): and a colon",
		"Bitte denkt alle daran, dass der Laternenumzug an der alten Brücke beginnt: bringt Licht",
		"Не забудьте, что прогулка с фонарями начинается у старого моста: возьмите свет",
		strings.Repeat("\u0301", 90) + ": only marks",
		"[]: nothing",
		strings.Repeat("Z\u0335\u0321\u0322\u0323\u0324\u0325", 400) + ": endless",
		": empty",
		"",
	} {
		who, kind, said := Read("cleo.marsh", TypeIM, "", KindSystem, text)
		if who != "" || kind != KindSystem || said != text {
			t.Errorf("%q became %q %s %q", text, who, kind, said)
		}
	}
}

// A line the frozen rule read comes back as it is, whatever it is.
func TestReadKeepsTheFrozenAnswer(t *testing.T) {
	for _, kind := range []Kind{KindMessage, KindEmote, KindSystem, KindRaw} {
		who, k, said := Read("cleo.marsh", TypeIM, "Cleo Marsh", kind, fancy+": hi")
		if who != "Cleo Marsh" || k != kind || said != fancy+": hi" {
			t.Errorf("%s changed: %q %s %q", kind, who, k, said)
		}
	}
	for _, kind := range []Kind{KindMessage, KindEmote, KindRaw} {
		if who, k, _ := Read("cleo.marsh", TypeIM, "", kind, fancy+": hi"); who != "" || k != kind {
			t.Errorf("%s without a name changed: %q %s", kind, who, k)
		}
	}
	if who, _, _ := Read("", TypeConversations, "", KindSystem, fancy+": hi"); who != "" {
		t.Error("the conversation list got a speaker")
	}
}
