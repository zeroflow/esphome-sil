//go:build sil_ui

package uitest

import (
	"context"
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
