package report

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// diagData is the diagnosis part of the report-data block.
type diagData struct {
	Steady []struct {
		ID        string     `json:"id"`
		X         []*float64 `json:"x"`
		Up        []*float64 `json:"up"`
		Down      []*float64 `json:"down"`
		CurveUp   []*float64 `json:"curve_up"`
		CurveDown []*float64 `json:"curve_down"`
	} `json:"steady"`
	Steps []struct {
		ID           string       `json:"id"`
		X            []*float64   `json:"x"`
		Measured     [][]*float64 `json:"measured"`
		Model        [][]*float64 `json:"model"`
		MeanMeasured []*float64   `json:"mean_measured"`
		MeanModel    []*float64   `json:"mean_model"`
	} `json:"steps"`
	Resp []struct {
		ID   string     `json:"id"`
		Size []*float64 `json:"size"`
		Band []int      `json:"band"`
		T50  []*float64 `json:"t50"`
		T90  []*float64 `json:"t90"`
	} `json:"resp"`
}

func diagOf(t testing.TB, out string) diagData {
	t.Helper()
	m := dataRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatal("no report-data block")
	}
	var d diagData
	if err := json.Unmarshal([]byte(m[1]), &d); err != nil {
		t.Fatalf("report-data is not JSON: %v", err)
	}
	return d
}

func count(ps []*float64) int {
	n := 0
	for _, p := range ps {
		if p != nil {
			n++
		}
	}
	return n
}

// TestReportSteadyCurve (spec fan-report, "Steady curve graph") on the golden input: the short plan has three
// sweep_down and three sweep_up dwells, so the plot has three points per direction, and both model curves have
// a value at every x. A recording without top or sweep segments gets the note instead of a plot.
func TestReportSteadyCurve(t *testing.T) {
	out := mustRender(t, goldenInput(t))
	d := diagOf(t, out)
	if len(d.Steady) != 2 || d.Steady[0].ID != "steady" || d.Steady[1].ID != "holdout_steady" {
		t.Fatalf("steady plots = %+v, want steady and holdout_steady", d.Steady)
	}
	for _, p := range d.Steady {
		if n := count(p.Up); n != 3 {
			t.Errorf("%s: %d up points, want 3", p.ID, n)
		}
		if n := count(p.Down); n != 3 {
			t.Errorf("%s: %d down points, want 3", p.ID, n)
		}
		if count(p.CurveUp) != len(p.X) || count(p.CurveDown) != len(p.X) {
			t.Errorf("%s: model curves have %d and %d of %d values", p.ID, count(p.CurveUp), count(p.CurveDown), len(p.X))
		}
		for i := 1; i < len(p.X); i++ {
			if *p.X[i] <= *p.X[i-1] {
				t.Errorf("%s: x is not ascending at %d", p.ID, i)
			}
		}
	}
	if !strings.Contains(out, `data-steady="steady"`) {
		t.Error("the page has no steady chart element")
	}

	// no sweeps: the plan of steps only
	fan, fsha := loadFan(t, arcticFile)
	plan := recording.Plan{Name: "steps-only", Segments: []recording.Segment{
		{Role: recording.RoleRest, Duty: 0, DwellS: 3}, {Role: recording.RoleStep, Duty: 0.5, DwellS: 15},
		{Role: recording.RoleStep, Duty: 0.9, DwellS: 15}}}
	in := Input{Fan: fan, FanName: "arctic.toml", FanSHA256: fsha, Fit: record(t, fan, plan, 5, "steps-only"),
		FitName: "fit.ndjson", Version: "sil test"}
	out = mustRender(t, in)
	if len(diagOf(t, out).Steady) != 0 || strings.Contains(out, `data-steady="steady"`) {
		t.Error("a recording without sweeps has a steady plot")
	}
	if !strings.Contains(out, "has no top, sweep_up or sweep_down segment") {
		t.Error("a recording without sweeps lacks the note")
	}
}

