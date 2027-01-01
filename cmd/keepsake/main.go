// Command keepsake archives, indexes and searches Second Life chat logs
// written by the Firestorm viewer, entirely on this computer.
//
// It reads the chat log folders (never changing them), copies every line
// into its own archive in the data folder, and shows the search page in
// Keepsake's own window (on Windows and the Mac) or in the browser. It only goes
// online to look for a new version of itself, and only when the user asks
// for that (internal/appcheck): no account, no telemetry.
//
// On Windows it is built as a window program, so double-clicking it opens
// no console. Start-up problems therefore go to a plain message box and to
// keepsake.log in the settings folder; -console sends output to the
// Command Prompt it was started from, for developers.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/appcheck"
	"keepsake/internal/debugreport"
	"keepsake/internal/index"
	"keepsake/internal/instance"
	"keepsake/internal/pickfolder"
	"keepsake/internal/runfrom"
	"keepsake/internal/selftest"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/version"
	"keepsake/internal/viewers"
	"keepsake/internal/window"
)

// folderName is used for this app's own folders: the settings folder and
// the default archive in Documents.
const folderName = "Keepsake"

// The window runs on the program's main thread: Windows ties a window to
// the thread that made it, and the Mac's windows only work on the main
// thread. Locking it here, before main starts, keeps main on it.
func init() { runtime.LockOSThread() }

// computerWord is what people call the computer this is built for.
var computerWord = map[bool]string{true: "Mac", false: "PC"}[runtime.GOOS == "darwin"]

// Window sizes at normal (100%) scaling.
const minWidth, minHeight = 720, 480

// jobGrace is how long closing Keepsake waits for a running job to stop
// safely (an update finishes the file it is on, a move removes its
// unfinished copy) before closing anyway.
const jobGrace = 2 * time.Minute

type options struct {
	logs                    []string
	data, state             string
	port                    int
	noBrowser, noWindow     bool
	noUpdate, rebuild, devs bool
	// viewers replaces the folder Keepsake looks for viewers' chat
	// folders in (v0.21.1, hidden, for tests and made-up data).
	viewers []string
	// welcome opens the first-run guide even when settings exist
	// (v0.21.1, hidden, for tests).
	welcome bool
	// runFrom shows the box about running from the Downloads or a
	// temporary folder (v0.99.3, hidden, for tests).
	runFrom string
	// offscreen makes the Mac's window without showing it, and shows no
	// message boxes (v1.1.0, hidden, for tests).
	offscreen bool
}

// quiet is a test run that puts nothing on the screen.
func (o options) quiet() bool { return o.noBrowser || o.offscreen }

// hidden are options for tests only, left out of the -help list.
var hidden = map[string]bool{"viewers": true, "welcome": true, "runfrom": true, "offscreen": true}

// speedHelp is -speedcheck's line in the -help list.
const speedHelp = "make a debug report: time the slow parts on this archive, print numbers and masked shapes only (no chats, names, file names or paths), save the same text as " + debugreport.FileName + " in the settings folder, and exit. It only reads, and Keepsake must be closed"

