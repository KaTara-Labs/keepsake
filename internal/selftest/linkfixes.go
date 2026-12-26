package selftest

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/settings"
)

// linkSteps checks v0.23.7's fixes after the Windows test of v0.23.6,
// on made-up folders in the self-test's own folder only:
//
//   - 315: Delete old copy refuses a folder still in use that the
//     settings reach through a link (a symbolic link on macOS and Linux,
//     a junction made with mklink /J on Windows): the Windows test's four OC9
//     shapes, the archive in use, the backup folder, a backup path through
//     a link and a chat log folder;
//   - 316: it fails closed when a folder in use cannot be looked at;
//   - 317: it looks at the folders in use again right before the first
//     delete;
//   - 318: an avatar's folder that cannot be listed is a folder problem
//     (the Windows test's RP4);
//   - 319: no "All caught up" on a check with problems (RP7);
//   - 320: the box under the menu and the calm pill (v0.23.8, T; the
//     short pink line until then): the box's words, no way to hide it,
//     the pill beside Check for new chats, and the window with how many
//     and why. The contrast of each look is step 311. Since v0.23.9
//     the pill says one short phrase only (at most 24 characters, never
//     a count), its whole line is its hover text, its name and a line in
//     Settings, the box never ends with two full stops, and a check that
//     failed says no number of computers.
func (r *run) linkSteps(w *web, root, template, logs, ajs, page, css string) {
	dir := filepath.Join(root, "links")
	old := filepath.Join(dir, "oldcopy")
	if err := copyPlain(template, old); err != nil {
		r.check("make a made-up old copy for the link steps", false, "%v", err)
		return
	}
	// Later than any file the steps write into it, however slow the computer.
	moved := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Second)
	rec := settings.OldArchive{ID: "oc9", Path: old, MovedAt: moved}
	mark, _ := json.Marshal(map[string]any{"app": "Keepsake", "id": rec.ID, "movedAt": moved, "note": "made up for the self-test"})
	os.WriteFile(filepath.Join(old, app.OldCopyMarker), mark, 0o644)
	n := 0
	install := func(data string, change func(*app.Config)) (*web, error) {
		n++
		state := filepath.Join(dir, "state", strings.Repeat("s", n))
		if data == "" {
			data = filepath.Join(dir, "archives", strings.Repeat("a", n))
		}
		cfg := app.Config{LogRoots: []string{logs}, DataDir: data, DefaultDataDir: data, StateDir: state, Locked: map[string]string{},
			ViewerBases: []string{filepath.Join(root, "no viewers")},
			Settings:    settings.Settings{AutoUpdate: "off", LogRoots: []string{logs}, LogRootsChosen: true, OldArchives: []settings.OldArchive{rec}}}
		if change != nil {
			change(&cfg)
		}
		x, err := serve(cfg)
		if err == nil {
			x.idle()
		}
		return x, err
	}
	// refused opens an install, sees Settings refuse Clean up with want in
	// the reason, presses Delete old copy with the word typed, and sees it
	// refused with the old copy unchanged.
	refused := func(x *web, want string) (bool, string) {
		keep := rcTree(old)
		var why string
		vs := x.a.OldCopies()
		offered := len(vs) != 1 || vs[0].Can || !strings.Contains(vs[0].Why, want)
		if len(vs) == 1 {
			why = vs[0].Why
		}
		var answer struct{ Error string }
		code := x.post("/api/cleanup/oldcopy", map[string]any{"id": rec.ID, "word": app.ConfirmWord}, &answer)
		x.idle()
		if code == 200 {
			if st, err := x.a.Status(); err == nil && st.Job != nil && !st.Job.OK {
				answer.Error = st.Job.Error
			} else {
				answer.Error = ""
			}
		}
		return !offered && strings.Contains(answer.Error, want) && rcTree(old) == keep, why
	}
	links := filepath.Join(dir, "links")
	os.MkdirAll(links, 0o755)
	kind := map[bool]string{true: "junction (mklink /J)", false: "symbolic link"}[runtime.GOOS == "windows"]

	// 315. The four OC9 shapes.
	shapes := []struct {
		name, want string
		make       func() (string, error) // the link
		install    func(link string) (*web, error)
	}{
		{"the archive in use is a link to the old copy", "your archive now",
			func() (string, error) { l := filepath.Join(links, "live"); return l, makeLink(old, l) },
			func(l string) (*web, error) { return install(l, nil) }},
		{"the backup folder is a link to the old copy", "backup folder",
			func() (string, error) { l := filepath.Join(links, "backup"); return l, makeLink(old, l) },
			func(l string) (*web, error) { return install("", func(c *app.Config) { c.Settings.BackupDir = l }) }},
		{"the backup folder's path goes through a link", "backup folder",
			func() (string, error) { l := filepath.Join(links, "above"); return l, makeLink(filepath.Dir(old), l) },
			func(l string) (*web, error) {
				return install("", func(c *app.Config) { c.Settings.BackupDir = filepath.Join(l, filepath.Base(old)) })
			}},
		{"a chat log folder is a link to the old copy", "chat log folder",
			func() (string, error) { l := filepath.Join(links, "logs"); return l, makeLink(old, l) },
			func(l string) (*web, error) {
				return install("", func(c *app.Config) {
					c.LogRoots = append(c.LogRoots, l)
					c.Settings.LogRoots = append(c.Settings.LogRoots, l)
				})
			}},
	}
	good, made := 0, 0
	var wrong []string
	for _, s := range shapes {
		l, err := s.make()
		if err != nil {
			wrong = append(wrong, s.name+" (the link could not be made: "+err.Error()+")")
			continue
		}
		made++
		x, err := s.install(l)
		if err != nil {
			wrong = append(wrong, s.name+" ("+err.Error()+")")
			os.Remove(l)
			continue
		}
		if ok, why := refused(x, s.want); ok {
			good++
		} else {
			wrong = append(wrong, s.name+" ("+why+")")
		}
		x.close()
		os.Remove(l)
	}
	r.check("Delete old copy refuses a folder in use reached through a "+kind, good == len(shapes),
		"%d of %d (the Windows test's OC9: live, backup, through, logs) refused in Settings and by the job, the old copy unchanged; links made %d; wrong: %v",
		good, len(shapes), made, wrong)

	// 316. Fail closed: a folder in use that cannot be looked at.
	{
		locked, undo, how, err := unlookable(dir)
		ok, why := false, ""
		if err == nil {
			var x *web
			if x, err = install("", func(c *app.Config) { c.Settings.BackupDir = locked }); err == nil {
				ok, why = refused(x, "cannot tell whether that folder is still in use")
				x.close()
			}
			undo()
		}
		if err == nil && how == "" {
			r.check("Delete old copy fails closed on a folder in use it cannot look at", true, "not made: the self-test runs as root here, which opens every folder")
		} else {
			r.check("Delete old copy fails closed on a folder in use it cannot look at", err == nil && ok,
				"the backup folder %s: refused with \"cannot tell whether that folder is still in use\", the old copy unchanged: %v (%s); %v", how, ok, why, err)
		}
	}

	// 317. The last look right before the first delete: the backup folder
	// is not there while the old copy is checked, and becomes a link to it
	// just before deleting. Then, all put back, Clean up deletes it.
	{
		late := filepath.Join(links, "late")
		x, err := install("", func(c *app.Config) { c.Settings.BackupDir = late })
		if err != nil {
			r.check("Delete old copy looks again right before the first delete", false, "%v", err)
			return
		}
		vs := x.a.OldCopies()
		offered := len(vs) == 1 && vs[0].Can
		keep := rcTree(old)
		var linkErr error
		app.BeforeOldCopyDelete = func() { linkErr = makeLink(old, late) }
		var started struct{ Started bool }
		x.post("/api/cleanup/oldcopy", map[string]any{"id": rec.ID, "word": app.ConfirmWord}, &started)
		x.idle()
		app.BeforeOldCopyDelete = nil
		st, _ := x.a.Status()
		stopped := started.Started && st.Job != nil && !st.Job.OK && strings.Contains(st.Job.Error, "backup folder") &&
			st.Job.Cleanup != nil && st.Job.Cleanup.Deleted == 0 && rcTree(old) == keep
		os.Remove(late)
		x.post("/api/cleanup/oldcopy", map[string]any{"id": rec.ID, "word": app.ConfirmWord}, &started)
		x.idle()
		st, _ = x.a.Status()
		_, gone := os.Stat(old)
		after := st.Job != nil && st.Job.OK && st.Job.Cleanup != nil && st.Job.Cleanup.Gone && os.IsNotExist(gone)
		x.close()
		r.check("Delete old copy looks again right before the first delete", offered && linkErr == nil && stopped && after,
			"Clean up offered while the backup folder is not there yet: %v; the backup folder became a %s to the old copy just before deleting: refused, nothing deleted: %v (%v); once the link is gone, Clean up deletes the old copy: %v",
			offered, kind, stopped, linkErr, after)
	}

	r.lockedAvatarStep(w, logs)
	r.shortLineSteps(ajs, page, css)
}

