// Package server shows the app in a web browser on this computer only.
//
// It listens on 127.0.0.1 at a random port and accepts nothing from the
// network, and it never goes online itself: only package appcheck does. Two more locks keep other web pages and programs out:
//
//   - Host check: requests must name 127.0.0.1 or localhost with our port.
//     This stops "DNS rebinding", where a web site points its own name at
//     127.0.0.1 to reach local servers.
//   - Per-run token: the browser is opened with a secret in the address,
//     exchanged for a cookie that only this browser holds. The cookie is
//     SameSite=Strict, so other sites cannot make the browser send it.
//
// One request is allowed without the cookie: a second launch of Keepsake
// asking this copy to show itself (package instance). It needs its own
// random key, which only the settings folder holds, and it can do nothing
// else.
package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"html"
	"io/fs"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"keepsake/internal/app"
	"keepsake/internal/brand"
	"keepsake/internal/instance"
	"keepsake/internal/pickfolder"
	"keepsake/internal/version"
	"keepsake/internal/viewers"
)

//go:embed web
var webFiles embed.FS

const cookieName = "keepsake_session"

// Server is the local web server.
type Server struct {
	app     *app.App
	token   string
	showKey string // lets a second launch ask this copy to show itself
	port    int
	ln      net.Listener
	srv     *http.Server
	mux     *http.ServeMux
	pick    func(title, start string) (string, error) // the system folder window; replaced in tests

	end    chan struct{} // closed when the server shuts down
	ending sync.Once

	exportLimit int // the most lines an export may hold; 0 is index.ExportLimit (tests set a smaller one)

	// Set these before Serve; each may be nil.
	OnShow func()             // a second launch asked to see Keepsake: bring the window or the browser tab back
	OnLook func(theme string) // the theme changed in Settings, for the window's title bar
	OnQuit func()             // the page's Quit button (shown in the browser, where closing the tab does not quit)
	// OnClose is asked first by the Quit button (v1.2.0): true means a
	// parcel may be dropped off before Keepsake quits, by itself.
	OnClose func() bool
	// OnOpenPage opens the release page (v0.99.9), the website or the
	// feedback page (v0.99.10) in the user's browser.
	// Nil (a test run) opens nothing, and the page gives the address.
	OnOpenPage func(address string) error
}

// New listens on 127.0.0.1. port 0 picks a free port.
func New(a *app.App, port int) (*Server, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		ln.Close()
		return nil, err
	}
	key, err := instance.NewKey()
	if err != nil {
		ln.Close()
		return nil, err
	}
	s := &Server{app: a, token: hex.EncodeToString(b), showKey: key, port: ln.Addr().(*net.TCPAddr).Port, ln: ln, pick: pickfolder.Pick, end: make(chan struct{})}
	s.srv = &http.Server{Handler: s}
	s.routes()
	return s, nil
}

// Port is the port the server listens on.
func (s *Server) Port() int { return s.port }

// ShowKey is the key a second launch needs to ask this copy to show
// itself (see package instance).
func (s *Server) ShowKey() string { return s.showKey }

// URL is the address to open in the browser, secret token included.
func (s *Server) URL() string {
	return "http://127.0.0.1:" + strconv.Itoa(s.port) + "/?t=" + s.token
}

// Serve handles requests until the server is shut down.
func (s *Server) Serve() error { return s.srv.Serve(s.ln) }

// Shutdown stops taking requests and waits for the ones under way to
// finish, or for ctx to end.
func (s *Server) Shutdown(ctx context.Context) error {
	s.ending.Do(func() { close(s.end) }) // the page's waiting question (closingState) is answered now
	return s.srv.Shutdown(ctx)
}

// Close stops the server at once.
func (s *Server) Close() error { return s.srv.Close() }