func main() {
	var o options
	flag.Func("logs", "Firestorm chat log folder (repeat for more than one)", func(s string) error {
		o.logs = append(o.logs, s)
		return nil
	})
	flag.StringVar(&o.data, "data", "", "Keepsake data folder holding the archive (default: the one chosen in Settings, or Documents/"+folderName+")")
	flag.StringVar(&o.state, "state", "", "this computer's own folder for its settings, and its identity and search index unless moved in Settings")
	flag.IntVar(&o.port, "port", 0, "port on 127.0.0.1 to serve on (default: a free one)")
	flag.BoolVar(&o.noBrowser, "no-browser", false, "open neither Keepsake's window nor the browser, and show no messages on screen (for tests)")
	flag.BoolVar(&o.noWindow, "no-window", false, "open in the browser instead of Keepsake's own window")
	flag.BoolVar(&o.noUpdate, "no-update", false, "do not read new chat logs at launch or by themselves while open (the search index still loads the archive; Check for new chats still works)")
	flag.BoolVar(&o.rebuild, "rebuild", false, "throw away the search index and rebuild it from the archive")
	flag.BoolVar(&o.devs, "console", false, "for developers: print to the Command Prompt Keepsake was started from, and allow the window's developer tools")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Func("viewers", "for tests: look for viewers' chat folders in this folder instead of this computer's own (repeat for more than one)", func(s string) error {
		o.viewers = append(o.viewers, s)
		return nil
	})
	flag.BoolVar(&o.welcome, "welcome", false, "for tests: open the first-run guide even when settings exist (nothing is saved unless you finish it)")
	flag.Func("runfrom", "for tests: show the box about running from the \"downloads\" or a \"temp\" folder, wherever Keepsake is", func(s string) error {
		if !runfrom.Valid(s) {
			return errors.New(`give "downloads" or "temp"`)
		}
		o.runFrom = s
		return nil
	})
	flag.BoolVar(&o.offscreen, "offscreen", false, "for tests on a Mac: make Keepsake's window but show nothing on the screen")
	flag.Usage = usage
	selfTest := flag.String("selftest", "", "run the headless self-test in this empty folder, on made-up chat logs only, write selftest-report.txt there and exit (0 pass, 1 fail)")
	speed := flag.Bool("speedcheck", false, speedHelp)
	flag.Parse()

	if o.devs || *speed {
		window.AttachConsole()
	}
	if *showVersion {
		fmt.Println(version.Name, version.Version)
		return
	}
	if *selfTest != "" {
		// Nothing else runs: no settings folder, no window, no real data.
		dir, err := filepath.Abs(*selfTest)
		ok := false
		if err == nil {
			ok, err = selftest.Run(dir, os.Stdout)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "self-test could not run:", err)
			os.Exit(2)
		}
		if !ok {
			os.Exit(1)
		}
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fail(err, "", o.quiet())
	}
	if o.state == "" {
		o.state = stateDir(home, folderName)
	}
	if *speed {
		// No log, no window: nothing is written but the report.
		if err := speedCheck(o, home); err != nil {
			fmt.Fprintln(os.Stderr, "The speed check could not run: "+err.Error()+".")
			os.Exit(1)
		}
		return
	}
	logPath := openLog(o.state)
	if err := run(o, home); err != nil {
		fail(err, logPath, o.quiet())
	}
}

// speedCheck is -speedcheck (v1.2.4): the debug report that Settings, About
// makes, without opening Keepsake. It changes nothing.
func speedCheck(o options, home string) error {
	log.SetOutput(io.Discard)
	state, err := filepath.Abs(o.state)
	if err != nil {
		return err
	}
	o.state = state
	if firstRun(o.state) {
		return index.ErrNoIndex // and Acquire would make the folder
	}
	lock, err := instance.Acquire(o.state)
	if errors.Is(err, instance.ErrRunning) {
		return errors.New("Keepsake is open. Close it and try again, or press Make a debug report in Settings, About")
	}
	if err != nil {
		return err
	}
	defer lock.Unlock() // Release would also take running.json away
	cfg, err := config(o.logs, o.data, o.state, home)
	if err != nil {
		return err
	}
	cfg.ViewerBases = viewerBases(o, home)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fmt.Fprintln(os.Stderr, "Making a debug report. This can take a few minutes with a very large archive. Press Ctrl+C to stop.")
	text, err := app.SpeedCheck(ctx, cfg, func(done, total int, label string) {
		fmt.Fprintf(os.Stderr, "%3d%%  %s\n", done*100/total, label)
	})
	if errors.Is(err, context.Canceled) {
		return errors.New("it was stopped, and nothing was saved")
	}
	if err != nil {
		return err
	}
	fmt.Print(text)
	path, err := app.WriteDebugReport(cfg, o.state, text, true)
	if err != nil {
		return fmt.Errorf("the report above could not be saved: %w", err)
	}
	fmt.Fprintln(os.Stderr, "\nSaved as "+path)
	return nil
}

// openLog sends log output to keepsake.log in the settings folder (and to
// the console, if there is one). The file is kept short: when it passes
// 512 KB it becomes keepsake.old.log and a new one starts. It holds
// start-up lines and errors only, never chat text.
func openLog(dir string) string {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	path := filepath.Join(dir, "keepsake.log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 512<<10 {
		os.Rename(path, filepath.Join(dir, "keepsake.old.log"))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return ""
	}
	// The file comes first: writing to a window program's missing console
	// fails, and MultiWriter stops at the first failure.
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	log.SetFlags(log.LstdFlags)
	return path
}

