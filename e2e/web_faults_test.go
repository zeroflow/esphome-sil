//go:build sil_e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/cdptest"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/control"
)

// wfMarks mirrors plot.js marksFor: the fault intervals and flags of one port's scope, in seconds of sim
// time; T1 is nil while an interval is open.
type wfMarks struct {
	Intervals []struct {
		Group string   `json:"group"`
		Kind  string   `json:"kind"`
		Label string   `json:"label"`
		T0    float64  `json:"t0"`
		T1    *float64 `json:"t1"`
	} `json:"intervals"`
	Flags []struct {
		T      float64 `json:"t"`
		Kind   string  `json:"kind"`
		Group  string  `json:"group"`
		Action string  `json:"action"`
		Label  string  `json:"label"`
	} `json:"flags"`
}

// wfPage drives one Chrome page against a real instance.
type wfPage struct {
	t    *testing.T
	page *cdptest.Page
	base string
}

func (w *wfPage) ctx(d time.Duration) context.Context {
	w.t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), sysClock, d)
	w.t.Cleanup(cancel)
	return ctx
}

// wait fails the test unless pred (a JS expression) holds within budget.
func (w *wfPage) wait(what, pred string, budget time.Duration) {
	w.t.Helper()
	if err := w.page.WaitFor(w.ctx(budget), pred); err != nil {
		w.t.Fatalf("%s: %v", what, err)
	}
}

// eval runs JS in the page and decodes its value into out.
func (w *wfPage) eval(js string, out any) {
	w.t.Helper()
	if err := w.page.Eval(w.ctx(15*time.Second), js, out); err != nil {
		w.t.Fatalf("eval %s: %v", js, err)
	}
}

// load opens the page, waits for LIVE and imports plot.js into window.__plot.
func (w *wfPage) load() {
	w.t.Helper()
	if err := w.page.Navigate(w.ctx(30*time.Second), w.base); err != nil {
		w.t.Fatalf("navigate to %s: %v", w.base, err)
	}
	w.wait("LINK LIVE", `document.getElementById('link').textContent === 'LIVE'`, 20*time.Second)
	w.eval(`(window.__plot = await import('/js/plot.js'), true)`, nil)
	w.wait("the fault bank", `document.querySelectorAll('#ports button.fkey').length > 0`, 20*time.Second)
}

func wfKeySel(port int, kind string) string {
	return fmt.Sprintf(`#ports button.fkey[data-port="%d"][data-kind="%s"]`, port, kind)
}

// press clicks the key (one click event, as a pointer or the keyboard does).
func (w *wfPage) press(port int, kind string) {
	w.t.Helper()
	var ok bool
	w.eval(fmt.Sprintf(`(() => { const k = document.querySelector(%q); if (!k) { return false; } k.click(); return true; })()`, wfKeySel(port, kind)), &ok)
	if !ok {
		w.t.Fatalf("no key %s on port %d", kind, port)
	}
}

// waitPressed waits for the key's aria-pressed to be want.
func (w *wfPage) waitPressed(port int, kind, want string) {
	w.t.Helper()
	w.wait(fmt.Sprintf("key %s of port %d aria-pressed %s", kind, port, want),
		fmt.Sprintf(`(document.querySelector(%q) || {getAttribute: () => null}).getAttribute('aria-pressed') === %q`, wfKeySel(port, kind), want), 15*time.Second)
}

// marks reads marksFor(port).
func (w *wfPage) marks(port int) wfMarks {
	w.t.Helper()
	var m wfMarks
	w.eval(fmt.Sprintf(`__plot.marksFor(%d)`, port), &m)
	return m
}

// waitMarks polls marksFor(port) until pred holds (budget d) and returns it.
func (w *wfPage) waitMarks(port int, what string, d time.Duration, pred func(wfMarks) bool) wfMarks {
	w.t.Helper()
	var m wfMarks
	if !pollUntil(w.t, d, func() bool {
		m = w.marks(port)
		return pred(m)
	}) {
		w.t.Fatalf("%s: marks of port %d = %+v", what, port, m)
	}
	return m
}

// wfAllowedRequest says whether a recorded request is one the web listener serves to the LAN: the
// page itself and its assets, the LAN rows of control.Operations and the /ws stream.
func wfAllowedRequest(method, path string) bool {
	if !strings.HasPrefix(path, "/api/") && path != "/ws" {
		return method == "GET" // the page, its scripts, styles and vendored files
	}
	wild := regexp.MustCompile(`\\\{[a-z_]+\\\}`)
	for _, op := range control.Operations {
		if !op.LAN || op.Method != method {
			continue
		}
		// A path wildcard such as {id} matches one path segment.
		if regexp.MustCompile("^" + wild.ReplaceAllString(regexp.QuoteMeta(op.Path), `[^/]+`) + "$").MatchString(path) {
			return true
		}
	}
	return false
}

