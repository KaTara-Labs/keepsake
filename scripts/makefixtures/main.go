// Command makefixtures writes the made-up Firestorm logs in testdata/logs.
//
// Every name and line here is invented. The files are generated rather than
// typed by hand because several tests depend on exact bytes: Windows line
// endings, a byte-order mark, and a file name spelled in decomposed (NFD)
// Unicode, which editors tend to "fix" silently.
//
// Run from the repository root:  go run ./scripts/makefixtures
package main

import (
	"log"
	"os"
	"path/filepath"
)

const root = "testdata/logs"

var files = []struct{ avatar, name, text string }{
	// Monthly IM log: full dates, a multi-line message, an emote, a notice,
	// a message with a colon inside it, and two identical "lol" lines in the
	// same minute that are both real.
	{"wren_holloway", "Maple Fairweather-2026-11.txt", "" +
		"[2026/11/14 20:38]  Maple Fairweather: did you see the new sim opened up?\n" +
		"[2026/11/14 20:39]  Wren Holloway: not yet! is it pretty\n" +
		"[2026/11/14 20:40]  Maple Fairweather: very. lots of fog and little cottages\n" +
		"[2026/11/14 20:42]  Maple Fairweather: okay meet at the lighthouse around 8, bring the new boots\n" +
		"[2026/11/14 20:42]  Wren Holloway: perfect, I will be there\n" +
		"[2026/11/14 20:43]  Maple Fairweather waves from the dock\n" +
		"[2026/11/14 20:44]  Maple Fairweather: packing list:\n" +
		"warm coat\n" +
		"lantern\n" +
		"\n" +
		"the good boots\n" +
		"[2026/11/14 20:45]  Wren Holloway: lol\n" +
		"[2026/11/14 20:45]  Wren Holloway: lol\n" +
		"[2026/11/14 20:46]  Maple Fairweather: note: the ferry leaves at 9\n" +
		"[2026/11/14 23:10]  Maple Fairweather is Offline\n"},
	{"wren_holloway", "Maple Fairweather-2026-10.txt", "" +
		"[2026/10/30 23:00]  Maple Fairweather: remember the pier with the string lights?\n" +
		"[2026/10/30 23:01]  Wren Holloway: the one near the fog sim\n" +
		"[2026/10/30 23:03]  Wren Holloway: we never did find that lighthouse on the map did we\n"},
	// Dropbox conflict copy: an older, shorter version of the November file
	// plus one line that only exists here. The shared lines must collapse;
	// the extra line must be kept.
	{"wren_holloway", "Maple Fairweather-2026-11 (Wren Holloway's conflicted copy 2026-11-15).txt", "" +
		"[2026/11/14 20:38]  Maple Fairweather: did you see the new sim opened up?\n" +
		"[2026/11/14 20:39]  Wren Holloway: not yet! is it pretty\n" +
		"[2026/11/14 20:41]  Wren Holloway: only in the conflict copy: bring tea\n"},
	// Group log with seconds in the stamps.
	{"wren_holloway", "Midnight Market (group)-2026-11.txt", "" +
		"[2026/11/09 14:10:05]  Juniper Vale: reminder: early access starts in five\n" +
		"[2026/11/09 14:12:41]  Sable Rook: is the gacha open too?\n" +
		"[2026/11/09 14:15:00]  Juniper Vale: sale starts at the lighthouse sim, boots and coats 50% off\n" +
		"[2026/11/09 14:17:30]  Sable Rook: save me a coat in the grey\n" +
		"[2026/11/09 14:18:02]  Market Helper bot: Welcome! Type /help for commands\n"},
	{"wren_holloway", "Conference 4f1c9a2e.txt", "" +
		"[2026/11/02 19:00]  Juniper Vale: thanks for joining, everyone\n" +
		"[2026/11/02 19:01]  Cobalt Quill: happy to be here\n" +
		"[2026/11/02 19:02]  Wren Holloway: same! where is the meetup?\n"},
	// Nearby chat, time-only stamps (dates switched off in the viewer),
	// crossing midnight. Starts with a byte-order mark and a stray line
	// with no timestamp.
	{"wren_holloway", "chat-2026-11-20.txt", "" +
		"\uFEFFLogging started\n" +
		"[23:58]  Sable Rook: almost midnight\n" +
		"[23:59]  Wren Holloway: make a wish\n" +
		"[00:01]  Sable Rook: happy tomorrow\n"},
	// Accented name in composed (NFC) form...
	{"wren_holloway", "Zoë Ashgrove.txt", "" +
		"[2026/11/01 10:00]  Zoë Ashgrove: café at the harbour?\n" +
		"[2026/11/01 10:02]  Wren Holloway: yes please\n"},
	// ...and a OneDrive per-device copy of it named in decomposed (NFD) form.
	{"wren_holloway", "Zoe\u0308 Ashgrove-DESKTOP-7Q2K9LM.txt", "" +
		"[2026/11/01 10:00]  Zoë Ashgrove: café at the harbour?\n" +
		"[2026/11/01 10:02]  Wren Holloway: yes please\n" +
		"[2026/11/01 10:05]  Zoë Ashgrove: see you in ten\n"},
	// Windows line endings and a 12-hour clock.
	{"wren_holloway", "Cobalt Quill.txt", "" +
		"[2026/09/12 8:05 PM]  Cobalt Quill: are you coming to the dance?\r\n" +
		"[2026/09/12 8:06 PM]  Wren Holloway: on my way, boots on\r\n" +
		"[2026/09/12 12:15 AM]  Cobalt Quill: that was fun\r\n"},
	{"wren_holloway", "conversation.log", "" +
		"[2026/11/14 20:38] 0 1 0 Maple Fairweather| 1d2c3b4a-0000-4000-8000-000000000001 0\n" +
		"[2026/11/09 14:10] 1 0 2 Midnight Market| 1d2c3b4a-0000-4000-8000-000000000002 0\n"},
	{"orla_penhallow", "Rowan Ellery-2026-10.txt", "" +
		"[2026/10/02 18:26]  Rowan Ellery: did you get the shots from sunset?\n" +
		"[2026/10/02 18:27]  Orla Penhallow: yes, uploading now\n" +
		"[2026/10/02 18:30]  Orla Penhallow: the lighthouse photo came out great\n" +
		"[2026/10/02 18:31]  Rowan Ellery: send the big version when you can\n"},
	{"orla_penhallow", "Wren Holloway-2026-11.txt", "" +
		"[2026/11/16 09:00]  Wren Holloway: morning! coffee at the lighthouse?\n" +
		"[2026/11/16 09:01]  Orla Penhallow: always\n"},
}

func main() {
	if err := os.RemoveAll(root); err != nil {
		log.Fatal(err)
	}
	for _, f := range files {
		dir := filepath.Join(root, f.avatar)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.text), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
