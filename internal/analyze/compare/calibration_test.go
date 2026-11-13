package compare

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// Seeds (D-30). DefaultTolerance is tuned only on the tuning seeds 1..20; every test that asserts a verify
// outcome runs the disjoint acceptance seeds 21 and up. These three helpers are the one definition of both;
// 06-08's fitted calibration (package compare_test) calls them instead of redefining seeds.

// TuningSeeds are the seeds DefaultTolerance may be tuned against: 1..20, fixed.
func TuningSeeds() []uint64 {
	s := make([]uint64, 20)
	for i := range s {
		s[i] = uint64(i + 1)
	}
	return s
}

// AcceptanceSeeds are the seeds a verify outcome is asserted on: 21 .. 20+N, with N the value of
// SIL_ANALYZE_SEEDS (default 4).
func AcceptanceSeeds() []uint64 {
	n := 4
	if v, err := strconv.Atoi(os.Getenv("SIL_ANALYZE_SEEDS")); err == nil && v >= 1 {
		n = v
	}
	s := make([]uint64, n)
	for i := range s {
		s[i] = uint64(21 + i)
	}
	return s
}

// RecordingSeeds is the one definition of the recording seeds a calibration seed s uses: the fit recording
// and the hold-out recording both take s, so a tuning seed never records outside 1..20.
func RecordingSeeds(s uint64) (fit, holdout uint64) { return s, s }

// namedFan is a fan of the calibration set.
type namedFan struct {
	name string
	p    model.Params
}

// fans is the calibration set: the shipped Arctic, the deliberately different fan2 and an Arctic without
// tach noise.
func fans(t testing.TB) []namedFan {
	arctic := loadFan(t, arcticFile)
	return []namedFan{
		{"arctic", arctic},
		{"fan2", loadFan(t, fan2File)},
		{"arctic-noise0", noiseless(arctic)},
	}
}

