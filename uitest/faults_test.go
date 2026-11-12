//go:build sil_ui

package uitest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/cdptest"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/events"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// faultKeyInfo is what the page shows for one fault key.
type faultKeyInfo struct {
	Text     string `json:"text"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	Port     string `json:"port"`
	Aria     string `json:"aria"`
	Pressed  string `json:"pressed"`
	Busy     string `json:"busy"`
	Disabled bool   `json:"disabled"`
	Error    bool   `json:"error"`
	W        float64
	H        float64
}

// faultGroupInfo is one bezel group of a bank.
type faultGroupInfo struct {
	Role   string         `json:"role"`
	Label  string         `json:"label"`
	Legend string         `json:"legend"`
	Top    float64        `json:"top"`
	Keys   []faultKeyInfo `json:"keys"`
}

// faultBankInfo is the bank of one port panel.
type faultBankInfo struct {
	Role   string           `json:"role"`
	Label  string           `json:"label"`
	Groups []faultGroupInfo `json:"groups"`
}

const faultBanksJS = `[...document.querySelectorAll('#ports .port')].map((q) => { const bank = q.querySelector('.bank');
  return {role: bank.getAttribute('role'), label: bank.getAttribute('aria-label'),
    groups: [...bank.querySelectorAll('.fgroup')].map((g) => ({role: g.getAttribute('role'), label: g.getAttribute('aria-label'),
      legend: (g.querySelector('.flegend') || {}).textContent, top: g.getBoundingClientRect().top,
      keys: [...g.querySelectorAll('button.fkey')].map((k) => { const r = k.getBoundingClientRect();
        return {text: k.textContent, title: k.title, kind: k.dataset.kind, port: k.dataset.port, aria: k.getAttribute('aria-label'),
          pressed: k.getAttribute('aria-pressed'), busy: k.getAttribute('aria-busy') || '', disabled: k.disabled,
          error: k.classList.contains('error'), W: r.width, H: r.height}; })}))}; })`

// faultBanks reads the banks of every panel in panel order.
func faultBanks(t *testing.T, p *cdptest.Page) []faultBankInfo {
	t.Helper()
	var out []faultBankInfo
	if err := p.Eval(within(t, 10*time.Second), faultBanksJS, &out); err != nil {
		t.Fatalf("reading the fault banks: %v", err)
	}
	return out
}

// faultKey reads one key (a fresh read of the page).
func faultKey(t *testing.T, p *cdptest.Page, port int, kind string) faultKeyInfo {
	t.Helper()
	for _, bank := range faultBanks(t, p) {
		for _, g := range bank.Groups {
			for _, k := range g.Keys {
				if k.Port == fmt.Sprint(port) && k.Kind == kind {
					return k
				}
			}
		}
	}
	t.Fatalf("no fault key %s on port %d", kind, port)
	return faultKeyInfo{}
}

// selectorOf is the CSS selector of one fault key.
func selectorOf(port int, kind string) string {
	return fmt.Sprintf(`#ports button.fkey[data-port="%d"][data-kind="%s"]`, port, kind)
}

// waitKeyPressed waits until the key's aria-pressed is want.
func waitKeyPressed(t *testing.T, p *cdptest.Page, port int, kind, want string) {
	t.Helper()
	pred := fmt.Sprintf(`(document.querySelector(%q) || {getAttribute: () => null}).getAttribute('aria-pressed') === %q`, selectorOf(port, kind), want)
	if err := p.WaitFor(within(t, 5*time.Second), pred); err != nil {
		t.Fatalf("key %s of port %d never got aria-pressed %s (now %+v): %v", kind, port, want, faultKey(t, p, port, kind), err)
	}
}

// clickFaultKey clicks the key the way the browser does for a pointer or the keyboard: one click event.
func clickFaultKey(t *testing.T, p *cdptest.Page, port int, kind string) {
	t.Helper()
	js := fmt.Sprintf(`(() => { document.querySelector(%q).click(); return true; })()`, selectorOf(port, kind))
	if err := p.Eval(within(t, 10*time.Second), js, nil); err != nil {
		t.Fatalf("pressing %s on port %d: %v", kind, port, err)
	}
}

// waitFaultBanks waits until every panel's bank holds n keys.
func waitFaultBanks(t *testing.T, p *cdptest.Page, n int) {
	t.Helper()
	pred := fmt.Sprintf(`[...document.querySelectorAll('#ports .bank')].length > 0 && [...document.querySelectorAll('#ports .bank')].every((b) => b.querySelectorAll('button.fkey').length === %d)`, n)
	if err := p.WaitFor(within(t, 15*time.Second), pred); err != nil {
		t.Fatalf("the fault banks never held %d keys each: %v", n, err)
	}
}

// TestFaultBankFromCatalog (FAULT-10, D-17): every port panel has a bank built from GET /api/v1/faults:
// one bezel group per catalog group in order of first appearance, one key per kind in table order, the
// key text the catalog label and its title the description. Pressing the unlit STUCK key of port 1 sends
// one fault.set with the port and the kind and no params, and the key lights when the server reports it.
func TestFaultBankFromCatalog(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := openPage(t, base)
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	catalog := control.NewFaultCatalog()
	waitFaultBanks(t, p, len(catalog))

	// The expected structure comes from the catalog, never from names written here.
	var groupOrder []string
	byGroup := map[string][]control.FaultKindInfo{}
	for _, k := range catalog {
		if _, ok := byGroup[k.Group]; !ok {
			groupOrder = append(groupOrder, k.Group)
		}
		byGroup[k.Group] = append(byGroup[k.Group], k)
	}
	if strings.Join(groupOrder, ",") != "mech,tach,plug" {
		t.Fatalf("catalog groups = %v, want mech, tach, plug for Rev 3.3", groupOrder)
	}

	banks := faultBanks(t, p)
	if len(banks) != 4 {
		t.Fatalf("%d banks, want one per port (4)", len(banks))
	}
	for i, bank := range banks {
		port := i + 1
		if bank.Role != "group" || bank.Label != fmt.Sprintf("Faults on port %d", port) {
			t.Errorf("bank %d: role %q label %q, want group and %q", i, bank.Role, bank.Label, fmt.Sprintf("Faults on port %d", port))
		}
		if len(bank.Groups) != len(groupOrder) {
			t.Errorf("bank %d has %d groups, want %d", i, len(bank.Groups), len(groupOrder))
			continue
		}
		for gi, name := range groupOrder {
			g := bank.Groups[gi]
			if g.Role != "group" || g.Label != strings.ToUpper(name)+" faults" || g.Legend != strings.ToUpper(name) {
				t.Errorf("bank %d group %d: role %q label %q legend %q, want group, %q and %q", i, gi, g.Role, g.Label, g.Legend, strings.ToUpper(name)+" faults", strings.ToUpper(name))
			}
			want := byGroup[name]
			if len(g.Keys) != len(want) {
				t.Errorf("bank %d group %s has %d keys, want %d", i, name, len(g.Keys), len(want))
				continue
			}
			for ki, k := range g.Keys {
				w := want[ki]
				wantAria := fmt.Sprintf("Set fault %s on port %d", strings.ReplaceAll(w.Kind, "_", " "), port)
				if k.Text != w.Label || k.Title != w.Description || k.Kind != w.Kind || k.Port != fmt.Sprint(port) || k.Aria != wantAria {
					t.Errorf("bank %d key %d = %+v, want label %q title %q kind %q port %d aria %q", i, ki, k, w.Label, w.Description, w.Kind, port, wantAria)
				}
				if k.Pressed != "false" || k.Disabled || k.Busy != "" {
					t.Errorf("bank %d key %s: pressed %q disabled %v busy %q, want an enabled unlit key", i, k.Kind, k.Pressed, k.Disabled, k.Busy)
				}
			}
		}
	}
	if k := faultKey(t, p, 3, "no_start"); k.Aria != "Set fault no start on port 3" {
		t.Errorf("no_start key of port 3 has aria-label %q, want %q", k.Aria, "Set fault no start on port 3")
	}
	if got := len(b.callsOf("Faults")); got != 1 {
		t.Errorf("GET faults was called %d times, want once for the connection", got)
	}

	clickFaultKey(t, p, 1, "stuck")
	calls := b.waitCalls(t, "SetFault", 1, 5*time.Second)
	if len(calls) != 1 || calls[0].Args != `{"port":1,"kind":"stuck"}` {
		t.Errorf("SetFault calls = %+v, want exactly one with port 1, kind stuck and no params", calls)
	}
	waitKeyPressed(t, p, 1, "stuck", "true")
	status := getStatus(t, base)
	ports, _ := status["ports"].([]any)
	faults, _ := ports[0].(map[string]any)["faults"].([]any)
	if len(faults) != 1 || faults[0].(map[string]any)["kind"] != "stuck" {
		t.Errorf("GET status ports[0].faults = %v, want [stuck]", faults)
	}
	for _, k := range []struct {
		port int
		kind string
	}{{1, "frozen"}, {2, "stuck"}, {4, "stuck"}} {
		if got := faultKey(t, p, k.port, k.kind); got.Pressed != "false" {
			t.Errorf("key %s of port %d is lit after a fault on port 1 stuck", k.kind, k.port)
		}
	}
	if msg := textOf(t, p, "#message"); msg != "" {
		t.Errorf("message line = %q after a successful press, want it empty", msg)
	}
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}

