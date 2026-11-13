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
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// FanAnalyzeCmd is `sil fan-analyze`: the offline analysis verbs. None of them connects to an instance,
// a run directory or a socket.
type FanAnalyzeCmd struct {
	Simulate SimulateCmd `cmd:"" help:"Measure a fan file on the simulated board with a plan and write the recording (NDJSON)."`
}

// SimulateCmd is `sil fan-analyze simulate`.
type SimulateCmd struct {
	Fan      string  `arg:"" name:"fan.toml" help:"Fan file (schema 2 with a [tach] table)."`
	Seed     *uint64 `required:"" name:"seed" help:"Noise seed of the simulated tach, 0 to 9007199254740991; the same fan, seed and plan write the same bytes."`
	Plan     string  `name:"plan" default:"default" help:"Measurement plan (built in: default)."`
	SampleMS int     `name:"sample-ms" default:"100" help:"Sample period in ms of device time: a multiple of 10 from 10 to 10000."`
	Out      string  `required:"" name:"out" help:"Recording file to write."`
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
		"seed": *c.Seed, "sample_ms": int(period / time.Millisecond), "port": simPort,
	}
	fmt.Fprintf(env.stderr, "simulate: wrote %s (%s plan, %d segments, %d samples, %g s, seed %d)\n",
		c.Out, plan.Name, sum.Segments, sum.Samples, secs, *c.Seed)
	return nil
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
