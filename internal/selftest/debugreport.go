package selftest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/debugreport"
	"keepsake/internal/settings"
)

// debugReportSteps checks v1.2.4 on made-up files: Make a debug report
// writes one file that holds none of the names and words of the chats, its
// last line notices a change, and nothing else is written.
func (r *run) debugReportSteps() {
	root := filepath.Join(r.dir, "debugreport", "plumwhistle cellar")
	logs := filepath.Join(root, "logs")
	p := filepath.Join(logs, "wren_holloway", "Cobalt Quill.txt")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("[2026/11/01 10:00]  Cobalt Quill: a teapot by the harbour\n[2026/11/01 10:01]  Wren Holloway: lantern\n"), 0o644)
	r.settle(p)
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "settings"),
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true}})
	if err != nil {
		r.check("debug report", false, "could not open an archive")
		return
	}
	defer a.Close()
	a.StartUpdate(true)
	for st, err := a.Status(); err == nil && st.Running; st, err = a.Status() {
		time.Sleep(10 * time.Millisecond)
	}
	before := [2]map[string]string{tree(logs), tree(filepath.Join(root, "archive"))}
	err = a.StartDebug()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	v := a.WaitDebug(ctx)
	b, _ := os.ReadFile(filepath.Join(root, "settings", debugreport.FileName))
	r.check("make a debug report", err == nil && v.Error == "" && v.Text != "" && string(b) == v.Text, "one file, the same text as on the screen")
	low, held := strings.ToLower(v.Text), 0
	for _, w := range []string{"cobalt", "quill", "wren", "holloway", "teapot", "harbour", "lantern", "plumwhistle", "cellar"} {
		if strings.Contains(low, w) {
			held++
		}
	}
	r.check("the debug report holds no names, words or paths", v.Text != "" && held == 0, "%d of the made-up ones found in it", held)
	r.check("the debug report's last line notices a change", debugreport.Check(v.Text) && !debugreport.Check(strings.Replace(v.Text, "Chats: 1", "Chats: 2", 1)),
		"unchanged passes, one number changed fails")
	r.check("the debug report changes nothing else", same(before[0], tree(logs)) && same(before[1], tree(filepath.Join(root, "archive"))),
		"chat logs and archive compared byte for byte")
}
