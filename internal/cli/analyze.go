package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// FanAnalyzeCmd is `sil fan-analyze`: the analysis verbs. Only run connects to anything, and then to a
// measuring board on the network, never to a sil instance, a run directory or a socket.
type FanAnalyzeCmd struct {
	Simulate SimulateCmd `cmd:"" help:"Measure a fan file on the simulated board with a plan and write the recording (NDJSON)."`
	Run      RunCmd      `cmd:"" help:"Measure a fan on a real board running the measuring firmware (analyze/firmware) and write the recording (NDJSON)."`
	Verify   VerifyCmd   `cmd:"" help:"Judge a fan file against a recording: replay it through the model and print the verdict (exit 1 and code tolerance_exceeded when it fails)."`
	Fit      FitCmd      `cmd:"" help:"Fit a recording to a schema 2 fan.toml (never into the fan library without --force-library)."`
	Report   ReportCmd   `cmd:"" help:"Write a self-contained report.html: measured vs model, fitted parameters, unobservable values and the verdict."`
	Repeat   RepeatCmd   `cmd:"" help:"Derive a tolerance file from two or more recordings of the same plan (pre-registration rule PD-05) and write it."`
}

// SimulateCmd is `sil fan-analyze simulate`.
type SimulateCmd struct {
	Fan      string  `arg:"" name:"fan.toml" help:"Fan file (schema 2 with a [tach] table)."`
	Seed     *uint64 `required:"" name:"seed" help:"Noise seed of the simulated tach, 0 to 9007199254740991; the same fan, seed and plan write the same bytes."`
	Plan     string  `name:"plan" default:"default" help:"Measurement plan: default, holdout, or the path of a plan .toml file."`
	SampleMS int     `name:"sample-ms" default:"100" help:"Sample period in ms of device time: a multiple of 10 from 10 to 10000."`
	DutyBits int     `name:"duty-bits" default:"0" help:"Quantise the commanded duty like a PWM of this many bits (0 = exact; 11 is the Rev 4.0 ledc at 25 kHz)."`
	Out      string  `required:"" name:"out" help:"Recording file to write. It is refused (input_write_refused) when it is the fan file or the --plan file."`
}

// maxSimSeed is the largest seed a JSON number carries exactly (2^53-1), as for `sil up --seed`.
const maxSimSeed uint64 = 1<<53 - 1

// simPort is the port number the simulated board's plant is keyed on.
const simPort = 1

// Run implements `sil fan-analyze simulate`. Nothing is written before every input is checked.
func (c *SimulateCmd) Run(env *runEnv) error {
	if *c.Seed > maxSimSeed {
		return apperr.Failed("invalid_argument", "--seed must be an integer from 0 to 9007199254740991", map[string]any{"seed": *c.Seed})
	}
	inputs := []outInput{{"fan", c.Fan}}
	if measure.IsPlanFile(c.Plan) { // ResolvePlan reads only a file path; a built-in or unknown name is not a file
		inputs = append(inputs, outInput{"plan", c.Plan})
	}
	if err := checkOutNotInput(c.Out, inputs...); err != nil {
		return err
	}
	params, _, err := fanlib.LoadFile(c.Fan)
	if err != nil {
		return fanFileError(c.Fan, err)
	}
	period := time.Duration(c.SampleMS) * time.Millisecond
	plan, err := measure.ResolvePlan(c.Plan, period)
	if err != nil {
		return planError(err)
	}
	board, err := measure.NewFakeBoard(params, simPort, *c.Seed, period)
	if err != nil {
		return apperr.Failed("invalid_argument", err.Error(), map[string]any{"fan": c.Fan})
	}
	if err := board.SetDutyBits(c.DutyBits); err != nil {
		return apperr.Failed("invalid_argument", "--duty-bits must be 0 (exact) or 8 to 16", map[string]any{"duty_bits": c.DutyBits})
	}
	var buf bytes.Buffer
	sum, err := measure.Run(env.context, board, plan, toolVersion(), &buf)
	if err != nil {
		var pe *measure.PlanError
		if errors.As(err, &pe) {
			return planError(err)
		}
		return apperr.Infra("internal", "measurement failed: "+err.Error(), nil)
	}
	if err := writeFileAtomic(c.Out, buf.Bytes()); err != nil {
		return apperr.Infra("output_write_failed", fmt.Sprintf("cannot write %s: %v", c.Out, err), map[string]any{"out": c.Out})
	}
	sha := sha256.Sum256(buf.Bytes())
	secs := sum.Duration.Seconds()
	env.result = map[string]any{
		"out": c.Out, "recording_sha256": hex.EncodeToString(sha[:]), "plan": plan.Name,
		"segments": sum.Segments, "samples": sum.Samples, "duration_s": secs,
		"seed": *c.Seed, "sample_ms": int(period / time.Millisecond), "port": simPort, "duty_bits": c.DutyBits,
	}
	fmt.Fprintf(env.stderr, "simulate: wrote %s (%s plan, %d segments, %d samples, %g s, seed %d)\n",
		c.Out, plan.Name, sum.Segments, sum.Samples, secs, *c.Seed)
	return nil
}