// mutants are the D-17 / D-24 realistic mistakes of p: a fan file that is wrong in one way.
func mutants(p model.Params) []namedFan {
	edit := func(name string, f func(*model.Params)) namedFan {
		c := p.Clone()
		f(&c)
		return namedFan{name, c}
	}
	scale := func(c model.Curve) {
		for i := range c {
			c[i].RPM *= 1.1
		}
	}
	return []namedFan{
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

// family groups a metric by name for the margin report: every sweep dwell of a direction is one family, the
// threshold-adjacent points (D-31) are their own, and every t90 step is one.
func family(m Metric) string {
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

func ratio(m Metric) float64 {
	if m.Limit == 0 {
		if m.Value == 0 {
			return 0
		}
		return math.Inf(1)
	}
	return m.Value / m.Limit
}

// report collects the margins of a sweep: for every fan the worst value/limit ratio per metric family of the
// true fan (the closest to failing), and for every mutant the weakest seed, the one whose largest ratio is
// the smallest (the closest to passing).
type report struct {
	mu     sync.Mutex
	worst  map[string]map[string]float64 // fan -> family -> max ratio over seeds
	worstS map[string]map[string]uint64
	weak   map[string]float64 // fan/mutant -> min over seeds of the max ratio
	weakBy map[string]string
	// near is the steady_near family of a mutant on its own (D-31): min over seeds of the largest
	// value/limit of its threshold-adjacent points, and the largest over seeds.
	nearMin, nearMax map[string]float64
}

func newReport() *report {
	return &report{worst: map[string]map[string]float64{}, worstS: map[string]map[string]uint64{},
		weak: map[string]float64{}, weakBy: map[string]string{}, nearMin: map[string]float64{}, nearMax: map[string]float64{}}
}

func (r *report) trueFan(fan string, seed uint64, v Verdict) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.worst[fan] == nil {
		r.worst[fan], r.worstS[fan] = map[string]float64{}, map[string]uint64{}
	}
	for _, m := range v.Metrics {
		f := family(m)
		if x := ratio(m); x > r.worst[fan][f] || r.worstS[fan][f] == 0 {
			r.worst[fan][f], r.worstS[fan][f] = x, seed
		}
	}
}

func (r *report) mutant(key string, seed uint64, v Verdict) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var top float64 = -1
	var by string
	near := -1.0
	for _, m := range v.Metrics {
		if x := ratio(m); x > top {
			top, by = x, m.Name
		}
		if m.NearThreshold {
			near = max(near, ratio(m))
		}
	}
	if old, ok := r.nearMin[key]; !ok || near < old {
		r.nearMin[key] = near
	}
	r.nearMax[key] = max(r.nearMax[key], near)
	if old, ok := r.weak[key]; !ok || top < old {
		r.weak[key], r.weakBy[key] = top, fmt.Sprintf("%s (seed %d)", by, seed)
	}
}

func (r *report) log(t *testing.T) {
	var fansSorted []string
	for f := range r.worst {
		fansSorted = append(fansSorted, f)
	}
	sort.Strings(fansSorted)
	for _, f := range fansSorted {
		var fams []string
		for fam := range r.worst[f] {
			fams = append(fams, fam)
		}
		sort.Strings(fams)
		var b strings.Builder
		for _, fam := range fams {
			fmt.Fprintf(&b, " %s=%.2f(s%d)", fam, r.worst[f][fam], r.worstS[f][fam])
		}
		t.Logf("true %-14s worst value/limit per family:%s", f, b.String())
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

// sweep runs the calibration set over seeds: the hold-out plan recorded from each fan at the hold-out seed of
// RecordingSeeds, verified against the true fan (must pass) and, when withMutants, against its mutants (each
// must fail). It returns the margins it saw.
func sweep(t *testing.T, seeds []uint64, withTrue, withMutants bool) *report {
	rep := newReport()
	t.Run("seeds", func(t *testing.T) {
		for _, f := range fans(t) {
			for _, s := range seeds {
				t.Run(fmt.Sprintf("%s/seed%d", f.name, s), func(t *testing.T) {
					t.Parallel()
					_, holdout := RecordingSeeds(s)
					rec := simulate(t, f.p, measure.HoldoutPlan(), holdout)
					v := verify(t, rec, f.p)
					rep.trueFan(f.name, s, v)
					if withTrue && !v.Pass {
						t.Errorf("the true fan fails: %v", failing(v))
					}
					if !withMutants {
						return
					}
					for _, m := range mutants(f.p) {
						mv := verify(t, rec, m.p)
						rep.mutant(f.name+"/"+m.name, s, mv)
						if mv.Pass {
							t.Errorf("mutant %q passes", m.name)
						} else if len(failing(mv)) == 0 {
							t.Errorf("mutant %q fails with no failing metric", m.name)
						}
					}
				})
			}
		}
	})
	return rep
}

func TestTrueFanPasses(t *testing.T) {
	sweep(t, AcceptanceSeeds(), true, false).log(t)
}

func TestMutantsFail(t *testing.T) {
	sweep(t, AcceptanceSeeds(), false, true).log(t)
}

// TestToleranceCalibration is the tuning run of DefaultTolerance (D-30, decision A7): the tuning seeds 1..20
// only, true fans pass and every mutant fails, margins printed. It is the long run, switched on by
// SIL_ANALYZE_SEEDS >= 20.
func TestToleranceCalibration(t *testing.T) {
	if n, _ := strconv.Atoi(os.Getenv("SIL_ANALYZE_SEEDS")); n < 20 {
		t.Skip("set SIL_ANALYZE_SEEDS=20 to run the tolerance calibration on the tuning seeds 1..20")
	}
	sweep(t, TuningSeeds(), true, true).log(t)
}

// TestDutyMetricResolution pins the D-28 resolution on noise-free fans: a start or stop duty moved by two ramp
// steps scores exactly 0.02 on its metric and passes it, one moved by three steps scores 0.03 and fails.
func TestDutyMetricResolution(t *testing.T) {
	arctic := noiseless(loadFan(t, arcticFile))
	fan2 := noiseless(loadFan(t, fan2File))
	onGrid := func(d, delta float64) float64 { return math.Round((d+delta)*100) / 100 }
	for _, f := range []namedFan{{"arctic-noise0", arctic}, {"fan2-noise0", fan2}} {
		for _, s := range AcceptanceSeeds() {
			t.Run(fmt.Sprintf("%s/seed%d", f.name, s), func(t *testing.T) {
				t.Parallel()
				_, holdout := RecordingSeeds(s)
				rec := simulate(t, f.p, measure.HoldoutPlan(), holdout)
				for _, c := range []struct {
					metric string
					delta  float64
					want   float64
					pass   bool
				}{
					{"start_duty", 0.02, 0.02, true}, {"start_duty", 0.03, 0.03, false},
					{"stop_duty", 0.02, 0.02, true}, {"stop_duty", 0.03, 0.03, false},
				} {
					p := f.p.Clone()
					if c.metric == "start_duty" {
						p.StartDuty = onGrid(p.StartDuty, c.delta)
					} else {
						p.MinDuty = onGrid(p.MinDuty, c.delta)
					}
					m, ok := find(verify(t, rec, p), c.metric)
					if !ok {
						t.Errorf("%s +%g: not scored", c.metric, c.delta)
						continue
					}
					if m.Value != c.want || m.Pass != c.pass || m.Limit != 0.02 {
						t.Errorf("%s +%g: value %v limit %v pass %v, want %v, 0.02, %v", c.metric, c.delta, m.Value, m.Limit, m.Pass, c.want, c.pass)
					}
				}
			})
		}
	}
}