// TestFaultKeyLitOnlyFromServer (D-17): a key lights only from the server's state. A successful press
// whose events the bench withholds leaves the key unlit; a fault set by someone else lights the matching
// key; a clear darkens it; a replacement (a clear of the old kind and a set of the new) darkens the old
// key and lights the new one; pressing a lit key sends nothing.
func TestFaultKeyLitOnlyFromServer(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := openPage(t, base)
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	waitFaultBanks(t, p, len(control.NewFaultCatalog()))
	ctx := context.Background()

	// Events muted: the press succeeds, the reply ends the pending state, the key stays dark.
	b.MuteFaultEvents(true)
	clickFaultKey(t, p, 1, "stuck")
	b.waitCalls(t, "SetFault", 1, 5*time.Second)
	pred := fmt.Sprintf(`!document.querySelector(%q).hasAttribute('aria-busy')`, selectorOf(1, "stuck"))
	if err := p.WaitFor(within(t, 5*time.Second), pred); err != nil {
		t.Fatalf("the key stayed pending after the reply: %v", err)
	}
	if k := faultKey(t, p, 1, "stuck"); k.Pressed != "false" || k.Disabled {
		t.Errorf("after a reply without events the key is %+v, want unlit and enabled", k)
	}
	b.MuteFaultEvents(false)
	b.Mutate(func(st *control.Status) { st.Ports[0].Faults = []control.Fault{} })

	// A fault set without any press lights the matching key and no other.
	if _, err := b.SetFault(ctx, control.FaultSetRequest{Port: 2, Kind: "degraded"}); err != nil {
		t.Fatal(err)
	}
	waitKeyPressed(t, p, 2, "degraded", "true")
	if k := faultKey(t, p, 1, "degraded"); k.Pressed != "false" {
		t.Errorf("degraded of port 1 is lit by a fault of port 2: %+v", k)
	}
	if _, err := b.ClearFault(ctx, control.FaultClearRequest{Port: intp(2), Kind: "degraded"}); err != nil {
		t.Fatal(err)
	}
	waitKeyPressed(t, p, 2, "degraded", "false")

	// A replacement arrives as a clear and a set: the old key goes dark, the new one lights.
	if _, err := b.SetFault(ctx, control.FaultSetRequest{Port: 3, Kind: "frozen"}); err != nil {
		t.Fatal(err)
	}
	waitKeyPressed(t, p, 3, "frozen", "true")
	if _, err := b.SetFault(ctx, control.FaultSetRequest{Port: 3, Kind: "stuck"}); err != nil {
		t.Fatal(err)
	}
	waitKeyPressed(t, p, 3, "stuck", "true")
	waitKeyPressed(t, p, 3, "frozen", "false")

	// Pressing a lit key records no call: the unlit key pressed right after is the only new one.
	before := len(b.callsOf("SetFault"))
	clickFaultKey(t, p, 3, "stuck")
	clickFaultKey(t, p, 4, "stuck")
	calls := b.waitCalls(t, "SetFault", before+1, 5*time.Second)
	waitKeyPressed(t, p, 4, "stuck", "true")
	if got := b.callsOf("SetFault"); len(got) != before+1 || got[len(got)-1].Args != `{"port":4,"kind":"stuck"}` {
		t.Errorf("SetFault calls after pressing a lit and an unlit key = %+v (had %d), want only the unlit key's call", calls, before)
	}
	if k := faultKey(t, p, 3, "stuck"); k.Pressed != "true" {
		t.Errorf("pressing the lit key changed it: %+v", k)
	}

	// The page store agrees with GET status, faults included.
	var state map[string]any
	if err := p.Eval(within(t, 10*time.Second), `(await import('/js/store.js')).getState()`, &state); err != nil {
		t.Fatal(err)
	}
	if d := diffPaths("", state, getStatus(t, base)); len(d) != 0 {
		t.Errorf("page state and GET status differ at %v", d)
	}
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}

func intp(n int) *int { return &n }

// keyLook is the computed look of one fault key.
type keyLook struct {
	OutlineStyle string `json:"outlineStyle"`
	OutlineWidth string `json:"outlineWidth"`
	OutlineColor string `json:"outlineColor"`
	BorderStyle  string `json:"borderStyle"`
	Opacity      string `json:"opacity"`
	Class        string `json:"class"`
}

// keyLookOf reads the computed look of the key of kind on port.
func keyLookOf(t *testing.T, p *cdptest.Page, port int, kind string) keyLook {
	t.Helper()
	js := fmt.Sprintf(`(() => { const k = document.querySelector(%q), cs = getComputedStyle(k);
	  return {outlineStyle: cs.outlineStyle, outlineWidth: cs.outlineWidth, outlineColor: cs.outlineColor,
	    borderStyle: cs.borderTopStyle, opacity: cs.opacity, class: k.className}; })()`, selectorOf(port, kind))
	var l keyLook
	if err := p.Eval(within(t, 10*time.Second), js, &l); err != nil {
		t.Fatalf("reading the look of %s on port %d: %v", kind, port, err)
	}
	return l
}

// litKinds lists the kinds of port whose key is lit, in page order.
func litKinds(t *testing.T, p *cdptest.Page, port int) []string {
	t.Helper()
	js := fmt.Sprintf(`[...document.querySelectorAll('#ports button.fkey[data-port="%d"][aria-pressed="true"]')].map((k) => k.dataset.kind)`, port)
	var out []string
	if err := p.Eval(within(t, 10*time.Second), js, &out); err != nil {
		t.Fatalf("reading the lit keys of port %d: %v", port, err)
	}
	return out
}

// livePage opens a page on base and waits until it is LIVE with every bank filled.
func livePage(t *testing.T, base string) *cdptest.Page {
	t.Helper()
	p := openPage(t, base)
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	waitFaultBanks(t, p, len(control.NewFaultCatalog()))
	return p
}

