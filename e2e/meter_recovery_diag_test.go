//go:build sil_e2e

package e2e

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
	"github.com/zeroflow/esphome-sil/internal/replay"
)

// Diagnostic tests of the host leg of ANLZ-07 (plan 07-15). Both are opt-in and judge nothing: they log the
// residual table of a host recording against the true fan replayed noise-free through the recording's own
// script, so a miss of TestMeterRecovery can be placed on the count path, the timing or the fit. 07-16 reruns
// them after its fix.

// diagRecordingEnv names a recording file for TestMeterRecordingDiagnosis; diagFanEnv optionally the truth fan
// (default: the shipped Arctic); diagEnv=1 switches TestMeterCountPathProbe on and diagSampleMSEnv asks it for a
// sample period other than the run default.
const (
	diagRecordingEnv = "SIL_E2E_DIAG_RECORDING"
	diagFanEnv       = "SIL_E2E_DIAG_FAN"
	diagEnv          = "SIL_E2E_DIAG"
	diagSampleMSEnv  = "SIL_E2E_DIAG_SAMPLE_MS"
)

// TestMeterRecordingDiagnosis logs the residual table of the recording named by SIL_E2E_DIAG_RECORDING.
func TestMeterRecordingDiagnosis(t *testing.T) {
	path := os.Getenv(diagRecordingEnv)
	if path == "" {
		t.Skipf("opt-in: set %s to a host recording (for example the one SIL_E2E_KEEP_DIR kept)", diagRecordingEnv)
	}
	rec, err := recording.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	diagTable(t, rec, diagTruth(t))
}

// diagTruth loads the truth fan of a diagnostic: SIL_E2E_DIAG_FAN, else the shipped Arctic.
func diagTruth(t *testing.T) model.Params {
	t.Helper()
	fan := os.Getenv(diagFanEnv)
	if fan == "" {
		fan = filepath.Join(repoRoot(t), "fans", "arctic-p12-pwm-pst.toml")
	}
	truth, _, err := fanlib.LoadFile(fan)
	if err != nil {
		t.Fatalf("load the truth fan %s: %v", fan, err)
	}
	return truth
}

// diagProbePlan is the short plan of the count-path probe (125 s): a rest, a start at full duty, a stop and a lead.
const diagProbePlan = `name = "meter-probe"

[[segment]]
role = "rest"
duty = 0.0
dwell_s = 20.0

[[segment]]
role = "start"
duty = 1.0
dwell_s = 25.0

[[segment]]
role = "stop"
duty = 0.0
dwell_s = 60.0

[[segment]]
role = "lead"
duty = 0.5
dwell_s = 20.0
`