// fail reports a problem that stops Keepsake and exits. Test runs
// (-no-browser) never put anything on screen.
func fail(err error, logPath string, quiet bool) {
	log.Print("stopped: ", err)
	if !quiet {
		text := "Keepsake could not start.\n\n" + err.Error()
		if logPath != "" {
			text += "\n\nDetails are in " + logPath
		}
		window.Message(version.Name, text)
	}
	os.Exit(1)
}

// run starts Keepsake.
func run(o options, home string) error {
	log.Printf("%s %s starting", version.Name, version.Version)
	lock, err := instance.Acquire(o.state)
	if errors.Is(err, instance.ErrRunning) {
		if o.quiet() {
			return errors.New("Keepsake is already running with this settings folder")
		}
		// Bring the running copy to the front instead of starting another.
		if err := instance.Show(o.state, 15*time.Second); err != nil {
			log.Print("could not reach the running copy: ", err)
			where := "on the taskbar"
			if runtime.GOOS == "darwin" {
				where = "in the Dock"
			}
			window.Message(version.Name, "Keepsake is already running. Look for its window "+where+".")
		}
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Release()

	// A truly fresh install (v0.21.1): no settings file and no computer
	// ID yet. Looked at before anything is made, so it is never wrong.
	fresh := firstRun(o.state)
	cfg, err := config(o.logs, o.data, o.state, home)
	if err != nil {
		return err
	}
	cfg.NoAutoUpdate = o.noUpdate
	cfg.AppChecker = appcheck.New()
	cfg.Welcome, cfg.ForceWelcome = fresh, o.welcome
	cfg.ViewerBases = viewerBases(o, home)
	if cfg.RunFrom = o.runFrom; cfg.RunFrom == runfrom.OK {
		cfg.RunFrom = runfrom.Here()
	}
	if cfg.RunFrom != runfrom.OK {
		log.Printf("running from a folder that may be emptied (%s): the page says so", cfg.RunFrom)
	}
	a, err := app.Open(cfg)
	if err != nil {
		return err
	}
	defer a.Close()
	if o.rebuild {
		if err := a.Rebuild(); err != nil {
			return err
		}
	}
	pickfolder.Use(window.PickFolder)
	srv, err := server.New(a, o.port)
	if err != nil {
		return err
	}
	if err := lock.Publish(srv.Port(), srv.ShowKey()); err != nil {
		log.Print("a second launch will not find this one: ", err)
	}
	fmt.Printf("%s %s\n", version.Name, version.Version)
	fmt.Println("Chat logs:", strings.Join(cfg.LogRoots, ", "))
	fmt.Println("Settings folder:", cfg.StateDir)
	fmt.Println("Data folder:", cfg.DataDir)
	fmt.Println("Open:", srv.URL())

	// Choose where the page shows: Keepsake's own window where this
	// computer has one, otherwise the browser as before.
	useWindow := !o.noBrowser && !o.noWindow
	if useWindow {
		if err := window.Available(cfg.StateDir); err != nil {
			useWindow = false
			log.Print("own window not available: ", err)
			if runtime.GOOS == "windows" {
				window.Message(version.Name, "Keepsake's own window needs Microsoft Edge WebView2, which isn't working on this PC. Keepsake will open in your browser instead.")
			}
		}
	}

	// quit ends the run, from the page's Quit button, Ctrl+C or closing
	// the window.
	var inWindow atomic.Bool
	quitCh := make(chan struct{})
	var quitOnce sync.Once
	quit := func() {
		quitOnce.Do(func() { close(quitCh) })
		window.Close()
	}
	srv.OnShow = func() {
		if inWindow.Load() {
			window.Focus()
		} else if !o.noBrowser {
			server.OpenBrowser(srv.URL())
		}
	}
	srv.OnLook = window.SetTheme
	if !o.noBrowser {
		srv.OnOpenPage = server.OpenBrowser
	}
	srv.OnQuit = quit
	// Closing Keepsake drops off its parcel first (v1.2.0), if the user
	// picked a drop-off folder and there is anything new. The window stays
	// for that and shows how far it is; Skip for now, or closing it again,
	// closes it at once. Shutting the computer down is never held up.
	beforeClose := func() bool { return a.BeginClose(quit, window.Focus) }
	srv.OnClose = beforeClose
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		<-stop
		quit()
	}()
	served := make(chan error, 1)
	go func() { served <- srv.Serve() }()

	// The index always catches up with the notebooks; -no-update only skips
	// reading the chat logs themselves. While a first setup's guide is
	// open nothing is read: its Start builds the archive (v0.21.1).
	if w := a.Welcome(); w.Show && w.Fresh {
		log.Print("first run: the welcome guide is open; nothing is read until Start")
	} else {
		a.OpenCheck(!o.noUpdate)
	}
	// While the app is open it keeps looking for new lines by itself, as
	// often as Settings says.
	autoCtx, stopAuto := context.WithCancel(context.Background())
	defer stopAuto()
	go a.KeepUpToDate(autoCtx)
	go a.ReadAhead(autoCtx)
	// Once per start, and only if the user turned it on (v0.99.9).
	go a.AutoAppCheck(autoCtx)

	if useWindow {
		inWindow.Store(true)
		set := a.Config().Settings
		var saved *window.Bounds
		if w := set.Window; w != nil {
			saved = &window.Bounds{X: w.X, Y: w.Y, W: w.W, H: w.H, Maximised: w.Maximised}
		}
		log.Print("opening the window")
		b, err := window.Run(window.Options{
			Title: version.Name, URL: srv.URL(), MinW: minWidth, MinH: minHeight, Bounds: saved,
			Theme: set.Look(), HomeDir: cfg.StateDir, DevTools: o.devs, Offscreen: o.offscreen,
			OpenExternal: func(u string) { server.OpenBrowser(u) }, Closing: beforeClose,
		})
		inWindow.Store(false)
		if b.W > 0 && b.H > 0 {
			if err := a.SaveWindow(settings.Window{X: b.X, Y: b.Y, W: b.W, H: b.H, Maximised: b.Maximised}); err != nil {
				log.Print("could not save the window's position: ", err)
			}
		}
		if err == nil {
			log.Print("window closed")
			window.Finish(func() { err = closeDown(a, srv, stopAuto) })
			return err
		}
		if o.offscreen {
			closeDown(a, srv, stopAuto)
			return err
		}
		// The window could not open, or stopped working: carry on in the
		// browser, so nothing the user was doing is lost.
		log.Print("window: ", err)
		window.Message(version.Name, "Keepsake's own window isn't working on this "+computerWord+". Keepsake will open in your browser instead.")
	}

	if !o.noBrowser {
		if err := server.OpenBrowser(srv.URL()); err != nil {
			log.Print("could not open the browser: ", err)
		}
	}
	select {
	case <-quitCh:
		log.Print("quit")
	case err := <-served:
		if err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, http.ErrServerClosed) {
			closeDown(a, srv, stopAuto)
			return err
		}
	}
	return closeDown(a, srv, stopAuto)
}

