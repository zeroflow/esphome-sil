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
	"strconv"
	"strings"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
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
	Out      string `required:"" name:"out" help:"Recording file to write, only for a complete recording that passes the gap rule. A failed or lossy run keeps what it recorded in OUT.invalid. Refused (input_write_refused) when OUT is the --plan file or the key file."`

	Base               string        `name:"base" help:"Fan file the preflight compares the chosen port to: the port must read within --preflight-tolerance of its max rpm at 100 %. It is an input, so --out may not be this file. Without it the band is --preflight-min-rpm to --preflight-max-rpm."`
	PreflightTolerance float64       `name:"preflight-tolerance" default:"0.30" help:"Preflight with --base: the allowed distance from the base fan's max rpm, as a fraction (0.30 is +/- 30 %)."`
	PreflightMinRPM    float64       `name:"preflight-min-rpm" default:"300" help:"Preflight without --base: the lowest plausible rpm at 100 %."`
	PreflightMaxRPM    float64       `name:"preflight-max-rpm" default:"5000" help:"Preflight without --base: the highest plausible rpm at 100 %."`
	PreflightWindow    time.Duration `name:"preflight-window" default:"3s" help:"Preflight: the reading that is judged, taken once the speed has settled."`
	PreflightSettle    time.Duration `name:"preflight-settle" default:"2s" help:"Preflight: the least time at 100 % before the speed may count as settled. It is polled after that until two consecutive 1 s readings agree, so a fan at speed is not kept waiting and a stopped one (about 16 s to full speed for the ARCTIC P12 Pro PST LN) is."`
	PreflightSettleMax time.Duration `name:"preflight-settle-max" default:"30s" help:"Preflight: how long to wait for the speed to settle; after that the run is refused (measurement_invalid) with the readings."`

	GapMaxFraction   float64       `name:"gap-max-fraction" default:"0.02" help:"Gap rule: the largest share of the expected samples that may be missing (0.02 is 2 %). Over it the run is measurement_invalid."`
	GapMaxHole       time.Duration `name:"gap-max-hole" default:"1s" help:"Gap rule: the longest single hole (missing samples x sample period)."`
	GapTransientStep float64       `name:"gap-transient-step" default:"0.05" help:"Gap rule: a hole within 2 s after a plan duty change of at least this much is measurement_invalid; smaller changes (1 % stairs) are exempt."`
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
	inputs := []outInput{{"key", c.KeyFile}, {"base", c.Base}}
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
	if err := c.checkGapFlags(); err != nil {
		return err
	}
	pre, err := c.preflightOptions()
	if err != nil {
		return err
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
	// client disconnects (D-18); the board then idles at 0 % (its disconnect fail-safe). The context of the run may be the very reason for leaving, so Abort works on a
	// context of its own; when the board does not acknowledge, its disconnect fail-safe is the second layer.
	defer func() {
		if err := board.Abort("run ended"); err != nil {
			fmt.Fprintln(env.stderr, "run: the board did not acknowledge 100 %; its disconnect fail-safe applies once no other client is left ("+scrubDevice(err.Error(), c.Device)+")")
		}
		board.Close()
	}()
	pf, err := measure.Preflight(env.context, board, pre)
	if err != nil {
		return c.failure(env, err, meter, board, "")
	}
	if !pf.Pass {
		return preflightRefused(pf, c.Port)
	}
	var buf bytes.Buffer
	sum, err := measure.Run(env.context, board, plan, toolVersion(), &buf)
	if err != nil {
		return c.failure(env, err, meter, board, c.keepInvalid(env, buf.Bytes(), sum.Segments))
	}
	// The complete recording is read back and judged before it may become --out (D-15): a lossy or
	// contaminated one is evidence of a failed run, kept as <out>.invalid and refused.
	rec, err := recording.Read(bytes.NewReader(buf.Bytes()), c.Out)
	if err != nil {
		return c.failure(env, fmt.Errorf("the run's own recording does not read back: %w", err), meter, board, c.keepInvalid(env, buf.Bytes(), sum.Segments))
	}
	stats := board.Stats()
	gaps := measure.SummariseGaps(rec)
	gapInfo := map[string]any{"holes": gaps.Holes, "missing": gaps.Missing, "fraction": gaps.Fraction, "longest_s": gaps.LongestS}
	if viol := measure.CheckGaps(rec, stats, c.Port, c.gapLimits()); len(viol) > 0 {
		return c.invalidRecording(env, buf.Bytes(), sum.Segments, viol, gapInfo)
	}
	if err := writeFileAtomic(c.Out, buf.Bytes()); err != nil {
		return apperr.Infra("output_write_failed", fmt.Sprintf("cannot write %s: %v", c.Out, err), map[string]any{"out": c.Out})
	}
	sha := sha256.Sum256(buf.Bytes())
	secs := sum.Duration.Seconds()
	info, binfo := meter.Info(), board.Info()
	holes := stats.Holes
	var crossCheck any
	var crossReason any
	if meter.HasStock(c.Port) {
		crossCheck = crossCheckResult(measure.CrossCheck(rec, stats, c.Port, measure.CrossCheckPPR))
	} else {
		crossReason = "no_stock_channel"
	}
	env.result = map[string]any{
		"out": c.Out, "recording_sha256": hex.EncodeToString(sha[:]), "plan": plan.Name,
		"segments": sum.Segments, "samples": sum.Samples, "holes": holes, "duration_s": secs,
		"sample_ms": c.SampleMS, "batch": c.Batch, "port": c.Port, "board": binfo.Board, "esphome": binfo.ESPHome, "fw": info.FW,
		"preflight": preflightInfo(pf), "gaps": gapInfo, "cross_check": crossCheck, "cross_check_reason": crossReason,
	}
	fmt.Fprintf(env.stderr, "run: wrote %s (%s plan, %d segments, %d samples, %d holes, port %d)\n",
		c.Out, plan.Name, sum.Segments, sum.Samples, holes, c.Port)
	return nil
}

