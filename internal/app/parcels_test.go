package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/parcel"
	"keepsake/internal/profiles"
	"keepsake/internal/reset"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
)

// parcelPair is two made-up computers with an archive each and one drop-off
// folder. The first has the made-up logs, the second one chat of its own.
func parcelPair(t *testing.T) (a, b *App, dirB, box string) {
	t.Helper()
	a, _ = openProfileApp(t)
	dirB, box = t.TempDir(), t.TempDir()
	b = openB(t, dirB, writeLogB(t, dirB, "Wren Alder", "the ferry leaves at noon"))
	b.StartUpdate(true)
	wait(t, b)
	return a, b, dirB, box
}

func writeLogB(t *testing.T, dir, who, text string) string {
	t.Helper()
	logs := filepath.Join(dir, "logs")
	os.MkdirAll(filepath.Join(logs, "ivo_lark"), 0o755)
	line := "[2025/03/04 10:15]  " + who + ": " + text + "\n"
	if err := os.WriteFile(filepath.Join(logs, "ivo_lark", strings.ToLower(strings.ReplaceAll(who, " ", "_"))+".txt"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	return logs
}

func openB(t *testing.T, dir, logs string) *App {
	t.Helper()
	b, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		DefaultDataDir: filepath.Join(dir, "data"), LogRoots: []string{logs}, DefaultLogRoots: []string{logs}, Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

func use(t *testing.T, a *App, box string) {
	t.Helper()
	if _, err := a.SetParcelFolder(box, true); err != nil {
		t.Fatal(err)
	}
}

func syncOK(t *testing.T, a *App) *ParcelDone {
	t.Helper()
	if err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if r.Job != "parcel" || !r.OK || r.Parcels == nil {
		t.Fatalf("sync: %+v %+v", r, r.Parcels)
	}
	return r.Parcels
}

func only(t *testing.T, a *App) ParcelComputer {
	t.Helper()
	s := a.parcelStatus()
	if s == nil || len(s.Computers) != 1 {
		t.Fatalf("parcels: %+v", s)
	}
	return s.Computers[0]
}

// TestParcelRoundTrip: one computer drops off, the other asks, picks up,
// and drops off its own; both then have everything, and neither has
// written in the other's folder or in any chat log.
func TestParcelRoundTrip(t *testing.T) {
	a, b, dirB, box := parcelPair(t)
	logsB := tree(t, filepath.Join(dirB, "logs"))
	if _, err := a.Decide(Decision{Action: "move", Key: "bryn hale", To: sorting.Hidden}, now); err != nil {
		t.Fatal(err)
	}
	use(t, a, box)
	if d := syncOK(t, a); !d.Arrived.empty() {
		t.Errorf("something arrived from an empty folder: %+v", d.Arrived)
	}
	use(t, b, box)
	before := hits(t, b, "stubborn")
	if d := syncOK(t, b); !d.Arrived.empty() {
		t.Errorf("a stranger's parcel was picked up: %+v", d.Arrived)
	}
	c := only(t, b)
	if c.Status != parcel.Ask || c.ID != a.Computer.ID || hits(t, b, "stubborn") != before {
		t.Fatalf("B was not asked first: %+v", c)
	}
	if err := b.AnswerParcel(c.ID, true); err != nil {
		t.Fatal(err)
	}
	got := syncOK(t, b).Arrived
	if got.Lines == 0 || got.Chats == 0 || !got.Yours {
		t.Errorf("counts: %+v", got)
	}
	if n := hits(t, b, "stubborn"); n != hits(t, a, "stubborn") || n == 0 {
		t.Errorf("B finds %d stubborn lines, A %d", n, hits(t, a, "stubborn"))
	}
	if got := tabOf(t, b, "bryn hale"); got != sorting.Hidden {
		t.Errorf("B shows Bryn in %q", got)
	}
	if d := syncOK(t, b); !d.Arrived.empty() {
		t.Errorf("the same parcel arrived twice: %+v", d.Arrived)
	}

	// And back: the parcel B dropped off is asked about on A.
	syncOK(t, a)
	if err := a.AnswerParcel(b.Computer.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := syncOK(t, a).Arrived; got.Lines != 1 || got.Chats != 1 {
		t.Errorf("back on A: %+v", got)
	}
	if hits(t, a, "ferry") == 0 {
		t.Error("A does not find B's line")
	}
	sameTree(t, "B's logs", logsB, tree(t, filepath.Join(dirB, "logs")))
	boxed, err := os.ReadDir(filepath.Join(box, parcel.FolderName))
	if err != nil || len(boxed) != 2 {
		t.Errorf("drop-off folder: %v %v", boxed, err)
	}

	// Notes on one friend from both computers: both show.
	if _, err := a.SaveNotes("tamsin reed", profiles.Notes{Notes: "met at the pier"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SaveNotes("tamsin reed", profiles.Notes{Notes: "likes tea"}, now); err != nil {
		t.Fatal(err)
	}
	syncOK(t, a)
	syncOK(t, b)
	m := mine(t, b, "tamsin reed")
	if m.Notes.Notes != "likes tea" || len(m.Joined) != 1 || m.Joined[0].Notes.Notes != "met at the pier" {
		t.Errorf("B's card: %+v", m)
	}
}

func fastClosing(t *testing.T) {
	l, f, s := landedFor, failedFor, secondClose
	landedFor, failedFor, secondClose = 10*time.Millisecond, 10*time.Millisecond, 0
	t.Cleanup(func() { landedFor, failedFor, secondClose = l, f, s })
}

// closeApp closes as the window does and gives the phases the page saw.
func closeApp(t *testing.T, a *App) (held bool, phases []string) {
	t.Helper()
	done := make(chan struct{})
	seen := make(chan []string, 1)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		var all []string
		for n := 0; ; {
			st := a.Closing(ctx, n)
			if st.N == n {
				seen <- all
				return
			}
			n = st.N
			if len(all) == 0 || all[len(all)-1] != st.Phase {
				all = append(all, st.Phase)
			}
		}
	}()
	if !a.BeginClose(func() { close(done) }, nil) {
		return false, nil
	}
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("Keepsake never closed")
	}
	stop()
	return true, <-seen
}

func TestCloseDropsOff(t *testing.T) {
	fastClosing(t)
	a, _, _, box := parcelPair(t)
	if held, _ := closeApp(t, a); held {
		t.Error("held up with the parcel drop off")
	}
	use(t, a, box)
	// A line written since the last check goes along.
	f, err := os.OpenFile(filepath.Join(a.Config().LogRoots[0], "ivo_lark", "Bryn Hale.txt"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("[2026/04/02 11:00]  Bryn Hale: marmalade before closing\n")
	f.Close()
	_, phases := closeApp(t, a)
	if hits(t, a, "marmalade") != 1 {
		t.Error("the last line was not read before the drop-off")
	}
	if got := strings.Join(phases, " "); !strings.Contains(got, "dropping") && !strings.Contains(got, "landed") {
		t.Errorf("phases %q", got)
	}
	if _, err := os.Stat(filepath.Join(box, parcel.FolderName, a.Computer.ID, parcel.ListName)); err != nil {
		t.Error("nothing was dropped off:", err)
	}
	if parcel.News(box, a.parcelSource(a.Config()), a.parcels.rec.Get()) {
		t.Error("there is still something new after the drop-off")
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Error(err)
	}
}

// Nothing new: it closes with no splash.
func TestCloseNothingNew(t *testing.T) {
	fastClosing(t)
	a, _, _, box := parcelPair(t)
	use(t, a, box)
	syncOK(t, a)
	shown := false
	done := make(chan struct{})
	if !a.BeginClose(func() { close(done) }, func() { shown = true }) {
		t.Fatal("not asked")
	}
	<-done
	if shown {
		t.Error("the splash showed with nothing new")
	}
}

// The folder is gone: it says so, closes by itself, and keeps the parcel
// for next time.
func TestCloseFolderMissing(t *testing.T) {
	fastClosing(t)
	a, _, _, box := parcelPair(t)
	use(t, a, box)
	away := box + "-away"
	if err := os.Rename(box, away); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(away) })
	_, phases := closeApp(t, a)
	if got := strings.Join(phases, " "); !strings.Contains(got, "failed") {
		t.Errorf("phases %q", got)
	}
	if s := a.parcelStatus(); s.Problem == "" || strings.Contains(s.Problem, box) {
		t.Errorf("problem: %q", s.Problem)
	}
	if _, err := os.Stat(box); err == nil {
		t.Error("Keepsake made the missing folder itself")
	}
	os.Rename(away, box)
	if !parcel.News(box, a.parcelSource(a.Config()), a.parcels.rec.Get()) {
		t.Error("the parcel was not kept for next time")
	}
}

// Skip for now, and closing a second time, both close at once.
func TestCloseSkip(t *testing.T) {
	fastClosing(t)
	failedFor = time.Hour // a splash that would stay
	a, b, _, box := parcelPair(t)
	for _, x := range []*App{a, b} {
		use(t, x, box)
	}
	os.RemoveAll(box)
	for i, skip := range []func(){a.SkipParcel, func() { b.BeginClose(func() {}, nil) }} {
		x := []*App{a, b}[i]
		done := make(chan struct{})
		if !x.BeginClose(func() { close(done) }, nil) {
			t.Fatal("not asked")
		}
		for x.Closing(context.Background(), 0).Phase != "failed" {
			time.Sleep(5 * time.Millisecond)
		}
		skip()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("still open after a skip")
		}
	}
}

// Delete everything: the copies picked up go, the drop-off folder is not
// touched, and picking it again brings nothing back without asking.
func TestDeleteEverythingAndParcels(t *testing.T) {
	a, b, dirB, box := parcelPair(t)
	use(t, a, box)
	syncOK(t, a)
	use(t, b, box)
	syncOK(t, b)
	if err := b.AnswerParcel(a.Computer.ID, true); err != nil {
		t.Fatal(err)
	}
	syncOK(t, b)
	boxed := tree(t, box)
	v, err := b.PreviewReset(reset.Everything)
	if err != nil || v.Refused != "" || v.ParcelFolder == "" || v.PickedUp == 0 || len(v.LeftAlone) != 0 {
		t.Fatalf("preview: %v %+v", err, v)
	}
	if err := b.StartReset(reset.Everything, "Delete"); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, b); !r.OK {
		t.Fatalf("reset: %+v", r)
	}
	sameTree(t, "drop-off folder", boxed, tree(t, box))
	if left := tree(t, filepath.Join(dirB, "data")); len(left) != 0 {
		t.Errorf("left in the archive: %v", left)
	}
	if b.parcelStatus() != nil {
		t.Error("the parcel drop is still on")
	}
	if _, err := os.Stat(filepath.Join(dirB, "state", parcel.StateName)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the record of parcels stayed:", err)
	}
	use(t, b, box)
	syncOK(t, b)
	if hits(t, b, "stubborn") != 0 {
		t.Error("the deleted chats came back by themselves")
	}
	for _, c := range b.parcelStatus().Computers {
		if c.Status != parcel.Ask {
			t.Errorf("%s: %q, want it asked about again", c.ID, c.Status)
		}
	}
}

// Reset settings turns it off but remembers which computers are yours.
func TestResetSettingsAndParcels(t *testing.T) {
	a, b, dirB, box := parcelPair(t)
	use(t, a, box)
	syncOK(t, a)
	use(t, b, box)
	syncOK(t, b)
	if err := b.AnswerParcel(a.Computer.ID, true); err != nil {
		t.Fatal(err)
	}
	b.StartReset(reset.Settings, "Delete")
	if r := waitJob(t, b); !r.OK {
		t.Fatalf("reset: %+v", r)
	}
	if b.parcelStatus() != nil {
		t.Error("still on")
	}
	if _, err := os.Stat(filepath.Join(dirB, "state", parcel.StateName)); err != nil {
		t.Error(err)
	}
	use(t, b, box)
	if d := syncOK(t, b); d.Arrived.Lines == 0 {
		t.Error("asked again about a computer already known")
	}
}

// The drop-off folder is kept apart from Keepsake's own folders and the
// chat logs, whichever is inside the other, and a cloud folder needs a yes.
func TestParcelFolderRefused(t *testing.T) {
	a, b, dirB, _ := parcelPair(t)
	cfg := b.Config()
	for _, p := range []string{cfg.DataDir, filepath.Join(cfg.DataDir, "notebooks"), cfg.StateDir, cfg.LogRoots[0], filepath.Join(dirB, "not there"), "relative"} {
		if _, err := b.SetParcelFolder(p, true); err == nil {
			t.Errorf("accepted %s", p)
		}
	}
	cloud := filepath.Join(t.TempDir(), "Dropbox", "drop")
	os.MkdirAll(cloud, 0o755)
	var ce *CloudError
	if _, err := a.SetParcelFolder(cloud, false); !errors.As(err, &ce) || a.parcelStatus() != nil {
		t.Errorf("a cloud folder without a yes: %v", err)
	}
	if _, err := a.SetParcelFolder(cloud, true); err != nil || a.parcelStatus().Cloud != "Dropbox" {
		t.Errorf("a cloud folder after a yes: %v", err)
	}
	if err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}
	waitJob(t, a)
	if err := a.StopParcels(); err != nil || a.parcelStatus() != nil {
		t.Error("not turned off", err)
	}
	if a.SyncNow() == nil {
		t.Error("a sync started with no folder")
	}
}

// A pick-up when Keepsake opens, with no drop-off.
func TestParcelAtOpen(t *testing.T) {
	a, b, dirB, box := parcelPair(t)
	use(t, a, box)
	syncOK(t, a)
	use(t, b, box)
	syncOK(t, b)
	b.AnswerParcel(a.Computer.ID, true)
	cfg := b.Config()
	b.Close()
	c, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.OpenCheck(false)
	st := wait(t, c)
	if st.Parcels == nil || st.Parcels.Arrived == nil || st.Parcels.Arrived.Lines == 0 || hits(t, c, "stubborn") == 0 {
		t.Errorf("nothing picked up at open: %+v", st.Parcels)
	}
	writeLogB(t, dirB, "Nell Gorse", "an unread line")
}
