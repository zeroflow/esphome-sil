package fit

import (
	"bytes"
	"context"
	"errors"
	"math"
	"reflect"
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

const arcticFile = "../../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml"

// Seeds of this file are 21 and up (D-30): DefaultTolerance is tuned on 1..20.
const fitSeed = 21

func loadFan(t *testing.T, path string) model.Params {
	t.Helper()
	p, _, err := fanlib.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// simulate records plan on a FakeBoard of p, in process: measure.Run into a buffer, read back.
func simulate(t *testing.T, p model.Params, plan recording.Plan, seed uint64, period time.Duration) *recording.Recording {
	t.Helper()
	board, err := measure.NewFakeBoard(p, 1, seed, period)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := measure.Run(context.Background(), board, plan, "fit test", &buf); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.Read(&buf, "simulated")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func within(got, want, tol float64) bool { return math.Abs(got-want) <= tol }

func TestFitArcticSmoke(t *testing.T) {
	t.Parallel() // a fit is seconds of CPU under -race; the tests share nothing
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	res, err := Run(rec, Options{Base: &arctic})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Params
	t.Logf("tau %.3f %.3f coast %.3f delay %v stop %g start %g noise %g objective %.1f evals %d",
		p.TauUp, p.TauDown, p.CoastTau, p.StartDelay, p.MinDuty, p.StartDuty, p.Tach.NoiseRPM, res.Objective, res.Evaluations)

	for _, c := range []struct {
		name      string
		got, want float64
	}{{"tau_up", p.TauUp, 1.0}, {"tau_down", p.TauDown, 2.5}, {"coast_tau", p.CoastTau, 6.0}} {
		if rel := math.Abs(c.got-c.want) / c.want; rel > 0.15 {
			t.Errorf("%s %g is %.1f %% from %g (band 15 %%)", c.name, c.got, rel*100, c.want)
		}
	}
	if d := p.StartDelay.Seconds(); !within(d, 0.4, 0.2) {
		t.Errorf("start delay %g s, want 0.4 within 0.2", d)
	}
	if p.StartDuty != 0.10 {
		t.Errorf("start duty %g, want exactly 0.10", p.StartDuty)
	}
	if !within(p.MinDuty, 0.05, 0.01) {
		t.Errorf("stop duty %g, want 0.05 within 0.01", p.MinDuty)
	}
	if !within(p.Tach.NoiseRPM, 20, 6) {
		t.Errorf("noise %g rpm, want 20 within 30 %%", p.Tach.NoiseRPM)
	}
	for name, got := range map[string]model.Curve{"curve.up": p.Curve.Up, "curve.down": p.Curve.Down} {
		want := arctic.Curve.Up
		if name == "curve.down" {
			want = arctic.Curve.Down
		}
		checked := 0
		for _, pt := range got {
			if pt.Duty < 0.15 {
				continue
			}
			checked++
			truth := want.At(pt.Duty)
			if !within(pt.RPM, truth, math.Max(30, 0.03*truth)) {
				t.Errorf("%s at duty %g: %g rpm, true %g", name, pt.Duty, pt.RPM, truth)
			}
		}
		if checked < 10 {
			t.Errorf("%s: only %d points at duty 0.15 and above: %v", name, checked, got)
		}
	}

	// Provenance of every value path but the optional dynamics.tau2_s and dynamics.lag_speed_exp, which a fit
	// without --tau2 and --lag-speed does not write.
	wantProv := map[string][2]string{
		"stop.duty": {"measured", ""}, "start.duty": {"measured", ""}, "start.delay_s": {"measured", ""},
		"dynamics.tau_up_s": {"measured", ""}, "dynamics.tau_down_s": {"measured", ""}, "dynamics.coast_tau_s": {"measured", ""},
		"curve.up": {"measured", ""}, "curve.down": {"measured", ""},
		"tach.ppr": {"assumed", ""}, "tach.noise_rpm": {"measured", ""},
		"datasheet.airflow_m3h": {"datasheet", "arctic_page"}, "datasheet.power_w": {"datasheet", "arctic_page"},
		"datasheet.ref_rpm":  {"datasheet", "arctic_page"},
		"measured.tolerance": {"assumed", ""},
	}
	paths := slices.DeleteFunc(slices.Clone(model.ValuePaths), func(s string) bool {
		return s == "dynamics.tau2_s" || s == "dynamics.lag_speed_exp"
	})
	if len(p.Provenance) != len(paths) {
		t.Fatalf("%d provenance entries, want %d", len(p.Provenance), len(paths))
	}
	for i, e := range p.Provenance {
		if e.Path != paths[i] {
			t.Errorf("provenance[%d] is %s, want %s (registry order)", i, e.Path, paths[i])
		}
		if w := wantProv[e.Path]; e.Kind != w[0] || e.Source != w[1] {
			t.Errorf("%s: %s:%s, want %s:%s", e.Path, e.Kind, e.Source, w[0], w[1])
		}
	}
	if len(res.Measured) != 9 || len(res.Copied) != 4 || len(res.Unobservable) != 0 || len(res.Warnings) != 0 {
		t.Errorf("measured %d copied %d unobservable %v warnings %v, want 9, 4, none, none",
			len(res.Measured), len(res.Copied), res.Unobservable, res.Warnings)
	}
	if !reflect.DeepEqual(p.Sources, arctic.Sources) || p.Name != arctic.Name || p.Datasheet == nil || *p.Datasheet != *arctic.Datasheet {
		t.Errorf("name, sources and datasheet are not the base's: %+v", p)
	}
	if m := p.Measured; m == nil || m.RecordingSHA256 != rec.SHA256 || m.Tolerance != "unverified" || m.Board != "fake" || m.Date != "synthetic" || m.ESPHome != "none" {
		t.Errorf("measured record %+v", m)
	}

	out, err := fanlib.Marshal(p)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	back, err := fanlib.Parse("fit", out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, p) {
		t.Errorf("the written file does not read back as the fit\n got %+v\nwant %+v", back, p)
	}
}

func TestFitNoBase(t *testing.T) {
	t.Parallel() // a fit is seconds of CPU under -race; the tests share nothing
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	// Two fits of one recording, run side by side: the result must not depend on scheduling either.
	var b Result
	var errB error
	done := make(chan struct{})
	go func() { defer close(done); b, errB = Run(rec, Options{}) }()
	a, err := Run(rec, Options{})
	<-done
	if err != nil || errB != nil {
		t.Fatal(err, errB)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("two fits of one recording differ:\n%+v\n%+v", a, b)
	}
	p := a.Params
	if p.Datasheet != nil {
		t.Errorf("Datasheet %+v, want none without --base (D-27)", p.Datasheet)
	}
	if want := "fan-analyze fit " + rec.SHA256[:12]; p.Name != want {
		t.Errorf("name %q, want %q", p.Name, want)
	}
	if p.Tach.PPR != 2 {
		t.Errorf("ppr %d, want 2", p.Tach.PPR)
	}
	if p.Measured == nil || p.Measured.RecordingSHA256 != rec.SHA256 || p.Measured.Tolerance != "unverified" {
		t.Errorf("measured record %+v", p.Measured)
	}
	var paths []string
	for _, f := range a.Unobservable {
		if f.Reason == "" {
			t.Errorf("%s is unobservable without a reason", f.Path)
		}
		paths = append(paths, f.Path)
	}
	if want := []string{"tach.ppr", "datasheet.airflow_m3h", "datasheet.power_w", "datasheet.ref_rpm"}; !slices.Equal(paths, want) {
		t.Errorf("unobservable %v, want %v", paths, want)
	}
	kinds := map[string]string{}
	for _, e := range p.Provenance {
		kinds[e.Path] = e.Kind
	}
	if kinds["tach.ppr"] != model.KindUnobservable || kinds["measured.tolerance"] != model.KindAssumed || len(kinds) != 11 {
		t.Errorf("provenance kinds %v, want tach.ppr unobservable and no datasheet entry (11 in all)", kinds)
	}
	if len(a.Copied) != 0 || len(a.Warnings) != 0 {
		t.Errorf("copied %v warnings %v, want none", a.Copied, a.Warnings)
	}
	out, err := fanlib.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "[datasheet]") {
		t.Errorf("the written file has a [datasheet] table:\n%s", out)
	}
	if _, err := fanlib.Parse("fit", out); err != nil {
		t.Errorf("the unchanged loader refuses the file: %v", err)
	}
}

func TestFitWrongPPRWarns(t *testing.T) {
	t.Parallel() // a fit is seconds of CPU under -race; the tests share nothing
	// The ratio rule itself, at its edges: exactly 1.5 and 1/1.5 are inside, the next step beyond warns.
	for _, c := range []struct {
		max, ref float64
		warn     bool
	}{
		{1800, 1200, false}, {1200, 1800, false}, {1801, 1200, true}, {1200, 1801, true},
		{1800, 1800, false}, {900, 1800, true}, {math.Nextafter(1.5, 2) * 1200, 1200, true},
	} {
		if w, got := pprWarning(c.max, c.ref); got != c.warn || (got && w.Code != "ppr_suspect") {
			t.Errorf("pprWarning(%g, %g) = %v %+v, want warning %v", c.max, c.ref, got, w, c.warn)
		}
	}

	// A base that says ppr 4 for a fan that has ppr 2: the fitted rpm is half the datasheet's.
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	wrong := arctic.Clone()
	wrong.Tach.PPR = 4
	res, err := Run(rec, Options{Base: &wrong})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || res.Warnings[0].Code != "ppr_suspect" || !strings.Contains(res.Warnings[0].Message, "(4 used)") {
		t.Errorf("warnings %+v, want one ppr_suspect naming ppr 4", res.Warnings)
	}
	if res.Params.Tach.PPR != 4 {
		t.Errorf("ppr %d, want the base's 4 (never fitted)", res.Params.Tach.PPR)
	}
}

func TestFitPlanWithoutSweeps(t *testing.T) {
	plan := recording.Plan{Name: "no-sweeps", Segments: []recording.Segment{
		{Role: recording.RoleRest, Duty: 0, DwellS: 2},
		{Role: recording.RoleStep, Duty: 0.5, DwellS: 6},
		{Role: recording.RoleRest, Duty: 0, DwellS: 2},
	}}
	rec := simulate(t, loadFan(t, arcticFile), plan, fitSeed, 100*time.Millisecond)
	_, err := Run(rec, Options{})
	var pe *ErrPlan
	if !errors.As(err, &pe) {
		t.Fatalf("error %v, want an *ErrPlan", err)
	}
	if want := []string{"sweep_up", "sweep_down", "ramp_up", "ramp_down"}; !slices.Equal(pe.Missing, want) {
		t.Errorf("missing %v, want %v", pe.Missing, want)
	}
	for _, r := range []string{"sweep_up", "sweep_down", "ramp_up", "ramp_down"} {
		if !strings.Contains(err.Error(), r) {
			t.Errorf("error %q does not name %s", err, r)
		}
	}
}

func TestNelderMeadRosenbrock(t *testing.T) {
	rosen := func(x []float64) float64 {
		var s float64
		for i := 0; i < len(x)-1; i++ {
			s += 100*(x[i+1]-x[i]*x[i])*(x[i+1]-x[i]*x[i]) + (1-x[i])*(1-x[i])
		}
		return s
	}
	const budget = 6000
	calls := 0
	x, fx, evals := NelderMead(func(x []float64) float64 { calls++; return rosen(x) }, []float64{-1.2, 1, -1.2, 1}, 0.5, budget, 1e-14)
	if evals != calls || evals > budget {
		t.Errorf("evals %d, calls %d, budget %d", evals, calls, budget)
	}
	for i, v := range x {
		if math.Abs(v-1) > 1e-6 {
			t.Errorf("x[%d] = %.9g, want 1 within 1e-6 (f %g after %d evaluations)", i, v, fx, evals)
		}
	}
	// The budget is a hard limit, also inside the first simplex and inside a shrink.
	for _, b := range []int{1, 3, 5, 6, 7, 12, 40} {
		calls = 0
		NelderMead(func(x []float64) float64 { calls++; return rosen(x) }, []float64{-1.2, 1, -1.2, 1}, 0.5, b, 1e-14)
		if calls > b {
			t.Errorf("budget %d: %d calls", b, calls)
		}
	}
}

func TestIsotonic(t *testing.T) {
	for _, c := range []struct{ in, want []float64 }{
		{[]float64{100, 300, 250, 400}, []float64{100, 275, 275, 400}},
		{[]float64{1, 2, 3}, []float64{1, 2, 3}},
		{[]float64{3, 2, 1}, []float64{2, 2, 2}},
		{[]float64{5}, []float64{5}},
		{nil, []float64{}},
		{[]float64{1, 5, 3, 3, 10}, []float64{1, 11.0 / 3, 11.0 / 3, 11.0 / 3, 10}},
	} {
		got := isotonic(c.in)
		if len(got) != len(c.want) {
			t.Fatalf("isotonic(%v) = %v", c.in, got)
		}
		for i := range got {
			if math.Abs(got[i]-c.want[i]) > 1e-12 {
				t.Errorf("isotonic(%v) = %v, want %v", c.in, got, c.want)
				break
			}
		}
	}
}

// TestObjectiveSamplePeriod (D-05): the objective works on recordings of any sample period, because the
// 100 ms of the replay is its integration step and not an assumed sample period.
func TestObjectiveSamplePeriod(t *testing.T) {
	arctic := loadFan(t, arcticFile)
	slow := arctic.Clone()
	slow.TauUp *= 2
	for _, period := range []time.Duration{50 * time.Millisecond, 200 * time.Millisecond} {
		rec := simulate(t, arctic, measure.DefaultPlan(), fitSeed, period)
		pr := newProblem(rec, 0, 2)
		from, to := pr.full()
		at := pr.sse(arctic, from, to)
		off := pr.sse(slow, from, to)
		if math.IsNaN(at) || math.IsInf(at, 0) || at <= 0 {
			t.Errorf("sample period %v: objective at the true params is %g", period, at)
		}
		if !(at < off) {
			t.Errorf("sample period %v: objective at the true params %g is not below %g at tau_up x2", period, at, off)
		}
		if n := pr.evals.Load(); n != 2 {
			t.Errorf("sample period %v: %d evaluations, want 2", period, n)
		}
	}
}

func TestSweepPointsShortDwell(t *testing.T) {
	s := time.Second
	for _, c := range []struct {
		dwell time.Duration
		want  time.Duration // 0: no window
	}{{3 * s, 2 * s}, {6 * s, 5 * s}, {30 * s, 5 * s}, {1500 * time.Millisecond, 500 * time.Millisecond}, {1 * s, 0}, {500 * time.Millisecond, 0}} {
		to := int64(100e6)
		from := to - c.dwell.Microseconds()
		w, ok := estimate.Tail(from, to, 5*s)
		switch {
		case c.want == 0 && ok:
			t.Errorf("dwell %v: window %+v, want none", c.dwell, w)
		case c.want > 0 && (!ok || w.To != to || w.To-w.From != c.want.Microseconds()):
			t.Errorf("dwell %v: window %+v (%v), want [To-%v, To]", c.dwell, w, ok, c.want)
		}
	}

	// A series at 600 rpm (ppr 2: 20 pulses/s) for 10 s, then 1500 rpm (50 pulses/s) in the 3 s sweep_up dwell.
	var c estimate.Counts
	n := 0.0
	for k := 0; k <= 130; k++ {
		c.T = append(c.T, int64(k)*100_000)
		c.N = append(c.N, n)
		if k < 100 {
			n += 2
		} else {
			n += 5
		}
	}
	spans := []recording.Span{
		{Seg: 0, Role: recording.RoleRest, Duty: 0.2, From: 0, To: 10_000_000},
		{Seg: 1, Role: recording.RoleSweepUp, Duty: 0.5, From: 10_000_000, To: 13_000_000},
	}
	up, down, err := sweepPoints(c, spans, 2)
	if err != nil || len(down) != 0 || len(up) != 1 {
		t.Fatalf("sweepPoints: up %v down %v err %v", up, down, err)
	}
	if math.Abs(up[0].rpm-1500) > 1e-9 || up[0].duty != 0.5 {
		t.Errorf("3 s dwell read %v, want 1500 rpm at duty 0.5 (an unclamped 5 s tail reads 1140)", up[0])
	}

	// Points below 60 rpm are dropped, equal duties are averaged, the lists are sorted by duty.
	slowC := estimate.Counts{T: []int64{0, 40_000_000}, N: []float64{0, 40}} // 60 rpm at ppr 2 would be 2 pulses/s
	spans = []recording.Span{
		{Seg: 0, Role: recording.RoleSweepDown, Duty: 0.3, From: 0, To: 10_000_000},
		{Seg: 1, Role: recording.RoleSweepDown, Duty: 0.2, From: 10_000_000, To: 20_000_000},
		{Seg: 2, Role: recording.RoleTop, Duty: 1, From: 20_000_000, To: 30_000_000},
		{Seg: 3, Role: recording.RoleSweepDown, Duty: 1, From: 30_000_000, To: 40_000_000},
	}
	_, down, err = sweepPoints(slowC, spans, 2) // one pulse a second: 30 rpm
	if err != nil || len(down) != 0 {
		t.Errorf("30 rpm dwells: down %v err %v, want none", down, err)
	}
	fastC := estimate.Counts{T: []int64{0, 40_000_000}, N: []float64{0, 40 * 5}} // 150 rpm
	_, down, err = sweepPoints(fastC, spans, 2)
	if err != nil || len(down) != 3 || down[0].duty != 0.2 || down[2].duty != 1 || math.Abs(down[2].rpm-150) > 1e-9 {
		t.Errorf("down %v err %v, want 3 points sorted by duty with the two duty-1 dwells averaged", down, err)
	}

	// A 1 s sweep_up dwell in a recorded plan fails with the segment named, before any replay.
	plan := recording.Plan{Name: "short-dwell", Segments: []recording.Segment{
		{Role: recording.RoleRest, Duty: 0, DwellS: 2},
		{Role: recording.RoleRampUp, Duty: 0.2, DwellS: 6},
		{Role: recording.RoleSweepUp, Duty: 0.5, DwellS: 1},
		{Role: recording.RoleSweepDown, Duty: 0.5, DwellS: 6},
		{Role: recording.RoleRampDown, Duty: 0.1, DwellS: 6},
	}}
	rec := simulate(t, loadFan(t, arcticFile), plan, fitSeed, 100*time.Millisecond)
	_, err = Run(rec, Options{})
	var pe *ErrPlan
	if !errors.As(err, &pe) || pe.Segment != 3 || pe.Role != recording.RoleSweepUp {
		t.Fatalf("error %v, want an *ErrPlan for segment 3, sweep_up", err)
	}
	if !strings.Contains(err.Error(), "segment 3") || !strings.Contains(err.Error(), "sweep_up") {
		t.Errorf("message %q does not name segment 3 and sweep_up", err)
	}
}
