package cli

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	fan2Fan = "../../testdata/fans-v2/analyze-fan2.toml"
	// holdoutDwells is the number of sweep dwells of the built-in hold-out plan: 10 up and 9 down (D-31).
	holdoutDwells = 19
	chainRamp     = 0.01
	chainEps      = 1e-9
)

// chainCurveBand is the band a fitted curve point must lie in around the true curve (D-22, D-23, D-29): a
// point within one ramp step of the true start or stop duty gets max(60 rpm, 10 %) of the true rpm, every
// other point max(30 rpm, 3 %). It is the rule of curveBand in package fit's recovery test, copied because a
// _test.go helper of another package cannot be imported.
func chainCurveBand(duty, trueRPM float64, truth model.Params) float64 {
	if math.Abs(duty-truth.StartDuty) <= chainRamp+chainEps || math.Abs(duty-truth.MinDuty) <= chainRamp+chainEps {
		return math.Max(60, 0.10*trueRPM)
	}
	return math.Max(30, 0.03*trueRPM)
}

// chainMutants are the D-17 mistakes of a fitted file, as functions on its parameters.
func chainMutants() []struct {
	name string
	edit func(*model.Params)
} {
	scale := func(c model.Curve) {
		for i := range c {
			c[i].RPM *= 1.1
		}
	}
	return []struct {
		name string
		edit func(*model.Params)
	}{
		{"tau_up x2", func(p *model.Params) { p.TauUp *= 2 }},
		{"start delay +1 s", func(p *model.Params) { p.StartDelay += time.Second }},
		{"curves +10 %", func(p *model.Params) {
			scale(p.Curve.Up)
			scale(p.Curve.Down)
			p.MinRPM *= 1.1
			p.MaxRPM *= 1.1
		}},
		{"up and down curves swapped", func(p *model.Params) { p.Curve.Up, p.Curve.Down = p.Curve.Down, p.Curve.Up }},
		{"ppr x2", func(p *model.Params) { p.Tach.PPR *= 2 }},
	}
}

// metricsByName indexes the metrics of a verify result.
func metricsByName(t *testing.T, o map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, x := range o["metrics"].([]any) {
		m := x.(map[string]any)
		out[m["name"].(string)] = m
	}
	return out
}

