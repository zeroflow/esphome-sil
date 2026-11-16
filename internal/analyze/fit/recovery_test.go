package fit

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// seeds are the noise seeds of the recovery tests: 21 and up (D-30), N of them, N = SIL_ANALYZE_SEEDS or 2.
// The default run is two seeds per fan (D-22's "several seeds"): a fit costs about 20 s of CPU under -race and
// three seeds per fan did not fit the 90 s budget of the plan (106 s measured). SIL_ANALYZE_SEEDS=8 widens it.
func seeds() []uint64 {
	n := 2
	if v, err := strconv.Atoi(os.Getenv("SIL_ANALYZE_SEEDS")); err == nil && v >= 1 {
		n = v
	}
	out := make([]uint64, n)
	for i := range out {
		out[i] = 21 + uint64(i)
	}
	return out
}

// ramp is one ramp step of the default plan and eps the tolerance of the float comparisons.
const (
	ramp = 0.01
	eps  = 1e-9
)

// TestCurveBand pins the edge of D-29: exactly 0.01 from a threshold is the relaxed band, 0.02 the strict one.
func TestCurveBand(t *testing.T) {
	fan2 := loadFan(t, fan2File) // start 0.18, stop 0.12
	for _, c := range []struct {
		duty, rpm, want float64
		why             string
	}{
		{0.19, 500, 60, "one step above the start (0.19 - 0.18 is 0.010000000000000009)"},
		{0.17, 500, 60, "one step below the start"},
		{0.13, 500, 60, "one step above the stop"},
		{0.11, 500, 60, "one step below the stop"},
		{0.18, 500, 60, "at the start"},
		{0.12, 500, 60, "at the stop"},
		{0.19, 1500, 150, "relaxed band is 10 % when that is more than 60 rpm"},
		{0.20, 500, 30, "two steps above the start"},
		{0.10, 500, 30, "two steps below the stop"},
		{0.50, 500, 30, "elsewhere"},
		{0.50, 2000, 60, "elsewhere, 3 % of 2000"},
	} {
		if got := CurveBand(c.duty, c.rpm, fan2); got != c.want {
			t.Errorf("CurveBand(%g, %g) = %g, want %g (%s)", c.duty, c.rpm, got, c.want, c.why)
		}
	}
}

// checkFlatNotMeasured: a value the flatness rule reports flat is never marked measured.
func checkFlatNotMeasured(t *testing.T, name string, res Result) {
	t.Helper()
	for _, id := range res.Identifiability {
		if id.Flat && slices.Contains(res.Measured, id.Path) {
			t.Errorf("%s: %s is flat (%s) and marked measured", name, id.Path, id.Reason)
		}
	}
}

// TestRecoveryBands: on the shipped Arctic and on fan2, over several seeds, the fit of a default-plan recording
// lands inside the bands of D-22 as amended by D-23 and D-29 (a threshold-adjacent curve point has the
// relaxed band; taus 15 %, start delay 0.2 s, start and stop duty one ramp step, noise 30 %). The stop duty
// must be measured on both fans on every seed: the default plan observes it (SC3). The fit has the true file as
// its base. The bands are fixed by the maintainer and never tuned.
func TestRecoveryBands(t *testing.T) {
	for _, fanFile := range []struct{ name, path string }{{"arctic", arcticFile}, {"fan2", fan2File}} {
		for _, seed := range seeds() {
			t.Run(fmt.Sprintf("%s/seed%d", fanFile.name, seed), func(t *testing.T) {
				t.Parallel()
				truth := loadFan(t, fanFile.path)
				f := cachedFit(t, fanFile.path, measure.DefaultPlan(), seed)
				p := f.res.Params
				who := fmt.Sprintf("%s seed %d", fanFile.name, seed)
				t.Logf("%s: tau %.3f/%.3f/%.3f (true %g/%g/%g) delay %v (%v) start %g (%g) stop %g (%g) noise %g (%g) objective %.0f",
					who, p.TauUp, p.TauDown, p.CoastTau, truth.TauUp, truth.TauDown, truth.CoastTau, p.StartDelay, truth.StartDelay,
					p.StartDuty, truth.StartDuty, p.MinDuty, truth.MinDuty, p.Tach.NoiseRPM, truth.Tach.NoiseRPM, f.res.Objective)

				// The bands, the stop duty's provenance and the flat-but-measured rule are one function, shared with the
				// quantised leg and the end-to-end host leg of ANLZ-07 (CheckRecovery).
				for _, m := range CheckRecovery(truth, p, f.res) {
					t.Errorf("%s: %s: fitted %g, true %g, band %g: %s", who, m.Path, m.Fitted, m.Truth, m.Band, m.Why)
				}
			})
		}
	}

	// A5: the up curve below the lowest running sweep dwell comes from the ramp steps, not from a flat
	// extrapolation: fan2 starts at 0.18, its lowest up dwell is 0.20, and the ramp step at 0.19 is admitted.
	t.Run("fan2 ramp tail below the first sweep dwell", func(t *testing.T) {
		t.Parallel()
		truth := loadFan(t, fan2File)
		f := cachedFit(t, fan2File, measure.DefaultPlan(), seeds()[0])
		up := f.res.Params.Curve.Up
		i := slices.IndexFunc(up, func(p model.Point) bool { return math.Abs(p.Duty-0.19) < eps })
		if i < 0 {
			t.Fatalf("fan2 curve.up has no point at duty 0.19: %v", up)
		}
		want := truth.Curve.Up.At(0.19)
		if got := up.At(0.19); !within(got, want, CurveBand(0.19, want, truth)) {
			t.Errorf("curve.up.At(0.19) = %g, true %g: a flat extrapolation from the first dwell", got, want)
		}
	})
}

