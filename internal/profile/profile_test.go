package profile

import (
	"strings"
	"testing"
)

func TestPick(t *testing.T) {
	for q, want := range map[string]string{
		"when did I first meet Tamsin":         AskFirst,
		"When did we first talk?":              AskFirst,
		"first time we talked":                 AskFirst,
		"how we met":                           AskFirst,
		"last time we talked":                  AskLast,
		"When did I last talk to her":          AskLast,
		"when did we last chat":                AskLast,
		"when is Tamsin's rezday":              AskRezday,
		"when is her birthday?":                AskRezday,
		"Rez day":                              AskRezday,
		"what is her bday":                     AskRezday,
		"first time anyone mentioned them":     AskMention,
		"who first mentioned Tamsin":           AskMention,
		"did someone talk about her":           AskMention,
		"what is her favourite colour":         "",
		"tell me everything":                   "",
		"":                                     "",
		"is she stubborn":                      "", // "born" only inside another word
		"FIRST TIME WE TALKED":                 AskFirst,
		"premièrement... first time we spoke?": AskFirst,
	} {
		if got := Pick(q); got != want {
			t.Errorf("Pick(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestDates(t *testing.T) {
	for text, want := range map[string]string{
		"my rezday is March 5th!":                   "Mar 5",
		"happy early rez day, 5 Mar 2009 right?":    "Mar 5, 2009",
		"bday party on the 5th of March":            "Mar 5",
		"birthday is 3/5 i think":                   "Mar 5 or May 3",
		"born 3/15/1990":                            "Mar 15, 1990",
		"rezday 15/3":                               "Mar 15",
		"joined 2009-03-05":                         "Mar 5, 2009",
		"rezday: mar. 5, 2009":                      "Mar 5, 2009",
		"Sept 9th and also December 25":             "Sep 9 | Dec 25",
		"my rezday is soon":                         "",
		"born on february 30":                       "", // no such day
		"rez day 7/7":                               "Jul 7",
		"birthday 05/03/09":                         "May 3, 2009 or Mar 5, 2009",
		"I joined on the 1st of jan":                "Jan 1",
		"in may 2 people came":                      "May 2", // a guess; the line is shown with it
		"Zoë's rezday is 12 Août":                   "",      // only English month names
		"happy rezday!!! (it was Feb 29 last time)": "Feb 29",
	} {
		var got []string
		for _, g := range Dates(text) {
			got = append(got, g.Label())
		}
		if s := strings.Join(got, " | "); s != want {
			t.Errorf("Dates(%q) = %q, want %q", text, s, want)
		}
	}
}

func TestKind(t *testing.T) {
	for text, want := range map[string]string{
		"my rezday is March 5th!":   "rezday",
		"Rez Day party":             "rezday",
		"she joined in 2009":        "rezday",
		"happy birthday":            "birthday",
		"bday cake":                 "birthday",
		"born in spring":            "birthday",
		"so stubborn":               "",
		"rejoined the group":        "",
		"birthdays are fun":         "",
		"res day is tomorrow":       "rezday",
		"Happy REZDAY and birthday": "rezday",
	} {
		if got := Kind(text); got != want {
			t.Errorf("Kind(%q) = %q, want %q", text, got, want)
		}
	}
	if q := Query(); q != `rezday OR "rez day" OR "res day" OR birthday OR bday OR born OR joined` {
		t.Errorf("query = %s", q)
	}
}
