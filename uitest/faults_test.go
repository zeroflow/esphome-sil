//go:build sil_ui

package uitest

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/cdptest"
	"github.com/zeroflow/esphome-sil/internal/control"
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
