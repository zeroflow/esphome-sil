package fit

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const noctuaFile = "../../../testdata/fans-v2/analyze-noctua.toml"
const fan2File = "../../../testdata/fans-v2/analyze-fan2.toml"

// fitted is one recording and its fit, computed once and shared by the tests that need it (a fit costs
// seconds of CPU under -race).
type fitted struct {
	rec *recording.Recording
	res Result
	err error
}

var (
	fitCacheMu sync.Mutex
	fitCache   = map[string]*fitEntry{}
)

type fitEntry struct {
	once sync.Once
	v    fitted
}

// cachedFit records plan on the fan at path with seed and fits it with the fan itself as the base; the
// same key is fitted once per test binary.
func cachedFit(t *testing.T, path string, plan recording.Plan, seed uint64) fitted {
	t.Helper()
	key := fmt.Sprintf("%s|%s|%d", path, plan.Name, seed)
	fitCacheMu.Lock()
	e := fitCache[key]
	if e == nil {
		e = &fitEntry{}
		fitCache[key] = e
	}
	fitCacheMu.Unlock()
	e.once.Do(func() {
		truth := loadFan(t, path)
		e.v.rec = simulate(t, truth, plan, seed, 100*time.Millisecond)
		e.v.res, e.v.err = Run(e.v.rec, Options{Base: &truth})
	})
	if e.v.err != nil {
		t.Fatal(e.v.err)
	}
	return e.v
}

func byPath(ids []Ident) map[string]Ident {
	m := map[string]Ident{}
	for _, id := range ids {
		m[id.Path] = id
	}
	return m
}

func unobservableReason(res Result, path string) (string, bool) {
	for _, f := range res.Unobservable {
		if f.Path == path {
			return f.Reason, true
		}
	}
	return "", false
}

func provKind(p model.Params, path string) string {
	for _, e := range p.Provenance {
		if e.Path == path {
			return e.Kind
		}
	}
	return ""
}

// assertUnobservable checks one path comes out unobservable: provenance, a reason, not measured, and
// flat in the identifiability list when flat is true.
func assertUnobservable(t *testing.T, res Result, path string) {
	t.Helper()
	if k := provKind(res.Params, path); k != model.KindUnobservable {
		t.Errorf("%s provenance %q, want unobservable", path, k)
	}
	if reason, ok := unobservableReason(res, path); !ok || strings.TrimSpace(reason) == "" {
		t.Errorf("%s is not in Unobservable with a reason (%q, %v)", path, reason, ok)
	}
	if slices.Contains(res.Measured, path) {
		t.Errorf("%s is in Measured", path)
	}
}

