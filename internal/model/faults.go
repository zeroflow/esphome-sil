package model

import (
	"fmt"
	"math"
	"slices"
	"time"
)

// Fault groups (D-01): at most one fault of a group is active on a port at a time. A mechanical and a
// tach fault combine; a second fault of the same group replaces the first.
const (
	GroupMech = "mech"
	GroupTach = "tach"
	GroupPlug = "plug"
)

// Fault kinds: the names of FaultKinds rows.
const (
	FaultStuck        = "stuck"
	FaultFrozen       = "frozen"
	FaultNoStart      = "no_start"
	FaultLateStart    = "late_start"
	FaultDegraded     = "degraded"
	FaultTachDead     = "tach_dead"
	FaultWrongPPR     = "wrong_ppr"
	FaultIntermittent = "intermittent"
	FaultUnplugged    = "unplugged"
)

// Fault change actions (D-02, D-03, D-04). ActionReplaced is the internal name of a clear that a
// replacement caused; the event goes out as Action "clear" with Reason "replaced".
const (
	ActionSet      = "set"
	ActionUpdate   = "update"
	ActionClear    = "clear"
	ActionReplaced = "replaced"
)

// FaultParam is one parameter of a fault kind: its name, default and the range it must stay in. An
// omitted parameter takes Default (D-08).
type FaultParam struct {
	Name              string
	Default, Min, Max float64
	// Integer says the value must be a whole number.
	Integer bool
}

// FaultKind is one row of FaultKinds: the identity of a fault. Validation, the catalog reply, the CLI
// help and the page's key bank all read the table; nothing else lists the kinds.
type FaultKind struct {
	Kind string
	// Label is the key abbreviation of the page: one to five capital letters.
	Label string
	Group string
	// Description is one sentence stating the user-visible effect.
	Description string
	Params      []FaultParam
}

// FaultKinds is the fault table in key-bank order, groups contiguous (D-01, D-08, D-13). Param names,
// defaults and ranges are part of the CLI/JSON surface (assumption A1). Only stuck has behaviour in
// plan 05-01; the doc comment of each other row names the plan that gives it behaviour.
var FaultKinds = []FaultKind{
	{
		Kind: FaultStuck, Label: "STUCK", Group: GroupMech,
		Description: "The rotor is blocked: rpm drops to 0 at once at any duty and stays there.",
	},
	// frozen: behaviour comes with plan 05-02.
	{
		Kind: FaultFrozen, Label: "FROZE", Group: GroupMech,
		Description: "The shaft holds the rpm it had when the fault was set and ignores the duty; the tach keeps measuring it.",
	},
	// no_start: behaviour comes with plan 05-02.
	{
		Kind: FaultNoStart, Label: "NOSTR", Group: GroupMech,
		Description: "A standing fan never starts; it takes effect from the next standstill and a running fan keeps running.",
	},
	// late_start: behaviour comes with plan 05-02.
	{
		Kind: FaultLateStart, Label: "LATE", Group: GroupMech,
		Description: "The start duty and the start delay of the fan are raised by the parameters; it takes effect from the next standstill and a running fan keeps running.",
		Params: []FaultParam{
			{Name: "start_duty", Default: 0.15, Min: 0, Max: 0.9},
			{Name: "delay_s", Default: 3, Min: 0, Max: 30},
		},
	},
	// degraded: behaviour comes with plan 05-02.
	{
		Kind: FaultDegraded, Label: "DEGR", Group: GroupMech,
		Description: "A worn fan: the curve rpm are scaled by max_rpm and the time constants multiplied by tau.",
		Params: []FaultParam{
			{Name: "max_rpm", Default: 0.7, Min: 0.1, Max: 1},
			{Name: "tau", Default: 2, Min: 1, Max: 10},
		},
	},
	// tach_dead: behaviour comes with plan 05-02.
	{
		Kind: FaultTachDead, Label: "DEAD", Group: GroupTach,
		Description: "The tach wire is dead: the firmware reads 0 rpm while the shaft keeps spinning.",
	},
	// wrong_ppr: behaviour comes with plan 05-02.
	{
		Kind: FaultWrongPPR, Label: "PPR", Group: GroupTach,
		Description: "The tach path counts ppr pulses per revolution instead of the fan's own, so the firmware reading scales by ppr/2.",
		Params:      []FaultParam{{Name: "ppr", Default: 4, Min: 1, Max: 16, Integer: true}},
	},
	// intermittent: behaviour comes with plan 05-02.
	{
		Kind: FaultIntermittent, Label: "INT", Group: GroupTach,
		Description: "A bad connector: each tach pulse is lost with probability loss, so the reading jitters downward reproducibly under the run seed.",
		Params:      []FaultParam{{Name: "loss", Default: 0.3, Min: 0.01, Max: 0.95}},
	},
	// unplugged: behaviour comes with plan 05-02.
	{
		Kind: FaultUnplugged, Label: "UNPLG", Group: GroupPlug,
		Description: "The fan is unplugged: no rpm, no airflow and no power; its other faults apply again on replug.",
	},
}

