package model

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestFaultKindsTable(t *testing.T) {
	want := []struct{ kind, label, group string }{
		{"stuck", "STUCK", "mech"}, {"frozen", "FROZE", "mech"}, {"no_start", "NOSTR", "mech"},
		{"late_start", "LATE", "mech"}, {"degraded", "DEGR", "mech"},
		{"tach_dead", "DEAD", "tach"}, {"wrong_ppr", "PPR", "tach"}, {"intermittent", "INT", "tach"},
		{"unplugged", "UNPLG", "plug"},
	}
	if len(FaultKinds) != len(want) {
		t.Fatalf("FaultKinds has %d rows, want %d", len(FaultKinds), len(want))
	}
	for i, w := range want {
		k := FaultKinds[i]
		if k.Kind != w.kind || k.Label != w.label || k.Group != w.group {
			t.Errorf("row %d = %s %s %s, want %s %s %s", i, k.Kind, k.Label, k.Group, w.kind, w.label, w.group)
		}
		if k.Description == "" {
			t.Errorf("%s: empty description", k.Kind)
		}
		for _, p := range k.Params {
			if p.Default < p.Min || p.Default > p.Max {
				t.Errorf("%s.%s: default %v outside %v..%v", k.Kind, p.Name, p.Default, p.Min, p.Max)
			}
		}
		if got, ok := FaultKindOf(w.kind); !ok || got.Kind != w.kind {
			t.Errorf("FaultKindOf(%q) = %v, %v", w.kind, got, ok)
		}
	}
	// Groups are contiguous in table order: mech, tach, plug.
	var groups []string
	for _, k := range FaultKinds {
		if len(groups) == 0 || groups[len(groups)-1] != k.Group {
			groups = append(groups, k.Group)
		}
	}
	if !slices.Equal(groups, []string{GroupMech, GroupTach, GroupPlug}) {
		t.Errorf("groups in table order = %v", groups)
	}
	ppr, _ := FaultKindOf(FaultWrongPPR)
	if p, ok := ppr.Param("ppr"); !ok || !p.Integer || p.Default != 4 || p.Min != 1 || p.Max != 16 {
		t.Errorf("wrong_ppr.ppr = %+v, %v", p, ok)
	}
	if _, ok := ppr.Param("nope"); ok {
		t.Error("Param found a name the kind does not have")
	}
	if _, ok := FaultKindOf("nope"); ok {
		t.Error("FaultKindOf found an unknown kind")
	}
	// Defaults is a fresh non-nil map every call.
	stuck, _ := FaultKindOf(FaultStuck)
	d := stuck.Defaults()
	if d == nil || len(d) != 0 {
		t.Errorf("stuck defaults = %v, want an empty non-nil map", d)
	}
	deg, _ := FaultKindOf(FaultDegraded)
	d1, d2 := deg.Defaults(), deg.Defaults()
	d1["max_rpm"] = 0.2
	if d2["max_rpm"] != 0.7 || d2["tau"] != 2 {
		t.Errorf("degraded defaults = %v, want max_rpm 0.7 tau 2 and a map of its own", d2)
	}
}

func fault(kind string, kv ...any) Fault {
	m := map[string]float64{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1].(float64)
	}
	return Fault{Kind: kind, Params: m}
}

func kinds(fs Faults) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return out
}

func actions(cs []FaultChange) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Kind+":"+c.Action)
	}
	return out
}