// TestFaultKeyRefused (FAULT-10, D-17): a refused fault.set shows the API's message verbatim in the
// message line and a 2 px red outline on the key for 5 s; the key stays unlit, as the server reports it;
// a second refusal of the same key inside the 5 s restarts the timer.
func TestFaultKeyRefused(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := livePage(t, base)

	const msg = "unknown fault kind stuck; known: <b>x</b> & y"
	refuse := func() {
		b.FailNext("setfault", apperr.Failed("unknown_fault", msg, nil))
	}
	refuse()
	clickFaultKey(t, p, 1, "stuck")
	waitText(t, p, "#message", msg, 5*time.Second)
	t0 := sysClock.Now()
	if err := p.WaitFor(within(t, 5*time.Second), fmt.Sprintf(`document.querySelector(%q).classList.contains('error')`, selectorOf(1, "stuck"))); err != nil {
		t.Fatalf("the refused key never got the error class: %v", err)
	}
	look := keyLookOf(t, p, 1, "stuck")
	if look.OutlineStyle != "solid" || look.OutlineWidth != "2px" || look.OutlineColor != "rgb(255, 77, 77)" {
		t.Errorf("refused key outline = %+v, want 2px solid rgb(255, 77, 77)", look)
	}
	if k := faultKey(t, p, 1, "stuck"); k.Pressed != "false" || k.Busy != "" || k.Disabled {
		t.Errorf("refused key = %+v, want unlit, not busy and enabled again", k)
	}
	if k := faultKey(t, p, 2, "stuck"); k.Error {
		t.Errorf("the key of port 2 got the error outline of port 1's refusal: %+v", k)
	}
	var shown struct{ Role, Title string }
	if err := p.Eval(within(t, 5*time.Second), `({role: document.getElementById('message').getAttribute('role'), title: document.getElementById('message').title})`, &shown); err != nil || shown.Title != msg {
		t.Errorf("message line title = %q (%v), want the whole API message", shown.Title, err)
	}
	if n := len(b.callsOf("SetFault")); n != 1 {
		t.Errorf("%d SetFault calls, want one (no retry)", n)
	}
	if n := len(litKinds(t, p, 1)); n != 0 {
		t.Errorf("%d keys lit on port 1 after a refusal", n)
	}

	// A second refusal about 3 s in restarts the 5 s timer: the outline is still there 3 s after it,
	// which is 6 s after the first.
	if err := sysClock.Sleep(within(t, 5*time.Second), 3*time.Second-(sysClock.Now()-t0)); err != nil {
		t.Fatal(err)
	}
	refuse()
	clickFaultKey(t, p, 1, "stuck")
	b.waitCalls(t, "SetFault", 2, 5*time.Second)
	t1 := sysClock.Now()
	if err := sysClock.Sleep(within(t, 5*time.Second), 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if k := faultKey(t, p, 1, "stuck"); !k.Error {
		t.Errorf("the outline was gone %v after the second refusal (%v after the first): the timer was not restarted", sysClock.Now()-t1, sysClock.Now()-t0)
	}
	if err := p.WaitFor(within(t, 8*time.Second), fmt.Sprintf(`!document.querySelector(%q).classList.contains('error')`, selectorOf(1, "stuck"))); err != nil {
		t.Fatalf("the outline never went away: %v", err)
	}
	if d := sysClock.Now() - t1; d < 4500*time.Millisecond {
		t.Errorf("the outline lasted %v after the second refusal, want about 5 s", d)
	}
}

// TestFaultKeyPending (FAULT-10, D-17): a pressed key is aria-busy, disabled, dashed at opacity 0.7 and
// not lit until the reply; a second press records no second call; after the reply the key is lit by the
// server's event and no longer busy.
func TestFaultKeyPending(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := livePage(t, base)

	b.HoldFaults()
	clickFaultKey(t, p, 1, "stuck")
	b.waitCalls(t, "SetFault", 1, 5*time.Second)
	if err := p.WaitFor(within(t, 5*time.Second), fmt.Sprintf(`document.querySelector(%q).getAttribute('aria-busy') === 'true'`, selectorOf(1, "stuck"))); err != nil {
		t.Fatalf("the pressed key never became busy: %v", err)
	}
	k := faultKey(t, p, 1, "stuck")
	look := keyLookOf(t, p, 1, "stuck")
	if k.Busy != "true" || !k.Disabled || k.Pressed != "false" || look.BorderStyle != "dashed" || look.Opacity != "0.7" {
		t.Errorf("pending key = %+v look %+v, want busy, disabled, unlit, dashed at opacity 0.7", k, look)
	}
	// A press on a pending key sends nothing (a disabled button gets no click from the browser; a
	// synthetic one on the element is what the module itself must also ignore).
	clickFaultKey(t, p, 1, "stuck")
	if err := sysClock.Sleep(within(t, 3*time.Second), 400*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if n := len(b.callsOf("SetFault")); n != 1 {
		t.Errorf("%d SetFault calls while the first is pending, want 1", n)
	}
	if k := faultKey(t, p, 1, "stuck"); k.Pressed != "false" {
		t.Errorf("the key lit before the server reported anything: %+v", k)
	}
	if k := faultKey(t, p, 1, "frozen"); k.Busy != "" || k.Disabled {
		t.Errorf("a neighbouring key was affected by the pending press: %+v", k)
	}

	b.ReleaseFaults()
	waitKeyPressed(t, p, 1, "stuck", "true")
	if err := p.WaitFor(within(t, 5*time.Second), fmt.Sprintf(`!document.querySelector(%q).hasAttribute('aria-busy') && !document.querySelector(%q).disabled`, selectorOf(1, "stuck"), selectorOf(1, "stuck"))); err != nil {
		t.Fatalf("the key stayed busy or disabled after the reply: %v (%+v)", err, faultKey(t, p, 1, "stuck"))
	}
	if n := len(b.callsOf("SetFault")); n != 1 {
		t.Errorf("%d SetFault calls in all, want 1", n)
	}
}

// TestFaultKeyPressRacesEvent (FAULT-10, D-17, concurrency): while a press of STUCK is in flight the
// server reports FROZE set by someone else. FROZE lights, STUCK stays unlit until the server's replace
// arrives (clear of FROZE, set of STUCK), and then only STUCK is lit; a second page on the same bench
// shows the same lit keys at every step, because both render only server data.
func TestFaultKeyPressRacesEvent(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p1 := livePage(t, base)
	p2 := livePage(t, base)
	// Two tabs: the one opened first is hidden and Chrome does not run animation frames for it, which
	// is when the page paints. Frames on a timer make both tabs paint, the page's own code unchanged.
	for _, p := range []*cdptest.Page{p1, p2} {
		if err := p.Eval(within(t, 5*time.Second), `(window.requestAnimationFrame = (cb) => setTimeout(() => cb(performance.now()), 16), true)`, nil); err != nil {
			t.Fatal(err)
		}
	}

	same := func(step string, want ...string) {
		t.Helper()
		for i, p := range []*cdptest.Page{p1, p2} {
			got := litKinds(t, p, 1)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("%s: page %d lights %v on port 1, want %v", step, i+1, got, want)
			}
		}
	}

	b.HoldFaults()
	clickFaultKey(t, p1, 1, "stuck")
	b.waitCalls(t, "SetFault", 1, 5*time.Second)

	// Someone else sets FROZE on port 1 meanwhile.
	frozen, _ := model.FaultKindOf("frozen")
	b.Emit(events.Event{K: "fault", Port: 1, ID: "frozen", Group: frozen.Group, Action: model.ActionSet, V: frozen.Defaults()}, func(st *control.Status) {
		st.Ports[0].Faults = control.NewFaults(model.Faults{{Kind: "frozen", Params: frozen.Defaults()}})
	})
	for _, p := range []*cdptest.Page{p1, p2} {
		waitKeyPressed(t, p, 1, "frozen", "true")
	}
	same("FROZE set while STUCK is pending", "frozen")
	if k := faultKey(t, p1, 1, "stuck"); k.Busy != "true" || k.Pressed != "false" {
		t.Errorf("the pending key = %+v, want busy and unlit", k)
	}
	if err := sysClock.Sleep(within(t, 3*time.Second), 400*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	same("a moment later, still held", "frozen")

	b.ReleaseFaults()
	for _, p := range []*cdptest.Page{p1, p2} {
		waitKeyPressed(t, p, 1, "stuck", "true")
		waitKeyPressed(t, p, 1, "frozen", "false")
	}
	same("after the replace", "stuck")
	if err := p1.WaitFor(within(t, 5*time.Second), fmt.Sprintf(`!document.querySelector(%q).hasAttribute('aria-busy')`, selectorOf(1, "stuck"))); err != nil {
		t.Fatalf("the key stayed busy after the reply: %v", err)
	}
	status := getStatus(t, base)
	ports, _ := status["ports"].([]any)
	faults, _ := ports[0].(map[string]any)["faults"].([]any)
	if len(faults) != 1 || faults[0].(map[string]any)["kind"] != "stuck" {
		t.Errorf("GET status ports[0].faults = %v, want [stuck]", faults)
	}
}

// TestFaultKeyRefusalSurvivesRebuild (D-17): the red outline belongs to the key of the refused port and
// kind, not to the element: when the next catalog changes the keys and the page rebuilds them inside the
// five seconds, the new STUCK key still carries the outline and no other key does.
func TestFaultKeyRefusalSurvivesRebuild(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := livePage(t, base)

	b.FailNext("setfault", apperr.Failed("unknown_fault", "refused for the rebuild test", nil))
	clickFaultKey(t, p, 1, "stuck")
	waitText(t, p, "#message", "refused for the rebuild test", 5*time.Second)

	catalog := control.NewFaultCatalog()
	catalog[0].Description = "a new description after the catalog changed"
	b.SetCatalog(catalog)
	b.DropStreams()
	pred := fmt.Sprintf(`document.querySelector(%q).title === %q`, selectorOf(1, catalog[0].Kind), catalog[0].Description)
	if err := p.WaitFor(within(t, 5*time.Second), pred); err != nil {
		t.Fatalf("the keys were never rebuilt from the new catalog: %v", err)
	}
	for _, bank := range faultBanks(t, p) {
		for _, g := range bank.Groups {
			for _, k := range g.Keys {
				want := k.Port == "1" && k.Kind == "stuck"
				if k.Error != want {
					t.Errorf("key %s of port %s has error %v after the rebuild, want %v", k.Kind, k.Port, k.Error, want)
				}
			}
		}
	}
}

// bankState is what one bank shows besides keys.
type bankState struct {
	H        float64 `json:"h"`
	Keys     int     `json:"keys"`
	Children int     `json:"children"`
	Head     string  `json:"head"`
	Body     string  `json:"body"`
	HasHead  bool    `json:"hasHead"`
}

// bankStates reads every bank's height, key count and empty-state words.
func bankStates(t *testing.T, p *cdptest.Page) []bankState {
	t.Helper()
	js := `[...document.querySelectorAll('#ports .bank')].map((b) => { const h = b.querySelector('.fempty-head'), d = b.querySelector('.fempty-body');
	  return {h: b.getBoundingClientRect().height, keys: b.querySelectorAll('button.fkey').length, children: b.children.length,
	    head: h ? h.textContent : '', body: d ? d.textContent : '', hasHead: h !== null}; })`
	var out []bankState
	if err := p.Eval(within(t, 10*time.Second), js, &out); err != nil {
		t.Fatalf("reading the banks: %v", err)
	}
	return out
}

// waitBankHead waits until every bank (at least one) shows the empty-state heading head.
func waitBankHead(t *testing.T, p *cdptest.Page, head string) {
	t.Helper()
	pred := fmt.Sprintf(`(() => { const bs = [...document.querySelectorAll('#ports .bank')];
	  return bs.length > 0 && bs.every((b) => (b.querySelector('.fempty-head') || {}).textContent === %q); })()`, head)
	if err := p.WaitFor(within(t, 15*time.Second), pred); err != nil {
		t.Fatalf("the banks never showed %q (now %+v): %v", head, bankStates(t, p), err)
	}
}

// wantEmptyBanks checks that every bank holds only the words head and body at its fixed 64 px.
func wantEmptyBanks(t *testing.T, p *cdptest.Page, head, body string) {
	t.Helper()
	banks := bankStates(t, p)
	if len(banks) == 0 {
		t.Fatal("no banks on the page")
	}
	for i, b := range banks {
		if b.Keys != 0 || b.Children != 1 || b.Head != head || b.Body != body || b.H != 64 {
			t.Errorf("bank %d = %+v, want only %q / %q at 64 px", i, b, head, body)
		}
	}
}

const (
	unavailableHead = "FAULT KEYS UNAVAILABLE"
	unavailableBody = "The fault catalog could not be loaded. It is fetched again on the next reconnect."
	noKindsHead     = "NO FAULT KINDS"
	noKindsBody     = "The simulator reports no fault kinds. Nothing to do."
)

// TestFaultBankCatalogStates (FAULT-10, D-17): before the catalog answers each bank is present, empty and
// 64 px high; a failed catalog fetch puts FAULT KEYS UNAVAILABLE and its body in every bank and the
// server's text in the message line, and the next reconnect fetches again and builds the keys; a catalog
// with no kinds shows NO FAULT KINDS; nothing is lit in any of these states.
func TestFaultBankCatalogStates(t *testing.T) {
	// Before the catalog answers: the snapshot is held, so nothing was fetched yet.
	b0 := newBench(t)
	b0.HoldSnapshot()
	p0 := openPage(t, newSite(t, b0))
	waitText(t, p0, "#link", "CONNECTING", 15*time.Second)
	banks := bankStates(t, p0)
	if len(banks) == 0 {
		t.Fatal("no banks before the catalog answered")
	}
	for i, b := range banks {
		if b.Keys != 0 || b.Children != 0 || b.H != 64 {
			t.Errorf("bank %d before the catalog = %+v, want present, empty and 64 px high", i, b)
		}
	}
	if got := len(b0.callsOf("Faults")); got != 0 {
		t.Errorf("GET faults was called %d times before the first snapshot", got)
	}
	b0.ReleaseSnapshot()
	waitFaultBanks(t, p0, len(control.NewFaultCatalog()))
	for i, b := range bankStates(t, p0) {
		if b.H != 64 {
			t.Errorf("bank %d is %v px high once filled, want it to stay 64 (no jump)", i, b.H)
		}
	}

	// A failed fetch: the words in every bank, the server's text in the message line.
	b := newBench(t)
	const msg = "cannot list the fault kinds: <b>boom</b>"
	b.FailNext("faults", apperr.Infra("internal", msg, nil))
	p := openPage(t, newSite(t, b))
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	waitText(t, p, "#message", msg, 10*time.Second)
	waitBankHead(t, p, unavailableHead)
	wantEmptyBanks(t, p, unavailableHead, unavailableBody)
	if n := len(litKinds(t, p, 1)); n != 0 {
		t.Errorf("%d keys lit while the catalog is unavailable", n)
	}

	// The reconnect fetches again and builds the keys in place of the words.
	b.DropStreams()
	waitFaultBanks(t, p, len(control.NewFaultCatalog()))
	if got := len(b.callsOf("Faults")); got != 2 {
		t.Errorf("GET faults was called %d times, want 2 (the failure, then the reconnect)", got)
	}
	if n := len(bankStates(t, p)); n != 4 {
		t.Errorf("%d banks, want 4", n)
	}

	// A catalog with no kinds.
	b.SetCatalog([]control.FaultKindInfo{})
	b.DropStreams()
	waitBankHead(t, p, noKindsHead)
	wantEmptyBanks(t, p, noKindsHead, noKindsBody)

	// And back: the next answer replaces the words with the keys.
	b.SetCatalog(nil)
	b.DropStreams()
	waitFaultBanks(t, p, len(control.NewFaultCatalog()))
	for i, bs := range bankStates(t, p) {
		if bs.HasHead {
			t.Errorf("bank %d still shows empty-state words next to its keys: %+v", i, bs)
		}
	}
}

// TestFaultKeysDisabledWhileStale (FAULT-10, D-17): while the WebSocket is lost every key is disabled at
// opacity 0.4 and the lit key keeps its state, even when the server's state changed meanwhile; the fresh
// snapshot after the reconnect enables the keys and re-derives every one. On first load, while LINK is
// CONNECTING, nothing is lit and no key is enabled.
func TestFaultKeysDisabledWhileStale(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := livePage(t, base)
	ctx := context.Background()

	if _, err := b.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "stuck"}); err != nil {
		t.Fatal(err)
	}
	waitKeyPressed(t, p, 1, "stuck", "true")
	enabledKeys := `[...document.querySelectorAll('#ports button.fkey')].filter((k) => !k.disabled).length`
	var enabled int
	if err := p.Eval(within(t, 5*time.Second), enabledKeys, &enabled); err != nil || enabled != 36 {
		t.Fatalf("enabled keys while live = %d (%v), want 36", enabled, err)
	}

	// The WebSocket is lost and the next snapshot is held, so the page stays stale long enough to look.
	b.HoldSnapshot()
	b.DropStreams()
	waitText(t, p, "#link", "DISCONNECTED, RETRYING", 5*time.Second)
	b.waitCalls(t, "Watch", 2, 10*time.Second)
	if err := p.WaitFor(within(t, 5*time.Second), `document.body.classList.contains('stale')`); err != nil {
		t.Fatalf("the page never went stale: %v", err)
	}
	if err := p.Eval(within(t, 5*time.Second), enabledKeys, &enabled); err != nil || enabled != 0 {
		t.Errorf("%d keys enabled while stale (%v), want none", enabled, err)
	}
	for _, kind := range []string{"stuck", "frozen"} {
		if l := keyLookOf(t, p, 1, kind); l.Opacity != "0.4" {
			t.Errorf("%s key opacity while stale = %s, want 0.4", kind, l.Opacity)
		}
	}
	if k := faultKey(t, p, 1, "stuck"); k.Pressed != "true" || !k.Disabled {
		t.Errorf("the lit key while stale = %+v, want disabled and still lit", k)
	}

	// The server's state moves on while the page is stale; the page shows its last report, never a guess.
	b.Mutate(func(st *control.Status) {
		st.Ports[0].Faults = control.NewFaults(model.Faults{{Kind: "frozen", Params: map[string]float64{}}})
	})
	settle(t, 500*time.Millisecond)
	if got := litKinds(t, p, 1); strings.Join(got, ",") != "stuck" {
		t.Errorf("lit keys while stale = %v, want the last report [stuck]", got)
	}
	before := len(b.callsOf("SetFault"))
	clickFaultKey(t, p, 1, "degraded")
	settle(t, 300*time.Millisecond)
	if n := len(b.callsOf("SetFault")); n != before {
		t.Errorf("a press on a disabled key sent a request")
	}

	// The reconnect: the fresh snapshot re-derives every key and the keys are enabled again.
	b.ReleaseSnapshot()
	waitText(t, p, "#link", "LIVE", 10*time.Second)
	waitKeyPressed(t, p, 1, "frozen", "true")
	waitKeyPressed(t, p, 1, "stuck", "false")
	if err := p.Eval(within(t, 5*time.Second), enabledKeys, &enabled); err != nil || enabled != 36 {
		t.Errorf("enabled keys after the reconnect = %d (%v), want 36", enabled, err)
	}
	if got := litKinds(t, p, 1); strings.Join(got, ",") != "frozen" {
		t.Errorf("lit keys after the reconnect = %v, want [frozen]", got)
	}

	// First load: while the link is connecting nothing is lit and no key is enabled.
	b2 := newBench(t)
	if _, err := b2.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "stuck"}); err != nil {
		t.Fatal(err)
	}
	b2.HoldSnapshot()
	p2 := openPage(t, newSite(t, b2))
	waitText(t, p2, "#link", "CONNECTING", 15*time.Second)
	settle(t, 300*time.Millisecond)
	var first struct{ Lit, Enabled int }
	if err := p2.Eval(within(t, 5*time.Second), `({lit: document.querySelectorAll('#ports button.fkey[aria-pressed="true"]').length, enabled: [...document.querySelectorAll('#ports button.fkey')].filter((k) => !k.disabled).length})`, &first); err != nil {
		t.Fatal(err)
	}
	if first.Lit != 0 || first.Enabled != 0 {
		t.Errorf("while CONNECTING %d keys are lit and %d enabled, want 0 and 0", first.Lit, first.Enabled)
	}
	b2.ReleaseSnapshot()
	waitKeyPressed(t, p2, 1, "stuck", "true")
	if err := p2.Eval(within(t, 5*time.Second), enabledKeys, &enabled); err != nil || enabled != 36 {
		t.Errorf("enabled keys once live = %d (%v), want 36", enabled, err)
	}
}