func (s *Server) routes() {
	static, _ := fs.Sub(webFiles, "web")
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", s.page)
	m.Handle("GET /app.js", http.FileServerFS(static))
	m.Handle("GET /reindex.js", http.FileServerFS(static))
	m.Handle("GET /settings.js", http.FileServerFS(static))
	m.Handle("GET /travel.js", http.FileServerFS(static))
	m.Handle("GET /welcome.js", http.FileServerFS(static))
	m.Handle("GET /picker.js", http.FileServerFS(static))
	m.Handle("GET /app.css", http.FileServerFS(static))
	// Drawn pictures of Firestorm's Preferences for the help panel. They
	// are part of the program, like the page, so nothing is fetched.
	m.Handle("GET /firestorm-privacy.svg", http.FileServerFS(static))
	m.Handle("GET /firestorm-directories.svg", http.FileServerFS(static))
	// The brand folder's pictures: the header logo and the larger
	// picture. Only those two; brand.json reaches the page through page().
	m.Handle("GET /brand/"+brand.Logo, http.StripPrefix("/brand", http.FileServerFS(brand.Files())))
	m.Handle("GET /brand/"+brand.Art, http.StripPrefix("/brand", http.FileServerFS(brand.Files())))
	m.HandleFunc("GET /api/status", s.status)
	m.HandleFunc("POST /api/update", s.startUpdate)
	m.HandleFunc("POST /api/hide", s.hideNotice)
	m.HandleFunc("GET /api/looking", s.looking)
	m.HandleFunc("POST /api/stop", s.stopUpdate)
	m.HandleFunc("GET /api/search", s.search)
	m.HandleFunc("GET /api/count", s.count)
	m.HandleFunc("GET /api/mentions", s.mentions)
	m.HandleFunc("GET /api/context", s.context)
	m.HandleFunc("GET /api/lines", s.lines)
	m.HandleFunc("POST /api/lines/names", s.lineNames)
	m.HandleFunc("GET /api/day", s.day)
	m.HandleFunc("GET /api/people", s.people)
	m.HandleFunc("GET /api/conversation", s.conversation)
	m.HandleFunc("GET /api/whois", s.whoIs)
	m.HandleFunc("GET /api/conversation/months", s.months)
	m.HandleFunc("GET /api/sorting", s.sortingHistory)
	m.HandleFunc("GET /api/sorting/undo", s.undoPreview)
	m.HandleFunc("POST /api/sorting", s.decide)
	m.HandleFunc("GET /api/rules", s.rules)
	m.HandleFunc("POST /api/rules/preview", s.rulePreview)
	m.HandleFunc("GET /api/why", s.why)
	m.HandleFunc("GET /api/profile", s.profile)
	m.HandleFunc("GET /api/profile/ask", s.ask)
	m.HandleFunc("POST /api/profile/notes", s.saveNotes)
	m.HandleFunc("POST /api/profile/picture", s.setPicture)
	m.HandleFunc("POST /api/profile/mine", s.mineAct)
	m.HandleFunc("GET /api/profile/picture/{name}", s.picture)
	m.HandleFunc("GET /api/calendar", s.calendar)
	m.HandleFunc("GET /api/calendar/banner", s.banner)
	m.HandleFunc("POST /api/calendar/banner", s.setBanner)
	m.HandleFunc("GET /api/travel", s.travelList)
	m.HandleFunc("GET /api/travel/stats", s.travelStats)
	m.HandleFunc("GET /api/travel/suggest", s.travelSuggest)
	m.HandleFunc("POST /api/travel/trip", s.travelSave)
	m.HandleFunc("POST /api/travel/picture", s.travelPicture)
	m.HandleFunc("POST /api/travel/act", s.travelAct)
	m.HandleFunc("GET /api/travel/around", s.travelAround)
	m.HandleFunc("GET /api/travel/nearby", s.travelNearby)
	m.HandleFunc("GET /api/travel/nearbychat", s.travelNearbyChat)
	m.HandleFunc("GET /api/travel/export", s.travelExport)
	m.HandleFunc("GET /api/suggestions", s.suggestions)
	m.HandleFunc("POST /api/suggestions", s.answer)
	m.HandleFunc("GET /api/raw", s.raw)
	m.HandleFunc("GET /api/export", s.export)
	m.HandleFunc("POST /api/reveal", s.reveal)
	m.HandleFunc("GET /api/settings", s.settings)
	m.HandleFunc("POST /api/settings/prefs", s.setPrefs)
	m.HandleFunc("POST /api/settings/search", s.setSearchMode)
	m.HandleFunc("POST /api/settings/logs", s.setLogs)
	m.HandleFunc("POST /api/settings/tab", s.setTab)
	m.HandleFunc("POST /api/settings/firestorm", s.setFirestorm)
	m.HandleFunc("GET /api/avatars", s.avatars)
	m.HandleFunc("POST /api/avatars/use", s.useAvatar)
	m.HandleFunc("POST /api/avatars/undo", s.undoAvatar)
	m.HandleFunc("POST /api/avatars/nearby", s.warnNearby)
	m.HandleFunc("POST /api/avatars/label", s.labelAvatar)
	m.HandleFunc("POST /api/avatars/label/undo", s.undoLabel)
	m.HandleFunc("GET /api/dates", s.dates)
	m.HandleFunc("POST /api/dates/order", s.setDateOrder)
	m.HandleFunc("POST /api/dates/undo", s.undoDateOrder)
	m.HandleFunc("POST /api/logfolder/preview", s.logFolderPreview)
	m.HandleFunc("GET /api/viewers", s.viewers)
	m.HandleFunc("GET /api/picker", s.pickerViewers)
	m.HandleFunc("POST /api/picker/look", s.pickerLook)
	m.HandleFunc("POST /api/picker/add", s.pickerAdd)
	m.HandleFunc("POST /api/picker/notnow", s.pickerNotNow)
	m.HandleFunc("POST /api/viewers", s.viewerAnswer)
	m.HandleFunc("GET /api/welcome", s.welcome)
	m.HandleFunc("POST /api/welcome", s.welcomeAct)
	m.HandleFunc("POST /api/welcome/start", s.welcomeStart)
	m.HandleFunc("GET /api/appcheck", s.appCheck)
	m.HandleFunc("POST /api/appcheck", s.appCheckAct)
	m.HandleFunc("GET /api/debug", s.debug)
	m.HandleFunc("POST /api/debug", s.debugAct)
	m.HandleFunc("POST /api/open", s.openLink)
	m.HandleFunc("GET /api/page", s.pageState)
	m.HandleFunc("POST /api/page", s.setPage)
	m.HandleFunc("GET /api/folders", s.folders)
	m.HandleFunc("POST /api/pick-folder", s.pickFolder)
	m.HandleFunc("POST /api/move", s.move)
	m.HandleFunc("POST /api/rebuild", s.rebuild)
	m.HandleFunc("GET /api/index", s.askIndex)
	m.HandleFunc("POST /api/index", s.answerIndex)
	m.HandleFunc("POST /api/check", s.check)
	m.HandleFunc("POST /api/backup", s.backup)
	m.HandleFunc("POST /api/backup/folder", s.backupFolder)
	m.HandleFunc("POST /api/backup/every", s.backupEvery)
	m.HandleFunc("POST /api/parcels/folder", s.parcelFolder)
	m.HandleFunc("POST /api/parcels/sync", s.parcelSync)
	m.HandleFunc("POST /api/parcels/answer", s.parcelAnswer)
	m.HandleFunc("POST /api/parcels/asked", s.parcelsAsked)
	m.HandleFunc("GET /api/closing", s.closingState)
	m.HandleFunc("POST /api/closing/skip", s.closingSkip)
	m.HandleFunc("GET /api/tidy", s.tidyPreview)
	m.HandleFunc("POST /api/tidy", s.tidy)
	m.HandleFunc("POST /api/import/preview", s.importPreview)
	m.HandleFunc("POST /api/import/run", s.importRun)
	m.HandleFunc("GET /api/reset", s.resetPreview)
	m.HandleFunc("POST /api/reset", s.reset)
	m.HandleFunc("POST /api/reveal-folder", s.revealFolder)
	m.HandleFunc("GET /api/leftovers", s.leftovers)
	m.HandleFunc("POST /api/cleanup/setaside", s.cleanSetAside)
	m.HandleFunc("POST /api/cleanup/oldcopy", s.cleanOldCopy)
	m.HandleFunc("POST /api/quit", s.quit)
	s.mux = m
}