// TestMeterCountPathProbe records diagProbePlan through the real `sil fan-analyze run` on meter-host.yaml
// (seed 21, ports 2 to 4 unplugged, the shipped Arctic as base and truth) and logs the residual table of that
// recording. The recording is kept as meter-probe.ndjson under SIL_E2E_KEEP_DIR when that is set. To probe a host
// loop interval, edit loop_interval in meter-host.yaml temporarily and restore it; to probe a sample period set
// SIL_E2E_DIAG_SAMPLE_MS.
func TestMeterCountPathProbe(t *testing.T) {
	if os.Getenv(diagEnv) != "1" {
		t.Skipf("opt-in (about 3 min): set %s=1", diagEnv)
	}
	in := meterUp(t, "e2e-meter-probe", "--seed", fmt.Sprint(meterRecoverySeed))
	truth := diagTruth(t)

	dir := t.TempDir()
	keyFile := filepath.Join(dir, "meter.key")
	if err := os.WriteFile(keyFile, []byte(in.key+"\n"), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	planPath := filepath.Join(dir, "probe-plan.toml")
	if err := os.WriteFile(planPath, []byte(diagProbePlan), 0o600); err != nil {
		t.Fatalf("write plan: %v", err)
	}
	recPath := filepath.Join(dir, "probe.ndjson")
	args := []string{"fan-analyze", "run", "--device", in.addr(), "--key-file", keyFile, "--port", "1", "--plan", planPath,
		"--base", filepath.Join(repoRoot(t), "fans", "arctic-p12-pwm-pst.toml"), "--board-id", meterHostBoardID, "--out", recPath}
	if ms := os.Getenv(diagSampleMSEnv); ms != "" {
		args = append(args, "--sample-ms", ms)
	}
	ctx, cancel := clock.WithTimeout(context.Background(), sysClock, 10*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, silBin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("fan-analyze run: %v\n%s", err, out)
	}
	t.Logf("run result: %s", out)

	if keep := os.Getenv("SIL_E2E_KEEP_DIR"); keep != "" {
		data, err := os.ReadFile(recPath)
		if err != nil {
			t.Fatalf("read the recording back: %v", err)
		}
		dst := filepath.Join(keep, "meter-probe.ndjson")
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			t.Fatalf("keep the recording: %v", err)
		}
		t.Logf("recording kept at %s", dst)
	}
	rec, err := recording.ReadFile(recPath)
	if err != nil {
		t.Fatalf("read the recording: %v", err)
	}
	diagTable(t, rec, truth)
}