// TestFaultBankZeroOneMany (FAULT-10, D-17): one bank per entry of the status ports array, never a
// hard-coded four; zero, one, two or three lit keys per port all render from ports[i].faults.
func TestFaultBankZeroOneMany(t *testing.T) {
	kinds := len(control.NewFaultCatalog())
	for _, n := range []int{1, 2} {
		b := newBench(t)
		b.SetPorts(n)
		p := livePage(t, newSite(t, b))
		banks := faultBanks(t, p)
		if len(banks) != n {
			t.Fatalf("%d ports give %d banks", n, len(banks))
		}
		for i, bank := range banks {
			if bank.Label != fmt.Sprintf("Faults on port %d", i+1) {
				t.Errorf("%d ports: bank %d is labelled %q", n, i, bank.Label)
			}
			count := 0
			for _, g := range bank.Groups {
				count += len(g.Keys)
			}
			if count != kinds {
				t.Errorf("%d ports: bank %d has %d keys, want %d", n, i, count, kinds)
			}
		}
	}

	// Zero, one, two and three active faults on the four default ports, from the first snapshot.
	b := newBench(t)
	set := func(port int, kinds ...string) {
		var fs model.Faults
		for _, k := range kinds {
			fk, _ := model.FaultKindOf(k)
			fs = append(fs, model.Fault{Kind: k, Params: fk.Defaults()})
		}
		b.Mutate(func(st *control.Status) { st.Ports[port-1].Faults = control.NewFaults(fs) })
	}
	set(2, "stuck")
	set(3, "degraded", "intermittent")
	set(4, "frozen", "tach_dead", "unplugged")
	p := livePage(t, newSite(t, b))
	want := map[int]string{1: "", 2: "stuck", 3: "degraded,intermittent", 4: "frozen,tach_dead,unplugged"}
	for port, w := range want {
		if got := strings.Join(litKinds(t, p, port), ","); got != w {
			t.Errorf("port %d lights %q, want %q", port, got, w)
		}
	}

	// Live: port 1 goes from zero to three lit keys by events, and back to one.
	ctx := context.Background()
	for _, k := range []string{"frozen", "intermittent", "unplugged"} {
		if _, err := b.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: k}); err != nil {
			t.Fatal(err)
		}
		waitKeyPressed(t, p, 1, k, "true")
	}
	if got := strings.Join(litKinds(t, p, 1), ","); got != "frozen,intermittent,unplugged" {
		t.Errorf("port 1 lights %q after three sets, want frozen, intermittent and unplugged", got)
	}
	for _, k := range []string{"frozen", "unplugged"} {
		if _, err := b.ClearFault(ctx, control.FaultClearRequest{Port: intp(1), Kind: k}); err != nil {
			t.Fatal(err)
		}
		waitKeyPressed(t, p, 1, k, "false")
	}
	if got := strings.Join(litKinds(t, p, 1), ","); got != "intermittent" {
		t.Errorf("port 1 lights %q after two clears, want intermittent", got)
	}
}

// TestFaultKeyLongLabel (FAULT-10, T-05-29): a label longer than five characters is truncated with an
// ellipsis in the 52 px key and never widens it; the description is the key's title literally, and its
// markup creates no element.
func TestFaultKeyLongLabel(t *testing.T) {
	b := newBench(t)
	const desc = `<b>x</b> & "quoted" <img src=x onerror=alert(1)>`
	b.SetCatalog([]control.FaultKindInfo{
		{Kind: "long_label", Label: "ABCDEFGHIJKL", Group: "mech", Description: desc, Params: []control.FaultParamInfo{}},
		{Kind: "short_one", Label: "OK", Group: "mech", Description: "plain", Params: []control.FaultParamInfo{}},
	})
	p := livePage2(t, newSite(t, b), 2)

	k := faultKey(t, p, 1, "long_label")
	if k.Text != "ABCDEFGHIJKL" || k.Title != desc || k.W != 52 || k.H != 44 {
		t.Errorf("long key = %+v, want the full text, the description literally as title and 52 x 44", k)
	}
	if o := faultKey(t, p, 1, "short_one"); o.W != 52 {
		t.Errorf("short key is %v px wide, want 52", o.W)
	}
	var look struct {
		Overflow   string `json:"overflow"`
		TextOver   string `json:"textOver"`
		WhiteSpace string `json:"whiteSpace"`
		Clipped    bool   `json:"clipped"`
		Injected   int    `json:"injected"`
	}
	js := fmt.Sprintf(`(() => { const k = document.querySelector(%q), cs = getComputedStyle(k);
	  return {overflow: cs.overflowX, textOver: cs.textOverflow, whiteSpace: cs.whiteSpace, clipped: k.scrollWidth > k.clientWidth,
	    injected: document.querySelectorAll('#ports .bank b, #ports .bank img, #ports .bank script').length}; })()`, selectorOf(1, "long_label"))
	if err := p.Eval(within(t, 5*time.Second), js, &look); err != nil {
		t.Fatal(err)
	}
	if look.Overflow != "hidden" || look.TextOver != "ellipsis" || look.WhiteSpace != "nowrap" || !look.Clipped {
		t.Errorf("long key style = %+v, want hidden, ellipsis, nowrap and a truncated text", look)
	}
	if look.Injected != 0 {
		t.Errorf("%d elements were created from the description's markup, want none", look.Injected)
	}
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors (an injected handler may have run): %v", errs)
	}
}

// livePage2 is livePage for a catalog of n kinds.
func livePage2(t *testing.T, base string, n int) *cdptest.Page {
	t.Helper()
	p := openPage(t, base)
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	waitFaultBanks(t, p, n)
	return p
}

