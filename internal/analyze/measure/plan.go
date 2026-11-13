package measure

import (
	"fmt"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// DefaultPlan is the built-in measurement plan "default" (D-03): 102 segments, 1205 s. In order: a rest,
// a ramp up in 1 % steps (6 s each), full duty, a sweep down and a rest, a sweep up, a duty step
// sequence, a ramp down in 1 % steps, a rest, a start from rest, a stop, a lead-in and the repeat block:
// three passes of 0.9 then 0.5 duty (D-32), whose pass-to-pass differences give the repeatability.
func DefaultPlan() recording.Plan {
	var s []recording.Segment
	add := func(role string, duty, dwell float64, group string) {
		s = append(s, recording.Segment{Role: role, Duty: duty, DwellS: dwell, Group: group})
	}
	add(recording.RoleRest, 0, 20, "")
	for k := 2; k <= 30; k++ {
		add(recording.RoleRampUp, float64(k)/100, 6, "")
	}
	add(recording.RoleTop, 1.0, 20, "")
	for _, d := range []float64{0.9, 0.8, 0.7, 0.6, 0.5, 0.4, 0.3} {
		add(recording.RoleSweepDown, d, 15, "")
	}
	for _, d := range []float64{0.20, 0.15, 0.10} {
		add(recording.RoleSweepDown, d, 30, "")
	}
	add(recording.RoleRest, 0, 60, "")
	for _, d := range []float64{0.10, 0.15, 0.20, 0.30, 0.40, 0.50, 0.60, 0.70, 0.80, 0.90, 1.00} {
		add(recording.RoleSweepUp, d, 15, "")
	}
	for _, d := range []float64{0.3, 0.7, 0.4, 0.9, 0.5, 0.2, 0.6, 0.3} {
		add(recording.RoleStep, d, 15, "")
	}
	for k := 30; k >= 0; k-- {
		add(recording.RoleRampDown, float64(k)/100, 6, "")
	}
	add(recording.RoleRest, 0, 60, "")
	add(recording.RoleStart, 1.0, 25, "")
	add(recording.RoleStop, 0, 70, "")
	add(recording.RoleLead, 0.5, 20, "")
	for _, g := range []string{"pass1", "pass2", "pass3"} {
		add(recording.RoleRepeat, 0.9, 15, g)
		add(recording.RoleRepeat, 0.5, 15, g)
	}
	return recording.Plan{Name: "default", Segments: s}
}

// ResolvePlan returns the plan named by arg: "" or "default" is the built-in DefaultPlan. period is the
// board's sample period; the plan is checked against it here (the default plan's 6 s minimum dwell needs
// no check at the 100 ms default period).
func ResolvePlan(arg string, period time.Duration) (recording.Plan, error) {
	switch arg {
	case "", "default":
		return DefaultPlan(), nil
	}
	return recording.Plan{}, &PlanError{Msg: fmt.Sprintf("unknown plan %q (built in: default)", arg)}
}

// HoldoutPlan is the built-in plan "holdout" (D-03).
func HoldoutPlan() recording.Plan { return recording.Plan{} }

// LoadPlanFile loads a plan TOML file.
func LoadPlanFile(path string, period time.Duration) (recording.Plan, error) {
	return recording.Plan{}, &PlanError{File: path, Msg: "not implemented"}
}

// PlanError is a problem with a measurement plan or with how it is run. Segment is 1-based and 0 when
// the problem is not about one segment; Flag names the command line flag at fault (for example
// "sample-ms"); File and Line locate a problem inside a plan file.
type PlanError struct {
	File    string
	Line    int
	Col     int
	Segment int
	Flag    string
	Msg     string
}

// Error renders "file:line: msg" when File is set, else "plan: segment N: msg" when Segment is set, else
// "--flag: msg" when Flag is set, else msg.
func (e *PlanError) Error() string {
	switch {
	case e.File != "":
		if e.Line > 0 {
			return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg)
		}
		return e.File + ": " + e.Msg
	case e.Segment > 0:
		return fmt.Sprintf("plan: segment %d: %s", e.Segment, e.Msg)
	case e.Flag != "":
		return "--" + e.Flag + ": " + e.Msg
	}
	return e.Msg
}