// diagTable logs the residual table of rec against truth replayed noise-free (as the fit replays: no noise, the
// fan's ppr) at model.Tick over rec.Script(), from rest at the first command. Rows:
//
//	(a) the lag of the measured counts against the replay, in 10 ms steps, that minimises the SSE of 0.5 s count increments
//	(b) per start from rest: time from the command to the first and third pulse, measured and replayed, both read at the sample grid
//	(c) per coast: pulses from the command to the end of the span and the decay time constant, measured and replayed
//	(d) the pooled variance of the 1 s rate residual over the spans noiseRPM reads, raw and less q^2/3
//	(e) the command spacing minus the plan dwell and each command's offset from the origin modulo 100 ms
//	(f) the end of segment 0: what the fan still does when the plan has run its first rest
func diagTable(t *testing.T, rec *recording.Recording, truth model.Params) {
	t.Helper()
	ppr := truth.Tach.PPR
	if ppr < 1 {
		t.Fatalf("the truth fan has no tach ppr")
	}
	free := truth
	free.Tach = model.TachParams{PPR: ppr}
	origin := rec.Origin()
	tr := replay.Run(free, rec.Script(), replay.Options{Port: rec.Header.Port, Tick: model.Tick, End: rec.End(), CountsOnly: true})
	rep := estimate.FromPulses(tr.Pulses, tr.Tick, origin)
	meas := estimate.FromSamples(rec.Samples)
	spans := rec.Spans()
	us := func(d time.Duration) int64 { return d.Microseconds() }
	rel := func(t int64) float64 { return float64(t-origin) / 1e6 }
	t.Logf("residual table: %s, %d samples, %d cmds, header sample_ms %d, seed %v, board %s; truth ppr %d; replay at %s tick from rest at the first cmd (device t %.3f s)",
		rec.File, len(rec.Samples), len(rec.Cmds), rec.Header.SampleMS, rec.Header.Seed, rec.Header.Board, ppr, tr.Tick, float64(origin)/1e6)

	// (a) lag
	{
		inc := us(500 * time.Millisecond)
		sseAt := func(lag int64) (sse float64, n int) {
			for t0 := meas.T[0]; t0+inc <= meas.T[len(meas.T)-1]; t0 += inc {
				m0, ok0 := meas.At(t0)
				m1, ok1 := meas.At(t0 + inc)
				r0, ok2 := rep.At(t0 - lag)
				r1, ok3 := rep.At(t0 + inc - lag)
				if !ok0 || !ok1 || !ok2 || !ok3 {
					continue
				}
				d := (m1 - m0) - (r1 - r0)
				sse += d * d
				n++
			}
			return sse, n
		}
		best, bestSSE := int64(0), math.Inf(1)
		for lag := int64(-500_000); lag <= 500_000; lag += 10_000 {
			if s, n := sseAt(lag); n > 0 && s < bestSSE {
				best, bestSSE = lag, s
			}
		}
		s0, n0 := sseAt(0)
		t.Logf("(a) lag: best %+d ms (measured counts later than the replay by that much), SSE %.1f pulse^2 against %.1f at lag 0 (%d increments of 0.5 s)", best/1000, bestSSE, s0, n0)
	}

	// Counts of both series on the recording's sample times (NaN outside the replay).
	nanIfNot := func(v float64, ok bool) float64 {
		if !ok {
			return math.NaN()
		}
		return v
	}
	repN := make([]float64, len(meas.T))
	for i, ts := range meas.T {
		v, ok := rep.At(ts)
		repN[i] = nanIfNot(v, ok)
	}
	// firstAt is the time after from at which a series of sample counts first holds at least m more pulses than
	// at the last sample at or before from; it reports false when that does not happen before to.
	firstAt := func(n []float64, from, to int64, m float64) (float64, bool) {
		j := -1
		for i, ts := range meas.T {
			if ts <= from {
				j = i
			}
		}
		if j < 0 || math.IsNaN(n[j]) {
			return 0, false
		}
		for k := j + 1; k < len(meas.T) && meas.T[k] <= to; k++ {
			if !math.IsNaN(n[k]) && n[k] >= n[j]+m {
				return float64(meas.T[k]-from) / 1e3, true
			}
		}
		return 0, false
	}
	pulses := func(c estimate.Counts, from, to int64) (float64, bool) {
		a, ok1 := c.At(from)
		b, ok2 := c.At(to)
		return b - a, ok1 && ok2
	}
	rateOf := func(c estimate.Counts, from, to int64) float64 {
		v, ok := estimate.Rate(c, from, to, ppr)
		return nanIfNot(v, ok)
	}
	ms := func(v float64, ok bool) string {
		if !ok {
			return "none"
		}
		return fmt.Sprintf("%.0f ms", v)
	}

	// (b) starts from rest: the replay at rest for the second before the cmd and turning within the span
	for i, s := range spans {
		if i == 0 || (s.Role != recording.RoleStart && s.Role != recording.RoleSweepUp && s.Role != recording.RoleRampUp) {
			continue
		}
		before, ok := pulses(rep, s.From-us(time.Second), s.From)
		within, ok2 := pulses(rep, s.From, s.To)
		if !ok || !ok2 || before != 0 || within < 1 {
			continue
		}
		mBefore, _ := pulses(meas, s.From-us(time.Second), s.From)
		m1, ok1 := firstAt(meas.N, s.From, s.To, 1)
		m3, ok3 := firstAt(meas.N, s.From, s.To, 3)
		r1, okr1 := firstAt(repN, s.From, s.To, 1)
		r3, okr3 := firstAt(repN, s.From, s.To, 3)
		t.Logf("(b) start seg %d %s duty %.4g at +%.3f s: measured first pulse %s third %s (pulses in the second before: %.0f); replay first %s third %s",
			s.Seg, s.Role, s.CmdDuty, rel(s.From), ms(m1, ok1), ms(m3, ok3), mBefore, ms(r1, okr1), ms(r3, okr3))
	}

	// (c) coasts: a cmd below the stop duty from a fan the replay has running
	decay := func(c estimate.Counts, from, to int64) string {
		var xs, ys []float64
		for _, w := range estimate.Grid(from, to, 500*time.Millisecond, 500*time.Millisecond) {
			r, ok := estimate.Rate(c, w.From, w.To, ppr)
			if !ok || r < 240 {
				break
			}
			xs, ys = append(xs, float64(w.From+w.To)/2e6-float64(from)/1e6), append(ys, math.Log(r))
		}
		if len(xs) < 4 {
			return "no decay (under 4 windows at 240 rpm or more)"
		}
		var sx, sy, sxx, sxy float64
		n := float64(len(xs))
		for i := range xs {
			sx, sy, sxx, sxy = sx+xs[i], sy+ys[i], sxx+xs[i]*xs[i], sxy+xs[i]*ys[i]
		}
		slope := (n*sxy - sx*sy) / (n*sxx - sx*sx)
		return fmt.Sprintf("tau %.2f s over %d windows", -1/slope, len(xs))
	}
	for i, s := range spans {
		if i == 0 || s.CmdDuty >= truth.MinDuty {
			continue
		}
		if r := rateOf(rep, s.From-us(time.Second), s.From); math.IsNaN(r) || r < 100 {
			continue
		}
		mp, ok1 := pulses(meas, s.From, s.To)
		rp, ok2 := pulses(rep, s.From, s.To)
		if !ok1 || !ok2 {
			continue
		}
		t.Logf("(c) coast seg %d %s duty %.4g at +%.3f s, span %.1f s: pulses measured %.0f replay %.0f (diff %+.0f); measured %s; replay %s",
			s.Seg, s.Role, s.CmdDuty, rel(s.From), float64(s.To-s.From)/1e6, mp, rp, mp-rp, decay(meas, s.From, s.To), decay(rep, s.From, s.To))
	}

	// (d) the noise residual over the spans noiseRPM reads
	{
		var ss, dof float64
		used := 0
		for _, s := range spans {
			if time.Duration(s.To-s.From)*time.Microsecond < 14*time.Second {
				continue
			}
			start := s.To - us(8*time.Second)
			if mean, ok := estimate.Rate(meas, start, s.To, ppr); !ok || mean < 100 {
				continue
			}
			grid := estimate.Grid(start, s.To, time.Second, time.Second)
			got, want := estimate.Series(meas, grid, ppr), estimate.Series(rep, grid, ppr)
			var d []float64
			for i := range got {
				if !math.IsNaN(got[i]) && !math.IsNaN(want[i]) {
					d = append(d, got[i]-want[i])
				}
			}
			if len(d) < 2 {
				continue
			}
			var m float64
			for _, x := range d {
				m += x / float64(len(d))
			}
			var sp float64
			for _, x := range d {
				sp += (x - m) * (x - m)
			}
			t.Logf("(d)   span seg %d duty %.4g: %d residuals, sd %.1f rpm, mean %+.1f rpm", s.Seg, s.CmdDuty, len(d), math.Sqrt(sp/float64(len(d)-1)), m)
			ss += sp
			dof += float64(len(d) - 1)
			used++
		}
		if dof > 0 {
			q := 60 / float64(ppr)
			v := ss / dof
			t.Logf("(d) pooled over %d spans (%.0f dof): variance %.1f rpm^2 (sd %.1f), q^2/3 = %.1f, less q^2/3 %.1f (sd %.1f rpm); the plant's own noise is %.0f rpm (variance %.0f)",
				used, dof, v, math.Sqrt(v), q*q/3, v-q*q/3, math.Sqrt(math.Max(v-q*q/3, 0)), truth.Tach.NoiseRPM, truth.Tach.NoiseRPM*truth.Tach.NoiseRPM)
		} else {
			t.Logf("(d) no span of 14 s or more with a steady tail at 100 rpm or more: the plan has none (a short probe plan)")
		}
	}

	// (e) cmd spacing against the plan dwell, and the cmd offsets on the 100 ms replay tick
	{
		var spacing, offs []float64
		for i, c := range rec.Cmds {
			offs = append(offs, float64((c.T-origin)%100_000)/1e3)
			if i+1 < len(rec.Cmds) {
				dwell := rec.Header.Plan.Segments[c.Seg].DwellS * 1e6
				spacing = append(spacing, (float64(rec.Cmds[i+1].T-c.T)-dwell)/1e3)
			}
		}
		q := func(x []float64, p float64) float64 {
			s := slices.Clone(x)
			slices.Sort(s)
			return s[int(p*float64(len(s)-1))]
		}
		if len(spacing) > 0 {
			abs := make([]float64, len(spacing))
			for i, v := range spacing {
				abs[i] = math.Abs(v)
			}
			t.Logf("(e) cmd spacing minus plan dwell over %d cmds: p50 %+.1f ms, p99 |.| %.1f ms, max |.| %.1f ms, first %+.1f ms, last %+.1f ms",
				len(spacing), q(spacing, 0.5), q(abs, 0.99), q(abs, 1), spacing[0], spacing[len(spacing)-1])
			// The drift of the cmd times against the plan: cumulative dwell vs the device times.
			var plan float64
			for _, c := range rec.Cmds {
				if c.Seg == rec.Cmds[len(rec.Cmds)-1].Seg {
					break
				}
				plan += rec.Header.Plan.Segments[c.Seg].DwellS
			}
			t.Logf("(e) cmd offset from the origin modulo 100 ms: min %.1f, p50 %.1f, max %.1f ms; last cmd at +%.3f s against the plan's %.3f s", q(offs, 0), q(offs, 0.5), q(offs, 1), rel(rec.Cmds[len(rec.Cmds)-1].T), plan)
		}
	}

	// (g) what-if: the SSE of 0.5 s count increments of the recording against the truth replayed with one
	// value changed. A value that lowers the SSE a lot is one the host data do not carry as the truth has it.
	{
		inc := us(500 * time.Millisecond)
		sseOf := func(p model.Params) float64 {
			p.Tach = model.TachParams{PPR: ppr}
			r := estimate.FromPulses(replay.Run(p, rec.Script(), replay.Options{Port: rec.Header.Port, Tick: model.Tick, End: rec.End(), CountsOnly: true}).Pulses, model.Tick, origin)
			var sse float64
			for t0 := meas.T[0]; t0+inc <= meas.T[len(meas.T)-1]; t0 += inc {
				m0, ok0 := meas.At(t0)
				m1, ok1 := meas.At(t0 + inc)
				r0, ok2 := r.At(t0)
				r1, ok3 := r.At(t0 + inc)
				if ok0 && ok1 && ok2 && ok3 {
					d := (m1 - m0) - (r1 - r0)
					sse += d * d
				}
			}
			return sse
		}
		noDelay, fastCoast, flat := truth, truth, truth
		noDelay.StartDelay = 0
		fastCoast.CoastTau = truth.TauDown
		noDelay.CoastTau = truth.TauDown
		flat.Curve.Down = slices.Clone(truth.Curve.Up)
		both := noDelay
		both.Curve.Down = slices.Clone(truth.Curve.Up)
		t.Logf("(g) what-if SSE of 0.5 s increments: truth %.0f | start.delay 0 and coast_tau = tau_down %.0f | coast_tau = tau_down %.0f | down curve = up curve %.0f | all three %.0f",
			sseOf(truth), sseOf(noDelay), sseOf(fastCoast), sseOf(flat), sseOf(both))
	}

	// (f) the end of segment 0 and the first samples
	if len(spans) > 0 {
		s := spans[0]
		mr, rr := rateOf(meas, s.To-us(time.Second), s.To), rateOf(rep, s.To-us(time.Second), s.To)
		m0r, r0r := rateOf(meas, s.From, s.From+us(time.Second)), rateOf(rep, s.From, s.From+us(time.Second))
		t.Logf("(f) segment 0 (%s, %.1f s): first second measured %.0f rpm, replay %.0f rpm (the replay starts from rest); last second measured %.0f rpm, replay %.0f rpm",
			s.Role, float64(s.To-s.From)/1e6, m0r, r0r, mr, rr)
	}
}
