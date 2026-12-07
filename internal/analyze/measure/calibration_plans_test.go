package measure

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// calDir is the Phase 8 campaign directory of the ARCTIC P12 Pro PST LN (PD-02, PD-03).
const calDir = "../../../analyze/calibration/arctic-p12-pro-pst-ln"

// calDwell is the dwell of every step and repeat segment of the campaign plans (PD-03, F-08).
const calDwell = 25.0

// TestCalibrationPlansDeriveFromBuiltins pins PD-03: each campaign plan file is the built-in plan it is named
// for, segment by segment, except that every step and repeat segment dwells 25 s.
func TestCalibrationPlansDeriveFromBuiltins(t *testing.T) {
	cases := []struct {
		file, name string
		builtin    recording.Plan
	}{
		{"plan-default.toml", "cal-default", DefaultPlan()},
		{"plan-holdout.toml", "cal-holdout", HoldoutPlan()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := LoadPlanFile(filepath.Join(calDir, c.file), 50*time.Millisecond)
			if err != nil {
				t.Fatalf("LoadPlanFile(%s): %v", c.file, err)
			}
			if got.Name != c.name {
				t.Errorf("name = %q, want %q", got.Name, c.name)
			}
			if len(got.Segments) != len(c.builtin.Segments) {
				t.Fatalf("%d segments, built-in %q has %d", len(got.Segments), c.builtin.Name, len(c.builtin.Segments))
			}
			steps := 0
			for i, g := range got.Segments {
				w := c.builtin.Segments[i]
				wantDwell := w.DwellS
				if w.Role == recording.RoleStep || w.Role == recording.RoleRepeat {
					wantDwell = calDwell
				}
				if w.Role == recording.RoleStep {
					steps++
				}
				if g.Role != w.Role || g.Duty != w.Duty || g.Group != w.Group || g.DwellS != wantDwell {
					t.Errorf("segment %d = {%s %v %v %q}, want {%s %v %v %q}", i+1,
						g.Role, g.Duty, g.DwellS, g.Group, w.Role, w.Duty, wantDwell, w.Group)
				}
			}
			if steps == 0 {
				t.Errorf("plan %q has no step segment", c.name)
			}
		})
	}
}
