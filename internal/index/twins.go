package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/binary"
	"hash/maphash"
	"slices"
	"sync"
)

// The same history under several avatars (v1.2.8), for the debug report:
// who was renamed, or read a copy of their logs, may have every chat once
// per avatar. This only counts; nothing is changed or offered.

// Twins says how much of the index is there under more than one avatar.
type Twins struct {
	Avatars int
	// Lines are the messages and emotes with a date and a time that are the
	// same (time, speaker and text) under another avatar too, every copy
	// counted; Once is how many there would be with each counted once, and
	// Chats how many chats hold them. Viewer notices are left out: two
	// avatars who are online together are told the same.
	Lines, Once, Chats int
	// Private are those of Lines in private chats, in PrivateChats chats.
	// Two avatars in one group or at one place have the same lines for that
	// reason alone; in private chats only a copy does.
	Private, PrivateChats int
	// Named are the chats with a chat of the same name and type under
	// another avatar, of AllChats.
	Named, AllChats int
}

// twinLine is a line as far as it is compared: a hash of its time, speaker
// and text, and its chat.
type twinLine struct {
	sum  uint64
	chat int32
}

// twinReaders is how many connections share the reading.
const twinReaders = 4

// Twins reads every line once. For ten million lines it needs some 160 MB
// of memory while it runs.
func (ix *Index) Twins(ctx context.Context) (Twins, error) {
	chats, err := loadChats(ix.db)
	if err != nil {
		return Twins{}, err
	}
	var out Twins
	avatars := map[string]int32{}
	of, private := map[int32]int32{}, map[int32]bool{} // by chat
	type name struct{ typ, key string }
	under := map[name]map[int32]bool{}
	convs := map[int64]name{}
	for _, c := range chats {
		av, ok := avatars[c.avatarKey]
		if !ok {
			av = int32(len(avatars))
			avatars[c.avatarKey] = av
		}
		of[int32(c.id)], private[int32(c.id)] = av, c.typ == "im"
		n := name{c.typ, c.key}
		if under[n] == nil {
			under[n] = map[int32]bool{}
		}
		under[n][av] = true
		if _, ok := convs[c.conv]; !ok {
			convs[c.conv] = n // spellings of one chat are one chat
		}
	}
	out.Avatars, out.AllChats = len(avatars), len(convs)
	for _, n := range convs {
		if len(under[n]) > 1 {
			out.Named++
		}
	}
	if len(avatars) < 2 {
		return out, nil
	}
	lines, err := ix.twinLines(ctx)
	if err != nil {
		return Twins{}, err
	}
	slices.SortFunc(lines, func(a, b twinLine) int { return cmp.Compare(a.sum, b.sum) })
	conv := map[int32]int64{}
	for _, c := range chats {
		conv[int32(c.id)] = c.conv
	}
	in, inPrivate := map[int64]bool{}, map[int64]bool{}
	for len(lines) > 0 {
		n, more := 1, false
		for n < len(lines) && lines[n].sum == lines[0].sum {
			more = more || of[lines[n].chat] != of[lines[0].chat]
			n++
		}
		if more {
			out.Once++
			out.Lines += n
			for _, l := range lines[:n] {
				in[conv[l.chat]] = true
				if private[l.chat] {
					out.Private++
					inPrivate[conv[l.chat]] = true
				}
			}
		}
		lines = lines[n:]
	}
	out.Chats, out.PrivateChats = len(in), len(inPrivate)
	return out, nil
}

func (ix *Index) twinLines(ctx context.Context) ([]twinLine, error) {
	var last int64
	if err := ix.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM lines`).Scan(&last); err != nil {
		return nil, err
	}
	seed := maphash.MakeSeed()
	parts, errs := make([][]twinLine, twinReaders), make([]error, twinReaders)
	var wg sync.WaitGroup
	for i := range parts {
		wg.Go(func() {
			parts[i], errs[i] = ix.readTwins(ctx, seed, last*int64(i)/twinReaders, last*int64(i+1)/twinReaders)
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return slices.Concat(parts...), nil
}

func (ix *Index) readTwins(ctx context.Context, seed maphash.Seed, from, to int64) ([]twinLine, error) {
	rows, err := ix.db.QueryContext(ctx, `SELECT chat, speaker, day, time, text FROM lines
		WHERE id > ? AND id <= ? AND kind IN ('message', 'emote') AND length(day) = 10 AND time <> ''`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]twinLine, 0, to-from)
	var h maphash.Hash
	h.SetSeed(seed)
	var day, clock, text sql.RawBytes
	for rows.Next() {
		var l twinLine
		var speaker uint64
		if err := rows.Scan(&l.chat, &speaker, &day, &clock, &text); err != nil {
			return nil, err
		}
		h.Reset()
		h.Write(binary.LittleEndian.AppendUint64(nil, speaker))
		h.Write(day)
		h.Write(clock)
		h.WriteByte(0)
		h.Write(text)
		l.sum = h.Sum64()
		out = append(out, l)
	}
	return out, rows.Err()
}