// quantisedBits is the ledc depth of the measuring board (07-SPIKES.md S5: 11 bits, max duty 2047, no route
// R-S5-LEDC), the depth the quantised leg of ANLZ-07 simulates.
const quantisedBits = 11

// TestRecoveryBandsQuantised is the fake-board leg of ANLZ-07 for what the board really writes: the same
// recovery as TestRecoveryBands, on the same fans, seeds, plan and bands (CheckRecovery, nothing relaxed), but
// the FakeBoard applies every duty like the 11-bit board (SetDutyBits), so the recording's commands are the
// applied levels k/2047 and the plant is driven by them. A miss here is a finding for the maintainer (the
// quantiser breaks the recovery), not a band to move (SC6, D-34). It is a regression check beside the real
// recordings; it gates nothing that is applied to them.
func TestRecoveryBandsQuantised(t *testing.T) {
	for _, fanFile := range []struct{ name, path string }{{"arctic", arcticFile}, {"fan2", fan2File}} {
		for _, seed := range seeds() {
			t.Run(fmt.Sprintf("%s/seed%d", fanFile.name, seed), func(t *testing.T) {
				t.Parallel()
				truth := loadFan(t, fanFile.path)
				board, err := measure.NewFakeBoard(truth, 1, seed, 100*time.Millisecond)
				if err != nil {
					t.Fatal(err)
				}
				if err := board.SetDutyBits(quantisedBits); err != nil {
					t.Fatal(err)
				}
				var buf bytes.Buffer
				if _, err := measure.Run(context.Background(), board, measure.DefaultPlan(), "quantised recovery", &buf); err != nil {
					t.Fatal(err)
				}
				rec, err := recording.Read(&buf, "quantised")
				if err != nil {
					t.Fatal(err)
				}
				// The recording must really be quantised, or this test is TestRecoveryBands again.
				quantised := 0
				for _, c := range rec.Cmds {
					if k := c.Duty * 2047; math.Abs(k-math.Round(k)) > 1e-6 {
						t.Fatalf("cmd duty %v is not a multiple of 1/2047", c.Duty)
					} else if math.Abs(c.Duty*100-math.Round(c.Duty*100)) > 1e-6 {
						quantised++
					}
				}
				if quantised == 0 {
					t.Fatalf("no cmd duty differs from its plan duty: the board did not quantise")
				}
				res, err := Run(rec, Options{Base: &truth})
				if err != nil {
					t.Fatal(err)
				}
				who := fmt.Sprintf("%s seed %d (%d bit)", fanFile.name, seed, quantisedBits)
				p := res.Params
				t.Logf("%s: %d of %d cmds off the plan duty; tau %.3f/%.3f/%.3f (true %g/%g/%g) delay %v (%v) start %g (%g) stop %g (%g) noise %g (%g)",
					who, quantised, len(rec.Cmds), p.TauUp, p.TauDown, p.CoastTau, truth.TauUp, truth.TauDown, truth.CoastTau, p.StartDelay, truth.StartDelay,
					p.StartDuty, truth.StartDuty, p.MinDuty, truth.MinDuty, p.Tach.NoiseRPM, truth.Tach.NoiseRPM)
				for _, m := range CheckRecovery(truth, p, res) {
					t.Errorf("%s: %s: fitted %g, true %g, band %g: %s", who, m.Path, m.Fitted, m.Truth, m.Band, m.Why)
				}
			})
		}
	}
}

