package supervisor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/engine"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// SetFault implements control.Control (D-15): one fault of one port, validated before anything is
// applied, then applied through applyChange. Faults live only in the engine's plants (D-20), so
// nothing is recorded here, and a set in a SimRestart gap is refused because the restart clears every
// fault (D-21).
func (s *supervisor) SetFault(ctx context.Context, r control.FaultSetRequest) (control.FaultResult, error) {
	op, err := parseFaultSet(r, len(s.fans))
	if err != nil {
		return control.FaultResult{}, err
	}
	res, err := s.applyChange(ctx, engine.Change{Faults: []engine.FaultOp{op}}, nil, false)
	if errors.Is(err, errRestartGap) {
		return control.FaultResult{}, apperr.Infra("engine_failed", "the simulator is restarting and a restart clears every fault; nothing was applied",
			map[string]any{"restarting": true})
	}
	if err != nil {
		return control.FaultResult{}, err
	}
	return faultResult(res), nil
}

// ClearFault implements control.Control (D-04, D-15): one kind of a port, a whole port or every port,
// applied through the same applyChange as Set and SetFault. There is nothing to record (D-20). In a
// SimRestart gap the restart clears every fault anyway, so the clear succeeds with an empty fault list
// and no change for each port it covered (D-21); a shutdown wins and answers stopping.
func (s *supervisor) ClearFault(ctx context.Context, r control.FaultClearRequest) (control.FaultResult, error) {
	ops, covered, err := parseFaultClear(r, len(s.fans))
	if err != nil {
		return control.FaultResult{}, err
	}
	res, err := s.applyChange(ctx, engine.Change{Faults: ops}, nil, false)
	if errors.Is(err, errRestartGap) {
		out := control.FaultResult{Ports: make([]control.PortFaults, 0, len(covered))}
		for _, n := range covered {
			out.Ports = append(out.Ports, control.PortFaults{Port: n, Faults: []control.Fault{}, Changed: []control.FaultChange{}})
		}
		return out, nil
	}
	if err != nil {
		return control.FaultResult{}, err
	}
	return faultResult(res), nil
}

// Faults implements control.Control (D-14): the catalog read from model.FaultKinds and the active
// faults of every port in activation order.
func (s *supervisor) Faults(_ context.Context) (control.FaultsResult, error) {
	snap := s.currentEngine().Snapshot()
	out := control.FaultsResult{Kinds: control.NewFaultCatalog(), Ports: make([]control.PortFaultList, 0, len(snap.Ports))}
	for _, p := range snap.Ports {
		out.Ports = append(out.Ports, control.PortFaultList{Port: p.Port, Faults: control.NewFaults(p.Faults)})
	}
	return out, nil
}

// faultKindNames lists the kinds of model.FaultKinds in table order.
func faultKindNames() []string {
	names := make([]string, 0, len(model.FaultKinds))
	for _, k := range model.FaultKinds {
		names = append(names, k.Kind)
	}
	return names
}