// VerifyCmd is `sil fan-analyze verify`.
type VerifyCmd struct {
	Fan       string `arg:"" name:"fan.toml" help:"Fan file (schema 2 with a [tach] table)."`
	Recording string `arg:"" name:"recording" help:"Recording (NDJSON) to judge the fan against."`
	Tolerance string `name:"tolerance" help:"A pre-registered tolerance file (TOML, schema 1) to judge against; default the provisional built-in tolerance."`
}

// Run implements `sil fan-analyze verify`. A failing verdict is still the result: it is printed on stdout
// with code tolerance_exceeded and the exit is 1 (see resultError). A recording with no segment verify can
// score is recording_invalid (exit 2, detail file = the recording): the recording is at fault. A fan
// without a [tach] table is invalid_argument (exit 1, detail fan). Any other Verify error is internal.
func (c *VerifyCmd) Run(env *runEnv) error {
	params, fanBytes, err := fanlib.LoadFile(c.Fan)
	if err != nil {
		return fanFileError(c.Fan, err)
	}
	rec, err := recording.ReadFile(c.Recording)
	if err != nil {
		return recordingError(c.Recording, err)
	}
	tol := compare.DefaultTolerance
	if c.Tolerance != "" {
		if tol, err = compare.LoadTolerance(c.Tolerance); err != nil {
			return toleranceError(c.Tolerance, err)
		}
	}
	fanSum := sha256.Sum256(fanBytes)
	verdict, err := compare.Verify(rec, params, hex.EncodeToString(fanSum[:]), tol)
	switch {
	case err == nil:
	case errors.Is(err, compare.ErrNothingToScore):
		return recordingError(c.Recording, &recording.Error{File: c.Recording, Msg: err.Error()})
	case errors.Is(err, compare.ErrNoTach):
		return apperr.Failed("invalid_argument", err.Error(), map[string]any{"fan": c.Fan})
	default:
		return apperr.Infra("internal", "verify failed: "+err.Error(), nil)
	}
	env.result = verdict
	if !verdict.Holdout {
		fmt.Fprintln(env.stderr, "verify: in-sample: the fan was fitted from this recording, this is not a hold-out verdict")
	}
	fmt.Fprintln(env.stderr, verdictLine(verdict))
	if !verdict.Pass {
		failed := 0
		for _, m := range verdict.Metrics {
			if !m.Pass {
				failed++
			}
		}
		return &resultError{apperr.Failed("tolerance_exceeded",
			fmt.Sprintf("%d of %d metrics exceed their limit", failed, len(verdict.Metrics)), nil)}
	}
	return nil
}