// TestFanAnalyzeChain runs the whole offline chain through the CLI on synthetic fans, with no hardware
// (SC1-SC5): simulate the true fan with the default plan, fit it with the true file as the base, simulate the
// hold-out plan with another seed, verify the fitted file on it, apply the D-17 mistakes to the fitted file
// and report. Seeds 21 and 22 only (D-30): 1..20 are the DefaultTolerance tuning set.
func TestFanAnalyzeChain(t *testing.T) {
	cases := []struct {
		name  string
		fan   string
		seed  int
		never bool     // the never-stops fan (D-10)
		near  []string // threshold-adjacent steady metrics of the hold-out plan (D-31)
	}{
		{"arctic_seed21", arcticFan, 21, false, []string{"steady_up_0.12"}},
		{"arctic_seed22", arcticFan, 22, false, []string{"steady_up_0.12"}},
		{"fan2_seed21", fan2Fan, 21, false, []string{"steady_up_0.18", "steady_down_0.12"}},
		{"fan2_seed22", fan2Fan, 22, false, []string{"steady_up_0.18", "steady_down_0.12"}},
		{"noctua_seed21", noctuaFan, 21, true, []string{"steady_up_0.18"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			rec, ho, fit := filepath.Join(dir, "rec.ndjson"), filepath.Join(dir, "ho.ndjson"), filepath.Join(dir, "fit.toml")
			seed, holdSeed := strconv.Itoa(c.seed), strconv.Itoa(c.seed+100)
			for _, step := range [][]string{
				{"fan-analyze", "simulate", c.fan, "--plan", "default", "--seed", seed, "--out", rec},
				{"fan-analyze", "fit", rec, "--base", c.fan, "--out", fit},
				{"fan-analyze", "simulate", c.fan, "--plan", "holdout", "--seed", holdSeed, "--out", ho},
			} {
				if r := run(t, step...); r.exit != 0 {
					t.Fatalf("%v: exit %d: %s %s", step[:2], r.exit, r.stdout, r.stderr)
				}
			}
			truth, _, err := fanlib.LoadFile(c.fan)
			if err != nil {
				t.Fatal(err)
			}
			fitted, _, err := fanlib.LoadFile(fit)
			if err != nil {
				t.Fatalf("the fitted file does not load: %v", err)
			}

			// verify of the fitted file on its hold-out recording passes (SC3, SC4).
			v := run(t, "fan-analyze", "verify", fit, ho)
			if v.exit != 0 {
				t.Fatalf("verify: exit %d: %s %s", v.exit, v.stdout, v.stderr)
			}
			o := v.object(t)
			if o["pass"] != true || o["holdout"] != true {
				t.Fatalf("pass %v holdout %v: %.300s", o["pass"], o["holdout"], v.stdout)
			}
			names := metricsByName(t, o)

			// D-28: the fit and verify duty resolutions agree.
			skipped := map[string]bool{}
			for _, s := range o["skipped"].([]any) {
				skipped[s.(map[string]any)["name"].(string)] = true
			}
			for _, n := range []string{"start_duty", "stop_duty"} {
				m := names[n]
				switch {
				case m == nil && c.never && skipped[n]:
				case m == nil:
					t.Errorf("%s is neither a metric nor (for the never-stops fan) skipped: skipped %v", n, o["skipped"])
				case m["pass"] != true || m["value"].(float64) > 0.02+chainEps:
					t.Errorf("%s = %v, want a pass with a value of at most 0.02 (two ramp steps, D-28)", n, m)
				}
			}

			// D-31: every sweep point is scored, the threshold-adjacent ones with the relaxed limit.
			steady := 0
			for n := range names {
				if strings.HasPrefix(n, "steady_up_") || strings.HasPrefix(n, "steady_down_") {
					steady++
				}
			}
			if steady != holdoutDwells {
				t.Errorf("%d steady_ metrics, want %d (one per sweep dwell of the hold-out plan)", steady, holdoutDwells)
			}
			for _, s := range o["skipped"].([]any) {
				if n := s.(map[string]any)["name"].(string); strings.HasPrefix(n, "steady_") {
					t.Errorf("%s is skipped: %v", n, s)
				}
			}
			for _, n := range c.near {
				m := names[n]
				switch {
				case m == nil:
					t.Errorf("%s is not scored", n)
				case m["near_threshold"] != true:
					t.Errorf("%s = %v, want near_threshold true", n, m)
				case m["pass"] != true:
					t.Errorf("%s = %v, want a pass", n, m)
				}
			}
			for n, m := range names {
				if m["near_threshold"] == true && !slices.Contains(c.near, n) {
					t.Errorf("%s is near_threshold but the chain does not expect it: %v", n, m)
				}
			}

			if c.never {
				// The never-stops fan keeps start.duty, start.delay_s and coast_tau_s unobservable (D-10, D-25).
				f := run(t, "fan-analyze", "fit", rec, "--base", c.fan, "--out", filepath.Join(dir, "fit2.toml"))
				if f.exit != 0 {
					t.Fatalf("fit: exit %d: %s %s", f.exit, f.stdout, f.stderr)
				}
				unobs := map[string]bool{}
				for _, u := range f.object(t)["unobservable"].([]any) {
					unobs[u.(map[string]any)["path"].(string)] = true
				}
				for _, path := range []string{"start.duty", "start.delay_s", "dynamics.coast_tau_s"} {
					if !unobs[path] {
						t.Errorf("%s is not unobservable in the fit of a fan that never stops: %v", path, f.object(t)["unobservable"])
					}
				}
			} else {
				// D-22, D-23, D-29: the fitted values lie in the bands of the true fan.
				for _, x := range []struct {
					name      string
					got, want float64
				}{{"tau_up", fitted.TauUp, truth.TauUp}, {"tau_down", fitted.TauDown, truth.TauDown}, {"coast_tau", fitted.CoastTau, truth.CoastTau}} {
					if rel := math.Abs(x.got-x.want) / x.want; rel > 0.15 {
						t.Errorf("%s %g is %.1f %% from %g (band 15 %%)", x.name, x.got, rel*100, x.want)
					}
				}
				if d, want := fitted.StartDelay.Seconds(), truth.StartDelay.Seconds(); math.Abs(d-want) > 0.2+chainEps {
					t.Errorf("start delay %g s, true %g (band 0.2 s)", d, want)
				}
				if math.Abs(fitted.StartDuty-truth.StartDuty) > chainRamp+chainEps || math.Abs(fitted.MinDuty-truth.MinDuty) > chainRamp+chainEps {
					t.Errorf("start/stop duty %g/%g, true %g/%g (band one ramp step)", fitted.StartDuty, fitted.MinDuty, truth.StartDuty, truth.MinDuty)
				}
				for dir, cv := range map[string]struct{ got, want model.Curve }{
					"up": {fitted.Curve.Up, truth.Curve.Up}, "down": {fitted.Curve.Down, truth.Curve.Down},
				} {
					for _, pt := range cv.got {
						want := cv.want.At(pt.Duty)
						if band := chainCurveBand(pt.Duty, want, truth); math.Abs(pt.RPM-want) > band+chainEps {
							t.Errorf("curve.%s at duty %g: %g rpm, true %g, off by %.0f rpm, band %.0f rpm", dir, pt.Duty, pt.RPM, want, pt.RPM-want, band)
						}
					}
				}

				// D-17: every mistake applied to the fitted file fails verify.
				for i, m := range chainMutants() {
					mp := fitted.Clone()
					m.edit(&mp)
					b, err := fanlib.Marshal(mp)
					if err != nil {
						t.Fatalf("%s: %v", m.name, err)
					}
					path := filepath.Join(dir, fmt.Sprintf("mutant%d.toml", i))
					if err := os.WriteFile(path, b, 0o644); err != nil {
						t.Fatal(err)
					}
					mv := run(t, "fan-analyze", "verify", path, ho)
					if mv.exit != 1 {
						t.Errorf("mutant %q: exit %d, want 1: %.200s", m.name, mv.exit, mv.stdout)
						continue
					}
					if mo := mv.object(t); mo["pass"] != false || mo["code"] != "tolerance_exceeded" {
						t.Errorf("mutant %q: verdict %.200s, want pass false and code tolerance_exceeded", m.name, mv.stdout)
					}
				}
			}

			// report: verdict pass and a page with no network reference (SC5).
			out := filepath.Join(dir, "report.html")
			r := run(t, "fan-analyze", "report", "--fit", rec, "--holdout", ho, "--base", c.fan, fit, "--out", out)
			if r.exit != 0 {
				t.Fatalf("report: exit %d: %s %s", r.exit, r.stdout, r.stderr)
			}
			if ro := r.object(t); ro["verdict"] != "pass" || ro["holdout"] != true {
				t.Errorf("report result = %v, want verdict pass and holdout true", ro)
			}
			page := string(readFile(t, out))
			for _, bad := range []string{"http://", "https://"} {
				if strings.Contains(page, bad) {
					t.Errorf("report.html contains %q", bad)
				}
			}
		})
	}
}
