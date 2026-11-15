package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

// RunCmd is `sil fan-analyze run`: the measuring side of the chain. It dials a board that runs the measuring
// firmware (analyze/firmware) over the Noise native API, drives the plan through measure.Run on a NativeBoard
// behind the same Board seam as the fake board of `simulate`, and writes the recording the other verbs read.
type RunCmd struct {
	Device   string `required:"" name:"device" help:"Address of the board, HOST:PORT (the native API port, usually 6053)."`
	Port     int    `name:"port" default:"1" help:"Fan port to measure, 1 to 4."`
	Plan     string `name:"plan" default:"default" help:"Measurement plan: default, holdout, or the path of a plan .toml file."`
	SampleMS int    `name:"sample-ms" default:"50" help:"Sample period in ms of device time: a multiple of 10 from 10 to 1000."`
	Batch    int    `name:"batch" default:"10" help:"Sample records the board publishes at once, 1 to 10 (at most 2000 ms of samples per publish)."`
	BoardID  string `name:"board-id" default:"wifi-fancontroller-rev4.0b" help:"Board id for the recording header: lower-case letters, digits, dots and dashes ending in -revN.N, for example wifi-fancontroller-rev4.0b."`
	KeyFile  string `name:"key-file" help:"File with the API key of the board, one base64 line. Preferred; else the environment variable SIL_BENCH_KEY."`
	Key      string `name:"key" help:"API key of the board, base64. It is visible in the process list: prefer --key-file or SIL_BENCH_KEY."`
	Out      string `required:"" name:"out" help:"Recording file to write. It is refused (input_write_refused) when it is the --plan file or the key file."`
}

