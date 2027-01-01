// Command checkspeed times what somebody with a very long history waits for
// (v1.2.7): checks for new chats that find nothing and a few lines, and the
// pages opened right after one.
//
// Unlike -speedcheck it runs real checks, so it adds lines to the logs. It
// therefore takes only logs that scripts/makestress -big wrote, and keeps
// its archive and index in a folder of their own. It prints counts and times
// only.
//
// Run from the repository root:
//
//	go run ./scripts/makestress -big -out /tmp/big/logs
//	go run ./scripts/checkspeed -logs /tmp/big/logs -work /tmp/big/work
//
// The first run reads everything, which takes minutes; later runs with the
// same -work go straight to the checks. To have more chats than log files,
// move avatar folders out of the logs after the first run.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/sorting"
	"keepsake/internal/update"
)

func main() {
	logs := flag.String("logs", "", "chat logs written by scripts/makestress -big")
	work := flag.String("work", "", "folder for the archive and the index")
	flag.Parse()
	if *logs == "" || *work == "" {
		log.Fatal("give -logs and -work")
	}
	if _, err := os.Stat(filepath.Join(*logs, "made-up-logs")); err != nil {
		log.Fatal("these are not logs from scripts/makestress -big, and this adds lines to them")
	}
	log.SetOutput(os.Stderr)
	t := &timer{logs: *logs, data: filepath.Join(*work, "data")}
	var err error
	t.time("open Keepsake", func() string {
		t.a, err = app.Open(app.Config{LogRoots: []string{*logs}, DataDir: t.data, StateDir: filepath.Join(*work, "state"), NoAutoUpdate: true})
		check(err)
		return ""
	})
	defer t.a.Close()
	if !t.a.Index().Built() {
		t.check("first read of everything")
		check(t.a.Index().Tidy(nil))
		check(t.a.Index().MarkBuilt())
		return
	}
	t.pages("after opening")
	t.check("nothing changed")
	t.pages("after a check that found nothing")
	t.touch()
	t.check("2 busy logs touched, no new line")
	for range 2 {
		t.add(4, 3)
		t.check("7 new lines")
		t.pages("after 7 new lines")
	}
}

type timer struct {
	a          *app.App
	logs, data string
	added      int
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func (t *timer) time(what string, f func() string) {
	start := time.Now()
	note := f()
	row(what, time.Since(start), note)
}

func row(what string, took time.Duration, note string) {
	fmt.Printf("%-44s %9.1f ms  %s\n", what, float64(took.Microseconds())/1000, note)
}

// check is a check for new chats, as App.update makes one.
func (t *timer) check(what string) {
	ctx, ix := context.Background(), t.a.Index()
	fmt.Printf("\ncheck: %s\n", what)
	nb, err := archive.OpenNotebook(t.data, t.a.Computer.ID)
	check(err)
	all := time.Now()
	ix.SetDateReading(index.DateReading{})
	first, err := ix.Sync(ctx, t.data, nil)
	check(err)
	before := time.Since(all)
	ms, err := archive.LoadManifests(t.data, t.a.Computer.ID, t.a.Computer.Name)
	check(err)
	res, err := update.RunWith(ctx, []string{t.logs}, nb, ms, ix, nil, update.Options{})
	check(err)
	start := time.Now()
	ix.SetDateReading(index.DateReading{})
	s, err := ix.Sync(ctx, t.data, nil)
	check(err)
	row("  index, before", before, fmt.Sprintf("%d lines", first.Lines))
	row("  list the folders", res.ListTook, fmt.Sprintf("%d files, %d changed", res.Files, res.Changed))
	row("  read the changed files", res.ParseTook, fmt.Sprintf("%d lines", res.LinesRead))
	row("  archive", res.ArchiveTook, fmt.Sprintf("%d new lines", res.LinesAdded))
	row("  index", time.Since(start), fmt.Sprintf("%d lines", s.Lines))
	row("  all", time.Since(all), "")
}

// pages opens what the page asks for, in an order that shows the first
// time of each.
func (t *timer) pages(when string) {
	fmt.Printf("\n%s\n", when)
	now := time.Now()
	t.time("  status line", func() string {
		s, err := t.a.Status()
		check(err)
		return fmt.Sprintf("%d lines, %d chats", s.Stats.Lines, s.Stats.Chats)
	})
	var l app.Lists
	lists := func() string {
		var err error
		l, err = t.a.Lists("")
		check(err)
		return fmt.Sprintf("%d friends, %d conferences, %d groups", l.Counts[sorting.Friends], l.Counts[sorting.Conferences], l.Counts[sorting.Groups])
	}
	t.time("  lists", lists)
	t.time("  lists, again", lists)
	var friends []index.Person
	for _, p := range l.Rows {
		if p.Place == sorting.Friends {
			friends = append(friends, p)
		}
	}
	sort.SliceStable(friends, func(i, j int) bool { return friends[i].Lines > friends[j].Lines })
	t.time("  profile of the biggest friend", func() string {
		_, err := t.a.Profile(friends[0].Key, "", now)
		check(err)
		return fmt.Sprintf("%d lines", friends[0].Lines)
	})
	for _, again := range []string{"", ", again"} {
		t.time("  Calendar month"+again, func() string {
			v, err := t.a.Calendar("", 0, 0, now)
			check(err)
			return fmt.Sprintf("%d entries", len(v.Entries))
		})
	}
	for _, typed := range []string{"cob", "coba", "cobal", "cobalt", "cobalt r"} {
		t.time("  a name typed, letter "+fmt.Sprint(len(typed)), func() string {
			l, _, err := t.a.FindNames("", typed)
			check(err)
			return fmt.Sprintf("%d names", len(l.Rows))
		})
	}
	t.time("  dates not settled", func() string {
		d, err := t.a.Index().UnsettledDates()
		check(err)
		return fmt.Sprintf("%d folders", len(d))
	})
}

// busy are the biggest logs of the first avatar.
func (t *timer) busy() []string {
	avs, err := update.FindAvatars(t.logs)
	check(err)
	files, err := update.ListLogs(avs[0])
	check(err)
	sort.Slice(files, func(i, j int) bool { return files[i].Size > files[j].Size })
	return []string{files[0].Path, files[1].Path}
}

// touch makes two logs look changed without a new line.
func (t *timer) touch() {
	t.added++
	at := time.Now().Add(-time.Duration(1000-t.added) * time.Second)
	for _, p := range t.busy() {
		check(os.Chtimes(p, at, at))
	}
}

// add writes n lines to the end of each of the biggest logs.
func (t *timer) add(n ...int) {
	paths := t.busy()
	for i, k := range n {
		f, err := os.OpenFile(paths[i], os.O_APPEND|os.O_WRONLY, 0)
		check(err)
		for j := range k {
			_, err := fmt.Fprintf(f, "[%s]  Wren Holloway: one more line, number %d\n", time.Now().Format("2006/01/02 15:04"), j)
			check(err)
		}
		check(f.Close())
	}
	t.touch() // long enough ago that the newest line need not wait
}
