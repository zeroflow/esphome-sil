package engine

import (
	"context"
	"slices"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/model"
)

func doChange(t *testing.T, e *Engine, c Change) ApplyResult {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), clock.NewReal(), guard)
	defer cancel()
	res, err := e.Do(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func changeNames(cs []model.FaultChange) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Kind+":"+c.Action)
	}
	return out
}

// A fault operation is one inbox event: the result is computed on the engine goroutine, the fault
// events come before the snapshot that shows them, and the snapshot carries a fresh copy of the list.
func TestEngineFaultOpsSetReplaceClear(t *testing.T) {
	h := newHarness(t)
	res := doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Kind: model.FaultStuck, Params: map[string]float64{}}}})
	if len(res.Faults) != 1 || res.Faults[0].Port != 2 || !slices.Equal(changeNames(res.Faults[0].Changed), []string{"stuck:set"}) {
		t.Fatalf("result %+v, want one port 2 entry with stuck:set", res)
	}
	if got := res.Faults[0].Faults; len(got) != 1 || got[0].Kind != model.FaultStuck {
		t.Fatalf("result list %v", got)
	}
	evs := h.rec.of("fault")
	if len(evs) != 1 {
		t.Fatalf("%d fault events, want 1: %+v", len(evs), evs)
	}
	ev := evs[0]
	if ev.Port != 2 || ev.ID != "stuck" || ev.Group != "mech" || ev.Action != "set" || ev.Reason != "" {
		t.Errorf("fault event %+v", ev)
	}
	if v, ok := ev.V.(map[string]float64); !ok || len(v) != 0 {
		t.Errorf("fault event v = %#v, want an empty params object", ev.V)
	}
	// A status read after Do shows the change, and only on the port that got it.
	snap := h.eng.Snapshot()
	for i, p := range snap.Ports {
		if want := i == 1; (len(p.Faults) == 1) != want {
			t.Errorf("port %d faults %v", p.Port, p.Faults)
		}
	}
	if snap.Ports[1].State != "stopped" || snap.Ports[1].RPM != 0 {
		t.Errorf("port 2 %+v, want stopped at 0 rpm", snap.Ports[1])
	}
	// Each snapshot has its own copy: a caller that edits one does not reach the engine or the next.
	snap.Ports[1].Faults[0].Params["x"] = 1
	doChange(t, h.eng, Change{})
	if _, ok := h.eng.Snapshot().Ports[1].Faults[0].Params["x"]; ok {
		t.Error("the snapshot shares its fault params with the engine")
	}

	// The same set again changes nothing and emits nothing.
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Kind: model.FaultStuck, Params: map[string]float64{}}}})
	if len(res.Faults[0].Changed) != 0 || len(h.rec.of("fault")) != 1 {
		t.Errorf("repeated set: %+v, %d events", res.Faults[0].Changed, len(h.rec.of("fault")))
	}

	// frozen replaces stuck: a clear with reason replaced, then the set.
	doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Kind: model.FaultFrozen, Params: map[string]float64{}}}})
	evs = h.rec.of("fault")
	if len(evs) != 3 {
		t.Fatalf("%d fault events after a replacement, want 3", len(evs))
	}
	if e := evs[1]; e.ID != "stuck" || e.Action != "clear" || e.Reason != "replaced" {
		t.Errorf("replacement clear event %+v", e)
	}
	if e := evs[2]; e.ID != "frozen" || e.Action != "set" || e.Reason != "" {
		t.Errorf("replacement set event %+v", e)
	}

	// Clear of an inactive kind is a no-op; a whole-port clear lists what it removed.
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Kind: model.FaultStuck, Clear: true}}})
	if len(res.Faults[0].Changed) != 0 || len(h.rec.of("fault")) != 3 {
		t.Errorf("clear of an inactive kind: %+v", res.Faults[0].Changed)
	}
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Clear: true}}})
	if !slices.Equal(changeNames(res.Faults[0].Changed), []string{"frozen:clear"}) || len(res.Faults[0].Faults) != 0 {
		t.Errorf("clear all: %+v", res.Faults[0])
	}
	if got := h.eng.Snapshot().Ports[1].Faults; len(got) != 0 {
		t.Errorf("faults after clear %v", got)
	}

	// A port the engine does not have is ignored.
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 9, Kind: model.FaultStuck, Params: map[string]float64{}}}})
	if len(res.Faults) != 0 {
		t.Errorf("unknown port gave %+v", res.Faults)
	}
}