// lockedAvatarStep (318): an avatar's folder that cannot be listed,
// inside a chat log folder that can, is a folder problem, and the line
// clears when it opens again.
func (r *run) lockedAvatarStep(w *web, logs string) {
	const name = "the locked avatar's folder is reported as a folder problem"
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		r.check(name, true, "made on macOS and Linux only (there is no chmod 000 here); the Windows test locks one with icacls")
		return
	}
	// An avatar already read: one new and not answered yet in Settings,
	// Avatars waits, and stays quiet like one turned off.
	av := filepath.Join(logs, "wren_holloway")
	os.Chmod(av, 0)
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	var st app.Status
	w.get("/api/status", &st)
	os.Chmod(av, 0o755)
	var first app.ReadProblem
	if st.Last != nil && len(st.Last.Unread) == 1 {
		first = st.Last.Unread[0]
	}
	shown := first.What == "folder" && first.Kind == app.ProblemDenied && strings.HasSuffix(first.Where, "wren_holloway") &&
		strings.HasPrefix(st.Last.UnreadLine, "1 folder could not be read: ")
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	var after app.Status
	w.get("/api/status", &after)
	clear := after.Last != nil && len(after.Last.Problems) == 0
	r.check(name, shown && clear, "an avatar's folder in a good chat log folder that cannot be listed: 1 folder problem, the system won't let Keepsake open it: %v; read again once it opens: %v", shown, clear)
}

