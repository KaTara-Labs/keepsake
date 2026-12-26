package selftest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/server"
)

// web is an app with its local server, asked the way the page asks
// (v0.21.1 steps).
type web struct {
	a    *app.App
	srv  *server.Server
	c    *http.Client
	base string
}

// serve opens the app and its server. close stops both.
func serve(cfg app.Config) (*web, error) {
	a, err := app.Open(cfg)
	if err != nil {
		return nil, err
	}
	srv, err := server.New(a, 0)
	if err != nil {
		a.Close()
		return nil, err
	}
	go srv.Serve()
	jar, _ := cookiejar.New(nil)
	w := &web{a: a, srv: srv, c: &http.Client{Jar: jar, Timeout: time.Minute}}
	res, err := w.c.Get(srv.URL())
	if err != nil {
		w.close()
		return nil, err
	}
	res.Body.Close()
	w.base = strings.SplitN(srv.URL(), "/?", 2)[0]
	return w, nil
}

func (w *web) close() { w.srv.Close(); w.a.Close() }

// get decodes a JSON answer into v (or the body into a *string) and
// returns the status code (0 when the request failed).
func (w *web) get(path string, v any) int {
	res, err := w.c.Get(w.base + path)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	if s, ok := v.(*string); ok {
		b, _ := io.ReadAll(res.Body)
		*s = string(b)
	} else if v != nil {
		json.NewDecoder(res.Body).Decode(v)
	}
	return res.StatusCode
}

func (w *web) post(path string, body, v any) int {
	b, _ := json.Marshal(body)
	res, err := w.c.Post(w.base+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	if v != nil {
		json.NewDecoder(res.Body).Decode(v)
	}
	return res.StatusCode
}

// idle waits until no job runs.
func (w *web) idle() {
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if st, err := w.a.Status(); err == nil && !st.Running {
			return
		}
	}
}