// closeDown quits cleanly: no new jobs, a running one stopped safely and
// waited for, requests under way finished, then the index closed (by the
// deferred a.Close) and the lock released.
func closeDown(a *app.App, srv *server.Server, stopAuto func()) error {
	stopAuto()
	ctx, cancel := context.WithTimeout(context.Background(), jobGrace)
	defer cancel()
	if err := a.Shutdown(ctx); err != nil {
		log.Print("a job was still stopping when Keepsake closed: ", err)
	}
	sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer scancel()
	srv.Shutdown(sctx)
	log.Print("closed")
	return nil
}

// config works out the folders. Settings chosen in the app come first; a
// command-line option overrides them for this run only, and Settings then
// shows that folder as fixed by the option rather than changing it. With
// neither, the defaults cover the usual Firestorm install.
func config(logs []string, data, state, home string) (app.Config, error) {
	set, err := settings.Load(state)
	if err != nil {
		return app.Config{}, err
	}
	standard := standardArchive(runtime.GOOS, home, firstRun(state) || set.SetupPending)
	cfg := app.Config{
		StateDir: state, IndexDir: set.IndexDir, IdentityDir: set.IdentityDir,
		DefaultDataDir: standard,
		LocalDataDir:   filepath.Join(home, folderName),
		Locked:         map[string]string{}, Settings: set,
	}
	if d := defaultLogs(home); d != "" {
		cfg.DefaultLogRoots = []string{d}
		// Firestorm keeps each avatar's teleport_history.txt in the same
		// folder, for the Travel tab (v0.19.0).
		cfg.DefaultFirestormDir = d
	}
	switch {
	case len(logs) > 0:
		cfg.LogRoots, cfg.Locked["logs"] = logs, "-logs"
		// A run pinned to its own log folders (a test) never reads the
		// real Firestorm folder for Travel either.
		cfg.DefaultFirestormDir = logs[0]
	case set.LogRootsChosen:
		cfg.LogRoots = set.LogRoots
	default:
		cfg.LogRoots = cfg.DefaultLogRoots
	}
	switch {
	case data != "":
		cfg.DataDir, cfg.Locked["data"] = data, "-data"
	case set.DataDir != "":
		cfg.DataDir = set.DataDir
	default:
		cfg.DataDir = cfg.DefaultDataDir
	}
	return cfg, nil
}