// boardIDRE is the board id of a recording header: a product name, then -rev and the revision.
var boardIDRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*-rev[0-9]+\.[0-9]+[a-z]?$`)

// benchKeyEnv names the environment variable that holds the board key when no key file is given.
const benchKeyEnv = "SIL_BENCH_KEY"

// maxKeyFileBytes caps the key file: a key is one base64 line of 44 characters.
const maxKeyFileBytes = 1024

// runMeterOptions and runAbortBudget are what the run dials and aborts with; the zero values take the defaults
// (a 5 s stale timeout, a 2 s abort budget). Tests set them to short values.
var (
	runMeterOptions = measure.MeterOptions{}
	runAbortBudget  time.Duration
)

// invalidSuffix is appended to --out for a recording that is not a measurement (D-15).
const invalidSuffix = ".invalid"

// runDay is the UTC day of a run, YYYY-MM-DD, the date of the recording header (day only, as the other
// artifacts of the chain). A variable so a test can fix it.
var runDay = func(clk clock.Clock) string { return clk.Deadline(0).UTC().Format(time.DateOnly) }

// Run implements `sil fan-analyze run`. Nothing is written at --out unless the whole plan was measured.
func (c *RunCmd) Run(env *runEnv) error {
	if c.Key != "" {
		fmt.Fprintln(env.stderr, "run: warning: --key puts the key in the process list; prefer --key-file or the environment variable "+benchKeyEnv)
	}
	if c.Port < 1 || c.Port > 4 {
		return apperr.Failed("invalid_argument", "--port must be 1 to 4", map[string]any{"port": c.Port})
	}
	if !boardIDRE.MatchString(c.BoardID) {
		return apperr.Failed("invalid_argument",
			"--board-id must be lower-case letters, digits, dots and dashes ending in -revN.N, for example wifi-fancontroller-rev4.0b",
			map[string]any{"board_id": c.BoardID})
	}
	key, err := c.loadKey()
	if err != nil {
		return err
	}
	inputs := []outInput{{"key", c.KeyFile}}
	if measure.IsPlanFile(c.Plan) {
		inputs = append(inputs, outInput{"plan", c.Plan})
	}
	if err := checkOutNotInput(c.Out, inputs...); err != nil {
		return err
	}
	if err := checkOutNotInput(c.Out+invalidSuffix, inputs...); err != nil {
		return err
	}
	period := time.Duration(c.SampleMS) * time.Millisecond
	plan, err := measure.ResolvePlan(c.Plan, period)
	if err != nil {
		return planError(err)
	}
	if _, err := meterline.FormatC(c.SampleMS, c.Batch); err != nil {
		detail := map[string]any{"batch": c.Batch}
		if c.SampleMS > 1000 {
			detail = map[string]any{"sample_ms": c.SampleMS}
		}
		return apperr.Failed("invalid_argument", fmt.Sprintf(
			"--sample-ms %d --batch %d: the board takes a sample period of 10 to 1000 ms, 1 to 10 records per publish and at most 2000 ms of samples per publish",
			c.SampleMS, c.Batch), detail)
	}
	if err := measure.CheckLookahead(plan, c.SampleMS, c.Batch); err != nil {
		var pe *measure.PlanError
		if errors.As(err, &pe) && measure.IsPlanFile(c.Plan) {
			pe.File = c.Plan
			pe.Msg = fmt.Sprintf("segment %d: %s", pe.Segment, pe.Msg)
		}
		return planError(err)
	}

	clk := clock.NewReal()
	meter, err := measure.DialMeter(env.context, c.Device, key, clk, runMeterOptions)
	if err != nil {
		return c.failure(env, err, nil, nil, "")
	}
	defer meter.Close() // idempotent; the board's own cleanup below closes it first once the board is configured
	board, err := measure.NewNativeBoard(env.context, meter, measure.NativeOptions{
		Port: c.Port, Board: c.BoardID, Date: runDay(clk), SampleMS: c.SampleMS, Batch: c.Batch, AbortBudget: runAbortBudget,
	})
	if err != nil {
		return c.failure(env, err, meter, nil, "")
	}
	// From here on every way out of Run, a finished plan included, commands 100 % on all ports before the
	// client disconnects (D-18). The context of the run may be the very reason for leaving, so Abort works on a
	// context of its own; when the board does not acknowledge, its disconnect fail-safe is the second layer.
	defer func() {
		if err := board.Abort("run ended"); err != nil {
			fmt.Fprintln(env.stderr, "run: the board did not acknowledge 100 %; its disconnect fail-safe applies ("+scrubDevice(err.Error(), c.Device)+")")
		}
		board.Close()
	}()
	var buf bytes.Buffer
	sum, err := measure.Run(env.context, board, plan, toolVersion(), &buf)
	if err != nil {
		return c.failure(env, err, meter, board, c.keepInvalid(env, buf.Bytes(), sum.Segments))
	}
	if err := writeFileAtomic(c.Out, buf.Bytes()); err != nil {
		return apperr.Infra("output_write_failed", fmt.Sprintf("cannot write %s: %v", c.Out, err), map[string]any{"out": c.Out})
	}
	sha := sha256.Sum256(buf.Bytes())
	secs := sum.Duration.Seconds()
	info, binfo := meter.Info(), board.Info()
	holes := board.Stats().Holes
	env.result = map[string]any{
		"out": c.Out, "recording_sha256": hex.EncodeToString(sha[:]), "plan": plan.Name,
		"segments": sum.Segments, "samples": sum.Samples, "holes": holes, "duration_s": secs,
		"sample_ms": c.SampleMS, "batch": c.Batch, "port": c.Port, "board": binfo.Board, "esphome": binfo.ESPHome, "fw": info.FW,
	}
	fmt.Fprintf(env.stderr, "run: wrote %s (%s plan, %d segments, %d samples, %d holes, port %d)\n",
		c.Out, plan.Name, sum.Segments, sum.Samples, holes, c.Port)
	return nil
}

// scrubDevice removes the address of the board from a message.
func scrubDevice(msg, device string) string { return measure.RedactDevice(msg, device) }

// keepInvalid writes what a failed run recorded to <out>.invalid, atomically, and returns its path; "" when
// the run recorded no segment or the file could not be written (the failure of the run is what is reported
// either way). The file is a recording of the format, so it can be inspected with the same tools, but it is
// never mistaken for a measurement: --out is not written (D-15).
func (c *RunCmd) keepInvalid(env *runEnv, data []byte, segments int) string {
	if segments == 0 || len(data) == 0 {
		return ""
	}
	path := c.Out + invalidSuffix
	if err := writeFileAtomic(path, data); err != nil {
		fmt.Fprintf(env.stderr, "run: cannot keep the partial recording at %s: %v\n", path, err)
		return ""
	}
	return path
}

// loadKey reads the board key: --key-file, else the environment variable, else --key. The key is base64 of
// 32 bytes; no error carries it.
func (c *RunCmd) loadKey() ([]byte, error) {
	var text string
	var detail map[string]any
	switch {
	case c.KeyFile != "":
		detail = map[string]any{"key_file": c.KeyFile}
		b, err := readKeyFile(c.KeyFile)
		if err != nil {
			return nil, apperr.Failed("invalid_argument", "cannot read the key file: "+err.Error(), map[string]any{"key_file": c.KeyFile})
		}
		text = string(b)
	case os.Getenv(benchKeyEnv) != "":
		text = os.Getenv(benchKeyEnv)
	case c.Key != "":
		text = c.Key
	default:
		return nil, apperr.Failed("invalid_argument",
			"no board key: give --key-file PATH or set "+benchKeyEnv+" (--key KEY also works but shows the key in the process list)", nil)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(key) != 32 {
		return nil, apperr.Failed("invalid_argument", "the board key must be the base64 of 32 bytes", detail)
	}
	return key, nil
}

// readKeyFile reads a regular file of at most maxKeyFileBytes.
func readKeyFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	switch {
	case err != nil:
		return nil, err
	case !fi.Mode().IsRegular():
		return nil, errors.New("not a regular file")
	case fi.Size() > maxKeyFileBytes:
		return nil, fmt.Errorf("larger than %d bytes", maxKeyFileBytes)
	}
	return io.ReadAll(io.LimitReader(f, maxKeyFileBytes))
}

// failure maps what went wrong on the way to a recording to its registered code. A MeterError keeps its
// code (one literal call per code, so the registry check sees each); everything is scrubbed of the address
// of the board.
//
// invalidOut is the path of the partial recording kept for the failure ("" when none); it goes into the detail
// of every failure that has one.
func (c *RunCmd) failure(env *runEnv, err error, meter *measure.Meter, board *measure.NativeBoard, invalidOut string) error {
	scrub := func(s string) string { return measure.RedactDevice(s, c.Device) }
	var me *measure.MeterError
	if errors.As(err, &me) {
		detail := map[string]any{}
		for k, v := range me.Detail {
			detail[k] = v
		}
		if invalidOut != "" {
			detail["invalid_out"] = invalidOut
		}
		if len(detail) == 0 {
			detail = nil
		}
		switch me.Code {
		case measure.CodeBoardUnreachable:
			return apperr.Infra("board_unreachable", scrub(me.Msg), detail)
		case measure.CodeBoardFirmwareMismatch:
			return apperr.Failed("board_firmware_mismatch", scrub(me.Msg), detail)
		case measure.CodeMeasurementInvalid:
			return apperr.Failed("measurement_invalid", scrub(me.Msg), detail)
		case measure.CodePlaintextAPI:
			return apperr.Infra("plaintext_api", scrub(me.Msg), detail)
		case measure.CodeHandshakeRejected:
			return apperr.Infra("handshake_rejected", scrub(me.Msg), detail)
		}
	}
	if errors.Is(err, context.Canceled) && env.context.Err() != nil {
		detail := map[string]any{"reason": "interrupted"}
		msg := "the run was interrupted"
		if board != nil && board.Current() >= 0 {
			detail["segment"] = board.Current()
			msg = fmt.Sprintf("the run was interrupted during segment %d", board.Current())
		}
		msg += "; " + c.Out + " was not written"
		if invalidOut != "" {
			detail["invalid_out"] = invalidOut
			msg += ", the partial recording is kept as " + invalidOut
		}
		return apperr.Failed("measurement_invalid", msg+"; the board is commanded to 100 % before this client leaves", detail)
	}
	var pe *measure.PlanError
	if errors.As(err, &pe) {
		return planError(err)
	}
	var detail map[string]any
	if invalidOut != "" {
		detail = map[string]any{"invalid_out": invalidOut}
	}
	return apperr.Infra("internal", "measurement failed: "+scrub(err.Error()), detail)
}
