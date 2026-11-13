package measure

import (
	"bytes"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	fan2Path   = "../../../testdata/fans-v2/analyze-fan2.toml"
	noctuaPath = "../../../testdata/fans-v2/analyze-noctua.toml"
)

// TestFixtureValues pins the D-25 values the later analysis tests rely on: a deliberately different fan
// (ppr 4, more noise, a slower coast, a long start delay) and a never-stops fan whose values are a pinned
// copy of the shipped Noctua, so a later edit of fans/ cannot change what 06-05..06-08 test against.
func TestFixtureValues(t *testing.T) {
	f := loadFan(t, fan2Path)
	if f.Tach.PPR != 4 || f.Tach.NoiseRPM != 25 || f.CoastTau != 8 || f.StartDelay != 900*time.Millisecond ||
		f.StartDuty != 0.18 || f.MinDuty != 0.12 || f.BelowMin != "stop" || f.TauUp != 2.2 || f.TauDown != 4.0 {
		t.Errorf("fan2 = ppr %d noise %g coast %g delay %s start %g stop %g below %q tau %g/%g",
			f.Tach.PPR, f.Tach.NoiseRPM, f.CoastTau, f.StartDelay, f.StartDuty, f.MinDuty, f.BelowMin, f.TauUp, f.TauDown)
	}
	if f.MaxRPM != 2900 || f.Datasheet == nil || f.Datasheet.RefRPM != 2900 || f.Datasheet.AirflowM3h != 150 || f.Datasheet.PowerW != 3 {
		t.Errorf("fan2 max %g datasheet %+v", f.MaxRPM, f.Datasheet)
	}

	n := loadFan(t, noctuaPath)
	if n.MinDuty != 0 || n.BelowMin != "hold" || n.StartDuty != 0.20 || n.StartDelay != 0 || n.TauUp != 1.0 ||
		n.TauDown != 2.5 || n.CoastTau != 6.0 || n.Tach.PPR != 2 || n.Tach.NoiseRPM != 20 {
		t.Errorf("noctua = stop %g below %q start %g delay %s tau %g/%g coast %g ppr %d noise %g",
			n.MinDuty, n.BelowMin, n.StartDuty, n.StartDelay, n.TauUp, n.TauDown, n.CoastTau, n.Tach.PPR, n.Tach.NoiseRPM)
	}
	for dir, c := range map[string]model.Curve{"up": n.Curve.Up, "down": n.Curve.Down} {
		if len(c) == 0 || c[0].Duty != 0 || c[0].RPM != 450 || c[len(c)-1].RPM != 2000 {
			t.Errorf("noctua curve %s = %v, want a 450 rpm floor at duty 0 and 2000 rpm at the top", dir, c)
		}
	}
	if n.Name != "Noctua NF-A12x25 PWM (pinned Phase 6 fixture)" {
		t.Errorf("noctua name = %q", n.Name)
	}
}

// TestFixturesRecord records both built-in plans on each D-25 fan and reads them back: the shipped Arctic,
// fan2 and the pinned Noctua. The Noctua never stops, so after the sweep down its last 10 s of rest still
// count pulses.
func TestFixturesRecord(t *testing.T) {
	for _, fan := range []struct{ name, path string }{
		{"arctic", arcticPath}, {"fan2", fan2Path}, {"noctua", noctuaPath},
	} {
		p := loadFan(t, fan.path)
		for _, plan := range []recording.Plan{DefaultPlan(), HoldoutPlan()} {
			t.Run(fan.name+"/"+plan.Name, func(t *testing.T) {
				data := record(t, p, fixtureSeed, ms100, plan)
				rec, err := recording.Read(bytes.NewReader(data), "f")
				if err != nil {
					t.Fatalf("the recording does not read back: %v", err)
				}
				if len(rec.Cmds) != len(plan.Segments) || rec.Header.Plan.Name != plan.Name {
					t.Errorf("%d cmds, plan %q", len(rec.Cmds), rec.Header.Plan.Name)
				}
				if fan.name != "noctua" {
					return
				}
				// the 60 s rest after the sweep down: the first rest segment that follows a sweep_down
				var rest *recording.Span
				spans := rec.Spans()
				for i, s := range spans {
					if s.Role == recording.RoleRest && i > 0 && spans[i-1].Role == recording.RoleSweepDown {
						rest = &spans[i]
						break
					}
				}
				if rest == nil {
					t.Fatal("no rest after the sweep down")
				}
				rate, ok := estimate.Rate(estimate.FromSamples(rec.Samples), rest.To-10_000_000, rest.To, p.Tach.PPR)
				if !ok || rate <= 300 {
					t.Errorf("the never-stops fan reads %g rpm (ok %v) at the end of its rest, want above 300", rate, ok)
				}
			})
		}
	}
}