func TestIdentifyArcticAllIdentified(t *testing.T) {
	t.Parallel()
	f := cachedFit(t, arcticFile, measure.DefaultPlan(), fitSeed)
	ids, err := Identify(f.rec, f.res.Params, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"stop.duty", "start.duty", "start.delay_s", "dynamics.tau_up_s", "dynamics.tau_down_s", "dynamics.coast_tau_s"}
	var got []string
	for _, id := range ids {
		got = append(got, id.Path)
		if math.Max(id.DeltaLo, id.DeltaHi) < FlatDelta || id.Flat {
			t.Errorf("%s: delta %.1f / %.1f flat %v (%s), want identified (>= %d noise variances)", id.Path, id.DeltaLo, id.DeltaHi, id.Flat, id.Reason, FlatDelta)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("paths %v, want %v (registry order)", got, want)
	}
}

func TestIdentifyFlatCoastOnHoldFan(t *testing.T) {
	t.Parallel()
	f := cachedFit(t, noctuaFile, measure.DefaultPlan(), fitSeed)
	ids, err := Identify(f.rec, f.res.Params, 2)
	if err != nil {
		t.Fatal(err)
	}
	m := byPath(ids)
	coast, ok := m["dynamics.coast_tau_s"]
	if !ok {
		t.Fatalf("no coast_tau entry in %+v", ids)
	}
	if coast.DeltaLo != 0 || coast.DeltaHi != 0 || !coast.Flat || coast.Reason == "" {
		t.Errorf("coast_tau on a fan that never stops: %+v, want delta exactly 0 on both sides, flat, with a reason", coast)
	}
	for _, p := range []string{"stop.duty", "start.duty"} {
		if _, ok := m[p]; ok {
			t.Errorf("a hold fan has no %s to test, got %+v", p, m[p])
		}
	}
	for _, p := range []string{"dynamics.tau_up_s", "dynamics.tau_down_s"} {
		if id := m[p]; id.Flat {
			t.Errorf("%s of the Noctua is flat: %+v", p, id)
		}
	}
}

func TestFitHoldFan(t *testing.T) {
	t.Parallel()
	truth := loadFan(t, noctuaFile)
	f := cachedFit(t, noctuaFile, measure.DefaultPlan(), fitSeed)
	res, p := f.res, f.res.Params
	if p.MinDuty != 0 || p.BelowMin != "hold" {
		t.Errorf("stop duty %g below_min %q, want 0 and hold", p.MinDuty, p.BelowMin)
	}
	if k := provKind(p, "stop.duty"); k != model.KindMeasured {
		t.Errorf("stop.duty provenance %q, want measured (the fan was seen not to stop)", k)
	}
	for name, c := range map[string]model.Curve{"curve.up": p.Curve.Up, "curve.down": p.Curve.Down} {
		if len(c) == 0 || c[0].Duty != 0 || !within(c[0].RPM, 450, 30) {
			t.Errorf("%s starts %v, want duty 0 within 30 rpm of 450", name, c)
		}
	}
	if p.StartDuty != truth.StartDuty || p.StartDelay != truth.StartDelay || p.CoastTau != truth.CoastTau {
		t.Errorf("start %g delay %v coast %g, want the base's %g %v %g", p.StartDuty, p.StartDelay, p.CoastTau, truth.StartDuty, truth.StartDelay, truth.CoastTau)
	}
	for _, path := range []string{"start.duty", "start.delay_s", "dynamics.coast_tau_s"} {
		assertUnobservable(t, res, path)
	}
	if r, _ := unobservableReason(res, "start.duty"); !strings.Contains(r, "never stops") {
		t.Errorf("start.duty reason %q does not say the fan never stops", r)
	}
	for name, c := range []struct {
		path      string
		got, want float64
	}{{"tau_up", p.TauUp, truth.TauUp}, {"tau_down", p.TauDown, truth.TauDown}} {
		_ = name
		if rel := math.Abs(c.got-c.want) / c.want; rel > 0.15 {
			t.Errorf("%s %g is %.1f %% from %g (band 15 %%)", c.path, c.got, rel*100, c.want)
		}
	}
	for _, path := range []string{"dynamics.tau_up_s", "dynamics.tau_down_s", "stop.duty"} {
		if !slices.Contains(res.Measured, path) {
			t.Errorf("%s is not measured: %v", path, res.Measured)
		}
	}
	out, err := fanlib.Marshal(p)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if _, err := fanlib.Parse("fit", out); err != nil {
		t.Errorf("the loader refuses the fit: %v\n%s", err, out)
	}
}

// flatPlanFile is a plan in which the fan never coasts and never crosses its stop duty: the ramp down ends
// at 0.06 and a lead-in at 0.5 follows, with no rest at duty 0.
func flatPlanFile(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("name = \"no-coast\"\n")
	seg := func(role string, duty, dwell float64) {
		fmt.Fprintf(&b, "\n[[segment]]\nrole = %q\nduty = %v\ndwell_s = %v\n", role, duty, dwell)
	}
	seg("rest", 0, 20)
	for k := 2; k <= 30; k++ {
		seg("ramp_up", float64(k)/100, 6)
	}
	seg("top", 1.0, 20)
	for _, d := range []float64{0.9, 0.8, 0.7, 0.6, 0.5, 0.4, 0.3} {
		seg("sweep_down", d, 15)
	}
	for _, d := range []float64{0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 1.0} {
		seg("sweep_up", d, 15)
	}
	for _, d := range []float64{0.3, 0.7, 0.4, 0.9} {
		seg("step", d, 15)
	}
	for k := 30; k >= 6; k-- {
		seg("ramp_down", float64(k)/100, 6)
	}
	seg("lead", 0.5, 20)
	path := filepath.Join(t.TempDir(), "no-coast.toml")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFitFlatParameterIsUnobservable(t *testing.T) {
	t.Parallel()
	arctic := loadFan(t, arcticFile)
	plan, err := measure.LoadPlanFile(flatPlanFile(t), 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	rec := simulate(t, arctic, plan, fitSeed, 100*time.Millisecond)
	res, err := Run(rec, Options{Base: &arctic})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Params
	for _, path := range []string{"dynamics.coast_tau_s", "stop.duty"} {
		assertUnobservable(t, res, path)
		if id, ok := byPath(res.Identifiability)[path]; !ok || !id.Flat {
			t.Errorf("%s: identifiability %+v, want a flat entry", path, id)
		}
	}
	if p.CoastTau != arctic.CoastTau || p.MinDuty != arctic.MinDuty {
		t.Errorf("coast %g stop %g, want the base's %g and %g kept", p.CoastTau, p.MinDuty, arctic.CoastTau, arctic.MinDuty)
	}
	for _, path := range []string{"dynamics.tau_up_s", "dynamics.tau_down_s", "start.duty"} {
		if slices.Contains(res.Measured, path) == false {
			t.Errorf("%s was observable in this plan but is not measured: %v", path, res.Measured)
		}
	}
	// Unobservable is in registry order, and no flat path is ever measured.
	idx := func(f Finding) int { return slices.Index(model.ValuePaths, f.Path) }
	if !slices.IsSortedFunc(res.Unobservable, func(a, b Finding) int { return idx(a) - idx(b) }) {
		t.Errorf("unobservable %+v is not in registry order", res.Unobservable)
	}
	for _, id := range res.Identifiability {
		if id.Flat && slices.Contains(res.Measured, id.Path) {
			t.Errorf("%s is flat and measured", id.Path)
		}
	}
}

// TestNeverStopsNeedsASteadyRest: a rest that is still coasting down (the 99 s mini plan's 10 s rest after a
// sweep at 0.3) is not a floor, a rest that holds its rate is, and a stopped fan is neither.
func TestNeverStopsNeedsASteadyRest(t *testing.T) {
	spans := []recording.Span{
		{Seg: 0, Role: recording.RoleSweepDown, Duty: 0.3, From: 0, To: 10_000_000},
		{Seg: 1, Role: recording.RoleRest, Duty: 0, From: 10_000_000, To: 20_000_000},
	}
	series := func(rate func(sec float64) float64) estimate.Counts { // ppr 2: pulses/s = rpm/30
		var c estimate.Counts
		n := 0.0
		for k := 0; k <= 200; k++ {
			c.T = append(c.T, int64(k)*100_000)
			c.N = append(c.N, n)
			n += rate(float64(k)/10) / 30 * 0.1
		}
		return c
	}
	for _, c := range []struct {
		name  string
		rate  func(float64) float64
		floor float64 // 0: not a never-stops fan
	}{
		{"flat 450 rpm", func(float64) float64 { return 450 }, 450},
		{"coasting from 600 rpm with a 6 s tau", func(s float64) float64 {
			if s < 10 {
				return 600
			}
			return 600 * math.Exp(-(s-10)/6)
		}, 0},
		{"stopped", func(s float64) float64 {
			if s < 10 {
				return 600
			}
			return 0
		}, 0},
		{"slow flat 40 rpm", func(float64) float64 { return 40 }, 0},
	} {
		floor, ok := neverStops(series(c.rate), spans, 2)
		if (c.floor > 0) != ok || (ok && math.Abs(floor-c.floor) > 1) {
			t.Errorf("%s: neverStops = %g, %v, want floor %g", c.name, floor, ok, c.floor)
		}
	}
}