// preflightOptions checks the preflight flags and loads the --base fan for its max rpm. An unreadable --base is
// invalid_argument, one the strict loader refuses is fan_toml_invalid; --base is an input of the out guard.
func (c *RunCmd) preflightOptions() (measure.PreflightOptions, error) {
	o := measure.PreflightOptions{Port: c.Port, Tolerance: c.PreflightTolerance, MinRPM: c.PreflightMinRPM, MaxRPM: c.PreflightMaxRPM,
		Settle: c.PreflightSettle, SettleMax: c.PreflightSettleMax, Window: c.PreflightWindow}
	switch {
	case !(c.PreflightTolerance > 0 && c.PreflightTolerance < 1):
		return o, apperr.Failed("invalid_argument", "--preflight-tolerance must be above 0 and below 1 (0.30 is +/- 30 %)", map[string]any{"preflight_tolerance": c.PreflightTolerance})
	case !(c.PreflightMinRPM > 0) || !(c.PreflightMaxRPM > c.PreflightMinRPM):
		return o, apperr.Failed("invalid_argument", "--preflight-min-rpm must be above 0 and below --preflight-max-rpm",
			map[string]any{"preflight_min_rpm": c.PreflightMinRPM, "preflight_max_rpm": c.PreflightMaxRPM})
	case c.PreflightWindow < time.Second || c.PreflightWindow > time.Minute:
		return o, apperr.Failed("invalid_argument", "--preflight-window must be from 1s to 1m", map[string]any{"preflight_window": c.PreflightWindow.String()})
	case c.PreflightSettle < 2*time.Second || c.PreflightSettleMax < c.PreflightSettle || c.PreflightSettleMax > 5*time.Minute:
		return o, apperr.Failed("invalid_argument", "--preflight-settle must be at least 2s, and --preflight-settle-max from there to 5m",
			map[string]any{"preflight_settle": c.PreflightSettle.String(), "preflight_settle_max": c.PreflightSettleMax.String()})
	}
	if c.Base != "" {
		bp, _, err := fanlib.LoadFile(c.Base)
		if err != nil {
			return o, fanFileError(c.Base, err)
		}
		if !(bp.MaxRPM > 0) {
			return o, apperr.Failed("invalid_argument", "the --base fan has no max rpm to compare the port with", map[string]any{"file": c.Base})
		}
		o.BaseMaxRPM = bp.MaxRPM
	}
	return o, nil
}

