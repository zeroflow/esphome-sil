package compare

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// pm builds a pair metric of the family f.
func pm(f string, value, rep float64) PairMetric {
	return PairMetric{Name: f + "_x", Family: f, Value: value, Repeatability: rep}
}

// familyResult finds one family's result.
func familyResult(t *testing.T, fs []FamilyResult, name string) FamilyResult {
	t.Helper()
	for _, f := range fs {
		if f.Family == name {
			return f
		}
	}
	t.Fatalf("no family %s in %v", name, fs)
	return FamilyResult{}
}

// ruleInputs is a fixed set of pair metrics, two pairs, one number per family chosen so that every rounding
// and every maximum of the rule is hit once.
func ruleInputs() []PairInfo {
	return []PairInfo{
		{Metrics: []PairMetric{
			pm(FamilySteady, 10, 4), pm(FamilySteady, 20, 5),
			pm(FamilyNear, 3, 2),
			pm(FamilySteadyBias, 0.0123, 0.01),
			pm(FamilyT90, 0.26, 0.1),
			pm(FamilyStartLatency, 0.2, 0.1),
			pm(FamilyDuty, 0.02, 0.5),
			pm(FamilyDutyRMS, 31, 10),
		}},
		{Metrics: []PairMetric{
			pm(FamilySteady, 18, 6), // a smaller value and ratio than the first pair's 20 and 4
			pm(FamilyRMS, 40.2, 10.4),
		}},
	}
}

