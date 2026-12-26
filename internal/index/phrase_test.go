package index

import (
	"context"
	"testing"
)

// Quoted words are whole words, in results, counts and marks alike
// (v0.99.16). Plain words, wildcards and names in from: and in: still
// match inside words.
func TestQuotesMeanWholeWords(t *testing.T) {
	ix := buildPeople(t, map[string]string{
		"wren_holloway/Lantern Walk (group).txt": "[2026/11/20 10:00]  Tarn Ellwood: Quokka!\n" +
			"[2026/11/20 10:01]  Tarn Ellwood: two quokkas\n" +
			"[2026/11/20 10:02]  Tarn Ellwood: (quokka_den) and quokka's hat\n" +
			"[2026/11/20 10:03]  Tarn Ellwood: megaquokka\n" +
			"[2026/11/20 10:04]  Tarn Ellwood: a quökka den\n" +
			"[2026/11/20 10:05]  Tarn Ellwood: 古い灯台の下で🎉\n" +
			"[2026/11/20 10:06]  Tarn Ellwood: zq by the zqx\n",
	})
	for q, want := range map[string]int{
		`quokka`:                            5,
		`"quokka"`:                          3,
		`"QUÖKKA"`:                          3,
		`quokk*`:                            4, // wildcards see accents, as before
		`/quokkas?/`:                        4,
		`"quokka den"`:                      1,
		`"a quokka"`:                        1,
		`quokka NOT "quokka"`:               2,
		`"quokkas" OR "megaquokka"`:         2,
		`"quokka" NEAR "hat"`:               1,
		`"quokk"`:                           0,
		`"灯台"`:                              1, // no spaces between words
		`"い灯台の"`:                            1,
		`"🎉"`:                               1,
		`"zq"`:                              1, // too short for the index
		`"zqx"`:                             1,
		`zq`:                                1,
		`from:"arn Ellw" "quokka"`:          3, // part of a name is fine
		`in:"antern Wal" from:"tarn" quokk`: 5,
	} {
		page, _, err := ix.Search(context.Background(), q, Filters{}, 0, 50)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		c, err := ix.Count(context.Background(), q, Filters{})
		if err != nil || len(page.Lines) != want || c.Total != want {
			t.Errorf("%s: %d results, counted %d (%v), want %d", q, len(page.Lines), c.Total, err, want)
		}
	}
	page, _, _ := ix.Search(context.Background(), `"zq"`, Filters{}, 0, 5)
	if len(page.Lines) == 1 {
		if p := page.Lines[0].Parts; len(p) != 2 || !p[0].Hit || p[0].Text != "zq" {
			t.Errorf("only the whole word should be marked: %+v", p)
		}
	}
}
