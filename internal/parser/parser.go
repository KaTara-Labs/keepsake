// Package parser reads Firestorm chat log files into entries, and since
// v0.23.0 the date and time styles of other viewers too (see dates.go).
//
// The parser is lenient by design: it never drops a byte. Every physical line
// of the file ends up in exactly one entry's Raw field, so joining the Raw of
// all entries in order gives back the original file byte for byte. A line it
// cannot understand is kept as a continuation of the message before it
// (Firestorm writes multi-line messages that way) or, at the top of a file,
// as an entry of its own.
package parser

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Kind says what an entry is.
type Kind string

// Entry kinds. Stored in the archive, so the values must never change.
const (
	KindMessage Kind = "message" // "Name: text"
	KindEmote   Kind = "emote"   // "Name waves" (a /me action, no colon)
	KindSystem  Kind = "system"  // viewer notices: online/offline, conversation.log rows
	KindRaw     Kind = "raw"     // text with no timestamp at the top of a file
)

// DateSource says how sure we are of an entry's date.
type DateSource string

// Date sources. Stored in the archive, so the values must never change.
const (
	DateWritten  DateSource = "written"  // the line carries its own date
	DateInferred DateSource = "inferred" // from the file name or an earlier line
	DateUnknown  DateSource = "unknown"  // no clue at all
)

// Entry is one message, possibly spanning several physical lines.
type Entry struct {
	Line       int        // 1-based number of the first physical line
	Lines      int        // how many physical lines the entry covers
	Raw        string     // the exact original bytes, line endings included
	Stamp      string     // timestamp text as written inside [ ], or ""
	Date       string     // "YYYY-MM-DD", "YYYY-MM" (month only) or ""
	Time       string     // "HH:MM" or "HH:MM:SS", 24-hour, or ""
	DateSource DateSource // how Date was found
	// Speaker, Kind and Text are the frozen answer that fingerprints are
	// made of. What people see is Read's (v1.2.10).
	Speaker    string // who wrote it, "" when unknown
	Kind       Kind   // what the entry is
	Text       string // what was said, continuation lines joined with "\n"
	Occurrence int    // how many earlier entries in this file share the same key

	// DateKey (v0.23.0) stands in for Date in the entry's fingerprint when
	// set: "~" for a date like 03/04/2026 whose reading depends on the
	// day/month order, so the fingerprint follows the date as written in
	// Stamp; "~03/04/2026+1" for a line with only a time that took its date
	// from such a line (one midnight later). It is never set for the shapes
	// earlier versions read, so their fingerprints are unchanged. It is not
	// stored in the archive.
	DateKey string
}

// FingerprintDate is the date part of the entry's fingerprint: DateKey when
// set, else Date.
func (e Entry) FingerprintDate() string {
	if e.DateKey != "" {
		return e.DateKey
	}
	return e.Date
}

// Firestorm timestamps: "[2026/11/14 20:42]", "[2026/11/14 20:42:15]",
// "[2026-11-14 8:42 PM]", or time only "[20:42]" when the user switched
// dates off in the viewer.
var (
	stampFull = regexp.MustCompile(`^\[(\d{4})[/-](\d{2})[/-](\d{2}) (\d{1,2}):(\d{2})(?::(\d{2}))? ?([AaPp][Mm])?\]`)
	stampTime = regexp.MustCompile(`^\[(\d{1,2}):(\d{2})(?::(\d{2}))? ?([AaPp][Mm])?\]`)
	// Notices Firestorm writes into IM logs after the person's name.
	noticeTail = regexp.MustCompile(`^(is (Online|Offline)|has (left|entered|joined)\b)`)
)

// Speakers whose "Name: text" lines are viewer notices, not people.
var systemSpeakers = map[string]bool{"Second Life": true, "Firestorm": true}

// ============================ FROZEN FOR GOOD ============================
//
// Everything Parse works out goes into the fingerprint of every archived
// line (see archive.Fingerprint): who it says wrote a line, the text without
// that name, the date, the stamp and the occurrence number. A fingerprint is
// how Keepsake knows that it has a line already. If Parse answers anything
// else for a line than it did when that line was archived, the line looks
// new and is ARCHIVED A SECOND TIME, in every archive there is.
//
// So longestName, splitSpeaker, classify, systemSpeakers, noticeTail,
// resolveDates and countOccurrences must never change, not even where their
// answer is plainly wrong. What people see comes from Read (reader.go),
// which can be made better at any time. TestFingerprintIsFrozen and
// TestOldArchiveRecordsAreTheSame fail when this is broken: put the code
// back then, never the numbers in the tests.
//
// =========================================================================

// longestName bounds how much text before ": " can be a speaker's name, in
// bytes. That is too few for a name in fancy letters, which Read knows; here
// it is frozen.
const longestName = 64

