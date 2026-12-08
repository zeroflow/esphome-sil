package fit

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const calDir = "../../../analyze/calibration/arctic-p12-pro-pst-ln/"

// TestFitRecoversTau2 is task 7.3 of OpenSpec p12-pro-model: a two-lag fan, simulated on the cal-rich c1
// plan, is fitted with Options.Tau2 and both lags come back within 15 %.
func TestFitRecoversTau2(t *testing.T) {
	if testing.Short() || raceOn {
		t.Skip("a 100 min plan: seconds of replay per evaluation (about 5 min under -race)")
	}
	t.Parallel()
	truth := loadFan(t, calDir+"fit-c1-r1.toml")
	truth.TauUp, truth.TauDown, truth.Tau2 = 3.5, 3.8, 1.5
	plan, err := measure.LoadPlanFile(calDir+"plan-rich-c1.toml", 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	rec := simulate(t, truth, plan, fitSeed, 50*time.Millisecond)
	res, err := Run(rec, Options{Base: &truth, Tau2: true})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Params
	t.Logf("tau_up %.3f tau_down %.3f tau2 %.3f coast %.3f delay %v objective %.1f evals %d",
		p.TauUp, p.TauDown, p.Tau2, p.CoastTau, p.StartDelay, res.Objective, res.Evaluations)
	for _, c := range []struct {
		name      string
		got, want float64
	}{{"tau_up", p.TauUp, truth.TauUp}, {"tau_down", p.TauDown, truth.TauDown}, {"tau2", p.Tau2, truth.Tau2}} {
		if math.Abs(c.got-c.want) > 0.15*c.want {
			t.Errorf("%s %.3f, true %.3f: more than 15 %% off", c.name, c.got, c.want)
		}
	}
	if !slices.Contains(res.Measured, "dynamics.tau2_s") {
		t.Errorf("tau2 not measured: measured %v, unobservable %v", res.Measured, res.Unobservable)
	}
}

// TestFitTau2OneLagFan: on a one-lag fan with a 1 s tau_up a short second lag is almost the same response
// (tau_up 0.84 s plus tau2 0.17 s on seed 21), which is why Options.Tau2 is opt-in. What holds is that the fit
// invents no extra lag: each total lag (tau + tau2, the mean delay of two lags in series) stays within 15 %
// of the true tau, and tau2 stays well below tau_up. tau2 has a provenance entry either way.
func TestFitTau2OneLagFan(t *testing.T) {
	t.Parallel()
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	res, err := Run(rec, Options{Base: &arctic, Tau2: true})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Params
	t.Logf("tau_up %.3f tau_down %.3f tau2 %.3f delay %v", p.TauUp, p.TauDown, p.Tau2, p.StartDelay)
	for _, c := range []struct {
		name      string
		got, want float64
	}{{"tau_up + tau2", p.TauUp + p.Tau2, arctic.TauUp}, {"tau_down + tau2", p.TauDown + p.Tau2, arctic.TauDown}} {
		if math.Abs(c.got-c.want) > 0.15*c.want {
			t.Errorf("%s %.3f, true %.3f: more than 15 %% off", c.name, c.got, c.want)
		}
	}
	if p.Tau2 > 0.3*p.TauUp {
		t.Errorf("tau2 %.3f against tau_up %.3f: a one-lag fan grew a second lag", p.Tau2, p.TauUp)
	}
	if !slices.ContainsFunc(p.Provenance, func(e model.ProvEntry) bool { return e.Path == "dynamics.tau2_s" }) {
		t.Errorf("no provenance entry for dynamics.tau2_s with Options.Tau2")
	}
}
