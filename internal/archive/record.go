// Package archive is the permanent store of every chat line: the notebooks.
//
// Each computer owns one notebook folder inside the shared data location and
// is the only one that ever writes to it. A notebook is a series of
// compressed, append-only chunk files plus a manifest. Chunks are written
// once under a temporary name, renamed into place, and never changed again,
// so a cloud sync service only ever sees whole new files and two computers
// can never conflict over the same file.
//
// The notebooks are the archive. The search index is a cache built from them
// and can be thrown away at any time.
package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"keepsake/internal/parser"
	"keepsake/internal/textnorm"
)

// Record types written to chunks.
const (
	TypeLine   = "line" // a chat line, stored in full
	TypeSource = "src"  // another place an already archived line was seen
)

// Record is one row of a chunk file. A line record holds everything about a
// chat line, including the raw original bytes. A source record only says
// "the line with this fingerprint also appears in this file at this line",
// so duplicate copies are listed without storing the text twice.
//
// Field names are short because they repeat on every line of every chunk;
// they are part of the file format and must not change.
type Record struct {
	T      string `json:"t"`
	FP     string `json:"fp"`
	Avatar string `json:"av"`   // avatar folder name, accents composed
	File   string `json:"file"` // log file name inside the avatar folder, accents composed
	Line   int    `json:"ln"`   // 1-based line number in that file

	Chat       string `json:"chat,omitempty"`
	ChatType   string `json:"ct,omitempty"`
	Copy       string `json:"copy,omitempty"` // sync-copy marker of the file, if any
	Lines      int    `json:"nl,omitempty"`   // physical lines the entry spans
	Stamp      string `json:"st,omitempty"`
	Date       string `json:"d,omitempty"`
	Time       string `json:"tm,omitempty"`
	DateSource string `json:"ds,omitempty"`
	Speaker    string `json:"who,omitempty"`
	Kind       string `json:"k,omitempty"`
	Text       string `json:"x,omitempty"`
	Raw        string `json:"raw,omitempty"`
}

// Fingerprint identifies a chat line independently of which file it was read
// from, so the same line in a conflict copy, a per-device copy or another
// computer's logs is recognised as a duplicate.
//
// It covers the avatar (two avatars talking to the same person are separate
// conversations), the chat, the date and timestamp as written, the speaker,
// the text, and the entry's occurrence number (so two identical lines in the
// same minute are both kept). It deliberately leaves out the line number, the
// file name and the line ending, which differ between copies of one log.
//
// The date is the entry's FingerprintDate (v0.23.0): its Date, except for
// a date like 03/04/2026 whose day/month order the file did not settle,
// which is fingerprinted as written. So the user's answer to "Is that 3
// April or March 4?" never changes a fingerprint. Every shape earlier
// versions read is fingerprinted exactly as before.
//
// FROZEN FOR GOOD. Any other answer for any line, from a change here, in the
// parser (see the note at its longestName) or in textnorm.Key, makes lines
// that are archived already look new, and they are archived twice. The
// fingerprint of an archived line is the one in its record: it is never
// worked out again from the record, which does not hold all it is made of
// (the occurrence number, for one).
func Fingerprint(avatar string, info parser.FileInfo, e parser.Entry) string {
	h := sha256.New()
	for _, part := range []string{
		textnorm.Key(avatar), textnorm.Key(info.Chat), string(info.Type),
		e.FingerprintDate(), e.Stamp, e.Speaker, e.Text, strconv.Itoa(e.Occurrence),
	} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	// 128 bits is far beyond any chance of collision for chat archives and
	// halves the size of every stored fingerprint.
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// LineRecord builds the archive record for a parsed entry.
func LineRecord(avatar, file string, info parser.FileInfo, e parser.Entry) Record {
	return Record{
		T: TypeLine, FP: Fingerprint(avatar, info, e),
		Avatar: textnorm.Compose(avatar), File: textnorm.Compose(file), Line: e.Line,
		Chat: info.Chat, ChatType: string(info.Type), Copy: info.Copy,
		Lines: e.Lines, Stamp: e.Stamp, Date: e.Date, Time: e.Time,
		DateSource: string(e.DateSource), Speaker: e.Speaker, Kind: string(e.Kind),
		Text: e.Text, Raw: e.Raw,
	}
}

// SourceRecord notes that an archived line was also found at file:line.
func SourceRecord(fp, avatar, file string, line int) Record {
	return Record{T: TypeSource, FP: fp, Avatar: textnorm.Compose(avatar), File: textnorm.Compose(file), Line: line}
}