// Parse splits a log file into entries. info comes from ClassifyFile and
// supplies the chat name and any date in the file name. selfNames are the
// avatar's own names, which help spot the avatar's emotes.
//
// Lines in the shapes of dates.go (v0.23.0) are read only until the first
// line in one of the shapes earlier versions read; see dates.go.
func Parse(data []byte, info FileInfo, selfNames []string) []Entry {
	var entries []Entry
	var dates []*StampDate // aligned with entries: a new-shape date, or nil
	open := -1             // index of the last stamped entry, which takes continuation lines
	legacy := false        // a line in an earlier version's shape was met

	for i, raw := range splitLines(data) {
		body := strings.TrimRight(raw, "\r\n")
		if i == 0 {
			body = strings.TrimPrefix(body, "\uFEFF") // byte-order mark; Raw keeps it
		}
		e, ok := parseStamped(body)
		var d *StampDate
		if ok {
			legacy = true
		} else if !legacy {
			e, d, ok = parseNewStamp(body)
		}
		if !ok {
			if open >= 0 {
				o := &entries[open]
				o.Raw += raw
				o.Lines++
				o.Text += "\n" + body
				continue
			}
			entries = append(entries, Entry{Line: i + 1, Lines: 1, Raw: raw, Kind: KindRaw, Text: body, DateSource: DateUnknown})
			dates = append(dates, nil)
			continue
		}
		e.Line, e.Lines, e.Raw = i+1, 1, raw
		entries = append(entries, e)
		dates = append(dates, d)
		open = len(entries) - 1
	}

	classify(entries, info, selfNames)
	if hasDates(dates) {
		applyDates(entries, dates, decideOrder(entries, dates, info.DateHint))
	}
	resolveDates(entries, dates, info.DateHint)
	countOccurrences(entries)
	return entries
}

func hasDates(dates []*StampDate) bool {
	for _, d := range dates {
		if d != nil {
			return true
		}
	}
	return false
}

// splitLines cuts data after every "\n", keeping the terminators so the
// pieces join back into the original bytes. A last line with no newline is
// kept as it is.
func splitLines(data []byte) []string {
	var out []string
	for len(data) > 0 {
		n := bytes.IndexByte(data, '\n') + 1
		if n == 0 {
			n = len(data)
		}
		out = append(out, string(data[:n]))
		data = data[n:]
	}
	return out
}

// parseStamped reads the timestamp at the start of a line. The text after it
// is left in Text for classify to split into speaker and message.
func parseStamped(body string) (Entry, bool) {
	if m := stampFull.FindStringSubmatch(body); m != nil {
		t, ok := clock(m[4], m[5], m[6], m[7])
		if !ok || !validDate(m[1], m[2], m[3]) {
			return Entry{}, false
		}
		return Entry{
			Stamp: m[0][1 : len(m[0])-1], Date: m[1] + "-" + m[2] + "-" + m[3], Time: t,
			DateSource: DateWritten, Text: strings.TrimLeft(body[len(m[0]):], " \t"),
		}, true
	}
	if m := stampTime.FindStringSubmatch(body); m != nil {
		t, ok := clock(m[1], m[2], m[3], m[4])
		if !ok {
			return Entry{}, false
		}
		return Entry{
			Stamp: m[0][1 : len(m[0])-1], Time: t,
			DateSource: DateUnknown, Text: strings.TrimLeft(body[len(m[0]):], " \t"),
		}, true
	}
	return Entry{}, false
}

// clock turns hour, minute, optional second and optional AM/PM into a
// 24-hour "HH:MM[:SS]" string.
func clock(h, m, s, ampm string) (string, bool) {
	hour, _ := strconv.Atoi(h)
	minute, _ := strconv.Atoi(m)
	if ampm != "" {
		if hour < 1 || hour > 12 {
			return "", false
		}
		hour %= 12
		if strings.EqualFold(ampm, "pm") {
			hour += 12
		}
	}
	if hour > 23 || minute > 59 {
		return "", false
	}
	out := fmt.Sprintf("%02d:%02d", hour, minute)
	if s != "" {
		sec, _ := strconv.Atoi(s)
		if sec > 59 {
			return "", false
		}
		out += fmt.Sprintf(":%02d", sec)
	}
	return out, true
}

func validDate(y, m, d string) bool {
	_, err := time.Parse("2006-01-02", y+"-"+m+"-"+d)
	return err == nil
}