// ServeHTTP applies the Host check, security headers and the session check
// before any handler runs.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	port := strconv.Itoa(s.port)
	if r.Host != "127.0.0.1:"+port && r.Host != "localhost:"+port {
		http.Error(w, "wrong host", http.StatusForbidden)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")

	if r.URL.Path == instance.ShowPath {
		s.show(w, r)
		return
	}

	// The first visit carries the token in the address. Swap it for a
	// cookie and reload without it, so the token is not left in history.
	if t := r.URL.Query().Get("t"); t != "" && r.URL.Path == "/" {
		if !s.validToken(t) {
			http.Error(w, "This link has expired. Close this tab and start the app again.", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	c, err := r.Cookie(cookieName)
	if err != nil || !s.validToken(c.Value) {
		http.Error(w, "Open this page from the app, which starts it with a private link.", http.StatusForbidden)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) validToken(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

// brandText fills the page's brand words, written in index.html as
// {{name}} and so on, from the brand folder, and {{accountEndLen}}.
var brandText = func() *strings.Replacer {
	in := brand.Get()
	esc := html.EscapeString
	return strings.NewReplacer(
		"{{name}}", esc(in.Name), "{{shortName}}", esc(in.ShortName), "{{company}}", esc(in.Company),
		"{{copyright}}", esc(in.Copyright), "{{artAlt}}", esc(in.ArtAlt), "{{version}}", esc(version.Version),
		// How many of an account key's last characters the page shows
		// (v0.23.2): the one number is viewers.AccountEndLen.
		"{{accountEndLen}}", strconv.Itoa(viewers.AccountEndLen))
}()

// page serves the page with the saved theme and text size already set, so
// it draws in them from the start instead of switching once the settings
// arrive. "system" depends on the computer's mode, which the page works out
// itself.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	b, err := webFiles.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	set := s.app.Config().Settings
	attrs := ` data-text="` + set.Text() + `"`
	if look := set.Look(); look != "system" {
		attrs += ` data-look="` + look + `"`
	}
	attrs += regionAttrs()
	b = bytes.Replace(b, []byte(`<html lang="en">`), []byte(`<html lang="en"`+attrs+`>`), 1)
	if runtime.GOOS == "darwin" {
		// For the few words that differ there (app.js, ON_MAC).
		b = bytes.Replace(b, []byte("<body"), []byte(`<body data-os="mac"`), 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	brandText.WriteString(w, string(b))
}

// show answers a second launch of Keepsake: bring this copy's window or
// browser tab back. It is the one request allowed without the page's
// cookie, so it checks its own key and does nothing else.
func (s *Server) show(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || subtle.ConstantTimeCompare([]byte(r.Header.Get(instance.ShowHeader)), []byte(s.showKey)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.OnShow != nil {
		s.OnShow()
	}
	w.WriteHeader(http.StatusNoContent)
}

// quit closes Keepsake from the page's Quit button. It answers first, so
// the page can say Keepsake has closed.
func (s *Server) quit(w http.ResponseWriter, r *http.Request) {
	if s.OnQuit == nil {
		http.Error(w, "Quit is not available here.", http.StatusNotFound)
		return
	}
	if s.OnClose != nil && s.OnClose() {
		writeJSON(w, map[string]bool{"ok": true, "parcel": true})
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
	go s.OnQuit()
}