// shortLineSteps (319, 320) read the page's own code.
func (r *run) shortLineSteps(ajs, page, css string) {
	nc := body(ajs, "function notClean(st) {")
	rs := body(ajs, "function renderStatus() {")
	soon := strings.Contains(nc, "!!l.error || !!l.stopped || !!(l.problems && l.problems.length)") &&
		strings.Contains(ajs, `} else if (otherJob(st) || notClean(st)) state.caughtUpUntil = 0;`) &&
		strings.Contains(rs, "if (state.caughtUpUntil > Date.now() && st.lastAt && !notClean(st)) bits[0] = CAUGHT_UP;")
	r.check("no \"All caught up\" on a check with problems", soon,
		"a check that ends with an error, a stop or something that could not be read clears the grimlins' moment, and their line is never drawn for it, even within 6 seconds of a good check: %v", soon)

	// 320 (v0.23.8: the pink line looked out of place in the header).
	// The box sits right under the menu on every page, before the progress
	// panel, as the rezday banner's component with an attention frame; it
	// says "Last check had problems:" and the plain reason (or a failed
	// check's own words), has See why and nothing that hides it, and is a
	// live region that stays in the page. The pill beside Check for new
	// chats is calm and shortens with "…"; the button never shrinks.
	ps := body(ajs, "function problemsSaid(last) {")
	ou := body(ajs, "function openUnread(list) {")
	cw := body(ajs, "function renderCheckWarn(st, again, lastGood) {")
	box := between(page, `<div id="check-warn-live" role="status">`, `<!-- Keepsake runs from`)
	words := strings.Contains(cw, `head = "Last check had problems:";`) &&
		strings.Contains(cw, `why = endStop(hideKeys(l.unreadLine || (n === 1 ? "1 could not be read" : num(n) + " could not be read")));`) &&
		strings.Contains(cw, `: endStop(l.error) + " " + again`) && strings.Contains(cw, `why = l.noSave ? l.noSave + "."`) &&
		strings.Contains(body(ajs, "function endStop(words) {"), `.replace(/[\s.]+$/, "") + "."`) &&
		strings.Contains(cw, `} else if (l && !l.stopped && l.problems && l.problems.length) {`) &&
		strings.Contains(cw, `head = "The last check for new chats failed:";`) && strings.Contains(cw, `$("check-warn-see").hidden = !unread;`) &&
		strings.Contains(cw, `if (!head) { box.hidden = true; return; }`) && strings.Contains(rs, "renderCheckWarn(st, again, lastGood);") &&
		!strings.Contains(rs, "Last check had problems") && !strings.Contains(ajs, "ATTN_SHORT") && !strings.Contains(ajs, "status-attn") &&
		strings.Contains(ps, `"Last check had " + (n === 1 ? "1 problem" : num(n) + " problems") + ": "`) &&
		!strings.Contains(strings.ToLower(ps), "error") && !regexp.MustCompile(`"[^"\n]*(?i:error)[^"\n]*"`).MatchString(cw)
	place := strings.HasPrefix(between(page, `<main class="wrap">`, `<section id="job"`), "<main class=\"wrap\">\n  <!-- Problems with the last check") &&
		strings.Contains(box, `<div id="check-warn" class="rez-banner warn-box" hidden>`) && strings.Contains(box, `<div class="rez-text">`) &&
		strings.Contains(box, `<div class="rez-btns">`) && strings.Count(box, "<button") == 1 && !strings.Contains(strings.ToLower(box), "hide") &&
		!strings.Contains(strings.ToLower(box), "close") && !strings.Contains(strings.ToLower(box), "dismiss")
	pill := cssRule(css, "#status {")
	row := strings.Contains(pill, "flex: none; width: 204px;") && strings.Contains(pill, "border-radius: 999px;") &&
		strings.Contains(pill, "white-space: nowrap;") && strings.Contains(cssRule(css, "#status-text {"), "overflow: hidden; text-overflow: ellipsis;") && !strings.Contains(pill, "attention") &&
		strings.Contains(css, ".update > #update { flex: none; }") && strings.Contains(cssRule(css, ".update {"), "flex: none; margin-left: auto;") &&
		strings.Index(page, `<button type="button" id="status" class="muted"`) < strings.Index(page, `<button type="button" id="update"`) &&
		strings.Index(page, `<div class="top-icons">`) < strings.Index(page, `<button type="button" id="status" class="muted"`)
	// v0.23.9: every phrase the pill can say is short, and the pill is
	// only ever given one of them; the whole line (counts, new lines still
	// to come) is its hover text, its name and the Settings line, and a
	// failed check says no number of computers.
	short := pillWords(ajs)
	quiet := len(short) >= 12 && strings.Contains(rs, "pillText(short, ") &&
		!strings.Contains(rs, "s.textContent = text") && strings.Count(rs, ".textContent =") == 0 &&
		strings.Contains(rs, `s.dataset.tip = [text + extra, when, how, ...news, ...notes].join("\n");`) &&
		strings.Contains(rs, "pillInfo(s, [text + extra, when, how, ...news, ...notes],") &&
		strings.Contains(body(ajs, "function pillInfo(s, lines, settingsLine) {"), `s.setAttribute("aria-label", label);`) &&
		strings.Contains(body(ajs, "function pillInfo(s, lines, settingsLine) {"), `const at = $("auto-last");`) &&
		strings.Contains(page, `<p id="auto-last" class="auto-last" hidden></p>`) &&
		strings.Contains(rs, `if (!failed && st.computers > 0) bits.push(`) &&
		strings.Contains(rs, `" will show within " + mins + " min (or press Check for new chats)"`) &&
		!strings.Contains(ajs, `$("status").textContent = e.message`)
	for _, w := range short {
		if len([]rune(w)) > 24 || (!strings.HasPrefix(w, "Checked on ") && strings.ContainsAny(w, "0123456789·")) {
			quiet = false
		}
	}
	row = row && quiet
	window := strings.Contains(page, `<p id="unread-sum" class="unread-sum"></p>`) && strings.Contains(ou, `$("unread-sum").textContent = last && last.problems && last.problems.length ? problemsSaid(last) : "";`) &&
		strings.Contains(ou, `files === 1 && folders === 1 ? "A file and a folder could not be read"`) &&
		strings.Contains(ou, `"The system said: " + hideKeys(p.system)`) && strings.Contains(page, ">Look again</button>")
	r.check("the read-problem box under the menu, the calm pill, the window says how many and why", words && place && row && window,
		"the box says \"Last check had problems:\" and the plain reason after its \"!\" (or a failed check's own words), See why only for read problems, never \"errors\", nothing in the pill: %v; right under the menu, the rezday banner's box, one button and no way to hide it, in a live region: %v; the pill beside Check for new chats, one short phrase with no counts that never needs \"…\" (the whole line in its hover text and in Settings), the button never shrinking: %v; the window says how many and why at the top, \"A file and a folder\" for two kinds, each with its reason and the system's words, and Look again: %v",
		words, place, row, window)
}

// pillWords is every phrase in the page's PILL (v0.23.9), with "Checked
// " and the longest "ago" (a date) for the one that takes a time.
func pillWords(ajs string) []string {
	p := body(ajs, "const PILL = Object.freeze({")
	var out []string
	for _, m := range regexp.MustCompile(`"([^"\n]*)"`).FindAllStringSubmatch(p, -1) {
		if m[1] == "Checked " {
			m[1] += "on 12/31/2026"
		}
		out = append(out, m[1])
	}
	return out
}

// copyPlain copies a folder's plain files and folders.
func copyPlain(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), b, 0o644)
	})
}