// stepPlan is a rest, a hold at 0.3 and steps up from 0.3 of growing size (about 330 to 1200 rpm, the range
// 08-FINDINGS read the real fan's timing over), each followed by a return to 0.3, 25 s each; tiny adds a
// 0.3 -> 0.302 step a 2 PPR tach cannot tell from noise.
func stepPlan(tiny bool) recording.Plan {
	s := []recording.Segment{{Role: recording.RoleRest, Duty: 0, DwellS: 3}, {Role: recording.RoleLead, Duty: 0.3, DwellS: 25}}
	for _, d := range []float64{0.5, 0.65, 0.8, 1.0} {
		s = append(s, recording.Segment{Role: recording.RoleStep, Duty: d, DwellS: 25},
			recording.Segment{Role: recording.RoleStep, Duty: 0.3, DwellS: 25})
	}
	if tiny {
		s = append(s, recording.Segment{Role: recording.RoleStep, Duty: 0.302, DwellS: 25})
	}
	return recording.Plan{Name: "step-ladder", Segments: s}
}

// TestReportSuperimposedSteps (spec "Superimposed step graph"): every drawn trace starts at about 0 and ends
// at about 1 on both sides, the means likewise, and a step whose change is under three times the tach noise is
// left out and listed.
func TestReportSuperimposedSteps(t *testing.T) {
	fan, fsha := loadFan(t, arcticFile)
	rec := record(t, fan, stepPlan(true), 7, "step-ladder-tiny")
	s := newSide(rec, fan)
	traces := s.stepTraces(fan.Tach.NoiseRPM)
	drawn, left := 0, 0
	for _, tr := range traces {
		if tr.leftOut != "" {
			left++
			if tr.toDuty != 0.302 {
				t.Errorf("segment %d (%g -> %g) left out: %s", tr.seg+1, tr.fromDuty, tr.toDuty, tr.because)
			}
			continue
		}
		drawn++
		for _, side := range []struct {
			name string
			ys   []float64
		}{{"measured", tr.measured}, {"model", tr.model}} {
			first, last := side.ys[0], math.NaN()
			for _, v := range side.ys {
				if !math.IsNaN(v) {
					last = v
				}
			}
			if math.Abs(first) > 0.02 || math.Abs(last-1) > 0.05 {
				t.Errorf("segment %d %s: starts at %.3f, ends at %.3f; want about 0 and 1", tr.seg+1, side.name, first, last)
			}
		}
	}
	if drawn != 8 || left != 1 {
		t.Fatalf("%d drawn, %d left out; want 8 and 1", drawn, left)
	}

	out := mustRender(t, Input{Fan: fan, FanName: "arctic.toml", FanSHA256: fsha, Fit: rec, FitName: "fit.ndjson", Version: "sil test"})
	d := diagOf(t, out)
	if len(d.Steps) != 1 || len(d.Steps[0].Measured) != 8 || len(d.Steps[0].Model) != 8 {
		t.Fatalf("steps plot = %+v, want one plot with 8 traces per side", d.Steps)
	}
	p := d.Steps[0]
	if *p.X[0] != -1 || *p.X[len(p.X)-1] != 25 {
		t.Errorf("x runs %g to %g s, want -1 to 25", *p.X[0], *p.X[len(p.X)-1])
	}
	for _, mean := range [][]*float64{p.MeanMeasured, p.MeanModel} {
		if math.Abs(*mean[0]) > 0.02 || math.Abs(*mean[len(mean)-5]-1) > 0.05 {
			t.Errorf("a mean starts at %.3f and ends at %.3f", *mean[0], *mean[len(mean)-5])
		}
	}
	rows := tableRowsByClass(t, out, "leftout")
	if len(rows) != 1 || rows[0][1] != "0.3 -> 0.302" || !strings.Contains(rows[0][2], "tach noise") {
		t.Errorf("left-out table = %v, want the one 0.3 -> 0.302 step", rows)
	}
}

