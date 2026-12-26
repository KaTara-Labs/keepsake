package region

import (
	"testing"

	"keepsake/internal/parser"
)

func TestOrderOfPattern(t *testing.T) {
	for p, want := range map[string]parser.Order{
		"M/d/yyyy": parser.OrderMDY, "dd/MM/yyyy": parser.OrderDMY, "yyyy-MM-dd": parser.OrderYMD,
		"d. M. yyyy": parser.OrderDMY, "dd.MM.yy": parser.OrderDMY, "yyyy/M/d": parser.OrderYMD,
		"'day' d 'of' MMMM": parser.OrderDMY, "MM-dd-yy": parser.OrderMDY, "": "", "yyyy": "",
	} {
		if got := OrderOfPattern(p); got != want {
			t.Errorf("%q: %q, want %q", p, got, want)
		}
	}
}

func TestHour12OfPattern(t *testing.T) {
	for p, want := range map[string][2]bool{
		"h:mm:ss tt": {true, true}, "HH:mm:ss": {false, true}, "H.mm": {false, true}, "'h' mm": {false, false},
	} {
		h, ok := Hour12OfPattern(p)
		if h != want[0] || ok != want[1] {
			t.Errorf("%q: %v %v", p, h, ok)
		}
	}
}

func TestFromTag(t *testing.T) {
	for tag, want := range map[string]parser.Order{
		"en_US.UTF-8": parser.OrderMDY, "en-GB": parser.OrderDMY, "de_DE": parser.OrderDMY, "ja_JP.UTF-8": parser.OrderYMD,
		"en": "", "C": "", "": "",
	} {
		if got := fromTag(tag); got != want {
			t.Errorf("%q: %q, want %q", tag, got, want)
		}
	}
	if cleanTag("en_GB.UTF-8") != "en-GB" || cleanTag("<script>") != "" {
		t.Error("cleanTag")
	}
}

func TestOverride(t *testing.T) {
	restore := Override(Info{Order: parser.OrderYMD, Locale: "sv-SE"})
	if Get().Order != parser.OrderYMD || Get().DayMonth() != "" {
		t.Error("override")
	}
	restore()
	if (Info{Order: parser.OrderDMY}).DayMonth() != parser.OrderDMY {
		t.Error("DayMonth")
	}
}