func init() {
	seen := map[string]bool{}
	groups := map[string]bool{GroupMech: true, GroupTach: true, GroupPlug: true}
	prev := ""
	closed := map[string]bool{}
	for _, k := range FaultKinds {
		if k.Kind == "" || seen[k.Kind] {
			panic(fmt.Sprintf("model.FaultKinds: empty or duplicate kind %q", k.Kind))
		}
		seen[k.Kind] = true
		if l := k.Label; l == "" || len(l) > 5 || !allUpper(l) {
			panic(fmt.Sprintf("model.FaultKinds: kind %q: label %q must be 1 to 5 capital letters", k.Kind, l))
		}
		if !groups[k.Group] {
			panic(fmt.Sprintf("model.FaultKinds: kind %q: unknown group %q", k.Kind, k.Group))
		}
		if k.Group != prev {
			if closed[k.Group] {
				panic(fmt.Sprintf("model.FaultKinds: kind %q: group %q is not contiguous", k.Kind, k.Group))
			}
			if prev != "" {
				closed[prev] = true
			}
			prev = k.Group
		}
		if k.Description == "" {
			panic(fmt.Sprintf("model.FaultKinds: kind %q has no description", k.Kind))
		}
		names := map[string]bool{}
		for _, p := range k.Params {
			if p.Name == "" || names[p.Name] {
				panic(fmt.Sprintf("model.FaultKinds: kind %q: empty or duplicate param %q", k.Kind, p.Name))
			}
			names[p.Name] = true
			for _, v := range []float64{p.Default, p.Min, p.Max} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					panic(fmt.Sprintf("model.FaultKinds: kind %q param %q: non-finite number", k.Kind, p.Name))
				}
				if p.Integer && v != math.Trunc(v) {
					panic(fmt.Sprintf("model.FaultKinds: kind %q param %q: integer param with non-whole %v", k.Kind, p.Name, v))
				}
			}
			if p.Min > p.Default || p.Default > p.Max {
				panic(fmt.Sprintf("model.FaultKinds: kind %q param %q: want min <= default <= max, got %v %v %v", k.Kind, p.Name, p.Min, p.Default, p.Max))
			}
		}
	}
}

