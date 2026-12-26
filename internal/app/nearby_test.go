package app

import "testing"

// A nearby name and an IM file's name meet as one person key, the user
// name in brackets only; a key that fits two rows is not matched.
func TestNearbyNameMatching(t *testing.T) {
	for _, c := range []struct{ speaker, file string }{
		{"Juno Star (juniper.larkspur)", "juniper.larkspur"},
		{"Juno Star ( juniper.larkspur )", "Juniper Larkspur"},
		{"Orrin Brook", "orrin_brook"},
		{"TAMSIN reed", "Tamsin Reed"},
		{"Wren Resident", "wren"},
		{"wren", "Wren Resident"},
	} {
		if speakerKey(c.speaker) != personKey(c.file) {
			t.Errorf("%q and %q do not meet: %q, %q", c.speaker, c.file, speakerKey(c.speaker), personKey(c.file))
		}
	}
	for _, c := range []struct{ speaker, file string }{
		{"Hazel Vale (wren.other)", "Hazel Vale"}, // the display name never counts
		{"Kip", "Kip Lowell"},                     // a first name alone never counts
		{"Juno Star (juniper.larkspur)", "Juno Star"},
	} {
		if speakerKey(c.speaker) == personKey(c.file) {
			t.Errorf("%q matched %q", c.speaker, c.file)
		}
	}
	rows := &nearbyRows{byKey: map[string][]int{"rue fenn": {0, 1}, "ash moss": {2}}}
	if rows.row("Rue Fenn") != -1 || rows.row("ash.moss") != 2 || rows.row("Nobody") != -1 || rows.row("") != -1 {
		t.Error("ambiguous or missing names matched")
	}
}