// classify splits each stamped entry's text into speaker and message.
//
// "Name: text" is a message. A line with no colon is an emote ("Name waves")
// when it starts with a name we have seen speak in this file, the chat
// partner's name or the avatar's own name; otherwise it is a viewer notice.
// Text is left exactly as written either way.
//
// Frozen: the answer is part of the fingerprint (see longestName).
func classify(entries []Entry, info FileInfo, selfNames []string) {
	known := map[string]bool{}
	if info.Type == TypeIM {
		known[info.Chat] = true
	}
	for _, n := range selfNames {
		known[n] = true
	}
	for i := range entries {
		e := &entries[i]
		if e.Kind == KindRaw {
			continue
		}
		if info.Type == TypeConversations {
			e.Kind = KindSystem
			continue
		}
		if name, rest, ok := splitSpeaker(e.Text); ok {
			e.Speaker, e.Text, e.Kind = name, rest, KindMessage
			if systemSpeakers[name] {
				e.Kind = KindSystem
			}
			known[name] = true
		}
	}

	names := make([]string, 0, len(known))
	for n := range known {
		names = append(names, n)
	}
	// Longest first, so "Maple Fairweather" wins over "Maple".
	sort.Slice(names, func(a, b int) bool { return len(names[a]) > len(names[b]) })

	for i := range entries {
		e := &entries[i]
		if e.Kind != "" {
			continue
		}
		e.Kind = KindSystem
		for _, n := range names {
			if n != "" && strings.HasPrefix(e.Text, n) && len(e.Text) > len(n) && strings.ContainsRune(" '", rune(e.Text[len(n)])) {
				e.Speaker = n
				e.Kind = KindEmote
				if noticeTail.MatchString(strings.TrimSpace(e.Text[len(n):])) {
					e.Kind = KindSystem
				}
				break
			}
		}
	}
}

// splitSpeaker splits "Name: text" at the first ": ". The text keeps the
// rest of the first line and any continuation lines.
//
// Frozen: the answer is part of the fingerprint (see longestName).
func splitSpeaker(s string) (name, rest string, ok bool) {
	first, _, _ := strings.Cut(s, "\n")
	i := strings.Index(first, ": ")
	if i < 0 && strings.HasSuffix(first, ":") {
		i = len(first) - 1 // "Name:" with an empty message
	}
	if i <= 0 || i > longestName || strings.ContainsAny(first[:i], "[]") {
		return "", "", false
	}
	rest = strings.TrimPrefix(s[i+1:], " ")
	return first[:i], rest, true
}

// resolveDates fills in dates for time-only entries.
//
// The date carries forward from the last dated line, or starts from a full
// date in the file name. When the clock goes backwards, a carried date moves
// to the next day: that is midnight passing in a time-only log. With only a
// month in the file name the day stays unknown and Date holds "YYYY-MM".
//
// dates (v0.23.0) are the new-shape dates, aligned with entries. A line
// whose date depends on a day/month order the file did not settle passes
// no date on: the lines after it get none either (not the file name's,
// which could be wrong for them). The DateKey of a line that follows an
// order-dependent date names that date as written and the midnights since,
// so its fingerprint does not change when the order is settled.
func resolveDates(entries []Entry, dates []*StampDate, hint string) {
	var day time.Time
	if len(hint) == len("2006-01-02") {
		day, _ = time.Parse("2006-01-02", hint)
	}
	prev := ""
	carry, nights := "", 0 // the order-dependent date passed on, as written, and midnights since
	blocked := false       // the date passed on is not known
	for i := range entries {
		e := &entries[i]
		if d := dates[i]; d != nil {
			carry, nights, blocked = "", 0, e.DateSource != DateWritten
			if e.DateKey != "" {
				carry = "~" + d.Text
			}
		}
		switch {
		case e.DateSource == DateWritten:
			day, _ = time.Parse("2006-01-02", e.Date)
		case dates[i] != nil:
			day = time.Time{}
		case e.Time == "":
			// Raw entries have no clock, so they keep whatever date they had.
		case blocked:
			if prev != "" && e.Time < prev {
				nights++
			}
			e.DateKey = fmt.Sprintf("%s+%d", carry, nights)
		case !day.IsZero():
			if prev != "" && e.Time < prev {
				day = day.AddDate(0, 0, 1)
				nights++
			}
			e.Date, e.DateSource = day.Format("2006-01-02"), DateInferred
			if carry != "" {
				e.DateKey = fmt.Sprintf("%s+%d", carry, nights)
			}
		case hint != "":
			e.Date, e.DateSource = hint, DateInferred
		}
		if e.Time != "" {
			prev = e.Time
		}
	}
}

// countOccurrences numbers entries that share date, stamp, speaker and text.
// Two identical "lol" lines in the same minute are both real; the number
// keeps their fingerprints apart so neither is dropped as a duplicate, while
// a copy of the same file still produces the same numbers.
//
// Frozen: the number is part of the fingerprint (see longestName).
func countOccurrences(entries []Entry) {
	seen := map[string]int{}
	for i := range entries {
		e := &entries[i]
		k := e.FingerprintDate() + "\x00" + e.Stamp + "\x00" + e.Speaker + "\x00" + e.Text
		e.Occurrence = seen[k]
		seen[k]++
	}
}
