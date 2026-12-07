package compare_test

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/fit"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// This file is the fitted-fan half of the DefaultTolerance calibration (D-15, D-17, D-30, D-31, A7-FIT): a fan
// is fitted from a default-plan recording (fit.Run with the true file as base), and the fitted parameters are
// verified on a hold-out recording of the true fan. The seeds are the shared ones of calibration_test.go
// (TuningSeeds 1..20, AcceptanceSeeds 21..20+N, RecordingSeeds): this file adds no seed or offset of its own.
// Tuning of DefaultTolerance looks at the "tuning" subtest only; "acceptance" is run once after it.

const (
	calArctic = "../../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml"
	calFan2   = "../../../testdata/fans-v2/analyze-fan2.toml"
)

type calFan struct {
	name string
	p    model.Params
}

func calLoad(t testing.TB, path string) model.Params {
	t.Helper()
	p, _, err := fanlib.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func calSimulate(t testing.TB, p model.Params, plan recording.Plan, seed uint64) *recording.Recording {
	t.Helper()
	board, err := measure.NewFakeBoard(p, 1, seed, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := measure.Run(context.Background(), board, plan, "fitted calibration", &buf); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.Read(&buf, "simulated")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func calFans(t testing.TB) []calFan {
	arctic := calLoad(t, calArctic)
	quiet := arctic.Clone()
	quiet.Tach.NoiseRPM = 0
	return []calFan{{"arctic", arctic}, {"fan2", calLoad(t, calFan2)}, {"arctic-noise0", quiet}}
}

// calMutants are the D-17 / D-24 mistakes of a fitted file (the list of mutants() in calibration_test.go).
func calMutants(p model.Params) []calFan {
	edit := func(name string, f func(*model.Params)) calFan {
		c := p.Clone()
		f(&c)
		return calFan{name, c}
	}
	scale := func(c model.Curve) {
		for i := range c {
			c[i].RPM *= 1.1
		}
	}
	return []calFan{
		edit("tau_up x2", func(c *model.Params) { c.TauUp *= 2 }),
		edit("start delay +1 s", func(c *model.Params) { c.StartDelay += time.Second }),
		edit("curves +10 %", func(c *model.Params) {
			scale(c.Curve.Up)
			scale(c.Curve.Down)
			c.MinRPM *= 1.1
			c.MaxRPM *= 1.1
		}),
		edit("up and down curves swapped", func(c *model.Params) { c.Curve.Up, c.Curve.Down = c.Curve.Down, c.Curve.Up }),
		edit("ppr x2", func(c *model.Params) { c.Tach.PPR *= 2 }),
		edit("ppr /2", func(c *model.Params) { c.Tach.PPR = max(1, c.Tach.PPR/2) }),
	}
}

func calFamily(m compare.Metric) string {
	switch {
	case m.NearThreshold:
		return "steady_near"
	case strings.HasPrefix(m.Name, "steady_up_"):
		return "steady_up"
	case strings.HasPrefix(m.Name, "steady_down_"):
		return "steady_down"
	case strings.HasPrefix(m.Name, "t90_step"):
		return "t90"
	}
	return m.Name
}

func calRatio(m compare.Metric) float64 {
	if m.Limit == 0 {
		if m.Value == 0 {
			return 0
		}
		return math.Inf(1)
	}
	return m.Value / m.Limit
}

func calFailing(v compare.Verdict) []string {
	var out []string
	for _, m := range v.Metrics {
		if !m.Pass {
			out = append(out, m.String())
		}
	}
	return out
}

// calReport collects margins: the worst value/limit ratio per metric family of the fitted fans that pass, and
// per mutant the weakest seed (the one whose largest ratio is the smallest, i.e. the closest to passing) with
// the steady_near family of the mutant on its own.
type calReport struct {
	mu               sync.Mutex
	worst            map[string]map[string]float64
	worstS           map[string]map[string]uint64
	weak             map[string]float64
	weakBy           map[string]string
	nearMin, nearMax map[string]float64
}

func newCalReport() *calReport {
	return &calReport{worst: map[string]map[string]float64{}, worstS: map[string]map[string]uint64{},
		weak: map[string]float64{}, weakBy: map[string]string{}, nearMin: map[string]float64{}, nearMax: map[string]float64{}}
}

func (r *calReport) fitted(fan string, seed uint64, v compare.Verdict) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.worst[fan] == nil {
		r.worst[fan], r.worstS[fan] = map[string]float64{}, map[string]uint64{}
	}
	for _, m := range v.Metrics {
		f := calFamily(m)
		if x := calRatio(m); x > r.worst[fan][f] || r.worstS[fan][f] == 0 {
			r.worst[fan][f], r.worstS[fan][f] = x, seed
		}
	}
}

func (r *calReport) mutant(key string, seed uint64, v compare.Verdict) {
	r.mu.Lock()
	defer r.mu.Unlock()
	top, by, near := -1.0, "", -1.0
	for _, m := range v.Metrics {
		if x := calRatio(m); x > top {
			top, by = x, m.Name
		}
		if m.NearThreshold {
			near = math.Max(near, calRatio(m))
		}
	}
	if old, ok := r.nearMin[key]; !ok || near < old {
		r.nearMin[key] = near
	}
	r.nearMax[key] = math.Max(r.nearMax[key], near)
	if old, ok := r.weak[key]; !ok || top < old {
		r.weak[key], r.weakBy[key] = top, fmt.Sprintf("%s (seed %d)", by, seed)
	}
}

func (r *calReport) log(t *testing.T) {
	var fans []string
	for f := range r.worst {
		fans = append(fans, f)
	}
	sort.Strings(fans)
	for _, f := range fans {
		var fams []string
		for fam := range r.worst[f] {
			fams = append(fams, fam)
		}
		sort.Strings(fams)
		var b strings.Builder
		for _, fam := range fams {
			fmt.Fprintf(&b, " %s=%.2f(s%d)", fam, r.worst[f][fam], r.worstS[f][fam])
		}
		t.Logf("fitted %-14s worst value/limit per family:%s", f, b.String())
	}
	var keys []string
	for k := range r.weak {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("mutant %-40s weakest seed: largest value/limit %.2f by %s; steady_near %.2f..%.2f over seeds",
			k, r.weak[k], r.weakBy[k], r.nearMin[k], r.nearMax[k])
	}
}

// fittedSweep fits every fan of the calibration set from its default-plan recording at each seed and checks
// the fitted parameters on the hold-out recording: they must pass (start_duty and stop_duty included, D-28,
// and every threshold-adjacent sweep point, D-31) and every mutant of them must fail.
func fittedSweep(t *testing.T, seeds []uint64) *calReport {
	rep := newCalReport()
	t.Run("seeds", func(t *testing.T) {
		for _, f := range calFans(t) {
			for _, s := range seeds {
				t.Run(fmt.Sprintf("%s/seed%d", f.name, s), func(t *testing.T) {
					t.Parallel()
					fitSeed, holdoutSeed := compare.RecordingSeeds(s)
					fitRec := calSimulate(t, f.p, measure.DefaultPlan(), fitSeed)
					holdRec := calSimulate(t, f.p, measure.HoldoutPlan(), holdoutSeed)
					base := f.p
					res, err := fit.Run(fitRec, fit.Options{Base: &base})
					if err != nil {
						t.Fatalf("fit: %v", err)
					}
					fitted := res.Params
					v, err := compare.Verify(holdRec, fitted, "fitted", compare.DefaultTolerance)
					if err != nil {
						t.Fatal(err)
					}
					rep.fitted(f.name, s, v)
					if !v.Pass {
						t.Errorf("the fitted fan fails its hold-out: %v", calFailing(v))
					}
					for _, name := range []string{"start_duty", "stop_duty"} {
						found := false
						for _, m := range v.Metrics {
							found = found || m.Name == name
						}
						if !found {
							t.Errorf("%s is not scored on the fitted fan (skipped: %v)", name, v.Skipped)
						}
					}
					for _, m := range calMutants(fitted) {
						mv, err := compare.Verify(holdRec, m.p, "mutant", compare.DefaultTolerance)
						if err != nil {
							t.Fatal(err)
						}
						rep.mutant(f.name+"/"+m.name, s, mv)
						if mv.Pass {
							t.Errorf("mutant %q of the fitted fan passes", m.name)
						} else if len(calFailing(mv)) == 0 {
							t.Errorf("mutant %q fails with no failing metric", m.name)
						}
					}
				})
			}
		}
	})
	return rep
}

// TestToleranceCalibrationFitted is the fitted-fan calibration of the provisional tolerance (D-30). The tuning
// subtest runs the tuning seeds 1..20, the acceptance subtest the disjoint seeds 21..20+N; tuning looks at the
// first only. It is the long run, switched on by SIL_ANALYZE_SEEDS >= 20.
func TestToleranceCalibrationFitted(t *testing.T) {
	if n, _ := strconv.Atoi(os.Getenv("SIL_ANALYZE_SEEDS")); n < 20 {
		t.Skip("set SIL_ANALYZE_SEEDS=20 to run the fitted-fan tolerance calibration")
	}
	t.Run("tuning", func(t *testing.T) { fittedSweep(t, compare.TuningSeeds()).log(t) })
	t.Run("acceptance", func(t *testing.T) { fittedSweep(t, compare.AcceptanceSeeds()).log(t) })
}