func TestFaultsSetRules(t *testing.T) {
	var fs Faults
	// A free group just appends.
	fs, ch := fs.Set(fault(FaultDegraded, "max_rpm", 0.7, "tau", 2.0))
	if !slices.Equal(actions(ch), []string{"degraded:set"}) || !slices.Equal(kinds(fs), []string{"degraded"}) {
		t.Fatalf("set into a free group: %v %v", kinds(fs), actions(ch))
	}
	fs, ch = fs.Set(fault(FaultIntermittent, "loss", 0.3))
	if !slices.Equal(kinds(fs), []string{"degraded", "intermittent"}) || !slices.Equal(actions(ch), []string{"intermittent:set"}) {
		t.Fatalf("a second group: %v %v", kinds(fs), actions(ch))
	}
	// Identical params: no change.
	same, ch := fs.Set(fault(FaultDegraded, "max_rpm", 0.7, "tau", 2.0))
	if len(ch) != 0 || !reflect.DeepEqual(same, fs) {
		t.Errorf("identical set changed something: %v %v", kinds(same), actions(ch))
	}
	// New params update in place and keep the index.
	up, ch := fs.Set(fault(FaultDegraded, "max_rpm", 0.5, "tau", 2.0))
	if !slices.Equal(kinds(up), []string{"degraded", "intermittent"}) || !slices.Equal(actions(ch), []string{"degraded:update"}) || ch[0].Params["max_rpm"] != 0.5 {
		t.Errorf("update in place: %v %v %v", kinds(up), actions(ch), ch)
	}
	if up[0].Params["max_rpm"] != 0.5 || fs[0].Params["max_rpm"] != 0.7 {
		t.Errorf("update params: new %v, receiver %v", up[0].Params, fs[0].Params)
	}
	// A replacement removes the old fault of the group and appends the new one.
	rep, ch := fs.Set(fault(FaultStuck))
	if !slices.Equal(kinds(rep), []string{"intermittent", "stuck"}) {
		t.Errorf("replace list = %v, want activation order intermittent, stuck", kinds(rep))
	}
	if !slices.Equal(actions(ch), []string{"degraded:replaced", "stuck:set"}) || ch[0].Params["tau"] != 2 {
		t.Errorf("replace changes = %v %v", actions(ch), ch)
	}
	// frozen over stuck: [stuck replaced, frozen set], stuck leaves the list.
	var s2 Faults
	s2, _ = s2.Set(fault(FaultStuck))
	s2, ch = s2.Set(fault(FaultFrozen))
	if !slices.Equal(actions(ch), []string{"stuck:replaced", "frozen:set"}) || !slices.Equal(kinds(s2), []string{"frozen"}) {
		t.Errorf("frozen over stuck: %v %v", kinds(s2), actions(ch))
	}
	// The receiver slice and its maps are not mutated.
	if !slices.Equal(kinds(fs), []string{"degraded", "intermittent"}) || fs[0].Params["max_rpm"] != 0.7 {
		t.Errorf("receiver mutated: %v %v", kinds(fs), fs[0].Params)
	}
	// An unknown kind changes nothing.
	un, ch := fs.Set(fault("nope"))
	if len(ch) != 0 || !reflect.DeepEqual(un, fs) {
		t.Errorf("unknown kind changed something: %v %v", kinds(un), actions(ch))
	}
	// The caller's map is copied; a later change to it does not reach the set.
	in := fault(FaultDegraded, "max_rpm", 0.6, "tau", 3.0)
	got, _ := Faults(nil).Set(in)
	in.Params["max_rpm"] = 0.1
	if got[0].Params["max_rpm"] != 0.6 {
		t.Errorf("Set kept the caller's map: %v", got[0].Params)
	}
	// Change params are their own maps.
	_, ch = Faults(nil).Set(in)
	ch[0].Params["max_rpm"] = 0.9
	if in.Params["max_rpm"] != 0.1 {
		t.Errorf("a change shares the caller's map")
	}
	// Has, Get, Clone.
	if !fs.Has("degraded") || fs.Has("stuck") {
		t.Error("Has is wrong")
	}
	g, ok := fs.Get("intermittent")
	g.Params["loss"] = 0.9
	if !ok || fs[1].Params["loss"] != 0.3 {
		t.Errorf("Get returned the stored map: %v %v", ok, fs[1].Params)
	}
	if _, ok := fs.Get("stuck"); ok {
		t.Error("Get found an inactive kind")
	}
	c := fs.Clone()
	maps.Copy(c[0].Params, map[string]float64{"tau": 9})
	if fs[0].Params["tau"] != 2 {
		t.Error("Clone is shallow")
	}
	if fs[0].Group() != GroupMech || fs[1].Group() != GroupTach {
		t.Errorf("Group = %s %s", fs[0].Group(), fs[1].Group())
	}
}

func TestFaultsClearRules(t *testing.T) {
	var fs Faults
	fs, _ = fs.Set(fault(FaultIntermittent, "loss", 0.3))
	fs, _ = fs.Set(fault(FaultStuck))
	fs, _ = fs.Set(fault(FaultUnplugged))
	if !slices.Equal(kinds(fs), []string{"intermittent", "stuck", "unplugged"}) {
		t.Fatalf("activation order = %v", kinds(fs))
	}
	same, ch := fs.Clear("frozen")
	if len(ch) != 0 || !reflect.DeepEqual(same, fs) {
		t.Errorf("clear of an inactive kind: %v %v", kinds(same), actions(ch))
	}
	left, ch := fs.Clear("stuck")
	if !slices.Equal(kinds(left), []string{"intermittent", "unplugged"}) || !slices.Equal(actions(ch), []string{"stuck:clear"}) {
		t.Errorf("clear stuck: %v %v", kinds(left), actions(ch))
	}
	if len(fs) != 3 {
		t.Error("Clear mutated the receiver")
	}
	empty, ch := fs.ClearAll()
	if len(empty) != 0 || !slices.Equal(actions(ch), []string{"intermittent:clear", "stuck:clear", "unplugged:clear"}) {
		t.Errorf("ClearAll: %v %v", kinds(empty), actions(ch))
	}
	if ch[0].Params["loss"] != 0.3 {
		t.Errorf("ClearAll change params = %v", ch[0].Params)
	}
	none, ch := Faults(nil).ClearAll()
	if len(none) != 0 || len(ch) != 0 {
		t.Errorf("ClearAll of nothing: %v %v", none, ch)
	}
}