func allUpper(s string) bool {
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// FaultKindOf returns the FaultKinds row of kind.
func FaultKindOf(kind string) (FaultKind, bool) {
	for _, k := range FaultKinds {
		if k.Kind == kind {
			return k, true
		}
	}
	return FaultKind{}, false
}

// Param returns the parameter called name.
func (k FaultKind) Param(name string) (FaultParam, bool) {
	for _, p := range k.Params {
		if p.Name == name {
			return p, true
		}
	}
	return FaultParam{}, false
}

// Defaults is the complete parameter set of the kind with every default; a new map on every call, never
// nil (empty for a kind without parameters).
func (k FaultKind) Defaults() map[string]float64 {
	m := make(map[string]float64, len(k.Params))
	for _, p := range k.Params {
		m[p.Name] = p.Default
	}
	return m
}

// Fault is one active fault: a kind and its complete parameters. It is immutable once built; every
// holder has its own Params map.
type Fault struct {
	Kind   string
	Params map[string]float64 // never nil
}

// Group is the conflict group of the fault's kind ("" for a kind that is not in FaultKinds).
func (f Fault) Group() string {
	k, _ := FaultKindOf(f.Kind)
	return k.Group
}

// Clone is a deep copy of f with a non-nil Params map.
func (f Fault) Clone() Fault {
	return Fault{Kind: f.Kind, Params: cloneParams(f.Params)}
}

func cloneParams(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func sameParams(a, b map[string]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || v != w {
			return false
		}
	}
	return true
}

// FaultChange is one change of a port's fault set: Action is one of the Action constants and Params
// the parameters the fault had after a set or update, or before a clear or replacement. It owns its
// map.
type FaultChange struct {
	Kind, Action string
	Params       map[string]float64
}

// Faults is the set of active faults of one port in activation order (oldest first), at most one per
// group. Its methods never mutate the receiver: each returns a fresh slice and the changes in order.
type Faults []Fault

// Clone is a deep copy.
func (fs Faults) Clone() Faults {
	if fs == nil {
		return nil
	}
	out := make(Faults, len(fs))
	for i, f := range fs {
		out[i] = f.Clone()
	}
	return out
}

func (fs Faults) index(kind string) int {
	return slices.IndexFunc(fs, func(f Fault) bool { return f.Kind == kind })
}

// Has reports whether kind is active.
func (fs Faults) Has(kind string) bool { return fs.index(kind) >= 0 }

// Get returns a copy of the active fault of kind.
func (fs Faults) Get(kind string) (Fault, bool) {
	if i := fs.index(kind); i >= 0 {
		return fs[i].Clone(), true
	}
	return Fault{}, false
}

// Set activates f (D-02, D-03, A3). The same kind with equal parameters changes nothing; with other
// parameters it is updated in place (ActionUpdate, the place in the list is kept); another kind of the
// same group is removed (ActionReplaced, carrying its parameters) before f is appended (ActionSet); a
// free group just gets f appended. An unknown kind changes nothing.
func (fs Faults) Set(f Fault) (Faults, []FaultChange) {
	f = f.Clone()
	next := fs.Clone()
	k, ok := FaultKindOf(f.Kind)
	if !ok {
		return next, nil
	}
	if i := next.index(f.Kind); i >= 0 {
		if sameParams(next[i].Params, f.Params) {
			return next, nil
		}
		next[i] = f
		return next, []FaultChange{{Kind: f.Kind, Action: ActionUpdate, Params: cloneParams(f.Params)}}
	}
	var changes []FaultChange
	if i := slices.IndexFunc(next, func(o Fault) bool { return o.Group() == k.Group }); i >= 0 {
		changes = append(changes, FaultChange{Kind: next[i].Kind, Action: ActionReplaced, Params: cloneParams(next[i].Params)})
		next = slices.Delete(next, i, i+1)
	}
	next = append(next, f)
	changes = append(changes, FaultChange{Kind: f.Kind, Action: ActionSet, Params: cloneParams(f.Params)})
	return next, changes
}

// Clear removes kind (ActionClear, carrying its parameters); a kind that is not active changes nothing
// (D-04).
func (fs Faults) Clear(kind string) (Faults, []FaultChange) {
	next := fs.Clone()
	i := next.index(kind)
	if i < 0 {
		return next, nil
	}
	ch := FaultChange{Kind: kind, Action: ActionClear, Params: cloneParams(next[i].Params)}
	return slices.Delete(next, i, i+1), []FaultChange{ch}
}

// ClearAll removes every fault: one ActionClear per fault in list order.
func (fs Faults) ClearAll() (Faults, []FaultChange) {
	var changes []FaultChange
	for _, f := range fs {
		changes = append(changes, FaultChange{Kind: f.Kind, Action: ActionClear, Params: cloneParams(f.Params)})
	}
	return Faults{}, changes
}

// effectiveParams is the parameter set the model advances with under the active faults (D-08, D-10, A5).
//
// Precedence (D-01): unplugged first (the shaft is at rest, no parameter matters), then the mechanical
// fault: stuck holds the shaft at rest and frozen holds it where it is (both in Plant.advance, neither
// needs parameters), while no_start, late_start and degraded edit a clone of base here. Tach faults act
// only on the tach path (Plant.stepTach, Plant.tachScale). One fault per group means at most one
// parameter edit applies at a time.
//
// base is never edited: with none of no_start, late_start and degraded active the result is base
// itself, the same value and not a clone, so the healthy path is bit-identical to Phase 4 (Pitfall 1).
// Otherwise the edits are plain float64 arithmetic on a deep copy, no rounding (FAULT-06).
func effectiveParams(base Params, fs Faults) Params {
	noStart := fs.Has(FaultNoStart)
	late, isLate := fs.Get(FaultLateStart)
	deg, isDeg := fs.Get(FaultDegraded)
	if !noStart && !isLate && !isDeg {
		return base
	}
	e := base.Clone()
	switch {
	case noStart:
		// advance clamps the duty to 0..1, so duty >= StartDuty never holds: a stopped fan never starts.
		// The start branch is evaluated only for a stopped fan, so a running fan keeps running (D-10,
		// Pitfall 4).
		e.StartDuty = 2
	case isLate:
		// The effective start duty is clamped at 1 so a large offset never turns into no_start (A5).
		e.StartDuty = min(base.StartDuty+late.Params["start_duty"], 1)
		e.StartDelay = base.StartDelay + time.Duration(math.Round(late.Params["delay_s"]*1e9))
	case isDeg:
		f, m := deg.Params["max_rpm"], deg.Params["tau"]
		for i := range e.Curve.Up {
			e.Curve.Up[i].RPM *= f
		}
		for i := range e.Curve.Down {
			e.Curve.Down[i].RPM *= f
		}
		e.MaxRPM *= f
		e.MinRPM *= f
		e.TauUp *= m
		e.TauDown *= m
		e.Tau2 *= m
		// Worn bearings do not slow an unpowered spin-down: a fan with coast_tau 0 coasts with its
		// healthy TauDown, not the stretched one (A5, Pitfall 5).
		if base.CoastTau == 0 {
			e.CoastTau = base.TauDown
		}
	}
	return e
}

// restFault reports whether a fault that holds the shaft at rest is active (stuck or unplugged).
func restFault(fs Faults) bool { return fs.Has(FaultStuck) || fs.Has(FaultUnplugged) }

// heldFault reports whether the shaft is held where it is (frozen). A rest fault wins (D-01): while one
// is active the shaft is at rest and nothing is held.
func heldFault(fs Faults) bool { return fs.Has(FaultFrozen) && !restFault(fs) }

// tachFault returns the active tach fault, if any. The result shares its Params map with fs and is
// read-only: the plant reads it on every step, so it is not copied.
func tachFault(fs Faults) (Fault, bool) {
	for _, f := range fs {
		if f.Group() == GroupTach {
			return f, true
		}
	}
	return Fault{}, false
}