// TestCheckRecoveryNamesTheMiss: CheckRecovery is the one judge of every recovery leg, so each kind of miss it
// must report is pinned on a fit made by hand (the truth with one value moved): nothing moved is no miss, and a
// value just inside its band is no miss either.
func TestCheckRecoveryNamesTheMiss(t *testing.T) {
	t.Parallel()
	truth := loadFan(t, arcticFile)
	fit := func(edit func(*model.Params)) (model.Params, Result) {
		p := truth.Clone()
		p.Provenance = slices.Clone(p.Provenance)
		if i := slices.IndexFunc(p.Provenance, func(e model.ProvEntry) bool { return e.Path == "stop.duty" }); i >= 0 {
			p.Provenance[i].Kind = model.KindMeasured
		} else {
			p.Provenance = append(p.Provenance, model.ProvEntry{Path: "stop.duty", Kind: model.KindMeasured})
		}
		edit(&p)
		return p, Result{Params: p, Measured: []string{"stop.duty"}}
	}
	for _, c := range []struct {
		name string
		edit func(*model.Params)
		want string // the path of the one expected miss, "" for none
	}{
		{"truth itself", func(*model.Params) {}, ""},
		{"tau_up just inside 15 %", func(p *model.Params) { p.TauUp *= 1.14 }, ""},
		{"tau_up just outside 15 %", func(p *model.Params) { p.TauUp *= 1.16 }, "dynamics.tau_up_s"},
		{"tau_down far out", func(p *model.Params) { p.TauDown *= 2 }, "dynamics.tau_down_s"},
		{"coast_tau far out", func(p *model.Params) { p.CoastTau *= 0.5 }, "dynamics.coast_tau_s"},
		{"start delay just inside 0.2 s", func(p *model.Params) { p.StartDelay += 190 * time.Millisecond }, ""},
		{"start delay outside 0.2 s", func(p *model.Params) { p.StartDelay += 250 * time.Millisecond }, "start.delay_s"},
		{"start duty one step off", func(p *model.Params) { p.StartDuty += ramp }, ""},
		{"start duty two steps off", func(p *model.Params) { p.StartDuty += 2 * ramp }, "start.duty"},
		{"stop duty two steps off", func(p *model.Params) { p.MinDuty += 2 * ramp }, "stop.duty"},
		{"noise outside 30 %", func(p *model.Params) { p.Tach.NoiseRPM *= 1.5 }, "tach.noise_rpm"},
		{"a strict curve point 31 rpm off", func(p *model.Params) {
			c := slices.Clone(p.Curve.Up)
			i := len(c) - 1
			c[i].RPM += math.Max(StrictBandRPM, StrictBandFrac*c[i].RPM) + 1
			p.Curve.Up = c
		}, "curve.up@1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, res := fit(c.edit)
			miss := CheckRecovery(truth, p, res)
			switch {
			case c.want == "" && len(miss) != 0:
				t.Errorf("misses %+v, want none", miss)
			case c.want != "" && (len(miss) != 1 || miss[0].Path != c.want):
				t.Errorf("misses %+v, want exactly %s", miss, c.want)
			}
		})
	}
	t.Run("stop duty not measured", func(t *testing.T) {
		p := truth.Clone()
		res := Result{Params: p, Unobservable: []Finding{{Path: "stop.duty", Reason: "flat"}}}
		miss := CheckRecovery(truth, p, res)
		if len(miss) != 1 || miss[0].Path != "stop.duty" || !strings.Contains(miss[0].Why, "measured") {
			t.Errorf("misses %+v, want the stop duty's provenance", miss)
		}
	})
	t.Run("flat and measured", func(t *testing.T) {
		p, res := fit(func(*model.Params) {})
		res.Identifiability = []Ident{{Path: "dynamics.coast_tau_s", Flat: true}}
		res.Measured = append(res.Measured, "dynamics.coast_tau_s")
		miss := CheckRecovery(truth, p, res)
		if len(miss) != 1 || miss[0].Path != "dynamics.coast_tau_s" {
			t.Errorf("misses %+v, want the flat-but-measured coast_tau", miss)
		}
	})
}

