package textnorm

import "testing"

// Every name here is made up.
func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"ʟᴀʀᴀ ᴍᴏᴏɴ": "lara moon",
		"ᴀʙᴄᴅᴇꜰɢʜɪᴊᴋʟᴍɴᴏᴘꞯʀꜱᴛᴜᴠᴡʏᴢ": "abcdefghijklmnopqrstuvwyz",
		"🅐🅑🅩 🅰🅱🆉":   "abz abz",
		"Ⓛⓐⓡⓐ":      "lara", // Unicode's own forms, by Fold
		"𝓛𝓪𝓻𝓪":      "lara",
		"Ｌａｒａ":      "lara",
		"ᴸᵃʳᵃ":      "lara",
		"Łarɑ":      "lara",
		"Ħɨɡħ Ŧɨđɇ": "high tide",
		"ƒɠƙ ƁƊ":    "fgk bd",
		"Zoë":       "zoe",
		"lara.moon": "lara.moon",
		"ᴁ":         "ae",
		// Left out on purpose: other alphabets stay as they are, and so do
		// letters that could be two.
		"Лара":  "лара",
		"Λάρα":  "λαρα",
		"lаrа":  "lаrа", // Cyrillic а between Latin letters
		"ᴙʁᴎ":   "ᴙʁᴎ",
		"ʋə":    "ʋə",
		"L4r4$": "l4r4$",
		"🇱🇦":    "🇱🇦",
	} {
		if got := Plain(in); got != want {
			t.Errorf("Plain(%q) = %q, want %q", in, got, want)
		}
	}
}

// Fold keys the rows of the lists and the decisions saved for them, so the
// lookalike letters must never find their way into it.
func TestFoldKeepsLookalikesApart(t *testing.T) {
	for _, in := range []string{"ʟᴀʀᴀ", "🅻🅰🆁🅰", "ɨvy", "ɠus"} {
		if Fold(in) == Plain(in) {
			t.Errorf("Fold(%q) = %q: two different names would share one key", in, Fold(in))
		}
	}
}

func TestSpelling(t *testing.T) {
	for in, want := range map[string]string{
		"ʟᴀʀᴀ":             "lara",
		"꧁ʟᴀʀᴀ꧂":           "lara",
		"♥ ʟᴀʀᴀ ♥ ʙᴇʟʟᴇ ♥": "lara belle",
		"ʟᴀʀᴀ♥ʙᴇʟʟᴇ":       "lara belle",
		"ᴏ'ɴᴇɪʟ":           "o'neil",
		"Zoë Moss":         "zoe moss",
		"Zoe\u0308":        "zoe",
		"𝓛𝓪𝓻𝓪 2":           "lara 2",
		"L\u0337a\u0337ra": "lara",
		"ʟᴀʀᴀ さん":          "", // never only a piece of a name
		"L·ΛRΛ":            "",
		"ʟ·ᴀʀᴀ ΛRΛ":        "",
		"Lara":             "",
		"♥ Lara ♥":         "",
		"~* Pip *~":        "",
		"lara.moon":        "",
		"Лара":             "",
		"lаrа":             "", // some letters have no plain spelling
		"さくら":              "",
		"":                 "",
		"♥":                "",
		"New Moon (away)":  "",
		"Nᴇᴡ Mᴏᴏɴ (ᴀᴡᴀʏ)":  "new moon away",
	} {
		if got := Spelling(in); got != want {
			t.Errorf("Spelling(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every word that can be typed plainly finds the name, also where the whole
// of it has no spelling to show.
func TestTypable(t *testing.T) {
	for in, want := range map[string]struct {
		words string
		whole bool
	}{
		"ʟᴀʀᴀ♥ʙᴇʟʟᴇ": {"lara belle", true}, "Lara": {"lara", true}, "lara.moon": {"lara.moon", true},
		"ʟᴀʀᴀ さん": {"lara", false}, "L·ΛRΛ": {"l", false}, "さくら": {"", false}, "♥": {"", false}, "": {"", false},
	} {
		if words, whole := PlainWords(in), Typable(in); words != want.words || whole != want.whole {
			t.Errorf("%q: %q %v, want %q %v", in, words, whole, want.words, want.whole)
		}
	}
}