// parseFaultSet validates a fault set request and builds the engine operation, or returns the first
// error (params are checked in sorted key order). It has no side effects; every parameter the request
// omits takes its default (D-08). The Params map of the result is new on every call.
func parseFaultSet(r control.FaultSetRequest, ports int) (engine.FaultOp, error) {
	if err := badFaultPort(r.Port, ports); err != nil {
		return engine.FaultOp{}, err
	}
	known := faultKindNames()
	if r.Kind == "" {
		return engine.FaultOp{}, apperr.Failed("invalid_argument", "fault set needs a kind; known: "+strings.Join(known, ", "),
			map[string]any{"known": known})
	}
	kind, ok := model.FaultKindOf(r.Kind)
	if !ok {
		return engine.FaultOp{}, apperr.Failed("unknown_fault", fmt.Sprintf("unknown fault kind %q; known: %s", r.Kind, strings.Join(known, ", ")),
			map[string]any{"kind": r.Kind, "known": known})
	}
	params := kind.Defaults()
	keys := make([]string, 0, len(r.Params))
	for k := range r.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		pdef, ok := kind.Param(k)
		if !ok {
			names := make([]string, 0, len(kind.Params))
			for _, p := range kind.Params {
				names = append(names, p.Name)
			}
			return engine.FaultOp{}, apperr.Failed("unknown_key", fmt.Sprintf("fault %s has no parameter %q; known: %s", kind.Kind, k, listOrNone(names)),
				map[string]any{"kind": kind.Kind, "key": k, "known": names})
		}
		raw := r.Params[k]
		v, ok := parseNumber(raw)
		if !ok {
			return engine.FaultOp{}, apperr.Failed("invalid_argument", fmt.Sprintf("%s needs a finite number, got %s", k, string(raw)),
				map[string]any{"kind": kind.Kind, "key": k, "value": string(raw)})
		}
		if pdef.Integer && v != math.Trunc(v) {
			return engine.FaultOp{}, apperr.Failed("invalid_argument", fmt.Sprintf("%s needs a whole number, got %g", k, v),
				map[string]any{"kind": kind.Kind, "key": k, "value": v})
		}
		if v < pdef.Min || v > pdef.Max {
			return engine.FaultOp{}, apperr.Failed("value_out_of_range", fmt.Sprintf("%s=%g is outside %g..%g", k, v, pdef.Min, pdef.Max),
				map[string]any{"kind": kind.Kind, "key": k, "value": v, "min": pdef.Min, "max": pdef.Max})
		}
		params[k] = v
	}
	return engine.FaultOp{Port: r.Port, Kind: kind.Kind, Params: params}, nil
}

// badFaultPort refuses a port outside 1..ports with invalid_argument naming the known ports.
func badFaultPort(port, ports int) error {
	if port >= 1 && port <= ports {
		return nil
	}
	return apperr.Failed("invalid_argument", fmt.Sprintf("unknown port %d; known: 1..%d", port, ports),
		map[string]any{"port": port, "known": fmt.Sprintf("1..%d", ports)})
}

// parseFaultClear validates a clear request and builds the engine operations plus the ports the reply
// covers, in port order (D-04): a kind needs a port; a port and a kind clear that kind; a port alone
// clears the whole port; neither clears every port, one op per port, the only multi-port operation
// (D-15). It has no side effects and runs outside inMu.
func parseFaultClear(r control.FaultClearRequest, ports int) ([]engine.FaultOp, []int, error) {
	if r.Port == nil {
		if r.Kind != "" {
			return nil, nil, apperr.Failed("invalid_argument", "a fault kind needs a port", map[string]any{"kind": r.Kind})
		}
		ops := make([]engine.FaultOp, 0, ports)
		covered := make([]int, 0, ports)
		for n := 1; n <= ports; n++ {
			ops = append(ops, engine.FaultOp{Port: n, Clear: true})
			covered = append(covered, n)
		}
		return ops, covered, nil
	}
	port := *r.Port
	if err := badFaultPort(port, ports); err != nil {
		return nil, nil, err
	}
	if r.Kind != "" {
		if _, ok := model.FaultKindOf(r.Kind); !ok {
			known := faultKindNames()
			return nil, nil, apperr.Failed("unknown_fault", fmt.Sprintf("unknown fault kind %q; known: %s", r.Kind, strings.Join(known, ", ")),
				map[string]any{"kind": r.Kind, "known": known})
		}
	}
	return []engine.FaultOp{{Port: port, Kind: r.Kind, Clear: true}}, []int{port}, nil
}

func listOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// faultResult converts the engine's result to the wire form: one entry per port it covered, Changed
// never nil (an empty list says nothing changed, D-04, D-16).
func faultResult(res engine.ApplyResult) control.FaultResult {
	out := control.FaultResult{Ports: make([]control.PortFaults, 0, len(res.Faults))}
	for _, pf := range res.Faults {
		changed := make([]control.FaultChange, 0, len(pf.Changed))
		for _, c := range pf.Changed {
			changed = append(changed, control.FaultChange{Kind: c.Kind, Action: c.Action})
		}
		out.Ports = append(out.Ports, control.PortFaults{Port: pf.Port, Faults: control.NewFaults(pf.Faults), Changed: changed})
	}
	return out
}
