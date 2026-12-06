package measure

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// DefaultPlan is the built-in measurement plan "default" (D-03): 102 segments, 1245 s. In order: a rest of
// 60 s (a fan that coasts for seconds is still turning at the end of a 20 s first rest, and the recording
// then holds no start from rest; maintainer decision 07.1-04), a ramp up in 1 % steps (6 s each), full duty,
// a sweep down and a rest, a sweep up, a duty step sequence, a ramp down in 1 % steps, a rest, a start from
// rest, a stop, a lead-in and the repeat block: three passes of 0.9 then 0.5 duty (D-32), whose
// pass-to-pass differences give the repeatability.
func DefaultPlan() recording.Plan {
	var s []recording.Segment
	add := func(role string, duty, dwell float64, group string) {
		s = append(s, recording.Segment{Role: role, Duty: duty, DwellS: dwell, Group: group})
	}
	add(recording.RoleRest, 0, 60, "")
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

// HoldoutPlan is the built-in plan "holdout" (D-03): 97 segments, 1135 s, with its own duty points, its own
// step sizes, an unseen step mix and its own three-pass repeat block, so a fit made on the default plan is
// judged on a recording it has never seen. No sweep duty is shared with the default plan.
func HoldoutPlan() recording.Plan {
	var s []recording.Segment
	add := func(role string, duty, dwell float64, group string) {
		s = append(s, recording.Segment{Role: role, Duty: duty, DwellS: dwell, Group: group})
	}
	add(recording.RoleRest, 0, 20, "")
	for k := 3; k <= 28; k++ {
		add(recording.RoleRampUp, float64(k)/100, 6, "")
	}
	add(recording.RoleTop, 0.95, 20, "")
	for _, d := range []float64{0.85, 0.75, 0.65, 0.55, 0.45, 0.35, 0.25} {
		add(recording.RoleSweepDown, d, 15, "")
	}
	for _, d := range []float64{0.18, 0.12} {
		add(recording.RoleSweepDown, d, 30, "")
	}
	add(recording.RoleRest, 0, 60, "")
	for _, d := range []float64{0.12, 0.18, 0.25, 0.35, 0.45, 0.55, 0.65, 0.75, 0.85, 0.95} {
		add(recording.RoleSweepUp, d, 15, "")
	}
	for _, st := range []struct{ duty, dwell float64 }{{0.45, 12}, {0.8, 9}, {0.22, 14}, {0.6, 10}, {1.0, 8},
		{0.35, 16}, {0.7, 11}, {0.15, 18}, {0.5, 12}, {0.30, 15}} {
		add(recording.RoleStep, st.duty, st.dwell, "")
	}
	for k := 28; k >= 0; k-- {
		add(recording.RoleRampDown, float64(k)/100, 6, "")
	}
	add(recording.RoleRest, 0, 60, "")
	add(recording.RoleStart, 0.8, 25, "")
	add(recording.RoleStop, 0, 70, "")
	add(recording.RoleLead, 0.4, 20, "")
	for _, g := range []string{"pass1", "pass2", "pass3"} {
		add(recording.RoleRepeat, 0.75, 15, g)
		add(recording.RoleRepeat, 0.4, 15, g)
	}
	return recording.Plan{Name: "holdout", Segments: s}
}

// ResolvePlan returns the plan named by arg: "" or "default" is DefaultPlan, "holdout" is HoldoutPlan, an
// argument ending in ".toml" or holding a path separator is a plan file (LoadPlanFile), anything else is
// unknown. period is the board's sample period; it and every dwell are checked with the one rule set of
// package recording, so a plan that resolves is a plan the Board records. A period that breaks the rule is
// a *PlanError with Flag "sample-ms"; a dwell that breaks it names its segment (and its file line for a
// plan file).
func ResolvePlan(arg string, period time.Duration) (recording.Plan, error) {
	ms, err := periodMS(period)
	if err != nil {
		return recording.Plan{}, err
	}
	var plan recording.Plan
	switch {
	case arg == "" || arg == "default":
		plan = DefaultPlan()
	case arg == "holdout":
		plan = HoldoutPlan()
	case IsPlanFile(arg):
		return LoadPlanFile(arg, period)
	default:
		return recording.Plan{}, &PlanError{Msg: fmt.Sprintf("unknown plan %q (built in: default, holdout; or a path to a plan .toml)", arg)}
	}
	if err := recording.ValidatePlan(plan, ms); err != nil {
		return recording.Plan{}, ruleError(err, plan.Name)
	}
	return plan, nil
}

// periodMS converts the board's sample period to whole milliseconds and checks it with
// recording.ValidateSamplePeriod; a failure is a *PlanError with Flag "sample-ms".
func periodMS(period time.Duration) (int, error) {
	ms := int(period / time.Millisecond)
	if period%time.Millisecond != 0 {
		return 0, &PlanError{Flag: "sample-ms", Msg: fmt.Sprintf("sample period %s is not a whole number of milliseconds; it must be a multiple of 10 ms between 10 and 10000 ms", period)}
	}
	if err := recording.ValidateSamplePeriod(ms); err != nil {
		return 0, &PlanError{Flag: "sample-ms", Msg: err.Error()}
	}
	return ms, nil
}

// ruleError turns a recording.ValidatePlan error into a *PlanError of the plan named name: a segment rule
// carries the segment number, a rule about the whole plan names the plan.
func ruleError(err error, name string) *PlanError {
	var re *recording.PlanRuleError
	if errors.As(err, &re) {
		if re.Segment > 0 {
			return &PlanError{Segment: re.Segment, Msg: re.Msg}
		}
		return &PlanError{Msg: fmt.Sprintf("plan %q: %s", name, re.Msg)}
	}
	return &PlanError{Msg: err.Error()}
}

// maxPlanFileBytes caps a plan file (T-06-04).
const maxPlanFileBytes = 64 << 10

// rawPlan and rawSegment are the plan file as decoded: every key a pointer so a missing key is told from
// a zero.
type rawPlan struct {
	Name    *string      `toml:"name"`
	Segment []rawSegment `toml:"segment"`
}

type rawSegment struct {
	Role   *string  `toml:"role"`
	Duty   *float64 `toml:"duty"`
	DwellS *float64 `toml:"dwell_s"`
	Group  *string  `toml:"group"`
}

// LoadPlanFile loads a plan from a strict TOML file: a top-level name and an array of [[segment]] tables
// with role, duty, dwell_s and an optional group. Unknown keys and wrong types are refused with the line and
// column of the key; a missing key or a value that breaks a plan rule names its segment and the line of
// that segment's [[segment]] header. period is the board's sample period, which every dwell must be at
// least as long as. Only a regular file of at most 64 KiB is read.
func LoadPlanFile(path string, period time.Duration) (recording.Plan, error) {
	fail := func(line, seg int, format string, args ...any) (recording.Plan, error) {
		return recording.Plan{}, &PlanError{File: path, Line: line, Segment: seg, Msg: fmt.Sprintf(format, args...)}
	}
	ms, err := periodMS(period)
	if err != nil {
		return recording.Plan{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return fail(0, 0, "cannot read plan file: %v", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	switch {
	case err != nil:
		return fail(0, 0, "cannot read plan file: %v", err)
	case !fi.Mode().IsRegular():
		return fail(0, 0, "plan file is not a regular file")
	case fi.Size() > maxPlanFileBytes:
		return fail(0, 0, "plan file is larger than 64 KiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPlanFileBytes+1))
	switch {
	case err != nil:
		return fail(0, 0, "cannot read plan file: %v", err)
	case len(data) > maxPlanFileBytes:
		return fail(0, 0, "plan file is larger than 64 KiB")
	}

	var raw rawPlan
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		var fe *fanlib.Error
		if errors.As(fanlib.LocateTOMLError(path, err), &fe) {
			return recording.Plan{}, &PlanError{File: path, Line: fe.Line, Col: fe.Col, Msg: fe.Msg}
		}
		return fail(0, 0, "%v", err)
	}

	headers := segmentHeaderLines(data)
	segLine := func(k int) int { // k is 1-based
		if k >= 1 && k <= len(headers) {
			return headers[k-1]
		}
		return 0
	}
	if raw.Name == nil {
		return fail(1, 0, `missing key "name"`)
	}
	plan := recording.Plan{Name: *raw.Name}
	for i, r := range raw.Segment {
		k := i + 1
		switch {
		case r.Role == nil:
			return fail(segLine(k), k, `segment %d: missing key "role"`, k)
		case r.Duty == nil:
			return fail(segLine(k), k, `segment %d: missing key "duty"`, k)
		case r.DwellS == nil:
			return fail(segLine(k), k, `segment %d: missing key "dwell_s"`, k)
		}
		seg := recording.Segment{Role: *r.Role, Duty: *r.Duty, DwellS: *r.DwellS}
		if r.Group != nil {
			seg.Group = *r.Group
		}
		plan.Segments = append(plan.Segments, seg)
	}
	if err := recording.ValidatePlan(plan, ms); err != nil {
		pe := ruleError(err, plan.Name)
		pe.File, pe.Line = path, segLine(pe.Segment)
		if pe.Segment > 0 {
			pe.Msg = fmt.Sprintf("segment %d: %s", pe.Segment, pe.Msg)
		}
		return recording.Plan{}, pe
	}
	return plan, nil
}

// segmentHeaderLines returns the 1-based line of each [[segment]] header in the file, in order.
func segmentHeaderLines(data []byte) []int {
	var out []int
	for i, l := range bytes.Split(data, []byte("\n")) {
		if bytes.HasPrefix(bytes.TrimSpace(l), []byte("[[segment]]")) {
			out = append(out, i+1)
		}
	}
	return out
}

// PlanError is a problem with a measurement plan or with how it is run. Segment is 1-based and 0 when
// the problem is not about one segment; Flag names the command line flag at fault (for example
// "sample-ms"); File, Line and Col locate a problem inside a plan file (Col only for a TOML syntax,
// unknown-key or type error, where the decoder knows it).
type PlanError struct {
	File    string
	Line    int
	Col     int
	Segment int
	Flag    string
	Msg     string
}

// Error renders "file:line:col: msg" (or "file:line: msg", or "file: msg") when File is set, else "plan: segment N: msg" when Segment is set, else
// "--flag: msg" when Flag is set, else msg.
func (e *PlanError) Error() string {
	switch {
	case e.File != "":
		if e.Line > 0 && e.Col > 0 {
			return fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Col, e.Msg)
		}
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

// IsPlanFile reports whether a --plan argument names a plan file rather than a built-in plan: it ends in
// ".toml" or holds a path separator. ResolvePlan decides by this predicate, and so do the commands that must
// not write over their own plan file.
func IsPlanFile(arg string) bool {
	return strings.HasSuffix(arg, ".toml") || strings.ContainsRune(arg, filepath.Separator)
}

// MinDwell is the shortest dwell of a middle segment that NativeBoard's one-segment lookahead can follow:
// batch x sampleMS + 1 s. NativeBoard sends the next segment only once a sample of the current one has
// arrived, and the board publishes that sample together with its batch, at most batch x sampleMS after the
// segment began; the 1 s covers the 500 ms arrival latency that spike S2 accepts and as much again for the
// command to cross back. A segment shorter than that lets the board's queue run dry, and it ends the plan.
func MinDwell(sampleMS, batch int) time.Duration {
	return time.Duration(batch*sampleMS)*time.Millisecond + time.Second
}

// CheckLookahead refuses a plan that NativeBoard cannot follow with this sample period and batch: the first
// segment among 2..n-1 (1-based) whose dwell is below MinDwell, compared in whole milliseconds, inclusive at
// the bound. The first segment is exempt (its successor is queued with it) and so is the last (it has no
// successor). The error is a *PlanError carrying the segment; the caller adds the plan file. FakeBoard owns
// no dwell timing and does not need the check.
func CheckLookahead(p recording.Plan, sampleMS, batch int) error {
	min := MinDwell(sampleMS, batch)
	minMS := int(min / time.Millisecond)
	for i := 1; i < len(p.Segments)-1; i++ {
		if ms := int(math.Round(p.Segments[i].DwellS * 1e3)); ms < minMS {
			return &PlanError{Segment: i + 1, Msg: fmt.Sprintf(
				"dwell %g s is below the %g s minimum that run can follow with --sample-ms %d --batch %d (batch x sample period + 1 s): the board must receive the next segment before this one ends",
				float64(ms)/1e3, min.Seconds(), sampleMS, batch)}
		}
	}
	return nil
}