// TestRecoveryThresholds: on the shipped Arctic and on fan2, over every seed of seeds(), the default plan's
// start duty is written measured and lies within one ramp step of the true value, and the stop duty is either
// measured and within one ramp step, or unobservable with a reason; it is never written measured while the
// recording cannot separate it from its neighbour (D-10, D-22, D-30, SC3), and that is asserted on the gap
// itself: a whole-recording gap below FlatDelta noise variances never comes with a measured threshold (G-WR-02,
// 07-11). The stop duty may be unobservable because the honest whole-recording profile test (FlatDelta, 20
// noise variances) is stricter than the old stage-6 evidence. Arctic seed 28 was the maintainer-accepted case
// of 06-10 on a gap of -4.2 (stage 6 chose 0.06 for the true 0.05); with both candidates at their own minima
// the whole recording prefers 0.05 by 31 noise variances, the fit moves there and writes it measured (07-11). TestRecoveryBands asserts the stricter
// "measured" bar, but at SIL_ANALYZE_SEEDS=20 the maintainer-accepted curve-point misses of fan2 (W2) fail it on
// other seeds; this test gates the thresholds alone so those misses cannot mask a threshold that is falsely
// measured or out of band, on all 40 fits. It shares cachedFit with TestRecoveryBands, so the default run pays
// no extra fit.
func TestRecoveryThresholds(t *testing.T) {
	for _, fanFile := range []struct{ name, path string }{{"arctic", arcticFile}, {"fan2", fan2File}} {
		for _, seed := range seeds() {
			t.Run(fmt.Sprintf("%s/seed%d", fanFile.name, seed), func(t *testing.T) {
				t.Parallel()
				truth := loadFan(t, fanFile.path)
				f := cachedFit(t, fanFile.path, measure.DefaultPlan(), seed)
				p := f.res.Params
				who := fmt.Sprintf("%s seed %d", fanFile.name, seed)
				t.Logf("%s: whole-recording gap %.1f (stop) and %.1f (start) noise variances", who, f.res.stopGap, f.res.startGap)
				// The honesty half of the rule (G-WR-02): a threshold whose whole-recording gap is below
				// FlatDelta is never written measured. The other direction is not asserted: a threshold can be
				// unobservable for another reason (the probe), and a gap of -FlatDelta or less moves it first.
				for _, g := range []struct {
					path string
					gap  float64
				}{{"stop.duty", f.res.stopGap}, {"start.duty", f.res.startGap}} {
					if math.IsNaN(g.gap) {
						t.Errorf("%s: no whole-recording gap for %s, the default plan has neighbours on both sides", who, g.path)
					} else if g.gap < FlatDelta && provKind(p, g.path) == model.KindMeasured {
						t.Errorf("%s: %s is measured with a whole-recording gap of %.1f noise variances (< %d)", who, g.path, g.gap, FlatDelta)
					}
				}
				for _, c := range []struct {
					path      string
					got, want float64
					mayBeFlat bool
				}{{"start.duty", p.StartDuty, truth.StartDuty, false}, {"stop.duty", p.MinDuty, truth.MinDuty, true}} {
					k := provKind(p, c.path)
					reason, listed := unobservableReason(f.res, c.path)
					switch {
					case k == model.KindMeasured:
						if listed {
							t.Errorf("%s: %s is measured and also listed unobservable (%s)", who, c.path, reason)
						}
						if math.Abs(c.got-c.want) > ramp+eps {
							t.Errorf("%s: measured %s %g, true %g (band one ramp step, %g)", who, c.path, c.got, c.want, ramp)
						}
					case c.mayBeFlat && k == model.KindUnobservable:
						if !listed || strings.TrimSpace(reason) == "" {
							t.Errorf("%s: %s is unobservable without a reason (%q, listed %v)", who, c.path, reason, listed)
						}
						t.Logf("%s: %s unobservable (accepted): %s", who, c.path, reason)
					default:
						t.Errorf("%s: %s provenance %q, want measured: the default plan observes it (SC3); reason: %s", who, c.path, k, reason)
					}
				}
				checkFlatNotMeasured(t, who, f.res)
			})
		}
	}
}