// standardArchive is where the archive goes when no folder was chosen:
// Keepsake in Documents, and on a Mac Keepsake in the user's folder
// (v1.1.0). A Mac asks the user before an app may use Documents, all of it,
// and iCloud may copy Documents to the internet; the user's own folder has
// neither.
//
// Builds before v1.1.0 used Documents on a Mac too. An archive never moves
// with a new version, so a settings folder that has been used (fresh is
// false) stays with Documents unless the new place already holds an
// archive. Documents itself is not looked at to find out.
func standardArchive(goos, home string, fresh bool) string {
	documents, own := filepath.Join(home, "Documents", folderName), filepath.Join(home, folderName)
	if goos != "darwin" {
		return documents
	}
	if fi, err := os.Stat(filepath.Join(own, "notebooks")); fresh || err == nil && fi.IsDir() {
		return own
	}
	return documents
}

// viewerBases are the folders to look for viewers' chat folders in
// (v0.21.1): -viewers if given; none for a run pinned to its own -logs
// (a test never reads the real AppData); otherwise this computer's own.
func viewerBases(o options, home string) []string {
	switch {
	case len(o.viewers) > 0:
		return o.viewers
	case len(o.logs) > 0:
		return nil
	}
	return viewers.Bases(runtime.GOOS, home, os.Getenv("APPDATA"))
}

// firstRun says whether the settings folder holds neither a settings file
// nor a computer ID: a truly fresh install, which gets the welcome guide.
func firstRun(state string) bool {
	for _, name := range []string{settings.FileName, "computer.json"} {
		if _, err := os.Stat(filepath.Join(state, name)); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	return true
}

// usage is -help's list, without the options for tests only.
func usage() {
	out := flag.CommandLine.Output()
	fmt.Fprintf(out, "Usage of %s:\n", filepath.Base(os.Args[0]))
	flag.VisitAll(func(f *flag.Flag) {
		if hidden[f.Name] {
			return
		}
		fmt.Fprintf(out, "  -%s\n    \t%s\n", f.Name, f.Usage)
	})
}

// defaultLogs returns Firestorm's standard chat log folder if it exists.
func defaultLogs(home string) string {
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		candidates = []string{filepath.Join(os.Getenv("APPDATA"), "Firestorm_x64"), filepath.Join(os.Getenv("APPDATA"), "Firestorm")}
	case "darwin":
		support := filepath.Join(home, "Library", "Application Support")
		candidates = []string{filepath.Join(support, "Firestorm_x64"), filepath.Join(support, "Firestorm")}
	default:
		candidates = []string{filepath.Join(home, ".firestorm_x64"), filepath.Join(home, ".firestorm")}
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			return c
		}
	}
	return ""
}

// stateDir picks the settings folder with the given name, in a place that
// stays on this computer. On Windows that is Local AppData, which roaming
// profiles do not copy between machines; a copied identity would make two
// computers write the same notebook.
func stateDir(home, name string) string {
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, name)
		}
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, name)
	}
	return filepath.Join(home, "."+strings.ToLower(strings.ReplaceAll(name, " ", "-")))
}