// TestReportResponseTimeFlat (spec "Response time graph", scenario "No rate limit"): on a noise-free one-lag
// fan the up steps from 0.3 of every size have the same t50 and t90 within 0.3 s, and so have the returns,
// measured and model, and every point carries a start band. The fan is the synthetic Arctic with 4 pulses per
// revolution: at 2 PPR one pulse in a 2 s window is 15 rpm, which at the flat end of its 2.5 s down lag moves
// t90 by up to 0.6 s. That is count resolution, not a dependence on step size, which is what this test is about.
func TestReportResponseTimeFlat(t *testing.T) {
	fan, _ := loadFan(t, arcticFile)
	fan.Tach.NoiseRPM = 0
	fan.Tach.PPR = 4
	rec := record(t, fan, stepPlan(false), 9, "step-ladder-quiet")
	traces := newSide(rec, fan).stepTraces(fan.Tach.NoiseRPM)
	for _, dir := range []struct {
		name string
		up   bool
	}{{"up", true}, {"down", false}} {
		for _, lvl := range []struct {
			name string
			get  func(stepTrace) float64
		}{
			{"t50", func(s stepTrace) float64 { return s.t50 }}, {"t90", func(s stepTrace) float64 { return s.t90 }},
			{"model t50", func(s stepTrace) float64 { return s.t50Mod }}, {"model t90", func(s stepTrace) float64 { return s.t90Mod }},
		} {
			lo, hi, n := math.Inf(1), math.Inf(-1), 0
			for _, tr := range traces {
				if tr.leftOut != "" || (tr.toDuty > tr.fromDuty) != dir.up {
					continue
				}
				v := lvl.get(tr)
				if math.IsNaN(v) {
					t.Fatalf("%s step %d: %s is NaN", dir.name, tr.seg+1, lvl.name)
				}
				lo, hi, n = math.Min(lo, v), math.Max(hi, v), n+1
			}
			if n != 4 || hi-lo > 0.3 {
				t.Errorf("%s steps: %s spans %.3f..%.3f s over %d steps; want 4 steps within 0.3 s", dir.name, lvl.name, lo, hi, n)
			}
			t.Logf("%s %s: %.3f..%.3f s", dir.name, lvl.name, lo, hi)
		}
	}
	_, rp := stepsPlot(traces)
	if rp == nil || len(rp.Band) != 8 {
		t.Fatalf("response data = %+v, want 8 points", rp)
	}
}

// TestReportWorstSegments (spec "Worst segments table"): sorted by replay rms, highest first, at most ten rows,
// each linking into the whole-recording plot.
func TestReportWorstSegments(t *testing.T) {
	fan, fsha := loadFan(t, arcticFile)
	rec := record(t, fan, stepPlan(false), 11, "step-ladder-worst")
	off := fan.Clone()
	for i := range off.Curve.Up {
		off.Curve.Up[i].RPM *= 1 + 0.1*off.Curve.Up[i].Duty // wrong by a duty-dependent amount
	}
	rows := newSide(rec, off).worstSegments("whole")
	if len(rows) != worstRows {
		t.Fatalf("%d rows, want %d (the plan has %d segments)", len(rows), worstRows, len(rec.Spans()))
	}
	prev := math.Inf(1)
	for _, r := range rows {
		v := parseF(t, r.RMS)
		if v > prev {
			t.Errorf("rows are not sorted by rms: %v", rows)
		}
		prev = v
		if r.Plot != "whole" || r.T1 <= r.T0 {
			t.Errorf("row %+v does not link a time range of the whole plot", r)
		}
	}
	if rows[0].To != "1" {
		t.Errorf("the worst segment is %+v, want the step to 1.0 (the largest curve error)", rows[0])
	}

	out := mustRender(t, Input{Fan: off, FanName: "off.toml", FanSHA256: fsha, Fit: rec, FitName: "fit.ndjson", Version: "sil test"})
	if got := tableRowsByClass(t, out, "worst"); len(got) != worstRows {
		t.Errorf("the page's worst table has %d rows, want %d", len(got), worstRows)
	}
	if !strings.Contains(out, `class="zoom" href="#plot-whole" data-plot="whole"`) {
		t.Error("the worst rows do not link into the whole-recording plot")
	}
}

// tableRowsByClass returns the body rows of the first table with the given class.
func tableRowsByClass(t testing.TB, out, class string) [][]string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<table class="` + regexp.QuoteMeta(class) + `".*?</table>`).FindString(out)
	if m == "" {
		t.Fatalf("no table with class %q", class)
	}
	if i := strings.Index(m, "<tbody>"); i >= 0 {
		m = m[i:]
	}
	var rows [][]string
	for _, r := range rowRE.FindAllStringSubmatch(m, -1) {
		var cells []string
		for _, c := range cellRE.FindAllStringSubmatch(r[1], -1) {
			cells = append(cells, plain(c[1]))
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
		}
	}
	return rows
}

func parseF(t testing.TB, s string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatalf("%q is not a number", s)
	}
	return v
}