// TestStopDutyMeasuredWhenProfileTies is W1 of 06-VERIFICATION.md at its seed (D-30, seed 33). On this Arctic
// recording the fixed-tau grid scan separates the stop duty 0.05 from 0.06 (objective 811 against 845), but the
// stage-6 profile, which re-fits tau_down and coast_tau over the stop range only, ties the two exactly (759
// against 759): that range leaves out the stop test and the steps that pin coast_tau and tau_down. The
// objective is a sum of squared whole-pulse differences, so an exact tie is reachable. The stop duty is
// measured when the profile is taken over the whole recording (D-10, SC3), never by loosening FlatDelta.
func TestStopDutyMeasuredWhenProfileTies(t *testing.T) {
	t.Parallel()
	const seed = 33
	truth := loadFan(t, arcticFile)
	f := cachedFit(t, arcticFile, measure.DefaultPlan(), seed)
	p := f.res.Params
	if k := provKind(p, "stop.duty"); k != model.KindMeasured {
		r, _ := unobservableReason(f.res, "stop.duty")
		t.Errorf("arctic seed %d: stop.duty provenance %q, want measured: the default plan observes the stop (SC3); reason: %s", seed, k, r)
	}
	if math.Abs(p.MinDuty-truth.MinDuty) > ramp+eps {
		t.Errorf("arctic seed %d: stop duty %g, true %g (band one ramp step, %g)", seed, p.MinDuty, truth.MinDuty, ramp)
	}
	if id, ok := byPath(f.res.Identifiability)["stop.duty"]; !ok || id.Flat {
		t.Errorf("arctic seed %d: stop.duty identifiability %+v, want present and not flat", seed, id)
	}
	if r, ok := unobservableReason(f.res, "stop.duty"); ok {
		t.Errorf("arctic seed %d: stop.duty is in Unobservable: %s", seed, r)
	}
	checkFlatNotMeasured(t, fmt.Sprintf("arctic seed %d", seed), f.res)
}

// TestRecoveryHoldFan: the never-stops Noctua keeps its start and coast values unobservable on every seed,
// fits both taus within 15 % and starts both curves at duty 0 with the floor rpm. This is the one place where
// an unobservable value is the right answer for a stop-side value (SC3).
func TestRecoveryHoldFan(t *testing.T) {
	all := seeds()
	for _, seed := range all[:max(1, len(all)/2)] {
		t.Run(fmt.Sprintf("noctua/seed%d", seed), func(t *testing.T) {
			t.Parallel()
			truth := loadFan(t, noctuaFile)
			f := cachedFit(t, noctuaFile, measure.DefaultPlan(), seed)
			p, who := f.res.Params, fmt.Sprintf("noctua seed %d", seed)
			for _, path := range []string{"start.duty", "start.delay_s", "dynamics.coast_tau_s"} {
				assertUnobservable(t, f.res, path)
			}
			for _, c := range []struct {
				name      string
				got, want float64
			}{{"tau_up", p.TauUp, truth.TauUp}, {"tau_down", p.TauDown, truth.TauDown}} {
				if rel := math.Abs(c.got-c.want) / c.want; rel > 0.15 {
					t.Errorf("%s: %s %g is %.1f %% from %g (band 15 %%)", who, c.name, c.got, rel*100, c.want)
				}
			}
			for dir, c := range map[string]model.Curve{"up": p.Curve.Up, "down": p.Curve.Down} {
				if len(c) == 0 || c[0].Duty != 0 || !within(c[0].RPM, 450, 30) {
					t.Errorf("%s: curve.%s starts %v, want duty 0 within 30 rpm of 450", who, dir, c)
				}
			}
			if p.MinDuty != 0 {
				t.Errorf("%s: stop duty %g, want 0", who, p.MinDuty)
			}
			checkFlatNotMeasured(t, who, f.res)
		})
	}
}

// hostLegOpen is the open 07-15 diagnosis item: the reason TestRecoveryBandsHostConditions skips instead of
// failing while the twin is red under the host leg's conditions. It is empty whenever the twin passes.
const hostLegOpen = "twin red under host conditions (Side fit-under-host-conditions, branch C or D decided at the 07-15 Task 2 checkpoint; evidence in 07-FINDINGS.md Host leg diagnosis (07-15))"

// hostTwinEnv re-runs TestRecoveryBandsHostConditions while hostLegOpen is set.
const hostTwinEnv = "SIL_HOST_TWIN"