func TestFaultStuck(t *testing.T) {
	stuck := Faults{fault(FaultStuck)}
	pl := NewPlant(ssFan, 1, 7)
	run(pl, 0.8, 5*time.Second, tick)
	if pl.Shaft() < 1000 || !pl.Running() {
		t.Fatalf("setup: shaft %v running %v, want a running fan", pl.Shaft(), pl.Running())
	}
	pl.SetFaults(stuck)
	if pl.Shaft() != 0 || pl.Running() {
		t.Fatalf("after SetFaults(stuck): shaft %v running %v, want 0 and false before any Step", pl.Shaft(), pl.Running())
	}
	for _, duty := range []float64{0.1, 0.5, 1.0} {
		run(pl, duty, 30*time.Second, tick)
		if pl.Shaft() != 0 || pl.Running() {
			t.Errorf("stuck at duty %v: shaft %v running %v", duty, pl.Shaft(), pl.Running())
		}
	}
	if got := pl.Faults(); len(got) != 1 || got[0].Kind != FaultStuck {
		t.Errorf("Faults() = %v", got)
	}
	// Clearing at duty 0.8 restarts through the start logic: rpm 0 until StartDelay, then it rises.
	pl.SetFaults(nil)
	for i := 0; i < 39; i++ {
		pl.Step(0.8, tick)
	}
	if pl.Shaft() != 0 || pl.Running() {
		t.Fatalf("390 ms after the clear: shaft %v running %v, want still at rest (StartDelay 400 ms)", pl.Shaft(), pl.Running())
	}
	pl.Step(0.8, 2*tick)
	if !pl.Running() || pl.Shaft() <= 0 {
		t.Fatalf("after the start delay: shaft %v running %v, want running", pl.Shaft(), pl.Running())
	}
	prev := pl.Shaft()
	run(pl, 0.8, 5*time.Second, tick)
	if pl.Shaft() <= prev || pl.Shaft() < 1400 {
		t.Errorf("shaft %v after 5 s, want rising towards the 0.8 curve (1550 rpm)", pl.Shaft())
	}

	// A BelowMin "hold" fan reports Running false while stuck.
	hold := ssFan
	hold.BelowMin = "hold"
	hp := NewPlant(hold, 1, 7)
	if !hp.Running() {
		t.Fatal("a hold fan starts running")
	}
	hp.SetFaults(stuck)
	if hp.Running() || hp.Shaft() != 0 {
		t.Errorf("stuck hold fan: running %v shaft %v", hp.Running(), hp.Shaft())
	}
	run(hp, 0.02, 10*time.Second, tick)
	if hp.Running() || hp.Shaft() != 0 {
		t.Errorf("stuck hold fan after 10 s: running %v shaft %v", hp.Running(), hp.Shaft())
	}
}

func TestFaultStuckTachReads(t *testing.T) {
	// The tach path sees the blocked rotor: the reading falls to 0 within two gates, for both kinds.
	for name, p := range map[string]Params{"ideal": idealFan(1200, 0.05), "pulse": tachFan(1200, 2, 0)} {
		pl := NewPlant(p, 1, 3)
		run(pl, 0.6, 5*time.Second, tick)
		if r, ok := pl.Reading(); !ok || r < 1100 {
			t.Fatalf("%s: reading %v %v before the fault, want about 1200", name, r, ok)
		}
		pl.Frame() // drain the pulses counted before the fault
		pl.SetFaults(Faults{fault(FaultStuck)})
		run(pl, 0.6, 2*time.Second, tick)
		if r, _ := pl.Reading(); r != 0 {
			t.Errorf("%s: reading %v 2 s after stuck, want 0", name, r)
		}
		if f := pl.Frame(); f != 0 {
			t.Errorf("%s: frame %v after stuck, want 0", name, f)
		}
	}
}

func TestFaultHealthyPathUnchanged(t *testing.T) {
	type snap struct {
		shaft, frame, cur, reading float64
		running, ok                bool
	}
	for name, p := range map[string]Params{"schema1": legacySchema1(), "tach": tachFan(1300, 2, 40)} {
		a := NewPlant(p, 2, 99)
		b := NewPlant(p, 2, 99)
		b.SetFaults(Faults{fault(FaultStuck)})
		b.SetFaults(nil)
		// A cleared stuck fan restarts from Initial, exactly like a fresh plant.
		for i := 0; i < 10000; i++ {
			duty := 0.3 + 0.6*float64((i/700)%2)
			a.Step(duty, tick)
			b.Step(duty, tick)
			var sa, sb snap
			sa.shaft, sa.frame, sa.cur, sa.running = a.Shaft(), a.Frame(), a.Current(), a.Running()
			sb.shaft, sb.frame, sb.cur, sb.running = b.Shaft(), b.Frame(), b.Current(), b.Running()
			sa.reading, sa.ok = a.Reading()
			sb.reading, sb.ok = b.Reading()
			if sa != sb {
				t.Fatalf("%s: tick %d: %+v != %+v", name, i, sa, sb)
			}
		}
		if len(b.Faults()) != 0 {
			t.Errorf("%s: faults left after clearing: %v", name, b.Faults())
		}
	}
}

// legacySchema1 is a v0.1.0 style fan: the legacy fields only, ideal tach.
func legacySchema1() Params {
	return Params{Name: "legacy", Schema: 1, MinDuty: 0.1, StartDuty: 0.2, BelowMin: "stop", MinRPM: 400, MaxRPM: 1700, TauUp: 0.5, TauDown: 0.8}
}
