package textnorm

import "testing"

func TestCompose(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain name", "plain name"},
		{"Zoe\u0308 Ashgrove", "Zoë Ashgrove"},
		{"Ame\u0301lie", "Amélie"},
		{"Zoë already composed", "Zoë already composed"},
		{"x\u0301", "x\u0301"}, // no precomposed letter: the accent is kept
		{"Nin\u0303o", "Niño"},
		{"Ðe\u0323\u0302", "Ðệ"}, // two accents on one letter
	}
	for _, tc := range tests {
		if got := Compose(tc.in); got != tc.want {
			t.Errorf("Compose(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestKeyMatchesAcrossForms(t *testing.T) {
	if Key("Zoe\u0308 Ashgrove.txt") != Key("ZOË ASHGROVE.TXT") {
		t.Fatal("NFD and NFC spellings should share a key")
	}
	if Key("Zoe Ashgrove") == Key("Zoë Ashgrove") {
		t.Fatal("Key must keep accents: they can be two different people")
	}
}

func TestFold(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Zoë Ashgrove", "zoe ashgrove"},
		{"Zoe\u0308 Ashgrove", "zoe ashgrove"},
		{"ZOE", "zoe"},
		{"Amélie Brontë", "amelie bronte"},
		{"Søren Straße", "soren strasse"}, // spelled as typed without the letter
		{"SØREN STRASSE", "soren strasse"},
		{"Æsa Œlund", "aesa oelund"},
		{"Łucja Đorđe Þóra", "lucja dorde thora"},
		{"𝓩𝓸𝓮 Ａｓｈｇｒｏｖｅ", "zoe ashgrove"}, // lookalike letters (NFKC)
		{"ℤ𝕠ë", "zoe"},
		{"İrem", "irem"}, // capital dotted I lower-cases to i plus a dot
		{"", ""},
	}
	for _, tc := range tests {
		if got := Fold(tc.in); got != tc.want {
			t.Errorf("Fold(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