// verdictLine is the one human summary line of a verdict: PASS or FAIL, each failing metric with its value
// and limit, and the tolerance it was judged against.
func verdictLine(v compare.Verdict) string {
	var b strings.Builder
	if v.Pass {
		b.WriteString("verify: PASS")
	} else {
		b.WriteString("verify: FAIL")
		for _, m := range v.Metrics {
			if !m.Pass {
				fmt.Fprintf(&b, " %s", m)
			}
		}
	}
	fmt.Fprintf(&b, " (tolerance %s", v.Tolerance.Source)
	if v.Tolerance.SHA256 != nil {
		fmt.Fprintf(&b, " sha256 %s", *v.Tolerance.SHA256)
	}
	if v.Tolerance.Provisional {
		b.WriteString(", provisional")
	} else {
		b.WriteString(", not provisional")
	}
	b.WriteString(")")
	return b.String()
}

// toleranceError maps a tolerance file problem to its CLI error: a located *compare.ToleranceError is
// tolerance_invalid (a human-edited file, exit 1, file:line:col in the message), a read error is
// invalid_argument.
func toleranceError(path string, err error) error {
	var te *compare.ToleranceError
	if errors.As(err, &te) {
		detail := map[string]any{"file": te.File}
		if te.Line > 0 {
			detail["line"] = te.Line
		}
		if te.Col > 0 {
			detail["col"] = te.Col
		}
		return apperr.Failed("tolerance_invalid", te.Error(), detail)
	}
	return apperr.Failed("invalid_argument", err.Error(), map[string]any{"file": path})
}

// recordingError maps a recording problem to its CLI error: a located *recording.Error is
// recording_invalid (file:line in the message), anything else (missing, unreadable) is
// recording_unreadable. Both are exit 2: a recording is a machine-written file.
func recordingError(path string, err error) error {
	var re *recording.Error
	if errors.As(err, &re) {
		return apperr.Infra("recording_invalid", re.Error(), map[string]any{"file": re.File, "line": re.Line})
	}
	return apperr.Infra("recording_unreadable", "cannot read recording: "+err.Error(), map[string]any{"file": path})
}

// toolVersion is the tool string of a recording header: "sil " and the module version of the binary
// ("(devel)" for a build from a checkout).
func toolVersion() string {
	v := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		v = bi.Main.Version
	}
	if v == "" {
		v = "(devel)"
	}
	return "sil " + v
}

// fanFileError maps a fan file problem to its CLI error: a located *fanlib.Error is fan_toml_invalid
// (user-fixable, file:line:col in the message), anything else (unreadable, not a regular file) is
// invalid_argument.
func fanFileError(path string, err error) error {
	var fe *fanlib.Error
	if errors.As(err, &fe) {
		return apperr.Failed("fan_toml_invalid", fe.Error(), map[string]any{
			"file": fe.File, "line": fe.Line, "col": fe.Col, "key": fe.Key})
	}
	return apperr.Failed("invalid_argument", "cannot read fan file: "+err.Error(), map[string]any{"file": path})
}

// writeFileAtomic writes data to path through a temp file in the same directory and a rename, so a
// failure never leaves a half-written file at path. An existing directory at path is refused.
func writeFileAtomic(path string, data []byte) error {
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		return fmt.Errorf("%s is a directory", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sil-write-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// planError maps a *measure.PlanError (found with errors.As, so a wrapped one counts) to plan_invalid, a
// human-chosen input and so exit 1. The detail holds file, line, segment and flag for each field that is
// set. Any other error is returned unchanged.
func planError(err error) error {
	var pe *measure.PlanError
	if !errors.As(err, &pe) {
		return err
	}
	detail := map[string]any{}
	if pe.File != "" {
		detail["file"] = pe.File
	}
	if pe.Line > 0 {
		detail["line"] = pe.Line
	}
	if pe.Col > 0 {
		detail["col"] = pe.Col
	}
	if pe.Segment > 0 {
		detail["segment"] = pe.Segment
	}
	if pe.Flag != "" {
		detail["flag"] = pe.Flag
	}
	if len(detail) == 0 {
		detail = nil
	}
	return apperr.Failed("plan_invalid", pe.Error(), detail)
}