// TestFaultGroupWraps (FAULT-10, D-17): a group is a wrapping flex row, so a catalog with more kinds than
// Rev 3.3 puts the keys that do not fit onto a further line inside the group instead of clipping them or
// pushing the group out of its bank. Eight kinds do not fit one line of the 356 px panel on a phone, and
// fourteen do not fit one of the 610 px panel at 1280 px.
func TestFaultGroupWraps(t *testing.T) {
	cases := []struct {
		name   string
		n      int
		phone  bool
		wantNL int // at least this many lines
	}{
		{"eight kinds on a phone", 8, true, 2},
		{"fourteen kinds on a desktop", 14, false, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var kinds []control.FaultKindInfo
			for i := 1; i <= c.n; i++ {
				kinds = append(kinds, control.FaultKindInfo{Kind: fmt.Sprintf("kind_%d", i), Label: fmt.Sprintf("K%d", i), Group: "mech",
					Description: fmt.Sprintf("kind %d", i), Params: []control.FaultParamInfo{}})
			}
			b := newBench(t)
			b.SetCatalog(kinds)
			base := newSite(t, b)
			var p *cdptest.Page
			if c.phone {
				p = openSized(t, base, 390, 844, true)
			} else {
				p = openSized(t, base, 1280, 720, false)
			}
			waitText(t, p, "#link", "LIVE", 15*time.Second)
			waitFaultBanks(t, p, c.n)

			var geo struct {
				Group struct{ L, R, T, B float64 }
				Bank  struct{ L, R float64 }
				Keys  []struct{ L, R, T, B, W float64 }
			}
			js := `(() => { const g = document.querySelector('#ports .port .fgroup'), gr = g.getBoundingClientRect(), br = g.parentElement.getBoundingClientRect();
			  return {group: {l: gr.left, r: gr.right, t: gr.top, b: gr.bottom}, bank: {l: br.left, r: br.right},
			    keys: [...g.querySelectorAll('button.fkey')].map((k) => { const r = k.getBoundingClientRect(); return {l: r.left, r: r.right, t: r.top, b: r.bottom, w: r.width}; })}; })()`
			if err := p.Eval(within(t, 10*time.Second), js, &geo); err != nil {
				t.Fatal(err)
			}
			if len(geo.Keys) != c.n {
				t.Fatalf("%d keys in the group, want %d", len(geo.Keys), c.n)
			}
			tops := map[float64]bool{}
			for i, k := range geo.Keys {
				tops[k.T] = true
				if k.W != 52 {
					t.Errorf("key %d is %v px wide, want 52", i+1, k.W)
				}
				if k.L < geo.Group.L || k.R > geo.Group.R+0.5 || k.T < geo.Group.T || k.B > geo.Group.B+0.5 {
					t.Errorf("key %d (%+v) is outside its group (%+v): clipped", i+1, k, geo.Group)
				}
			}
			if len(tops) < c.wantNL {
				t.Errorf("the keys sit on %d line(s), want at least %d (they must wrap inside the group)", len(tops), c.wantNL)
			}
			if geo.Group.R > geo.Bank.R+0.5 {
				t.Errorf("the group ends at %v, beyond its bank at %v", geo.Group.R, geo.Bank.R)
			}
			if h := geo.Group.B - geo.Group.T; h <= 64 {
				t.Errorf("the group is %v px high with %d lines of keys, want it to grow past 64", h, len(tops))
			}
		})
	}
}

// menuRow is one parameter row of the parameter menu as the page shows it.
type menuRow struct {
	Name         string `json:"name"`
	Range        string `json:"rng"`
	RowTitle     string `json:"rowTitle"`
	NameOverflow string `json:"nameOverflow"`
	Value        string `json:"value"`
	Aria         string `json:"aria"`
	Dirty        bool   `json:"dirty"`
	Error        bool   `json:"error"`
	Disabled     bool   `json:"disabled"`
	Type         string `json:"type"`
	Inputmode    string `json:"inputmode"`
	Autocomplete string `json:"autocomplete"`
	Bottom       string `json:"bottom"`
	W            float64
	H            float64
}

// menuButton is one softkey of the parameter menu.
type menuButton struct {
	Text     string `json:"text"`
	Disabled bool   `json:"disabled"`
	H        float64
}

// menuInfo is what the page shows for the parameter menu of one port.
type menuInfo struct {
	Exists     bool         `json:"exists"`
	Hidden     bool         `json:"hidden"`
	Visible    bool         `json:"visible"`
	Role       string       `json:"role"`
	Label      string       `json:"label"`
	Title      string       `json:"title"`
	TitleFlow  string       `json:"titleOverflow"`
	None       string       `json:"none"`
	Rows       []menuRow    `json:"rows"`
	Buttons    []menuButton `json:"buttons"`
	FocusIn    bool         `json:"focusIn"`
	FocusText  string       `json:"focusText"`
	FocusKey   string       `json:"focusKey"`
	Position   string       `json:"position"`
	X          float64
	Y          float64
	W          float64
	H          float64
	BodyScroll bool `json:"bodyScroll"`
}

const menuJS = `(() => { const m = document.getElementById('fmenu-p%d'); if (!m) { return {exists: false}; }
  const a = document.activeElement, t = m.querySelector('.fmenu-title'), n = m.querySelector('.fmenu-none');
  const body = m.querySelector('.fmenu-body'), r = m.getBoundingClientRect();
  return {exists: true, hidden: m.hidden, visible: m.getClientRects().length > 0, role: m.getAttribute('role'),
    label: m.getAttribute('aria-label'), title: t ? t.textContent : '', titleOverflow: t ? getComputedStyle(t).textOverflow : '',
    none: n ? n.textContent : '', position: getComputedStyle(m).position, X: r.x, Y: r.y, W: r.width, H: r.height,
    bodyScroll: body ? body.scrollHeight > body.clientHeight : false,
    rows: [...m.querySelectorAll('.fparam')].map((row) => { const i = row.querySelector('input'), nm = row.querySelector('.fparam-n'),
      rg = row.querySelector('.fparam-r'), ir = i.getBoundingClientRect(), rr = row.getBoundingClientRect();
      return {name: nm.textContent, rng: rg.textContent, rowTitle: row.title, nameOverflow: getComputedStyle(nm).textOverflow,
        value: i.value, aria: i.getAttribute('aria-label'), dirty: i.classList.contains('dirty'), error: i.classList.contains('error'),
        disabled: i.disabled, type: i.type, inputmode: i.getAttribute('inputmode'), autocomplete: i.getAttribute('autocomplete'),
        bottom: getComputedStyle(i).borderBottomWidth, W: ir.width, H: rr.height}; }),
    buttons: [...m.querySelectorAll('button')].map((b) => ({text: b.textContent, disabled: b.disabled, H: b.getBoundingClientRect().height})),
    focusIn: m.contains(a), focusText: a ? a.tagName + ':' + (a.getAttribute('aria-label') || a.textContent) : '',
    focusKey: a && a.matches && a.matches('button.fkey') ? a.dataset.port + ':' + a.dataset.kind : ''}; })()`

// menuOf reads the parameter menu of a port (Exists is false until the page created it).
func menuOf(t *testing.T, p *cdptest.Page, port int) menuInfo {
	t.Helper()
	var m menuInfo
	if err := p.Eval(within(t, 10*time.Second), fmt.Sprintf(menuJS, port), &m); err != nil {
		t.Fatalf("reading the menu of port %d: %v", port, err)
	}
	return m
}

// waitMenuOpen waits until the menu of port is shown.
func waitMenuOpen(t *testing.T, p *cdptest.Page, port int) menuInfo {
	t.Helper()
	pred := fmt.Sprintf(`(() => { const m = document.getElementById('fmenu-p%d'); return !!m && !m.hidden; })()`, port)
	if err := p.WaitFor(within(t, 5*time.Second), pred); err != nil {
		t.Fatalf("the menu of port %d never opened (now %+v): %v", port, menuOf(t, p, port), err)
	}
	return menuOf(t, p, port)
}

// waitMenuClosed waits until the menu of port is hidden (or was never created).
func waitMenuClosed(t *testing.T, p *cdptest.Page, port int) {
	t.Helper()
	pred := fmt.Sprintf(`(() => { const m = document.getElementById('fmenu-p%d'); return !m || m.hidden; })()`, port)
	if err := p.WaitFor(within(t, 5*time.Second), pred); err != nil {
		t.Fatalf("the menu of port %d never closed (now %+v): %v", port, menuOf(t, p, port), err)
	}
}

