package app

import (
	"context"
	"log"
	"time"
)

// ReadAhead gets ready, once per start, what the first profile and the first
// Calendar month need (v1.2.7): with millions of lines that is seconds of
// reading, better done before anybody waits for it. It starts when the
// check at launch has ended, shows nothing, writes nothing, and a failure
// (the index was closed or swapped meanwhile) only means the page reads it
// when it is opened, as before. Only the real program calls it.
func (a *App) ReadAhead(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ready := false; !ready; {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.mu.Lock()
		busy, closing, built := a.running || a.ask != nil, a.closing, a.ix.Built()
		a.mu.Unlock()
		if closing {
			return
		}
		ready = !busy && built
	}
	start := time.Now()
	if _, _, n, err := a.calendarFriends("", true); err != nil {
		log.Print("reading ahead: not finished, the pages read it when they are opened")
	} else {
		log.Printf("reading ahead: ready in %d ms (%d friends)", time.Since(start).Milliseconds(), n.friends)
	}
}
