// Command makestress writes a large set of made-up Firestorm chat logs for
// speed and size tests.
//
// Every name and word is invented or common English, and the output is the
// same every time for the same flags, so timings from two runs (or two
// versions of the app) compare like for like. The logs include the messy
// shapes real logs have: monthly IM files, group and conference chats, nearby
// chat, seconds and AM/PM in stamps, time-only stamps, multi-line messages,
// emotes, online notices, Dropbox conflict copies and a decomposed (NFD)
// accented file name.
//
// Run from the repository root:
//
//	go run ./scripts/makestress -out /tmp/stress -mb 100
//
// With -big it writes one person's very long history instead (v1.2.7, see
// internal/madeup): many friends, a few chats with over 100,000 lines, and the same
// history once per avatar, as somebody has who was renamed or moved viewer:
//
//	go run ./scripts/makestress -big -out /tmp/big
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"keepsake/internal/madeup"
)

func main() {
	out := flag.String("out", "", "folder to write the logs into (must not exist yet)")
	mb := flag.Int("mb", 100, "approximate total size in megabytes")
	avatars := flag.Int("avatars", 2, "number of avatar folders")
	seed := flag.Uint64("seed", 1, "random seed; the same seed gives the same logs")
	big := flag.Bool("big", false, "one very long history, the same for every avatar (-mb and -avatars do not count)")
	shape := madeup.Big
	flag.IntVar(&shape.Avatars, "big-avatars", shape.Avatars, "with -big: how many avatar folders hold the history")
	flag.IntVar(&shape.Lines, "big-lines", shape.Lines, "with -big: lines in each avatar folder")
	flag.IntVar(&shape.Friends, "big-friends", shape.Friends, "with -big: friends")
	flag.Parse()
	if *out == "" {
		log.Fatal("-out is required")
	}
	if _, err := os.Stat(*out); err == nil {
		log.Fatalf("%s already exists; pick a new folder", *out)
	}
	var n madeup.Written
	var err error
	if *big {
		n, err = madeup.History(*out, *seed, shape)
	} else {
		n, err = madeup.Mixed(*out, *seed, *mb, *avatars)
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("wrote %d files, %d lines, %.1f MB to %s\n", n.Files, n.Lines, float64(n.Bytes)/(1<<20), *out)
}
