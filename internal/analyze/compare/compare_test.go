package compare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	arcticFile = "../../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml"
	fan2File   = "../../../testdata/fans-v2/analyze-fan2.toml"
	noctuaFile = "../../../testdata/fans-v2/analyze-noctua.toml"
)

// Every seed of this file is 21 or more (D-30): DefaultTolerance is tuned on seeds 1..20 only.
const testSeed = 21

func loadFan(t testing.TB, path string) model.Params {
	t.Helper()
	p, _, err := fanlib.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// simulate records plan on a FakeBoard of p with the given seed (100 ms samples), in process.
func simulate(t testing.TB, p model.Params, plan recording.Plan, seed uint64) *recording.Recording {
	t.Helper()
	board, err := measure.NewFakeBoard(p, 1, seed, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := measure.Run(context.Background(), board, plan, "compare test", &buf); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.Read(&buf, "simulated")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func verify(t testing.TB, rec *recording.Recording, fan model.Params) Verdict {
	t.Helper()
	v, err := Verify(rec, fan, "fan-sha", DefaultTolerance)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func noiseless(p model.Params) model.Params {
	p = p.Clone()
	p.Tach.NoiseRPM = 0
	return p
}

func find(v Verdict, name string) (Metric, bool) {
	for _, m := range v.Metrics {
		if m.Name == name {
			return m, true
		}
	}
	return Metric{}, false
}

func skipped(v Verdict, name string) (Skip, bool) {
	for _, s := range v.Skipped {
		if s.Name == name {
			return s, true
		}
	}
	return Skip{}, false
}

func failing(v Verdict) []string {
	var out []string
	for _, m := range v.Metrics {
		if !m.Pass {
			out = append(out, m.String())
		}
	}
	return out
}

func TestVerifyFullMetricSet(t *testing.T) {
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.HoldoutPlan(), testSeed)
	v := verify(t, rec, arctic)
	if !v.Pass {
		t.Fatalf("the true fan fails: %v", failing(v))
	}
	for _, prefix := range []string{"steady_up_", "steady_down_", "t90_step"} {
		if !slices.ContainsFunc(v.Metrics, func(m Metric) bool { return strings.HasPrefix(m.Name, prefix) }) {
			t.Errorf("no %s metric", prefix)
		}
	}
	for _, name := range []string{"steady_bias_up", "steady_bias_down", "start_latency", "start_duty", "stop_duty",
		"start_duty_rms", "stop_duty_rms", "rms_windowed"} {
		if _, ok := find(v, name); !ok {
			t.Errorf("no %s metric (skipped: %v)", name, v.Skipped)
		}
	}
	for _, name := range []string{"start_duty", "stop_duty"} {
		m, _ := find(v, name)
		if m.Unit != "duty" || m.Floor != 0.02 || m.K != 0 || m.Limit != 0.02 || m.Repeatability != 0 {
			t.Errorf("%s = %+v, want unit duty, floor 0.02, k 0, limit 0.02 (D-28)", name, m)
		}
	}
	// 19 sweep dwells of the holdout plan, none of them skipped (D-31).
	steady := 0
	for _, m := range v.Metrics {
		if strings.HasPrefix(m.Name, "steady_up_") || strings.HasPrefix(m.Name, "steady_down_") {
			steady++
		}
	}
	if steady != 19 {
		t.Errorf("%d steady metrics, want one per sweep dwell (19)", steady)
	}
	for _, s := range v.Skipped {
		if strings.HasPrefix(s.Name, "steady_") {
			t.Errorf("steady point skipped: %+v", s)
		}
	}
	if v.Repeatability.Source != SourceRepeatBlock || v.Repeatability.Pairs != 3 {
		t.Errorf("repeatability = %+v, want repeat_block over 3 pairs", v.Repeatability)
	}
	if v.Plan != "holdout" || !v.Holdout {
		t.Errorf("plan %q holdout %v", v.Plan, v.Holdout)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"skipped":[`)) {
		t.Errorf("verdict JSON has no skipped array: %.200s", raw)
	}
}

func TestNoiseFreeScoresZero(t *testing.T) {
	for name, path := range map[string]string{"arctic": arcticFile, "fan2": fan2File} {
		for _, plan := range []recording.Plan{measure.HoldoutPlan(), measure.DefaultPlan()} {
			fan := noiseless(loadFan(t, path))
			v := verify(t, simulate(t, fan, plan, testSeed), fan)
			if !v.Pass {
				t.Errorf("%s %s fails: %v", name, plan.Name, failing(v))
			}
			for _, m := range v.Metrics {
				if m.Value != 0 {
					t.Errorf("%s %s %s = %v, want exactly 0", name, plan.Name, m.Name, m.Value)
				}
			}
		}
	}
}

func TestDutyMetricsSkip(t *testing.T) {
	noctua := loadFan(t, noctuaFile)
	v := verify(t, simulate(t, noctua, measure.HoldoutPlan(), testSeed), noctua)
	if !v.Pass {
		t.Fatalf("the true Noctua fails: %v", failing(v))
	}
	for _, name := range []string{"start_duty", "stop_duty"} {
		s, ok := skipped(v, name)
		if !ok || s.Reason == "" {
			t.Errorf("%s of the never-stops fan is not skipped with a reason (skipped %v)", name, v.Skipped)
		}
		if _, ok := find(v, name); ok {
			t.Errorf("%s is both scored and skipped", name)
		}
	}

	// A plan with no ramp segments skips both.
	dir := t.TempDir()
	path := filepath.Join(dir, "noramp.toml")
	plan := `name = "noramp"
[[segment]]
role = "rest"
duty = 0
dwell_s = 10
[[segment]]
role = "sweep_up"
duty = 0.5
dwell_s = 15
[[segment]]
role = "sweep_down"
duty = 0.3
dwell_s = 15
`
	if err := os.WriteFile(path, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := measure.LoadPlanFile(path, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	arctic := loadFan(t, arcticFile)
	v = verify(t, simulate(t, arctic, p, testSeed), arctic)
	for _, name := range []string{"start_duty", "stop_duty", "start_duty_rms", "stop_duty_rms"} {
		if s, ok := skipped(v, name); !ok || !strings.Contains(s.Reason, "no ramp") {
			t.Errorf("%s of a plan without ramps: skipped = %+v, %v", name, s, ok)
		}
	}
}

// TestQuantisationAloneNeverFails: two count series of one constant rate that differ only by a fractional
// pulse phase differ by at most one pulse per window, below the default steady and rms floors (SC4).
func TestQuantisationAloneNeverFails(t *testing.T) {
	const period = 100 * time.Millisecond
	for _, ppr := range []int{2, 4} {
		for _, rpm := range []float64{300, 1000, 3000} {
			for _, phase := range []float64{0.25, 0.5, 0.75} {
				var a, b estimate.Counts
				for i := 0; i <= 600; i++ { // 60 s
					at := time.Duration(i) * period
					x := rpm / 60 * float64(ppr) * at.Seconds()
					a.T, b.T = append(a.T, at.Microseconds()), append(b.T, at.Microseconds())
					a.N, b.N = append(a.N, math.Floor(x)), append(b.N, math.Floor(x+phase))
				}
				tail, _ := estimate.Tail(30e6, 40e6, tailNominal)
				ra, _ := estimate.Rate(a, tail.From, tail.To, ppr)
				rb, _ := estimate.Rate(b, tail.From, tail.To, ppr)
				if d, max := math.Abs(ra-rb), 60/(float64(ppr)*5)+1e-9; d > max {
					t.Errorf("ppr %d %g rpm phase %g: 5 s tails differ by %g > %g", ppr, rpm, phase, d, max)
				} else if d >= DefaultTolerance.Steady.FloorRPM {
					t.Errorf("tail difference %g reaches the steady floor", d)
				}
				for _, w := range estimate.Grid(5e6, 55e6, windowLen, windowStride) {
					wa, _ := estimate.Rate(a, w.From, w.To, ppr)
					wb, _ := estimate.Rate(b, w.From, w.To, ppr)
					if d, max := math.Abs(wa-wb), 60/float64(ppr)+1e-9; d > max || d >= DefaultTolerance.RMS.FloorRPM {
						t.Fatalf("ppr %d %g rpm phase %g: 1 s windows differ by %g (max %g, rms floor %g)",
							ppr, rpm, phase, d, max, DefaultTolerance.RMS.FloorRPM)
					}
				}
			}
		}
	}
}

func TestScoreBoundary(t *testing.T) {
	for _, c := range []struct{ floor, k, rep, want float64 }{
		{30, 3, 5, 30}, {30, 3, 20, 60}, {0.02, 0, 0, 0.02}, {45, 3, 15, 45}, {30, 3, 10, 30},
	} {
		limit, pass := Score(c.want, c.floor, c.k, c.rep)
		if limit != c.want || !pass {
			t.Errorf("Score(%g,%g,%g,%g) = %g, %v; want limit %g and a pass at the limit", c.want, c.floor, c.k, c.rep, limit, pass, c.want)
		}
		if _, pass := Score(math.Nextafter(limit, math.Inf(1)), c.floor, c.k, c.rep); pass {
			t.Errorf("the next float above %g passes", limit)
		}
	}
	// floor == k x r: the floor wins the tie and the limit is that number.
	if limit, _ := Score(0, 60, 3, 20); limit != 60 {
		t.Errorf("tie limit = %g, want 60", limit)
	}
}

// TestVerdictPrecisionRoundTrip: the verdict JSON carries the float64 values exactly, so value <= limit
// recomputed from the decoded JSON equals pass for every metric, for a passing and a failing verdict.
func TestVerdictPrecisionRoundTrip(t *testing.T) {
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.HoldoutPlan(), testSeed)
	wrong := arctic.Clone()
	wrong.TauUp *= 2
	for name, fan := range map[string]model.Params{"true": arctic, "tau_up x2": wrong} {
		v := verify(t, rec, fan)
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("NaN")) || bytes.Contains(raw, []byte("Inf")) {
			t.Fatalf("%s: the verdict holds a NaN or Inf", name)
		}
		var back Verdict
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		if len(back.Metrics) != len(v.Metrics) {
			t.Fatalf("%s: %d metrics decoded, %d written", name, len(back.Metrics), len(v.Metrics))
		}
		for i, m := range back.Metrics {
			if m != v.Metrics[i] {
				t.Errorf("%s: %s did not round-trip: %+v != %+v", name, m.Name, m, v.Metrics[i])
			}
			if (m.Value <= m.Limit) != m.Pass {
				t.Errorf("%s: %s value %v limit %v pass %v", name, m.Name, m.Value, m.Limit, m.Pass)
			}
		}
	}
	// Two ramp steps compare equal to the limit although the duties carry float error (D-28).
	if got := dutyValue(0.12, 0.10); got != 0.02 {
		t.Errorf("dutyValue(0.12, 0.10) = %v, want exactly 0.02", got)
	}
	if got := dutyValue(0.05, 0.07); got != 0.02 {
		t.Errorf("dutyValue(0.05, 0.07) = %v, want exactly 0.02", got)
	}
	if got := dutyValue(0.1, 0.13); got <= 0.02 {
		t.Errorf("dutyValue(0.1, 0.13) = %v, want above 0.02", got)
	}
}

func TestRepeatabilityPairs(t *testing.T) {
	// pooled: pairs (0,1), (0,2), (1,2) over two positions, by hand.
	got := pooled([][]float64{{1, 2}, {3, 4}, {5, 9}})
	if want := math.Sqrt(51.0 / 6); math.Abs(got-want) > 1e-12 {
		t.Errorf("pooled = %v, want %v", got, want)
	}
	if got := pooled([][]float64{{1, math.NaN()}, {1, 5}}); got != 0 {
		t.Errorf("a NaN position is left out: pooled = %v, want 0", got)
	}
	if got := pooled(nil); got != 0 {
		t.Errorf("pooled(nil) = %v", got)
	}

	arctic := loadFan(t, arcticFile)
	v := verify(t, simulate(t, arctic, measure.HoldoutPlan(), testSeed), arctic)
	r := v.Repeatability
	if r.Source != SourceRepeatBlock || r.Pairs != 3 || r.Steady <= 0 || r.RMS <= 0 || r.T90 <= 0 {
		t.Errorf("repeatability = %+v, want repeat_block, 3 pairs and positive noise in every class", r)
	}
	m, _ := find(v, "rms_windowed")
	if m.Repeatability != r.RMS {
		t.Errorf("rms_windowed repeatability %v != the rms class %v", m.Repeatability, r.RMS)
	}
	if s, ok := find(v, "steady_up_0.45"); !ok || s.Repeatability != r.Steady {
		t.Errorf("steady_up_0.45 = %+v (%v), want the steady class %v", s, ok, r.Steady)
	}

	// Groups with another span count are ignored: drop one span of pass3.
	spans := rec3(t).Spans()
	cut := slices.DeleteFunc(slices.Clone(spans), func(s recording.Span) bool { return s.Group == "pass3" && s.Duty == 0.4 })
	if g := repeatGroups(cut); len(g) != 2 {
		t.Errorf("%d groups kept, want the two complete ones", len(g))
	}
}

func rec3(t *testing.T) *recording.Recording {
	t.Helper()
	return simulate(t, loadFan(t, arcticFile), measure.HoldoutPlan(), testSeed)
}

func TestRepeatabilityNone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "norepeat.toml")
	plan := `name = "norepeat"
[[segment]]
role = "rest"
duty = 0
dwell_s = 10
[[segment]]
role = "sweep_up"
duty = 0.5
dwell_s = 15
[[segment]]
role = "sweep_down"
duty = 0.3
dwell_s = 15
`
	if err := os.WriteFile(path, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := measure.LoadPlanFile(path, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	arctic := loadFan(t, arcticFile)
	v := verify(t, simulate(t, arctic, p, testSeed), arctic)
	if r := v.Repeatability; r != (RepeatInfo{Source: SourceNone}) {
		t.Errorf("repeatability = %+v, want source none and zeros", r)
	}
	for _, m := range v.Metrics {
		if m.Repeatability != 0 && m.Name != "steady_bias_up" && m.Name != "steady_bias_down" {
			t.Errorf("%s repeatability %v, want 0", m.Name, m.Repeatability)
		}
		if m.Limit != m.Floor {
			t.Errorf("%s limit %v != floor %v without a repeat block", m.Name, m.Limit, m.Floor)
		}
	}
}

func TestHoldoutFlag(t *testing.T) {
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.HoldoutPlan(), testSeed)
	if v := verify(t, rec, arctic); !v.Holdout {
		t.Error("a fan without [measured] gives holdout false")
	}
	other := arctic.Clone()
	other.Measured = &model.Measured{RecordingSHA256: strings.Repeat("0", 64)}
	if v := verify(t, rec, other); !v.Holdout {
		t.Error("a fan measured from another recording gives holdout false")
	}
	same := arctic.Clone()
	same.Measured = &model.Measured{RecordingSHA256: rec.SHA256}
	if v := verify(t, rec, same); v.Holdout {
		t.Error("a fan fitted from this very recording gives holdout true")
	}
}

func TestThresholdAdjacentPointsScored(t *testing.T) {
	tol := DefaultTolerance.Steady
	// The near constants as tuned by 06-08 on the tuning seeds 1..20 (near floor 60 -> 70 rpm); the margin
	// 0.03 is never tuned.
	if tol.NearFloorRPM != 70 || tol.NearFloorRel != 0.10 || tol.NearK != 3 || tol.ThresholdMargin != 0.03 {
		t.Errorf("near constants: %+v, want 70, 0.10, 3 and margin 0.03", tol)
	}
	check := func(label string, v Verdict, near map[string]bool) {
		t.Helper()
		// the two-point boundary plan has too few points for a bias floor of 2 %: only its flags are asserted
		if !v.Pass && label != "boundary" {
			t.Errorf("%s: the true fan fails: %v", label, failing(v))
		}
		for name, want := range near {
			m, ok := find(v, name)
			if !ok {
				t.Errorf("%s: %s is not scored (skipped: %v)", label, name, v.Skipped)
				continue
			}
			if m.NearThreshold != want {
				t.Errorf("%s: %s near_threshold = %v, want %v", label, name, m.NearThreshold, want)
			}
			if want {
				// the relaxed floor: max(70 rpm, 10 % of the replay rpm), k 3
				if m.K != 3 || m.Floor < 70 || !m.Pass {
					t.Errorf("%s: %s = %+v, want the relaxed floor (>= 70), k 3 and a pass", label, name, m)
				}
			} else if m.K != 3 || m.Floor < 30 {
				t.Errorf("%s: %s = %+v, want the regular floor (>= 30) and k 3", label, name, m)
			}
			if _, ok := skipped(v, name); ok {
				t.Errorf("%s: %s is skipped as well", label, name)
			}
		}
	}
	arctic := loadFan(t, arcticFile)
	check("arctic holdout", verify(t, simulate(t, arctic, measure.HoldoutPlan(), testSeed), arctic),
		map[string]bool{"steady_up_0.12": true, "steady_up_0.18": false, "steady_down_0.12": false})
	fan2 := loadFan(t, fan2File)
	check("fan2 holdout", verify(t, simulate(t, fan2, measure.HoldoutPlan(), testSeed), fan2),
		map[string]bool{"steady_up_0.18": true, "steady_down_0.12": true, "steady_up_0.25": false})
	noctua := loadFan(t, noctuaFile)
	check("noctua holdout", verify(t, simulate(t, noctua, measure.HoldoutPlan(), testSeed), noctua),
		map[string]bool{"steady_up_0.18": true})
	check("arctic default", verify(t, simulate(t, arctic, measure.DefaultPlan(), testSeed), arctic),
		map[string]bool{"steady_up_0.1": true, "steady_up_0.15": false, "steady_down_0.1": false})

	// The 0.03 / 0.04 boundary on a plan file: 0.13 is exactly 0.03 above the start duty 0.10.
	dir := t.TempDir()
	path := filepath.Join(dir, "boundary.toml")
	plan := `name = "boundary"
[[segment]]
role = "rest"
duty = 0
dwell_s = 10
[[segment]]
role = "sweep_up"
duty = 0.13
dwell_s = 15
[[segment]]
role = "sweep_up"
duty = 0.14
dwell_s = 15
`
	if err := os.WriteFile(path, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := measure.LoadPlanFile(path, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	check("boundary", verify(t, simulate(t, arctic, p, testSeed), arctic),
		map[string]bool{"steady_up_0.13": true, "steady_up_0.14": false})
}

func TestSteadyBiasLeavesOutThresholdPoints(t *testing.T) {
	pts := []steadyPoint{
		{Up: true, Near: true, M: 450, R: 300},
		{Up: true, M: 1000, R: 1000},
		{Up: true, M: 2000, R: 2000},
		{Up: false, M: 1000, R: 1000},
	}
	if v, meanR, n := steadyBias(pts, true); v != 0 || n != 2 || meanR != 1500 {
		t.Errorf("up bias = %v over %d points (mean %v), want 0 over 2", v, n, meanR)
	}
	// a near_threshold point at +50 % does not move it; a regular point does, with its sign.
	pts = append(pts, steadyPoint{Up: true, M: 1100, R: 1000})
	if v, _, n := steadyBias(pts, true); n != 3 || math.Abs(v-0.1/3) > 1e-12 {
		t.Errorf("up bias = %v over %d points, want 0.0333 over 3", v, n)
	}
	// points below the minimum replay rpm are left out as well.
	if _, _, n := steadyBias([]steadyPoint{{Up: true, M: 80, R: 50}}, true); n != 0 {
		t.Errorf("a 50 rpm point counts")
	}
}

// TestVerifySentinels: the two ways Verify can refuse are exported sentinels, so a caller can tell which
// input is at fault (the fan or the recording) with errors.Is, also through a %w wrapping (WR-04).
func TestVerifySentinels(t *testing.T) {
	fan := loadFan(t, arcticFile)

	t.Run("a fan without a tach table", func(t *testing.T) {
		rec := simulate(t, fan, recording.Plan{Name: "rest", Segments: []recording.Segment{
			{Role: recording.RoleRest, Duty: 0, DwellS: 0.5}}}, testSeed)
		noTach := fan.Clone()
		noTach.Tach.PPR = 0
		_, err := Verify(rec, noTach, "fan-sha", DefaultTolerance)
		if !errors.Is(err, ErrNoTach) {
			t.Fatalf("err = %v, want ErrNoTach", err)
		}
		if errors.Is(err, ErrNothingToScore) {
			t.Errorf("err = %v is also ErrNothingToScore", err)
		}
	})

	t.Run("a recording with no segment verify can score", func(t *testing.T) {
		rec := simulate(t, fan, recording.Plan{Name: "rest", Segments: []recording.Segment{
			{Role: recording.RoleRest, Duty: 0, DwellS: 0.5}}}, testSeed)
		_, err := Verify(rec, fan, "fan-sha", DefaultTolerance)
		if !errors.Is(err, ErrNothingToScore) {
			t.Fatalf("err = %v, want ErrNothingToScore", err)
		}
		if errors.Is(err, ErrNoTach) {
			t.Errorf("err = %v is also ErrNoTach", err)
		}
		if wrapped := fmt.Errorf("render: %w", err); !errors.Is(wrapped, ErrNothingToScore) {
			t.Errorf("errors.Is does not find ErrNothingToScore through %%w: %v", wrapped)
		}
	})
}
