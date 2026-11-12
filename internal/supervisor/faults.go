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
	if r.Port < 1 || r.Port > ports {
		return engine.FaultOp{}, apperr.Failed("invalid_argument", fmt.Sprintf("unknown port %d; known: 1..%d", r.Port, ports),
			map[string]any{"port": r.Port, "known": fmt.Sprintf("1..%d", ports)})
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