// TestWebFaults is roadmap criterion 5 against a real instance with the real firmware and a real
// Chrome (offline, 1278 x 1308): the developer presses port 1's STUCK key and the firmware reads 0
// through the shared fault rows; the scope marks the open interval and the marks are the same after a
// reload (the history is exact, D-19); the lit key's menu clears the fault and closes the interval;
// and a fault active across `sil sim restart` shows an interval closed at its engine_stopped clear,
// before the restart gap, with nothing open after it and the key unlit.
func TestWebFaults(t *testing.T) {
	const name = "e2e-webfaults"
	in := fkUp(t, name)
	in.setFan(t, 1, 60)
	st := in.env.WaitStatus(t, name, 20*time.Second, rpmWithin(0, 1300, 2))
	in.waitFW(t, 1, 20*time.Second, "above 1200 before the fault", func(v float64) bool { return v > 1200 })
	port := int(jget(st, "web", "port").(float64))

	lctx, lcancel := clock.WithTimeout(context.Background(), sysClock, 60*time.Second)
	defer lcancel()
	b, err := cdptest.Launch(lctx, sysClock, cdptest.LaunchOptions{Offline: true, Width: 1278, Height: 1308})
	if errors.Is(err, cdptest.ErrNoChrome) {
		t.Fatal("Chrome not found; install google-chrome or set SIL_CHROME")
	}
	if err != nil {
		t.Fatalf("launch Chrome: %v", err)
	}
	defer b.Close()
	pctx, pcancel := clock.WithTimeout(context.Background(), sysClock, 5*time.Minute)
	defer pcancel()
	page, err := b.NewPage(pctx)
	if err != nil {
		t.Fatalf("new page: %v", err)
	}
	defer page.Close()
	w := &wfPage{t: t, page: page, base: webBase(port) + "/"}
	w.load()
	t.Logf("page is LIVE with the bank on %s", w.base)

	// Press: the key lights from the server's fault event, the status and the firmware agree.
	w.press(1, "stuck")
	w.waitPressed(1, "stuck", "true")
	st = in.env.Status(t, name)
	if got := faultKinds(st, 0); !reflect.DeepEqual(got, []string{"stuck"}) {
		t.Fatalf("status faults of port 1 = %v after the key press, want [stuck]", got)
	}
	fw := in.waitFW(t, 1, 20*time.Second, "0", func(v float64) bool { return v == 0 })
	open := w.waitMarks(1, "one open mech interval", 15*time.Second, func(m wfMarks) bool {
		return len(m.Intervals) == 1 && m.Intervals[0].T1 == nil
	})
	if iv := open.Intervals[0]; iv.Group != "mech" || iv.Kind != "stuck" || iv.Label != "STUCK" {
		t.Errorf("open interval %+v, want mech stuck STUCK", iv)
	}
	t.Logf("key press: status faults [stuck], firmware Fan 1 Speed %v, scope 1 marks %+v", fw, open.Intervals)

	// Reload: the marks drawn from the history equal the marks drawn live.
	w.load()
	again := w.waitMarks(1, "the marks after the reload", 20*time.Second, func(m wfMarks) bool { return reflect.DeepEqual(m, open) })
	t.Logf("reload: marks of port 1 equal the marks before it (%d interval, %d flags)", len(again.Intervals), len(again.Flags))
	w.waitPressed(1, "stuck", "true")

	// Menu: a lit key opens its menu, CLEAR FAULT sends the shared row, the key darkens and the interval closes.
	w.press(1, "stuck")
	w.wait("the menu of port 1", `(() => { const m = document.getElementById('fmenu-p1'); return !!m && !m.hidden; })()`, 10*time.Second)
	var clicked bool
	w.eval(`(() => { const b = [...document.querySelectorAll('#fmenu-p1 button')].find((x) => x.textContent === 'CLEAR FAULT'); if (!b) { return false; } b.click(); return true; })()`, &clicked)
	if !clicked {
		t.Fatal("no CLEAR FAULT softkey in the menu of port 1")
	}
	w.waitPressed(1, "stuck", "false")
	st = in.env.Status(t, name)
	if got := faultKinds(st, 0); len(got) != 0 {
		t.Errorf("status faults of port 1 = %v after CLEAR FAULT, want []", got)
	}
	closed := w.waitMarks(1, "the interval closed", 15*time.Second, func(m wfMarks) bool {
		return len(m.Intervals) == 1 && m.Intervals[0].T1 != nil
	})
	t.Logf("menu clear: status faults [], interval closed at %.2f s (opened %.2f s)", *closed.Intervals[0].T1, closed.Intervals[0].T0)

	// The restart-gap edge: press STUCK again, restart the simulator, and the interval closes at its
	// engine_stopped clear, before the first sample of the new engine.
	w.press(1, "stuck")
	w.waitPressed(1, "stuck", "true")
	w.waitMarks(1, "the second interval open", 15*time.Second, func(m wfMarks) bool {
		return len(m.Intervals) == 2 && m.Intervals[1].T1 == nil
	})
	if out, code, stderr := in.env.Sil(t, "sim", "restart", name); code != 0 {
		t.Fatalf("sil sim restart: exit %d: %v\nstderr: %s", code, out, stderr)
	}
	hist, code, stderr := in.env.Sil(t, "history", "-i", name)
	if code != 0 {
		t.Fatalf("sil history: exit %d: %v\nstderr: %s", code, hist, stderr)
	}
	var stoppedAt float64
	for _, h := range jgetSlice(hist, "faults") {
		if jget(h, "id") == "stuck" && jget(h, "action") == "clear" && jget(h, "reason") == "engine_stopped" {
			stoppedAt, _ = jget(h, "t").(float64)
		}
	}
	if stoppedAt == 0 {
		t.Fatalf("history faults %v hold no engine_stopped clear of stuck", jget(hist, "faults"))
	}
	w.wait("LINK LIVE after the sim restart", `document.getElementById('link').textContent === 'LIVE'`, 30*time.Second)
	// The gap sample is the last null point of the rpm ring: Ring.push renders the marker of an engine's
	// first sample as one null point at that sample's own x.
	const gapJS = `(() => { const r = __plot.ringFor(1); let g = -1; for (let i = 0; i < r.rpm.length; i++) { if (r.rpm[i] === null) { g = i; } } return g < 0 ? null : r.xs[g]; })()`
	var gapX *float64
	if !pollUntil(t, 30*time.Second, func() bool {
		w.eval(gapJS, &gapX)
		return gapX != nil && *gapX > stoppedAt/1e6
	}) {
		t.Fatalf("the ring never got a gap sample after the engine_stopped clear at %.3f s (gap %v)", stoppedAt/1e6, gapX)
	}
	w.waitPressed(1, "stuck", "false")
	final := w.waitMarks(1, "both intervals closed", 15*time.Second, func(m wfMarks) bool {
		return len(m.Intervals) == 2 && m.Intervals[0].T1 != nil && m.Intervals[1].T1 != nil
	})
	t1 := *final.Intervals[1].T1
	if math.Abs(t1-stoppedAt/1e6) > 1e-6 || !(t1 < *gapX) {
		t.Errorf("second interval closed at %.6f s: want the engine_stopped clear at %.6f s, before the gap sample at %.6f s", t1, stoppedAt/1e6, *gapX)
	}
	if st := in.env.Status(t, name); len(faultKinds(st, 0)) != 0 {
		t.Errorf("status faults of port 1 = %v after the sim restart, want []", faultKinds(st, 0))
	}
	t.Logf("sim restart: interval 2 opened at %.2f s, closed at %.2f s (the engine_stopped clear), gap sample at %.2f s, nothing open, key unlit", final.Intervals[1].T0, t1, *gapX)

	w.load()
	after := w.waitMarks(1, "the marks after the second reload", 20*time.Second, func(m wfMarks) bool { return reflect.DeepEqual(m, final) })
	w.waitPressed(1, "stuck", "false")
	t.Logf("second reload: marks of port 1 equal the marks before it (%d intervals, %d flags)", len(after.Intervals), len(after.Flags))

	// Every request the page made stayed on the origin and went to a row the LAN listener serves.
	for _, r := range page.Requests() {
		if !cdptest.SameOrigin(w.base, r.URL) {
			t.Errorf("request %s %s (%s) is not same-origin with %s", r.Method, r.URL, r.Kind, w.base)
			continue
		}
		u, err := url.Parse(r.URL)
		if err != nil {
			t.Errorf("request URL %q: %v", r.URL, err)
			continue
		}
		method := r.Method
		if r.Kind == "ws" {
			method = "GET"
		}
		if !wfAllowedRequest(method, u.Path) {
			t.Errorf("request %s %s (%s) is not a row served to the LAN", r.Method, u.Path, r.Kind)
		}
	}
	if errs := page.ConsoleErrors(); len(errs) != 0 {
		raw, _ := json.Marshal(errs)
		t.Errorf("console errors: %s", raw)
	}
}
