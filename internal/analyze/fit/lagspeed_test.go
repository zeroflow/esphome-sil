package fit

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
)

// TestFitRecoversLagSpeedExp is round 3 of OpenSpec p12-pro-model: a two-lag fan whose lags grow at low speed
// (k 0.5), simulated on the cal-rich c1 plan, is fitted with Options.Tau2 and Options.LagSpeed; the lags come
// back within 15 % and k within 0.1.
func TestFitRecoversLagSpeedExp(t *testing.T) {
	if testing.Short() || raceOn {
		t.Skip("a 100 min plan: seconds of replay per evaluation (about 5 min under -race)")
	}
	t.Parallel()
	truth := loadFan(t, calDir+"fit-c1-r1.toml")
	truth.TauUp, truth.TauDown, truth.Tau2, truth.LagSpeedExp = 2.5, 2.8, 0.8, 0.5
	plan, err := measure.LoadPlanFile(calDir+"plan-rich-c1.toml", 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	rec := simulate(t, truth, plan, fitSeed, 50*time.Millisecond)
	res, err := Run(rec, Options{Base: &truth, Tau2: true, LagSpeed: true})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Params
	t.Logf("tau_up %.3f tau_down %.3f tau2 %.3f k %.3f coast %.3f delay %v objective %.1f evals %d",
		p.TauUp, p.TauDown, p.Tau2, p.LagSpeedExp, p.CoastTau, p.StartDelay, res.Objective, res.Evaluations)
	for _, c := range []struct {
		name      string
		got, want float64
	}{{"tau_up", p.TauUp, truth.TauUp}, {"tau_down", p.TauDown, truth.TauDown}, {"tau2", p.Tau2, truth.Tau2}} {
		if math.Abs(c.got-c.want) > 0.15*c.want {
			t.Errorf("%s %.3f, true %.3f: more than 15 %% off", c.name, c.got, c.want)
		}
	}
	if math.Abs(p.LagSpeedExp-truth.LagSpeedExp) > 0.1 {
		t.Errorf("lag_speed_exp %.3f, true %.3f: more than 0.1 off", p.LagSpeedExp, truth.LagSpeedExp)
	}
	if !slices.Contains(res.Measured, "dynamics.lag_speed_exp") {
		t.Errorf("lag_speed_exp not measured: measured %v, unobservable %v", res.Measured, res.Unobservable)
	}
}

// TestFitLagSpeedOnASpeedFreeFan: on the synthetic Arctic, whose lags do not depend on speed, the fit with
// Options.LagSpeed finds k near 0 and keeps the taus within the recovery band.
func TestFitLagSpeedOnASpeedFreeFan(t *testing.T) {
	t.Parallel()
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	res, err := Run(rec, Options{Base: &arctic, LagSpeed: true})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Params
	t.Logf("tau_up %.3f tau_down %.3f k %.3f delay %v", p.TauUp, p.TauDown, p.LagSpeedExp, p.StartDelay)
	if p.LagSpeedExp > 0.15 {
		t.Errorf("lag_speed_exp %.3f on a fan without one, want at most 0.15", p.LagSpeedExp)
	}
	for _, c := range []struct {
		name      string
		got, want float64
	}{{"tau_up", p.TauUp, arctic.TauUp}, {"tau_down", p.TauDown, arctic.TauDown}} {
		if math.Abs(c.got-c.want) > TauBand*c.want {
			t.Errorf("%s %.3f, true %.3f: outside the %.0f %% band", c.name, c.got, c.want, 100*TauBand)
		}
	}
}