// TestDeriveRule pins PD-04 and PD-05 on fixed numbers, independent of any recording.
func TestDeriveRule(t *testing.T) {
	tol, fams, err := derive(CalibrationRule, 10.4, ruleInputs())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		got, want float64
	}{
		// floor = max(resolution, 2 x the largest value), rounded up: rpm to 1, s to 0.01, fraction to 0.001.
		{"steady.floor_rpm", tol.Steady.FloorRPM, 40},
		{"steady.near_floor_rpm", tol.Steady.NearFloorRPM, 6}, // 2 x 3 = 6, the resolution
		{"rms.floor_rpm", tol.RMS.FloorRPM, 81},               // 2 x 40.2 = 80.4 up to 81
		{"duty_rms.floor_rpm", tol.DutyRMS.FloorRPM, 62},
		{"t90.floor_s", tol.T90.FloorS, 0.52},
		{"start_latency.floor_s", tol.StartLatency.FloorS, 0.4},
		{"duty.floor", tol.Duty.Floor, 0.04},
		{"steady_bias.floor_rel", tol.SteadyBias.FloorRel, 0.025}, // 2 x 0.0123 = 0.0246 up to 0.025
		// k = 2 x the largest value/repeatability, rounded up to 0.5.
		{"steady.k", tol.Steady.K, 8}, // the largest ratio is 20/5 = 4, not 10/4 or 18/6
		{"steady.near_k", tol.Steady.NearK, 3},
		{"t90.k", tol.T90.K, 5.5},          // 2 x 2.6 = 5.2
		{"duty_rms.k", tol.DutyRMS.K, 6.5}, // 2 x 3.1 = 6.2
		{"rms.k", tol.RMS.K, 8},            // 2 x 3.865 = 7.73
		// k is 0 where there is no repeatability to multiply, whatever the pair carried.
		{"steady_bias.k", tol.SteadyBias.K, 0},
		{"start_latency.k", tol.StartLatency.K, 0},
		{"duty.k", tol.Duty.K, 0},
		// relative floors are 0, the margin is the rule's, the minimum step is 10 x ceil(30 x 10.4 / 10).
		{"steady.floor_rel", tol.Steady.FloorRel, 0},
		{"steady.near_floor_rel", tol.Steady.NearFloorRel, 0},
		{"t90.floor_rel", tol.T90.FloorRel, 0},
		{"steady.threshold_margin", tol.Steady.ThresholdMargin, 0.03},
		{"t90.min_step_rpm", tol.T90.MinStepRPM, 320},
	} {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if tol.Provisional {
		t.Error("a derived tolerance is provisional")
	}
	if f := familyResult(t, fams, FamilySteady); f.Metrics != 3 || f.MaxValue != 20 || f.MaxRatio != 4 {
		t.Errorf("steady = %+v, want 3 metrics, largest value 20, largest ratio 4", f)
	}

	// A value exactly on a rounding step stays there, and the minimum step follows its formula at the edges
	// of its rounding.
	for _, c := range []struct {
		rrms, want float64
	}{{0, 0}, {10, 300}, {10.4, 320}, {10.34, 320}, {10.35, 320}, {10.4 + 1e-3, 320}, {10.7, 330}, {11, 330}} {
		if got := CalibrationRule.minStepRPM(c.rrms); got != c.want {
			t.Errorf("min step for r_rms %v = %v, want %v", c.rrms, got, c.want)
		}
	}
	edge, _, err := derive(CalibrationRule, 0, []PairInfo{{Metrics: []PairMetric{
		pm(FamilySteadyBias, 0.0125, 0), // 2 x 0.0125 = 0.025 exactly, not 0.026
		pm(FamilyT90, 0.255, 0.1),       // 0.51 exactly, not 0.52
		pm(FamilyRMS, 45, 15),           // 90 and k 2 x 3 = 6 exactly, not 6.5
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if edge.SteadyBias.FloorRel != 0.025 || edge.T90.FloorS != 0.51 || edge.RMS.FloorRPM != 90 || edge.RMS.K != 6 {
		t.Errorf("bias floor %v, t90 floor %v, rms floor %v k %v, want 0.025, 0.51, 90, 6",
			edge.SteadyBias.FloorRel, edge.T90.FloorS, edge.RMS.FloorRPM, edge.RMS.K)
	}
	if edge.T90.MinStepRPM != 0 {
		t.Errorf("min step %v with r_rms 0, want 0", edge.T90.MinStepRPM)
	}

	// Numbers a tolerance file cannot hold are an error, not a clipped value.
	if _, _, err := derive(CalibrationRule, 0, []PairInfo{{Metrics: []PairMetric{pm(FamilyRMS, 60000, 1)}}}); err == nil {
		t.Fatal("a floor above 100000 rpm was accepted")
	}
	if _, _, err := derive(CalibrationRule, 0, []PairInfo{{Metrics: []PairMetric{pm("nonsense", 1, 1)}}}); err == nil {
		t.Fatal("a metric of an unknown family was accepted")
	}
}

// TestDeriveEmptyFamily: a family with no metric in any pair gets its resolution and k 0 and is reported.
func TestDeriveEmptyFamily(t *testing.T) {
	tol, fams, err := derive(CalibrationRule, 0, []PairInfo{{Metrics: []PairMetric{pm(FamilySteady, 10, 4)}}})
	if err != nil {
		t.Fatal(err)
	}
	var empty []string
	for _, f := range fams {
		if f.Empty {
			empty = append(empty, f.Family)
			if f.Floor != f.Resolution || f.K != 0 || f.Metrics != 0 {
				t.Errorf("empty family %+v: floor must be its resolution and k 0", f)
			}
		}
	}
	want := []string{FamilyNear, FamilySteadyBias, FamilyT90, FamilyStartLatency, FamilyDuty, FamilyDutyRMS, FamilyRMS}
	if !reflect.DeepEqual(empty, want) {
		t.Errorf("empty families %v, want %v", empty, want)
	}
	if tol.RMS.FloorRPM != 30 || tol.RMS.K != 0 || tol.T90.FloorS != 0.5 || tol.Steady.FloorRPM != 20 || tol.Steady.K != 5 {
		t.Errorf("tolerance %+v", tol)
	}

	// The same through DeriveTolerance: the derivation lists exactly the families that are flagged empty.
	fan := loadFan(t, fan2File)
	plan := shortPlan(t)
	recs := []*recording.Recording{simulate(t, fan, plan, testSeed), simulate(t, fan, plan, testSeed+1)}
	_, d, err := DeriveTolerance(recs, fan, CalibrationRule)
	if err != nil {
		t.Fatal(err)
	}
	var flagged []string
	for _, f := range d.Families {
		if f.Empty {
			flagged = append(flagged, f.Family)
		}
	}
	if !reflect.DeepEqual(flagged, d.EmptyFamily) {
		t.Errorf("empty_families %v, families flagged empty %v", d.EmptyFamily, flagged)
	}
	if len(d.Pairs) != 2 || len(d.Recordings) != 2 {
		t.Errorf("%d pairs and %d recordings, want 2 and 2", len(d.Pairs), len(d.Recordings))
	}
}

// TestMarshalToleranceRoundTrip: what MarshalTolerance writes, LoadTolerance reads back.
func TestMarshalToleranceRoundTrip(t *testing.T) {
	derived, _, err := derive(CalibrationRule, 10.4, ruleInputs())
	if err != nil {
		t.Fatal(err)
	}
	// No repeat block (r_rms 0) and an empty family: zeros that must be written as 0, never as -0.
	zeros, _, err := derive(CalibrationRule, 0, []PairInfo{{Metrics: []PairMetric{pm(FamilySteady, 10, 4)}}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, tol := range map[string]Tolerance{"derived": derived, "zeros": zeros, "builtin": DefaultTolerance} {
		data, err := MarshalTolerance(tol, []string{"first line", "second line\nthird line", "", "backticks `like this`"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(string(data), "-0\n") {
			t.Errorf("%s: the file holds a negative zero:\n%s", name, data)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "schema") {
				break
			}
			if !strings.HasPrefix(line, "#") {
				t.Errorf("%s: header line %d %q does not start with #", name, i+1, line)
			}
		}
		path := filepath.Join(dir, name+".toml")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := LoadTolerance(path)
		if err != nil {
			t.Fatalf("%s: the file does not load: %v\n%s", name, err, data)
		}
		if got.Source != path || len(got.SHA256) != 64 {
			t.Errorf("%s: source %q sha256 %q", name, got.Source, got.SHA256)
		}
		got.Source, got.SHA256 = "", ""
		tol.Source, tol.SHA256 = "", ""
		if got != tol {
			t.Errorf("%s: loaded %+v, want %+v", name, got, tol)
		}
		if name == "derived" && got.Provisional {
			t.Error("the derived file is provisional")
		}
	}
}
