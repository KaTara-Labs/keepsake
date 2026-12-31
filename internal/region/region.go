// Package region reads how this computer writes dates and times (v0.23.0):
// its date order (day first, month first or year first), whether its clock
// is 12-hour or 24-hour, and the region's name for the page's date
// formatting. Nobody is ever asked to pick a format; this is read from the
// computer's own settings, and only read.
//
// On Windows it comes from the user's regional format (Settings, Time &
// language, Region), read with GetLocaleInfoEx, and on a Mac from Language
// & Region in System Settings. Elsewhere (the Linux builds used for
// development) it comes from LC_ALL, LC_TIME or LANG.
package region

import (
	"regexp"
	"strings"
	"sync"

	"keepsake/internal/parser"
)

// Info is what the computer says.
type Info struct {
	// Order is the short date's order: parser.OrderDMY, OrderMDY,
	// OrderYMD, or "" when it is not known.
	Order parser.Order
	// Hour12 is a 12-hour clock; Hour12Known says the computer said so
	// either way.
	Hour12, Hour12Known bool
	// Locale is the region's name as a language tag, "en-GB"; "" when not
	// known. Only letters, digits and "-".
	Locale string
}

// DayMonth is the order to read dates like 03/04/2026 by when nothing else
// settles them: the region's own day first or month first, or "" when it
// is year first or not known, which settles nothing.
func (i Info) DayMonth() parser.Order {
	if i.Order == parser.OrderDMY || i.Order == parser.OrderMDY {
		return i.Order
	}
	return ""
}

var (
	mu       sync.Mutex
	cached   *Info
	override *Info
)

// Get gives this computer's region, read once.
func Get() Info {
	mu.Lock()
	defer mu.Unlock()
	if override != nil {
		return *override
	}
	if cached == nil {
		i := read()
		i.Locale = cleanTag(i.Locale)
		cached = &i
	}
	return *cached
}

// Override makes Get answer i until the returned function is called, for
// tests and the self-test.
func Override(i Info) (restore func()) {
	mu.Lock()
	old := override
	override = &i
	mu.Unlock()
	return func() {
		mu.Lock()
		override = old
		mu.Unlock()
	}
}

var tagShape = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// cleanTag turns "en_GB.UTF-8" or "en-GB" into "en-GB", and anything else
// into "".
func cleanTag(s string) string {
	s, _, _ = strings.Cut(s, ".")
	s, _, _ = strings.Cut(s, "@")
	s = strings.ReplaceAll(s, "_", "-")
	if !tagShape.MatchString(s) {
		return ""
	}
	return s
}

// OrderOfPattern reads the order of a date pattern such as Windows writes
// ("dd/MM/yyyy", "M/d/yyyy", "yyyy-MM-dd", "d. MMMM yyyy"): which of d, M
// and y comes first. Text in quotes is skipped.
func OrderOfPattern(p string) parser.Order {
	at := map[rune]int{}
	quoted := false
	for i, r := range p {
		if r == '\'' {
			quoted = !quoted
			continue
		}
		if quoted {
			continue
		}
		if _, ok := at[r]; !ok && (r == 'd' || r == 'M' || r == 'y') {
			at[r] = i
		}
	}
	d, okD := at['d']
	m, okM := at['M']
	y, okY := at['y']
	if !okD || !okM {
		return ""
	}
	switch {
	case okY && y < m && y < d:
		return parser.OrderYMD
	case d < m:
		return parser.OrderDMY
	default:
		return parser.OrderMDY
	}
}

// Hour12OfPattern reads whether a time pattern ("h:mm tt", "HH:mm:ss") is
// a 12-hour clock: an "h" outside quotes.
func Hour12OfPattern(p string) (hour12, ok bool) {
	quoted := false
	for _, r := range p {
		switch {
		case r == '\'':
			quoted = !quoted
		case quoted:
		case r == 'h':
			return true, true
		case r == 'H':
			return false, true
		}
	}
	return false, false
}

// Countries whose dates are month first, and year first, in their usual
// short form. Every other country writes the day first.
var (
	monthFirst = map[string]bool{"US": true, "PH": true, "PR": true, "GU": true, "VI": true, "AS": true, "MP": true, "UM": true, "FM": true, "MH": true, "PW": true}
	yearFirst  = map[string]bool{"CN": true, "JP": true, "KR": true, "KP": true, "TW": true, "HU": true, "LT": true, "MN": true, "IR": true, "SE": true, "CA": true, "BT": true}
)

// fromTag guesses the order from a language tag's country ("en-GB" ->
// day first), for systems that give only the tag.
func fromTag(tag string) parser.Order {
	parts := strings.Split(cleanTag(tag), "-")
	if len(parts) < 2 {
		return ""
	}
	c := strings.ToUpper(parts[len(parts)-1])
	switch {
	case len(c) != 2:
		return ""
	case monthFirst[c]:
		return parser.OrderMDY
	case yearFirst[c]:
		return parser.OrderYMD
	}
	return parser.OrderDMY
}