// openMenus counts the menus shown on the page.
func openMenus(t *testing.T, p *cdptest.Page) int {
	t.Helper()
	var n int
	if err := p.Eval(within(t, 10*time.Second), `[...document.querySelectorAll('.fmenu')].filter((m) => !m.hidden).length`, &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// clickMenuButton clicks the softkey of port's menu whose text is text.
func clickMenuButton(t *testing.T, p *cdptest.Page, port int, text string) {
	t.Helper()
	js := fmt.Sprintf(`(() => { const b = [...document.querySelectorAll('#fmenu-p%d button')].find((x) => x.textContent === %q);
	  if (!b) { return false; } b.click(); return true; })()`, port, text)
	var ok bool
	if err := p.Eval(within(t, 10*time.Second), js, &ok); err != nil || !ok {
		t.Fatalf("clicking %q in the menu of port %d: %v (found %v)", text, port, err, ok)
	}
}

// paramSel is the CSS selector of one parameter input of a port's menu.
func paramSel(port int, kind, param string) string {
	return fmt.Sprintf(`#fmenu-p%d input[aria-label="%s of fault %s on port %d"]`, port, param, strings.ReplaceAll(kind, "_", " "), port)
}

// typeParam focuses the parameter input, selects its text and types text key by key.
func typeParam(t *testing.T, p *cdptest.Page, sel, text string) {
	t.Helper()
	var ok bool
	js := fmt.Sprintf(`(() => { const e = document.querySelector(%q); e.focus(); e.select(); return document.activeElement === e; })()`, sel)
	if err := p.Eval(within(t, 10*time.Second), js, &ok); err != nil || !ok {
		t.Fatalf("focusing %s: %v (focused %v)", sel, err, ok)
	}
	for _, r := range text {
		pressKey(t, p, string(r))
	}
}

// waitFocusOnKey waits until the focus is on the fault key of port and kind.
func waitFocusOnKey(t *testing.T, p *cdptest.Page, port int, kind string) {
	t.Helper()
	pred := fmt.Sprintf(`document.activeElement === document.querySelector(%q)`, selectorOf(port, kind))
	if err := p.WaitFor(within(t, 5*time.Second), pred); err != nil {
		t.Fatalf("the focus never returned to key %s of port %d (menu %+v): %v", kind, port, menuOf(t, p, port), err)
	}
}

// keyExpansion reads aria-expanded and aria-controls of a key ("" when absent).
func keyExpansion(t *testing.T, p *cdptest.Page, port int, kind string) (expanded, controls string) {
	t.Helper()
	var out [2]string
	js := fmt.Sprintf(`(() => { const k = document.querySelector(%q); return [k.getAttribute('aria-expanded') || '', k.getAttribute('aria-controls') || '']; })()`, selectorOf(port, kind))
	if err := p.Eval(within(t, 10*time.Second), js, &out); err != nil {
		t.Fatal(err)
	}
	return out[0], out[1]
}

// setFaultWith sets kind on port in the bench with the given numeric params (the others take defaults).
func setFaultWith(t *testing.T, b *bench, port int, kind string, params map[string]string) {
	t.Helper()
	req := control.FaultSetRequest{Port: port, Kind: kind}
	if len(params) > 0 {
		req.Params = map[string]json.RawMessage{}
		for k, v := range params {
			req.Params[k] = json.RawMessage(v)
		}
	}
	if _, err := b.SetFault(context.Background(), req); err != nil {
		t.Fatal(err)
	}
}

// litPage is a live page with the given faults already set (port, kind) and their keys lit.
func litPage(t *testing.T, b *bench, base string, faults ...[2]string) *cdptest.Page {
	t.Helper()
	for _, f := range faults {
		var port int
		fmt.Sscan(f[0], &port)
		setFaultWith(t, b, port, f[1], nil)
	}
	p := livePage(t, base)
	for _, f := range faults {
		var port int
		fmt.Sscan(f[0], &port)
		waitKeyPressed(t, p, port, f[1], "true")
	}
	return p
}

// TestFaultMenuClear (FAULT-10, D-17, the tracer): pressing a lit STUCK key opens its side menu (title,
// `No parameters`, only CLEAR FAULT, focus on it, aria-expanded and aria-controls on the key); CLEAR FAULT
// sends one fault.clear with the port and the kind, and the key darkens, the menu closes and the focus
// returns to the key only from the server's clear event.
func TestFaultMenuClear(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := litPage(t, b, base, [2]string{"1", "stuck"})

	if exp, ctl := keyExpansion(t, p, 1, "stuck"); exp != "false" || ctl != "fmenu-p1" {
		t.Errorf("lit closed key: aria-expanded %q aria-controls %q, want false and fmenu-p1", exp, ctl)
	}
	if exp, ctl := keyExpansion(t, p, 1, "frozen"); exp != "" || ctl != "" {
		t.Errorf("unlit key: aria-expanded %q aria-controls %q, want neither", exp, ctl)
	}
	clickFaultKey(t, p, 1, "stuck")
	m := waitMenuOpen(t, p, 1)
	if !m.Visible || m.Role != "group" || m.Label != "Parameters of fault stuck on port 1" || m.Title != "STUCK \u00b7 P1" {
		t.Errorf("menu = %+v, want a visible group labelled for stuck on port 1 titled STUCK \u00b7 P1", m)
	}
	if m.None != "No parameters" || len(m.Rows) != 0 {
		t.Errorf("menu body = %q with %d rows, want `No parameters` and no rows", m.None, len(m.Rows))
	}
	if len(m.Buttons) != 1 || m.Buttons[0].Text != "CLEAR FAULT" || m.Buttons[0].Disabled || m.Buttons[0].H < 44 {
		t.Errorf("menu softkeys = %+v, want only an enabled CLEAR FAULT at least 44 px high", m.Buttons)
	}
	if !m.FocusIn || m.FocusText != "BUTTON:CLEAR FAULT" {
		t.Errorf("focus = %q (in menu %v), want CLEAR FAULT", m.FocusText, m.FocusIn)
	}
	if exp, ctl := keyExpansion(t, p, 1, "stuck"); exp != "true" || ctl != "fmenu-p1" {
		t.Errorf("open key: aria-expanded %q aria-controls %q, want true and fmenu-p1", exp, ctl)
	}
	if n := len(b.callsOf("ClearFault")) + len(b.callsOf("SetFault")); n != 1 {
		t.Errorf("opening the menu sent a request (%d fault calls, want only the setup's one)", n)
	}

	clickMenuButton(t, p, 1, "CLEAR FAULT")
	calls := b.waitCalls(t, "ClearFault", 1, 5*time.Second)
	if len(calls) != 1 || calls[0].Args != `{"port":1,"kind":"stuck"}` {
		t.Errorf("ClearFault calls = %+v, want exactly one with port 1 and kind stuck", calls)
	}
	waitKeyPressed(t, p, 1, "stuck", "false")
	waitMenuClosed(t, p, 1)
	waitFocusOnKey(t, p, 1, "stuck")
	if exp, ctl := keyExpansion(t, p, 1, "stuck"); exp != "" || ctl != "" {
		t.Errorf("cleared key: aria-expanded %q aria-controls %q, want neither", exp, ctl)
	}
	if msg := textOf(t, p, "#message"); msg != "" {
		t.Errorf("message line = %q after a clear, want it empty", msg)
	}
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}

// TestFaultMenuApply (D-03, D-17, A-MENU-TEXT): the DEGR menu shows one row per catalog param (the exact
// name over its range, an input pre-filled with the server's value), typing marks an input dirty, APPLY
// PARAMS sends one fault.set with every param as the text typed, the menu closes on success and a new
// menu shows the server's value; Enter in an input applies too.
func TestFaultMenuApply(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := litPage(t, b, base, [2]string{"1", "degraded"})

	clickFaultKey(t, p, 1, "degraded")
	m := waitMenuOpen(t, p, 1)
	if m.Title != "DEGR \u00b7 P1" || m.Label != "Parameters of fault degraded on port 1" || m.None != "" {
		t.Errorf("menu = title %q label %q none %q, want DEGR \u00b7 P1, the degraded label and no `No parameters`", m.Title, m.Label, m.None)
	}
	if len(m.Rows) != 2 {
		t.Fatalf("menu rows = %+v, want max_rpm and tau", m.Rows)
	}
	want := []struct{ name, rng, value string }{{"max_rpm", "0.1\u20131", "0.7"}, {"tau", "1\u201310", "2"}}
	for i, w := range want {
		r := m.Rows[i]
		if r.Name != w.name || r.Range != w.rng || r.Value != w.value || r.Aria != w.name+" of fault degraded on port 1" ||
			r.Type != "text" || r.Inputmode != "decimal" || r.Autocomplete != "off" || r.Dirty || r.Error || r.Disabled ||
			r.W != 96 || r.H != 44 || r.RowTitle != w.name+" "+w.rng {
			t.Errorf("row %d = %+v, want %+v pre-filled, clean, 96 x 44 with its title", i, r, w)
		}
	}
	if len(m.Buttons) != 2 || m.Buttons[0].Text != "APPLY PARAMS" || m.Buttons[1].Text != "CLEAR FAULT" {
		t.Errorf("softkeys = %+v, want APPLY PARAMS then CLEAR FAULT", m.Buttons)
	}
	if m.FocusText != "INPUT:max_rpm of fault degraded on port 1" {
		t.Errorf("focus = %q, want the first input", m.FocusText)
	}
	if m.W != 256 || m.H > 172 {
		t.Errorf("menu is %.0f x %.0f, want 256 wide and at most 172 high", m.W, m.H)
	}
	shoot(t, p, "fault-menu-degr")

	typeParam(t, p, paramSel(1, "degraded", "max_rpm"), "0.5")
	if r := menuOf(t, p, 1).Rows[0]; !r.Dirty || r.Value != "0.5" || r.Bottom != "2px" {
		t.Errorf("edited row = %+v, want dirty, 0.5 and a 2 px bottom border", r)
	}
	before := len(b.callsOf("SetFault"))
	clickMenuButton(t, p, 1, "APPLY PARAMS")
	b.waitCalls(t, "SetFault", before+1, 5*time.Second)
	calls := b.callsOf("SetFault")
	if len(calls) != before+1 || calls[before].Args != `{"port":1,"kind":"degraded","params":{"max_rpm":"0.5","tau":"2"}}` {
		t.Errorf("SetFault calls = %+v, want one more with both params as typed text", calls)
	}
	waitMenuClosed(t, p, 1)
	waitFocusOnKey(t, p, 1, "degraded")
	waitStore(t, p, "ports.0.faults.0.params.max_rpm", 0.5)
	if k := faultKey(t, p, 1, "degraded"); k.Pressed != "true" {
		t.Errorf("the key after an update is %+v, want it still lit", k)
	}
	clickFaultKey(t, p, 1, "degraded")
	if r := waitMenuOpen(t, p, 1).Rows[0]; r.Value != "0.5" || r.Dirty {
		t.Errorf("reopened row = %+v, want the server's 0.5, clean", r)
	}

	// Enter in an input applies the same way.
	typeParam(t, p, paramSel(1, "degraded", "tau"), "3")
	pressKey(t, p, "Enter")
	b.waitCalls(t, "SetFault", before+2, 5*time.Second)
	calls = b.callsOf("SetFault")
	if got := calls[before+1].Args; got != `{"port":1,"kind":"degraded","params":{"max_rpm":"0.5","tau":"3"}}` {
		t.Errorf("Enter sent %s, want both params with tau 3", got)
	}
	waitMenuClosed(t, p, 1)
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}

// TestFaultMenuRefused (D-17): a refused APPLY PARAMS shows the API's message verbatim, gives every sent
// input a red outline until its own next edit, keeps the menu open with the user's text; a refused CLEAR
// FAULT shows the message and keeps the menu open.
func TestFaultMenuRefused(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := litPage(t, b, base, [2]string{"1", "degraded"})

	clickFaultKey(t, p, 1, "degraded")
	waitMenuOpen(t, p, 1)
	typeParam(t, p, paramSel(1, "degraded", "max_rpm"), "5")
	const msg = "max_rpm=5 is outside 0.1..1"
	b.FailNext("setfault", apperr.Failed("value_out_of_range", msg, map[string]any{"key": "max_rpm"}))
	clickMenuButton(t, p, 1, "APPLY PARAMS")
	waitText(t, p, "#message", msg, 5*time.Second)
	if err := p.WaitFor(within(t, 5*time.Second), `[...document.querySelectorAll('#fmenu-p1 input')].every((i) => i.classList.contains('error'))`); err != nil {
		t.Fatalf("the sent inputs never got the error class: %v", err)
	}
	m := menuOf(t, p, 1)
	if m.Hidden || len(m.Rows) != 2 || m.Rows[0].Value != "5" || !m.Rows[0].Dirty {
		t.Errorf("after a refusal the menu is %+v, want it open with the typed 5 kept and dirty", m)
	}
	for _, bt := range m.Buttons {
		if bt.Disabled {
			t.Errorf("softkey %q stayed disabled after the refusal", bt.Text)
		}
	}
	var outline string
	if err := p.Eval(within(t, 5*time.Second), fmt.Sprintf(`(() => { const cs = getComputedStyle(document.querySelector(%q)); return cs.outlineStyle + ' ' + cs.outlineWidth + ' ' + cs.outlineColor; })()`, paramSel(1, "degraded", "max_rpm")), &outline); err != nil {
		t.Fatal(err)
	}
	if outline != "solid 2px rgb(255, 77, 77)" {
		t.Errorf("error outline = %q, want solid 2px rgb(255, 77, 77)", outline)
	}
	if k := faultKey(t, p, 1, "degraded"); k.Pressed != "true" {
		t.Errorf("the key after a refused apply is %+v, want it as the server reports (lit)", k)
	}

	// The red outline of an input ends at its own next edit, not the other's.
	typeParam(t, p, paramSel(1, "degraded", "tau"), "3")
	if m := menuOf(t, p, 1); m.Rows[1].Error || !m.Rows[0].Error {
		t.Errorf("after editing tau: errors = %v, %v, want max_rpm outlined and tau clean", m.Rows[0].Error, m.Rows[1].Error)
	}

	// A refused clear shows the message and keeps the menu open.
	const clearMsg = "port 1 cannot be cleared right now"
	b.FailNext("clearfault", apperr.Failed("busy", clearMsg, nil))
	clickMenuButton(t, p, 1, "CLEAR FAULT")
	waitText(t, p, "#message", clearMsg, 5*time.Second)
	b.waitCalls(t, "ClearFault", 1, 5*time.Second)
	settle(t, 300*time.Millisecond)
	m = menuOf(t, p, 1)
	if m.Hidden || m.Rows[0].Value != "5" {
		t.Errorf("after a refused clear the menu is %+v, want it open with the text kept", m)
	}
	for _, bt := range m.Buttons {
		if bt.Disabled {
			t.Errorf("softkey %q stayed disabled after the refused clear", bt.Text)
		}
	}
	if k := faultKey(t, p, 1, "degraded"); k.Pressed != "true" {
		t.Errorf("the key after a refused clear is %+v, want it still lit", k)
	}
}

// TestFaultMenuDirtyProtected (D-17): an update event does not overwrite a dirty (or focused) input but
// the clean input takes the server's value; Escape in a dirty input reverts it to the server's value,
// Escape in a clean input closes the menu.
func TestFaultMenuDirtyProtected(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := litPage(t, b, base, [2]string{"1", "degraded"})

	clickFaultKey(t, p, 1, "degraded")
	waitMenuOpen(t, p, 1)
	typeParam(t, p, paramSel(1, "degraded", "max_rpm"), "0.5")
	setFaultWith(t, b, 1, "degraded", map[string]string{"max_rpm": "0.9", "tau": "5"})
	waitStore(t, p, "ports.0.faults.0.params.tau", 5)
	if err := p.WaitFor(within(t, 5*time.Second), fmt.Sprintf(`document.querySelector(%q).value === '5'`, paramSel(1, "degraded", "tau"))); err != nil {
		t.Fatalf("the clean tau input never took the server's 5: %v", err)
	}
	settle(t, 300*time.Millisecond)
	m := menuOf(t, p, 1)
	if m.Rows[0].Value != "0.5" || !m.Rows[0].Dirty {
		t.Errorf("dirty max_rpm = %+v after an update event, want the user's 0.5 kept", m.Rows[0])
	}
	if m.Rows[1].Value != "5" || m.Rows[1].Dirty {
		t.Errorf("clean tau = %+v, want the server's 5", m.Rows[1])
	}

	pressKey(t, p, "Escape")
	m = menuOf(t, p, 1)
	if m.Hidden || m.Rows[0].Value != "0.9" || m.Rows[0].Dirty || m.Rows[0].Error {
		t.Errorf("after Escape in a dirty input: %+v, want the menu open and max_rpm back to the server's 0.9, clean", m)
	}

	// A focused but unedited input is protected as well.
	setFaultWith(t, b, 1, "degraded", map[string]string{"max_rpm": "0.8", "tau": "5"})
	waitStore(t, p, "ports.0.faults.0.params.max_rpm", 0.8)
	settle(t, 300*time.Millisecond)
	if v := menuOf(t, p, 1).Rows[0].Value; v != "0.9" {
		t.Errorf("focused clean max_rpm = %q, want 0.9 kept while it has the focus", v)
	}

	// Escape in a clean input closes the menu and the focus returns to the key.
	pressKey(t, p, "Escape")
	waitMenuClosed(t, p, 1)
	waitFocusOnKey(t, p, 1, "degraded")
}

// TestFaultMenuCloseRules (D-17): one menu at a time; it closes on a pointerdown outside it and its key
// (not on one inside), on pressing its key again, on opening another menu, on a clear event for its kind
// and on the clear a fan swap sends.
func TestFaultMenuCloseRules(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := litPage(t, b, base, [2]string{"1", "stuck"}, [2]string{"2", "degraded"}, [2]string{"1", "tach_dead"})
	ctx := within(t, 20*time.Second)
	press := func(sel string) {
		x, y, err := p.Center(ctx, sel)
		if err != nil {
			t.Fatal(err)
		}
		mouse(t, p, "mousePressed", x, y)
		mouse(t, p, "mouseReleased", x, y)
	}

	// A pointerdown inside the menu keeps it; one outside it and its key closes it.
	clickFaultKey(t, p, 1, "stuck")
	waitMenuOpen(t, p, 1)
	press("#fmenu-p1 .fmenu-none")
	settle(t, 200*time.Millisecond)
	if m := menuOf(t, p, 1); m.Hidden {
		t.Errorf("a pointerdown inside the menu closed it")
	}
	mouse(t, p, "mousePressed", 2, 2)
	mouse(t, p, "mouseReleased", 2, 2)
	waitMenuClosed(t, p, 1)

	// Pressing its key again closes it (the pointerdown on the key itself must not close and reopen it).
	clickFaultKey(t, p, 1, "stuck")
	waitMenuOpen(t, p, 1)
	press(selectorOf(1, "stuck"))
	waitMenuClosed(t, p, 1)
	waitFocusOnKey(t, p, 1, "stuck")
	if exp, _ := keyExpansion(t, p, 1, "stuck"); exp != "false" {
		t.Errorf("closed key aria-expanded = %q, want false", exp)
	}

	// Opening another menu closes the first: one open page-wide, also for two keys of one port.
	clickFaultKey(t, p, 1, "stuck")
	waitMenuOpen(t, p, 1)
	clickFaultKey(t, p, 2, "degraded")
	waitMenuOpen(t, p, 2)
	waitMenuClosed(t, p, 1)
	if n := openMenus(t, p); n != 1 {
		t.Errorf("%d menus are open, want 1", n)
	}
	clickFaultKey(t, p, 1, "tach_dead")
	waitMenuOpen(t, p, 1)
	waitMenuClosed(t, p, 2)
	if m := menuOf(t, p, 1); m.Title != "DEAD \u00b7 P1" {
		t.Errorf("menu of port 1 = %q, want the DEAD one", m.Title)
	}
	clickFaultKey(t, p, 1, "stuck")
	if m := waitMenuOpen(t, p, 1); m.Title != "STUCK \u00b7 P1" {
		t.Errorf("one port's second key left menu %q, want STUCK \u00b7 P1", m.Title)
	}
	if n := openMenus(t, p); n != 1 {
		t.Errorf("%d menus are open after switching keys of one port, want 1", n)
	}

	// The server's clear event for the open kind closes the menu.
	clickFaultKey(t, p, 2, "degraded")
	waitMenuOpen(t, p, 2)
	if _, err := b.ClearFault(context.Background(), control.FaultClearRequest{Port: intp(2), Kind: "degraded"}); err != nil {
		t.Fatal(err)
	}
	waitKeyPressed(t, p, 2, "degraded", "false")
	waitMenuClosed(t, p, 2)

	// A fan swap sends a clear for the port's faults (reason fan_swap).
	clickFaultKey(t, p, 1, "stuck")
	waitMenuOpen(t, p, 1)
	b.Emit(events.Event{K: "fault", Port: 1, ID: "stuck", Group: "mech", Action: "clear", Reason: "fan_swap"}, func(st *control.Status) {
		keep := []control.Fault{}
		for _, f := range st.Ports[0].Faults {
			if f.Kind != "stuck" {
				keep = append(keep, f)
			}
		}
		st.Ports[0].Faults = keep
	})
	waitKeyPressed(t, p, 1, "stuck", "false")
	waitMenuClosed(t, p, 1)

	// Escape closes an open menu while the focus is on its key.
	clickFaultKey(t, p, 1, "tach_dead")
	waitMenuOpen(t, p, 1)
	if err := p.Eval(within(t, 5*time.Second), fmt.Sprintf(`document.querySelector(%q).focus()`, selectorOf(1, "tach_dead")), nil); err != nil {
		t.Fatal(err)
	}
	pressKey(t, p, "Escape")
	waitMenuClosed(t, p, 1)
	waitFocusOnKey(t, p, 1, "tach_dead")
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}

// TestFaultMenuPendingAndStale (D-17): while a request is in flight APPLY PARAMS, CLEAR FAULT and the
// inputs are disabled (a second click sends nothing); a menu open when the link drops stays open with
// every control disabled and works again after the reconnect.
func TestFaultMenuPendingAndStale(t *testing.T) {
	b := newBench(t)
	base := newSite(t, b)
	p := litPage(t, b, base, [2]string{"1", "degraded"})
	allDisabled := func(m menuInfo) bool {
		for _, r := range m.Rows {
			if !r.Disabled {
				return false
			}
		}
		for _, bt := range m.Buttons {
			if !bt.Disabled {
				return false
			}
		}
		return len(m.Rows) == 2 && len(m.Buttons) == 2
	}

	clickFaultKey(t, p, 1, "degraded")
	waitMenuOpen(t, p, 1)
	typeParam(t, p, paramSel(1, "degraded", "max_rpm"), "0.4")
	before := len(b.callsOf("SetFault"))
	b.HoldFaults()
	clickMenuButton(t, p, 1, "APPLY PARAMS")
	b.waitCalls(t, "SetFault", before+1, 5*time.Second)
	if err := p.WaitFor(within(t, 5*time.Second), `[...document.querySelectorAll('#fmenu-p1 input, #fmenu-p1 button')].every((e) => e.disabled)`); err != nil {
		t.Fatalf("the controls were not disabled while the request was in flight (%+v): %v", menuOf(t, p, 1), err)
	}
	clickMenuButton(t, p, 1, "APPLY PARAMS")
	clickMenuButton(t, p, 1, "CLEAR FAULT")
	settle(t, 300*time.Millisecond)
	if n := len(b.callsOf("SetFault")) - before; n != 1 || len(b.callsOf("ClearFault")) != 0 {
		t.Errorf("second clicks while pending sent %d more SetFault and %d ClearFault, want none", n-1, len(b.callsOf("ClearFault")))
	}
	if m := menuOf(t, p, 1); !allDisabled(m) || m.Rows[0].Value != "0.4" {
		t.Errorf("pending menu = %+v, want every control disabled and the typed text kept", m)
	}
	b.ReleaseFaults()
	waitMenuClosed(t, p, 1)
	waitStore(t, p, "ports.0.faults.0.params.max_rpm", 0.4)

	// A clear in flight disables the same controls and ends with the menu closed.
	clickFaultKey(t, p, 1, "degraded")
	waitMenuOpen(t, p, 1)
	b.HoldFaults()
	clickMenuButton(t, p, 1, "CLEAR FAULT")
	b.waitCalls(t, "ClearFault", 1, 5*time.Second)
	if err := p.WaitFor(within(t, 5*time.Second), `[...document.querySelectorAll('#fmenu-p1 input, #fmenu-p1 button')].every((e) => e.disabled)`); err != nil {
		t.Fatalf("the controls were not disabled while the clear was in flight (%+v): %v", menuOf(t, p, 1), err)
	}
	b.ReleaseFaults()
	waitMenuClosed(t, p, 1)
	waitKeyPressed(t, p, 1, "degraded", "false")

	// Stale: the menu stays open with every control disabled; after the reconnect it is usable again.
	setFaultWith(t, b, 1, "degraded", nil)
	waitKeyPressed(t, p, 1, "degraded", "true")
	clickFaultKey(t, p, 1, "degraded")
	waitMenuOpen(t, p, 1)
	b.HoldSnapshot()
	b.DropStreams()
	waitText(t, p, "#link", "DISCONNECTED, RETRYING", 5*time.Second)
	b.waitCalls(t, "Watch", 2, 10*time.Second)
	if err := p.WaitFor(within(t, 5*time.Second), `document.body.classList.contains('stale')`); err != nil {
		t.Fatalf("the page never went stale: %v", err)
	}
	if m := menuOf(t, p, 1); m.Hidden || !allDisabled(m) {
		t.Errorf("stale menu = %+v, want it open with every control disabled", m)
	}
	b.ReleaseSnapshot()
	waitText(t, p, "#link", "LIVE", 10*time.Second)
	if err := p.WaitFor(within(t, 5*time.Second), `[...document.querySelectorAll('#fmenu-p1 input, #fmenu-p1 button')].every((e) => !e.disabled)`); err != nil {
		t.Fatalf("the controls stayed disabled after the reconnect (%+v): %v", menuOf(t, p, 1), err)
	}
	if m := menuOf(t, p, 1); m.Hidden {
		t.Errorf("the menu closed over a reconnect that still reports the fault")
	}
}

// threeParamCatalog is the shipped catalog whose DEGR row has four params, one with a long name.
func threeParamCatalog() []control.FaultKindInfo {
	kinds := control.NewFaultCatalog()
	for i := range kinds {
		if kinds[i].Kind == "degraded" {
			kinds[i].Params = []control.FaultParamInfo{
				{Name: "max_rpm", Default: 0.7, Min: 0.1, Max: 1},
				{Name: "tau", Default: 2, Min: 1, Max: 10},
				{Name: "ripple", Default: 0.1, Min: 0, Max: 0.5},
				{Name: "a_rather_long_parameter_name", Default: 1, Min: 0.0001, Max: 123456.789},
			}
		}
	}
	return kinds
}

// degradedWithFour makes the bench report DEGR on port 1 with the four params of threeParamCatalog.
func degradedWithFour(b *bench) {
	b.SetCatalog(threeParamCatalog())
	b.Mutate(func(st *control.Status) {
		st.Ports[0].Faults = []control.Fault{{Kind: "degraded", Params: map[string]float64{
			"max_rpm": 0.7, "tau": 2, "ripple": 0.1, "a_rather_long_parameter_name": 1,
		}}}
	})
}

// TestFaultMenuNarrowAndOverflow (UI-SPEC overflow backstop): a kind with more params than fit scrolls
// inside a menu of at most 172 px that stays inside its panel and below the bank; at 390 px the menu is in
// flow, full width, right under the bank; a 40-character typed value does not widen the 256 px menu.
func TestFaultMenuNarrowAndOverflow(t *testing.T) {
	b := newBench(t)
	degradedWithFour(b)
	base := newSite(t, b)

	p := openSized(t, base, 1278, 1308, false)
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	waitFaultBanks(t, p, len(control.NewFaultCatalog()))
	waitKeyPressed(t, p, 1, "degraded", "true")
	clickFaultKey(t, p, 1, "degraded")
	m := waitMenuOpen(t, p, 1)
	if len(m.Rows) != 4 || m.H > 172 || m.W != 256 || !m.BodyScroll || m.Position != "absolute" {
		t.Errorf("four-param menu = %d rows, %.0f x %.0f, scrolls %v, position %s; want 4 rows, 256 wide, at most 172 high, scrolling, absolute", len(m.Rows), m.W, m.H, m.BodyScroll, m.Position)
	}
	var geo struct{ PanelL, PanelR, PanelB, BankB, BankL, BankR, MenuT, MenuL, MenuR, MenuB float64 }
	geoJS := `(() => { const panel = document.querySelector('#ports .port'), bank = panel.querySelector('.bank'), pr = panel.getBoundingClientRect(),
	  br = bank.getBoundingClientRect(), mr = document.getElementById('fmenu-p1').getBoundingClientRect();
	  return {PanelL: pr.left, PanelR: pr.right, PanelB: pr.bottom, BankB: br.bottom, BankL: br.left, BankR: br.right, MenuT: mr.top, MenuL: mr.left, MenuR: mr.right, MenuB: mr.bottom}; })()`
	if err := p.Eval(within(t, 5*time.Second), geoJS, &geo); err != nil {
		t.Fatal(err)
	}
	if geo.MenuT < geo.BankB || geo.MenuL < geo.PanelL || geo.MenuR > geo.PanelR+1 || geo.MenuB > geo.PanelB {
		t.Errorf("menu %+v leaves its panel or covers the bank", geo)
	}

	// Long typed value: nothing widens the menu or the input.
	long := strings.Repeat("1234567890", 4)
	js := fmt.Sprintf(`(() => { const e = document.querySelector(%q); e.focus(); e.value = %q; e.dispatchEvent(new Event('input', {bubbles: true})); return true; })()`, paramSel(1, "degraded", "max_rpm"), long)
	if err := p.Eval(within(t, 5*time.Second), js, nil); err != nil {
		t.Fatal(err)
	}
	m = menuOf(t, p, 1)
	if m.W != 256 || m.Rows[0].W != 96 || m.Rows[0].Value != long || !m.Rows[0].Dirty {
		t.Errorf("after a 40 character value: menu %.0f wide, input %.0f wide, value %q, dirty %v; want 256, 96, the text kept, dirty", m.W, m.Rows[0].W, m.Rows[0].Value, m.Rows[0].Dirty)
	}

	// Narrow: in flow under the bank at the full width of the panel.
	b2 := newBench(t)
	degradedWithFour(b2)
	base2 := newSite(t, b2)
	q := openSized(t, base2, 390, 844, true)
	waitText(t, q, "#link", "LIVE", 15*time.Second)
	waitFaultBanks(t, q, len(control.NewFaultCatalog()))
	waitKeyPressed(t, q, 1, "degraded", "true")
	clickFaultKey(t, q, 1, "degraded")
	nm := waitMenuOpen(t, q, 1)
	shoot(t, q, "fault-menu-narrow")
	var nar struct{ BankB, BankW, MenuT, MenuW, LoadsT, ScrollW, InnerW float64 }
	narJS := `(() => { const panel = document.querySelector('#ports .port'), bank = panel.querySelector('.bank'), br = bank.getBoundingClientRect(),
	  wr = panel.querySelector('.bankwrap').getBoundingClientRect(), mr = document.getElementById('fmenu-p1').getBoundingClientRect(),
	  loads = panel.querySelector('.row.loads').getBoundingClientRect();
	  return {BankB: br.bottom, BankW: wr.width, MenuT: mr.top, MenuW: mr.width, LoadsT: loads.top, ScrollW: document.documentElement.scrollWidth, InnerW: window.innerWidth}; })()`
	if err := q.Eval(within(t, 5*time.Second), narJS, &nar); err != nil {
		t.Fatal(err)
	}
	if nm.Position != "relative" || !near(nar.MenuW, nar.BankW, 1) || nar.MenuT < nar.BankB || nar.MenuT-nar.BankB > 8 || nar.LoadsT < nm.Y+nm.H {
		t.Errorf("narrow menu = position %s, %+v: want in flow (relative, not absolute), as wide as the bank wrapper, within 8 px under the bank and above the loads row", nm.Position, nar)
	}
	if nar.ScrollW > nar.InnerW {
		t.Errorf("the page scrolls sideways at 390 px with the menu open: %v > %v", nar.ScrollW, nar.InnerW)
	}
	if nm.H > 172 || !nm.BodyScroll {
		t.Errorf("narrow four-param menu is %.0f high and scrolls %v, want at most 172 and scrolling", nm.H, nm.BodyScroll)
	}
}

// TestFaultMenuLongText (UI-SPEC long-text, T-05-19): a long param name and range sit on one line each in
// the 96 px name block with an ellipsis and the full text in the row's title; the menu title is
// ellipsised; markup in catalog strings stays text.
func TestFaultMenuLongText(t *testing.T) {
	b := newBench(t)
	degradedWithFour(b)
	kinds := threeParamCatalog()
	for i := range kinds {
		if kinds[i].Kind == "degraded" {
			kinds[i].Label = "<b>DX"
		}
	}
	b.SetCatalog(kinds)
	base := newSite(t, b)
	p := livePage(t, base)
	waitKeyPressed(t, p, 1, "degraded", "true")
	clickFaultKey(t, p, 1, "degraded")
	m := waitMenuOpen(t, p, 1)
	if len(m.Rows) != 4 {
		t.Fatalf("rows = %+v, want 4", m.Rows)
	}
	r := m.Rows[3]
	if r.Name != "a_rather_long_parameter_name" || r.Range != "0.0001\u2013123456.789" || r.RowTitle != r.Name+" "+r.Range || r.NameOverflow != "ellipsis" {
		t.Errorf("long row = %+v, want the full text in the title and an ellipsis on the name", r)
	}
	var flow struct{ Name, Range, TitleOver string }
	js := `(() => { const row = [...document.querySelectorAll('#fmenu-p1 .fparam')][3], n = row.querySelector('.fparam-n'), g = row.querySelector('.fparam-r');
	  const one = (e) => { const cs = getComputedStyle(e); return cs.whiteSpace + ' ' + cs.overflow + ' ' + cs.textOverflow + ' ' + (e.scrollWidth > e.clientWidth) + ' ' + e.clientWidth; };
	  return {Name: one(n), Range: one(g), TitleOver: getComputedStyle(document.querySelector('#fmenu-p1 .fmenu-title')).whiteSpace}; })()`
	if err := p.Eval(within(t, 5*time.Second), js, &flow); err != nil {
		t.Fatal(err)
	}
	if flow.Name != "nowrap hidden ellipsis true 96" || flow.Range != "nowrap hidden ellipsis true 96" || flow.TitleOver != "nowrap" || m.TitleFlow != "ellipsis" {
		t.Errorf("long text layout = %+v title overflow %q, want nowrap, hidden, ellipsis, clipped in 96 px", flow, m.TitleFlow)
	}
	if m.Title != "<b>DX \u00b7 P1" {
		t.Errorf("menu title = %q, want the markup as text", m.Title)
	}
	var tags int
	if err := p.Eval(within(t, 5*time.Second), `document.querySelectorAll('#fmenu-p1 b, #ports .fkey b').length`, &tags); err != nil || tags != 0 {
		t.Errorf("markup in a label created %d elements (%v), want none", tags, err)
	}
}