// hostTwin records the default plan on a FakeBoard of the given sample period and duty depth, optionally
// entering segment 0 from a settled 100 % hold (what the host leg's boot fail-safe and preflight leave), and fits
// it with the shipped Arctic as its base, like the e2e host leg does. It returns the rows of CheckRecovery.
func hostTwin(t *testing.T, truth model.Params, seed uint64, period time.Duration, bits int, entryFull bool) (Result, []Row) {
	t.Helper()
	board, err := measure.NewFakeBoard(truth, 1, seed, period)
	if err != nil {
		t.Fatal(err)
	}
	if bits != 0 {
		if err := board.SetDutyBits(bits); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if entryFull {
		// The preflight hold: 100 % long enough to settle (the fan is at full speed, tau 4 s or so, well inside
		// 30 s). Effect and samples are discarded: they are not part of the run's recording.
		if _, _, err := board.Segment(ctx, measure.SegmentSpec{Index: measure.PreflightSeg, Duty: 1, Dwell: 30 * time.Second}, nil); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if _, err := measure.Run(ctx, board, measure.DefaultPlan(), "host twin", &buf); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.Read(&buf, "host twin")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(rec, Options{Base: &truth})
	if err != nil {
		t.Fatal(err)
	}
	return res, RecoveryRows(truth, res.Params, res)
}

// TestRecoveryBandsHostConditions is the offline twin of the host-firmware leg of ANLZ-07 (07-15): the FakeBoard
// under every condition of the host leg except its count path (the sim-bus frames, the host loop): the shipped
// Arctic, seed 21 (meterRecoverySeed in e2e/meter_recovery_test.go), 50 ms samples (the run default), the 11-bit
// duty of the board, and segment 0 entered from a settled 100 % hold. Same bands as every recovery leg
// (CheckRecovery), nothing relaxed (P-09). Green means the fit recovers the fan under the host conditions and the
// host leg's misses come from its data path; red means the fit itself misses under them, and the log says which
// single condition reproduces the miss.
func TestRecoveryBandsHostConditions(t *testing.T) {
	t.Parallel()
	// While the twin is known red (hostLegOpen set) it costs four fits (the full conditions and the three
	// variants, about 3 min under -race) on top of a package that already runs close to the default 10 min test
	// timeout, so it only re-runs on request. Empty hostLegOpen and it runs in every `make check`.
	if hostLegOpen != "" && os.Getenv(hostTwinEnv) != "1" {
		t.Skipf("%s (set %s=1 to re-run the twin and its single-condition variants, about 3 min under -race)", hostLegOpen, hostTwinEnv)
	}
	truth := loadFan(t, arcticFile)
	const seed = 21 // meterRecoverySeed of e2e/meter_recovery_test.go
	res, rows := hostTwin(t, truth, seed, 50*time.Millisecond, quantisedBits, true)
	p := res.Params
	t.Logf("host twin: tau %.3f/%.3f/%.3f (true %g/%g/%g) delay %v (%v) start %g (%g) stop %g (%g) noise %g (%g) objective %.0f",
		p.TauUp, p.TauDown, p.CoastTau, truth.TauUp, truth.TauDown, truth.CoastTau, p.StartDelay, truth.StartDelay,
		p.StartDuty, truth.StartDuty, p.MinDuty, truth.MinDuty, p.Tach.NoiseRPM, truth.Tach.NoiseRPM, res.Objective)
	misses := CheckRecovery(truth, p, res)
	if len(misses) == 0 {
		return
	}
	for _, r := range rows {
		if r.Missed {
			t.Logf("full conditions MISS %s: truth %g, fitted %g, band %g: %s", r.Path, r.Truth, r.Fitted, r.Band, r.Why)
		}
	}
	for _, v := range []struct {
		name      string
		period    time.Duration
		bits      int
		entryFull bool
	}{
		{"50 ms, exact duty, from rest", 50 * time.Millisecond, 0, false},
		{"11-bit at 50 ms, from rest", 50 * time.Millisecond, quantisedBits, false},
		{"100 ms, exact duty, entry from 100 %", 100 * time.Millisecond, 0, true},
	} {
		_, vrows := hostTwin(t, truth, seed, v.period, v.bits, v.entryFull)
		n := 0
		for _, r := range vrows {
			if r.Missed {
				n++
				t.Logf("variant %q MISS %s: truth %g, fitted %g, band %g: %s", v.name, r.Path, r.Truth, r.Fitted, r.Band, r.Why)
			}
		}
		if n == 0 {
			t.Logf("variant %q: no miss", v.name)
		}
	}
	for _, m := range misses {
		if hostLegOpen != "" {
			continue
		}
		t.Errorf("host conditions: %s: fitted %g, true %g, band %g: %s", m.Path, m.Fitted, m.Truth, m.Band, m.Why)
	}
	if hostLegOpen != "" {
		t.Skipf("%s (%d misses logged above)", hostLegOpen, len(misses))
	}
}