// preflightInfo is the JSON form of a preflight result: the port, the rpm read, the band, and what each other
// port counted (keyed by port number).
func preflightInfo(pf measure.PreflightResult) map[string]any {
	others := map[string]int64{}
	for i, n := range pf.Others {
		if i != pf.Port-1 {
			others[strconv.Itoa(i+1)] = n
		}
	}
	return map[string]any{"port": pf.Port, "rpm": pf.RPM, "band": []float64{pf.Band[0], pf.Band[1]}, "others": others,
		"settled": pf.Settled, "settle_s": pf.SettleS}
}

// preflightRefused is the measurement_invalid of a port that does not look right at 100 %. Nothing is written:
// there is no recording yet.
func preflightRefused(pf measure.PreflightResult, port int) error {
	info := preflightInfo(pf)
	info["reason"] = pf.Why
	readings := pf.Readings
	if len(readings) > 60 {
		readings = readings[len(readings)-60:]
	}
	info["readings"] = readings
	return apperr.Failed("measurement_invalid", "preflight refused port "+strconv.Itoa(port)+": "+pf.Msg+"; nothing was written", map[string]any{"preflight": info})
}

// checkGapFlags refuses limits of the gap rule that cannot mean anything.
func (c *RunCmd) checkGapFlags() error {
	switch {
	case !(c.GapMaxFraction >= 0 && c.GapMaxFraction < 1):
		return apperr.Failed("invalid_argument", "--gap-max-fraction must be from 0 up to (not including) 1", map[string]any{"gap_max_fraction": c.GapMaxFraction})
	case c.GapMaxHole < 0:
		return apperr.Failed("invalid_argument", "--gap-max-hole must not be negative", map[string]any{"gap_max_hole": c.GapMaxHole.String()})
	case !(c.GapTransientStep >= 0 && c.GapTransientStep <= 1):
		return apperr.Failed("invalid_argument", "--gap-transient-step must be from 0 to 1", map[string]any{"gap_transient_step": c.GapTransientStep})
	}
	return nil
}

// gapLimits are the limits of the flags.
func (c *RunCmd) gapLimits() measure.GapLimits {
	l := measure.DefaultGapLimits
	l.MaxFraction, l.MaxHole, l.TransientStep = c.GapMaxFraction, c.GapMaxHole, c.GapTransientStep
	return l
}

// maxViolationsListed bounds the violations in an error detail; the total is always given.
const maxViolationsListed = 20

// invalidRecording keeps a complete recording that broke the gap rule as <out>.invalid and refuses it with the
// violations listed (measurement_invalid). --out is not written.
func (c *RunCmd) invalidRecording(env *runEnv, data []byte, segments int, viol []measure.GapViolation, gapInfo map[string]any) error {
	listed := viol
	if len(listed) > maxViolationsListed {
		listed = listed[:maxViolationsListed]
	}
	items := make([]map[string]any, 0, len(listed))
	for _, v := range listed {
		items = append(items, map[string]any{"rule": v.Rule, "message": v.Msg, "segment": v.Seg, "from_us": v.FromUS, "to_us": v.ToUS})
	}
	detail := map[string]any{"violations": items, "violation_count": len(viol), "gaps": gapInfo}
	msg := fmt.Sprintf("the recording is not a measurement: %s", viol[0].Msg)
	if len(viol) > 1 {
		msg += fmt.Sprintf(" (and %d more)", len(viol)-1)
	}
	if path := c.keepInvalid(env, data, segments); path != "" {
		detail["invalid_out"] = path
		msg += "; kept as " + path + ", " + c.Out + " was not written"
	} else {
		msg += "; " + c.Out + " was not written"
	}
	return apperr.Failed("measurement_invalid", msg, detail)
}

// crossCheckResult is the JSON form of the cross-check entries.
func crossCheckResult(entries []measure.CrossCheckEntry) []map[string]any {
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		out = append(out, map[string]any{"seg": e.Seg, "readings": e.Readings, "stock_rpm": e.StockRPM, "count_rpm": e.CountRPM, "diff_pct": e.DiffPct})
	}
	return out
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
