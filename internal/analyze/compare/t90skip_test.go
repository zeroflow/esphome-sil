package compare

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// TestT90SkipsSmallSteps pins F-06: a t90 step the replay moves by less than t90.min_step_rpm is not scored, and
// it is not dropped silently either: it is listed in `skipped` with a reason that names the replay's step and
// the limit. For every step span after the first span exactly one of {t90 metric, t90 skip} carries its name.
func TestT90SkipsSmallSteps(t *testing.T) {
	arctic := loadFan(t, arcticFile)
	plan := recording.Plan{Name: "t90skip", Segments: []recording.Segment{
		{Role: recording.RoleRest, Duty: 0, DwellS: 20},
		{Role: recording.RoleStep, Duty: 0.5, DwellS: 15},  // from rest: far above the limit
		{Role: recording.RoleStep, Duty: 0.52, DwellS: 15}, // 0.02 duty: far below 500 rpm
		{Role: recording.RoleStep, Duty: 0.9, DwellS: 15},  // large
		{Role: recording.RoleStep, Duty: 0.5, DwellS: 15},  // large, downwards
	}}
	if err := recording.ValidatePlan(plan, 100); err != nil {
		t.Fatalf("test setup: the plan is not valid: %v", err)
	}
	rec := simulate(t, arctic, plan, testSeed)
	v := verify(t, rec, arctic)

	// the step names, from the recording's spans
	var names []string
	step := 0
	for i, sp := range rec.Spans() {
		if sp.Role != recording.RoleStep {
			continue
		}
		step++
		if i == 0 {
			continue
		}
		prev := rec.Spans()[i-1]
		names = append(names, fmt.Sprintf("t90_step%d_%s_%s", step, fmtDuty(prev.Duty), fmtDuty(sp.Duty)))
	}
	if len(names) != 4 {
		t.Fatalf("test setup: %d step spans named, want 4: %v", len(names), names)
	}

	for _, n := range names {
		_, scored := find(v, n)
		_, skip := skipped(v, n)
		if scored == skip {
			t.Errorf("%s: scored %v, skipped %v, want exactly one (skipped list %v)", n, scored, skip, v.Skipped)
		}
	}

	small := names[1] // t90_step2_0.5_0.52
	s, ok := skipped(v, small)
	if !ok {
		t.Fatalf("the 0.02 step %s is not in skipped: %v", small, v.Skipped)
	}
	if !strings.Contains(s.Reason, "min_step_rpm") {
		t.Errorf("reason %q does not name t90.min_step_rpm", s.Reason)
	}
	if !regexp.MustCompile(`\d+ rpm`).MatchString(s.Reason) {
		t.Errorf("reason %q does not give the replay's step in rpm", s.Reason)
	}
	for _, n := range []string{names[0], names[2], names[3]} {
		if _, ok := find(v, n); !ok {
			t.Errorf("the large step %s is not a metric (skipped %v)", n, v.Skipped)
		}
	}
}
