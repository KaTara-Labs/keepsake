package index

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

// numbers is every row of the tables worked out from the lines, by name of
// the chat.
func (c *countsArchive) numbers() (out []string) {
	c.t.Helper()
	for _, q := range []string{
		`SELECT 'day', c.avatar, c.type, c.name, d.day, d.you, d.them, d.you_emote, d.them_emote, d.you_first || '/' || d.them_first, d.untimed, d.system, d.online
			FROM talkdays d JOIN chats c ON c.id = d.chat ORDER BY d.chat, d.day`,
		`SELECT 'hour', c.avatar, c.type, c.name, d.what, d.hour, d.n FROM talkhours d JOIN chats c ON c.id = d.chat ORDER BY d.chat, d.what, d.hour`,
		`SELECT 'cover', c.avatar, c.type, c.name, d.reason, d.n FROM talkcover d JOIN chats c ON c.id = d.chat ORDER BY d.chat, d.reason`,
		`SELECT 'count', c.avatar, c.type, c.name, d.conv, d.lines, d.first, d.last, d.notices, d.onesided FROM chatcounts d JOIN chats c ON c.id = d.chat ORDER BY d.chat`,
		`SELECT 'speaker', c.avatar, c.type, c.name, s.name, d.lines FROM confcounts d JOIN chats c ON c.id = d.chat JOIN speakers s ON s.id = d.speaker ORDER BY d.chat, s.name`,
	} {
		rows, err := c.ix.db.Query(q)
		if err != nil {
			c.t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			row, at := make([]any, len(cols)), make([]any, len(cols))
			for i := range row {
				at[i] = &row[i]
			}
			if err := rows.Scan(at...); err != nil {
				c.t.Fatal(err)
			}
			out = append(out, fmt.Sprint(row...))
		}
		if err := rows.Err(); err != nil {
			c.t.Fatal(err)
		}
		rows.Close()
	}
	return out
}

// afresh works every chat's numbers out from its lines.
func (c *countsArchive) afresh() {
	c.t.Helper()
	c.do(`INSERT OR IGNORE INTO talkdirty(chat) SELECT id FROM chats WHERE type = 'im'`)
	c.do(`DELETE FROM meta WHERE key = 'counts'`)
	c.sync()
}

// Adding to the numbers gives what working them out from every line gives,
// for every kind of line, chat after chat and check after check.
func TestAddedNumbersAreRight(t *testing.T) {
	for seed := range uint64(6) {
		rnd := rand.New(rand.NewPCG(seed, 127))
		c := newCounts(t, mixedLogs())
		chats := []string{"ivy_quillon/Lantern Cove.txt", "ivy_quillon/Lantern Cove (group).txt", "ivy_quillon/Zoe Etoile.txt",
			"ivy_quillon/Second Life.txt", "ivy_quillon/Moss Fenn.txt", "ivy_quillon/Conference with Zoe Etoile.txt",
			"ivy_quillon/zoe etoile.txt", "wren_holloway/Zoe Etoile.txt", "ivy_quillon/Ad-hoc Conference hash1234.txt", "ivy_quillon/Plain Words.txt",
			"ivy_quillon/Zoe Etoile (conflicted copy).txt", "ivy_quillon/Moss Fenn (conflicted copy).txt"}
		speakers := []string{"Ivy Quillon", "Zoe Etoile", "Lantern Cove", "Moss Fenn", "Second Life", "You", "Dov Ashcombe"}
		begun := map[string]bool{}
		for round := range 8 {
			files := map[string]string{}
			for range 1 + rnd.IntN(5) {
				var b strings.Builder
				f := chats[rnd.IntN(len(chats))]
				if !begun[f] && rnd.IntN(2) == 0 { // text before the first timestamp
					fmt.Fprintf(&b, "just text %d\n", rnd.IntN(1000))
				}
				begun[f] = true
				for range 1 + rnd.IntN(4) {
					who, n := speakers[rnd.IntN(len(speakers))], rnd.IntN(1000)
					at := fmt.Sprintf("2026/%02d/%02d %02d:%02d", 11+rnd.IntN(2), 1+rnd.IntN(3), rnd.IntN(24), rnd.IntN(60)) // few days, so most get lines again and again
					switch rnd.IntN(12) {
					case 0:
						fmt.Fprintf(&b, "[%s]  %s is online\n", at, who)
					case 1:
						fmt.Fprintf(&b, "[%s]  %s /me waves %d\n", at, who, n)
					case 2:
						fmt.Fprintf(&b, "[%s]  Your object %d has been returned\n", at, n)
					case 3:
						fmt.Fprintf(&b, "[%s]  %s: only a time %d\n", at[11:], who, n)
					case 4:
						fmt.Fprintf(&b, "[%02d/%02d/2026 10:%02d]  %s: which month %d\n", 1+rnd.IntN(28), 1+rnd.IntN(12), rnd.IntN(60), who, n)
					case 5:
						fmt.Fprintf(&b, "a line going on %d\n", n) // the line before it grows
					default:
						fmt.Fprintf(&b, "[%s]  %s: words %d\n", at, who, n)
					}
				}
				files[f] += b.String()
			}
			c.archive(files)
			c.sync()
			got := c.numbers()
			shown := c.right(fmt.Sprintf("seed %d, round %d", seed, round))
			c.afresh()
			if want := c.numbers(); !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d, round %d:\n got %s\nwant %s", seed, round, strings.Join(got, "\n     "), strings.Join(want, "\n     "))
			}
			if !reflect.DeepEqual(showAll(t, c.ix), shown) {
				t.Fatalf("seed %d, round %d: something else is shown", seed, round)
			}
		}
	}
}

// A few lines more in a long chat are added to its talk numbers without
// reading the chat again, and what the profile keeps loaded follows.
func TestTalkIsAddedTo(t *testing.T) {
	c := newCounts(t, mixedLogs())
	c.right("at first")
	chat := c.one(`SELECT id FROM chats WHERE name = 'Zoe Etoile' AND avatar = 'ivy_quillon' AND type = 'im'`)
	c.do(`UPDATE talkdays SET them = them + 1000 WHERE chat = ?`, chat) // stays only where it is added to
	c.archive(map[string]string{"ivy_quillon/Zoe Etoile.txt": "[2026/12/01 10:00]  Zoe Etoile: two\n"})
	c.sync()
	if n := c.one(`SELECT COUNT(*) FROM talkdays WHERE chat = ? AND them >= 1000`, chat); n == 0 {
		t.Error("the whole chat was read again")
	}
	c.do(`UPDATE talkdays SET them = them - 1000 WHERE chat = ? AND them >= 1000`, chat)
	if n := c.one(`SELECT them FROM talkdays WHERE chat = ? AND day = '2026-12-01'`, chat); n != 1 {
		t.Errorf("the new day has %d lines, want 1", n)
	}
	c.reopen()
	c.right("after one more line")

	// What a line of plain text counts as goes by the rest of its file.
	tx, err := c.ix.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRow(`UPDATE lines SET kind = 'raw' WHERE id = (SELECT MAX(id) FROM lines WHERE chat = ?) RETURNING id`, chat).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if done, err := talkChat(tx, int64(chat), []int64{id}); done || err != nil {
		t.Errorf("a line of plain text was added: %v %v", done, err)
	}
}
