package compare

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// shortPlanFile is the 171 s plan of the report golden test (three repeat passes): small enough to simulate
// in a test, and it holds every role Between has a family for. The synthetic fan is fan2 (not the Arctic: the
// 08-04 tests must not depend on the library fan that leaves the library in 08-06).
const shortPlanFile = "../report/testdata/report-short-plan.toml"

func shortPlan(t testing.TB) recording.Plan {
	t.Helper()
	p, err := measure.LoadPlanFile(shortPlanFile, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// families of a verdict's metrics.
func familiesOf(v Verdict) map[string]int {
	out := map[string]int{}
	for _, m := range v.Metrics {
		out[familyOf(m)]++
	}
	return out
}

func TestBetweenSelfIsZero(t *testing.T) {
	fan := loadFan(t, fan2File)
	rec := simulate(t, fan, shortPlan(t), testSeed)
	v, err := Between(rec, rec, fan, DefaultTolerance)
	if err != nil {
		t.Fatal(err)
	}
	if v.Holdout {
		t.Error("a Between verdict is marked as a hold-out")
	}
	fams := familiesOf(v)
	for _, f := range []string{FamilySteady, FamilySteadyBias, FamilyStartLatency, FamilyDuty, FamilyDutyRMS, FamilyRMS} {
		if fams[f] == 0 {
			t.Errorf("no %s metric (families %v, skipped %v)", f, fams, v.Skipped)
		}
	}
	if fams[""] != 0 {
		t.Errorf("a metric belongs to no family: %v", fams)
	}
	for _, m := range v.Metrics {
		if m.Value != 0 {
			t.Errorf("%s = %g between a recording and itself, want 0", m.Name, m.Value)
		}
	}
}

func TestBetweenTwoSeeds(t *testing.T) {
	fan := loadFan(t, fan2File)
	plan := shortPlan(t)
	a, b := simulate(t, fan, plan, testSeed), simulate(t, fan, plan, testSeed+1)
	v, err := Between(a, b, fan, DefaultTolerance)
	if err != nil {
		t.Fatal(err)
	}
	var positive bool
	for _, m := range v.Metrics {
		if math.IsNaN(m.Value) || math.IsInf(m.Value, 0) {
			t.Errorf("%s = %v", m.Name, m.Value)
		}
		positive = positive || m.Value > 0
	}
	if !positive {
		t.Error("two seeds of a noisy fan do not differ in any metric")
	}
	if v.RecordingSHA256 != a.SHA256 {
		t.Errorf("recording_sha256 %s is not that of the reference", v.RecordingSHA256)
	}

	// The same metrics as the verdict of the fan on the reference recording: Between scores through verify's scorer.
	names := func(v Verdict) []string {
		var out []string
		for _, m := range v.Metrics {
			out = append(out, m.Name)
		}
		return out
	}
	ref := verify(t, a, fan)
	if got, want := names(v), names(ref); !slices.Equal(got, want) {
		t.Errorf("Between scores %v, Verify scores %v", got, want)
	}
}

func TestBetweenRefusesOtherPlan(t *testing.T) {
	fan := loadFan(t, fan2File)
	plan := shortPlan(t)
	a := simulate(t, fan, plan, testSeed)

	// One sweep duty moved by 0.01: the same plan name and shape, not the same plan.
	k := slices.IndexFunc(plan.Segments, func(s recording.Segment) bool { return s.Role == recording.RoleSweepUp })
	other := plan
	other.Segments = slices.Clone(plan.Segments)
	other.Segments[k].Duty += 0.01
	b := simulate(t, fan, other, testSeed)

	_, err := Between(a, b, fan, DefaultTolerance)
	var pm *PlanMismatchError
	if !errors.As(err, &pm) {
		t.Fatalf("err = %v, want a *PlanMismatchError", err)
	}
	if pm.Segment != k || pm.Field != "duty" {
		t.Errorf("mismatch at segment %d field %q, want segment %d field duty", pm.Segment, pm.Field, k)
	}
	if msg := err.Error(); !strings.Contains(msg, "segment "+strconv.Itoa(k)) || !strings.Contains(msg, "duty") {
		t.Errorf("message %q names neither the segment %d nor the duty", msg, k)
	}

	// A dwell more than one sample period apart is a different plan too, and so is another segment count.
	longer := plan
	longer.Segments = slices.Clone(plan.Segments)
	longer.Segments[k].DwellS += 0.5
	c := simulate(t, fan, longer, testSeed)
	if _, err := Between(a, c, fan, DefaultTolerance); !errors.As(err, &pm) || pm.Field != "dwell" || pm.Segment != k {
		t.Errorf("dwell: err = %v, want a dwell mismatch at segment %d", err, k)
	}
	shorter := plan
	shorter.Segments = slices.Clone(plan.Segments[:len(plan.Segments)-1])
	d := simulate(t, fan, shorter, testSeed)
	if _, err := Between(a, d, fan, DefaultTolerance); !errors.As(err, &pm) || pm.Field != "count" {
		t.Errorf("count: err = %v, want a count mismatch", err)
	}
}
