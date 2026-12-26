package app

import (
	"context"
	"errors"
	"log"
	"sync"

	"keepsake/internal/appcheck"
	"keepsake/internal/version"
)

// Check for app update (v0.99.9). It is the only time Keepsake goes
// online, and only package appcheck does it. A check is made when the
// user presses the button, or once per start when they turned "Auto check
// on app launch" on; the switch is off until they do, and nothing but
// their own click ever turns it on (SetAppCheckAuto).

// errNoAppCheck is for a run without a checker: every test and self-test
// that did not ask for one.
var errNoAppCheck = errors.New("checking for app updates is switched off for this run")

// appChecks is the state of the checks this run.
type appChecks struct {
	mu   sync.Mutex
	run  *appCheckRun     // the check under way
	last *appcheck.Result // the last answer to show in Settings
	bell string           // the newer version an automatic check found, for the bell
}

type appCheckRun struct {
	done   chan struct{}
	result appcheck.Result // set before done closes
}

// AppCheckView is Settings' App updates section.
type AppCheckView struct {
	Auto     bool             `json:"auto"` // Auto check on app launch
	Current  string           `json:"current"`
	Checking bool             `json:"checking,omitempty"`
	Result   *appcheck.Result `json:"result,omitempty"`
	Page     string           `json:"page"` // the release page, as the button opens it
}

// AppCheck is the section as it stands; it never goes online.
func (a *App) AppCheck() AppCheckView {
	v := AppCheckView{Auto: a.Config().Settings.AppCheckAuto, Current: version.Version, Page: appcheck.Page()}
	a.appChecks.mu.Lock()
	defer a.appChecks.mu.Unlock()
	v.Checking, v.Result = a.appChecks.run != nil, a.appChecks.last
	return v
}

// CheckApp makes the check the button asks for and waits for its answer.
func (a *App) CheckApp(ctx context.Context) (AppCheckView, error) {
	r, err := a.checkApp(ctx)
	if err != nil {
		return AppCheckView{}, err
	}
	c := &a.appChecks
	c.mu.Lock()
	c.last = &r
	// The bell keeps to the newest answer: a version it tells of that is
	// no longer the newest is replaced, one that is gone is dropped.
	if c.bell != "" && !r.Kind.Failed() {
		c.bell = r.Version
	}
	c.mu.Unlock()
	return a.AppCheck(), nil
}

// AutoAppCheck makes the one check of this start, if the user turned Auto
// check on app launch on; main calls it once. A newer version goes to the
// bell. A check that got no answer says nothing anywhere on the page.
func (a *App) AutoAppCheck(ctx context.Context) {
	if !a.Config().Settings.AppCheckAuto {
		return
	}
	r, err := a.checkApp(ctx)
	if err != nil || r.Kind.Failed() {
		return
	}
	c := &a.appChecks
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last, c.bell = &r, r.Version
}

// checkApp asks once. While a check is under way another waits for its
// answer instead of asking again.
func (a *App) checkApp(ctx context.Context) (appcheck.Result, error) {
	ch := a.Config().AppChecker
	if ch == nil {
		return appcheck.Result{}, errNoAppCheck
	}
	c := &a.appChecks
	c.mu.Lock()
	run := c.run
	if run == nil {
		run = &appCheckRun{done: make(chan struct{})}
		c.run = run
		go func() {
			// Not the caller's ctx: a page closed halfway must not turn
			// another caller's answer into "no internet". The checker has
			// its own short time limit.
			run.result = ch.Check(context.Background())
			log.Printf("app update check: %s", run.result.Kind)
			c.mu.Lock()
			c.run = nil
			c.mu.Unlock()
			close(run.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-run.done:
		return run.result, nil
	case <-ctx.Done():
		return appcheck.Result{}, ctx.Err()
	}
}

// AppUpdateFound is the newer version an automatic check found this run,
// for the bell; "" for none.
func (a *App) appUpdateFound() string {
	a.appChecks.mu.Lock()
	defer a.appChecks.mu.Unlock()
	return a.appChecks.bell
}

// SetAppCheckAuto turns Auto check on app launch on or off. Turning it on
// checks nothing yet: the first check is at the next start.
func (a *App) SetAppCheckAuto(on bool) error {
	return a.switchTo(func(c *Config) { c.Settings.AppCheckAuto = on })
}

// forgetAppChecks is for Delete everything: as on a first launch.
func (a *App) forgetAppChecks() {
	a.appChecks.mu.Lock()
	defer a.appChecks.mu.Unlock()
	a.appChecks.last, a.appChecks.bell = nil, ""
}
