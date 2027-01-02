// Command checkspeed is the speed guard (internal/speedguard) on a history as
// large as a real one: it times what somebody with a very long history waits
// for, checks for new chats and the pages opened after one, and says what is
// over its limit (v1.2.8; the times alone since v1.2.7).
//
// Unlike -speedcheck it runs real checks, so it adds lines to the logs. It
// therefore takes only logs that scripts/makestress -big wrote, and keeps
// its archive and index in a folder of their own. It prints counts and times
// only, and ends with exit code 1 when something is over its limit.
//
// Run from the repository root:
//
//	go run ./scripts/makestress -big -out /tmp/big/logs
//	go run ./scripts/checkspeed -logs /tmp/big/logs -work /tmp/big/work
//
// The first run reads everything, which takes minutes; later runs with the
// same -work go straight to the checks. To compare two versions, copy the
// -logs and -work folders after the first run and give each version a copy.
// With -small it makes and measures the small history of go test, in a few
// seconds and without -logs.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"keepsake/internal/madeup"
	"keepsake/internal/speedguard"
)

func main() {
	logs := flag.String("logs", "", "chat logs written by scripts/makestress -big")
	work := flag.String("work", "", "folder for the archive and the index")
	small := flag.Bool("small", false, "the small history go test uses, made in a new folder in -work")
	flag.Parse()
	if *work == "" || (*logs == "") == !*small {
		log.Fatal("give -work, and -logs or -small")
	}
	log.SetOutput(os.Stderr)
	limits := speedguard.FullLimits
	if *small {
		limits = speedguard.SmallLimits
		check(os.MkdirAll(*work, 0o755))
		dir, err := os.MkdirTemp(*work, "small-")
		check(err)
		*logs, *work = filepath.Join(dir, "logs"), filepath.Join(dir, "work")
		_, err = madeup.History(*logs, 1, speedguard.Small)
		check(err)
	}
	over := 0
	g, err := speedguard.New(*logs, *work, limits, func(r speedguard.Result) {
		fmt.Println(r)
		if o := r.Over(); o != "" {
			over++
			fmt.Printf("    TOO SLOW: %s\n", o)
		}
	})
	check(err)
	start := time.Now()
	check(g.Fill())
	pages, err := g.Pages()
	check(err)
	fmt.Printf("ready after %v, the index has %d pages\n", time.Since(start).Round(time.Millisecond), pages)
	check(g.Run())
	if over > 0 {
		fmt.Printf("%d over the limit\n", over)
		os.Exit(1)
	}
	fmt.Println("everything is within its limit")
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
