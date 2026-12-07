package report

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/fit"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	arcticFile = "../../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml"
	noctuaFile = "../../../testdata/fans-v2/analyze-noctua.toml"
	shortPlan  = "testdata/report-short-plan.toml"
)

// Every verdict a report test shows is made on seeds 21 and up (D-30): DefaultTolerance is tuned on 1..20.
const (
	fitSeed  = 21
	holdSeed = 22
)

// fixtureDir holds the recordings written for the whole test run, so the temp path is known to the
// determinism test and the recordings carry a real absolute path in Recording.File.
var fixtureDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "report-fixtures-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fixtureDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func loadFan(t testing.TB, path string) (model.Params, string) {
	t.Helper()
	p, raw, err := fanlib.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return p, sha(raw)
}

// record simulates plan on p with the seed, writes the recording to fixtureDir and reads it back from there.
func record(t testing.TB, p model.Params, plan recording.Plan, seed uint64, name string) *recording.Recording {
	t.Helper()
	board, err := measure.NewFakeBoard(p, 1, seed, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := measure.Run(context.Background(), board, plan, "sil test", &buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(fixtureDir, fmt.Sprintf("%s-%d.ndjson", name, seed))
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// arctic is the shipped Arctic with its default-plan fit recording (seed 21) and holdout-plan recording (seed 22),
// simulated once per run.
var arctic struct {
	once      sync.Once
	fan       model.Params
	sha       string
	fit, hold *recording.Recording
}

func arcticFixtures(t testing.TB) (model.Params, string, *recording.Recording, *recording.Recording) {
	t.Helper()
	arctic.once.Do(func() {
		arctic.fan, arctic.sha = loadFan(t, arcticFile)
		arctic.fit = record(t, arctic.fan, measure.DefaultPlan(), fitSeed, "arctic-fit")
		arctic.hold = record(t, arctic.fan, measure.HoldoutPlan(), holdSeed, "arctic-hold")
	})
	if arctic.fit == nil {
		t.Fatal("the Arctic fixtures failed to build")
	}
	return arctic.fan, arctic.sha, arctic.fit, arctic.hold
}

// arcticInput is the usual input: the Arctic reported against its own simulated recordings, base = the Arctic.
func arcticInput(t testing.TB, withHoldout bool) Input {
	t.Helper()
	fan, fsha, fit, hold := arcticFixtures(t)
	in := Input{
		Fan: fan, FanName: "arctic.toml", FanSHA256: fsha,
		Fit: fit, FitName: "fit.ndjson",
		Base: &fan, BaseName: "arctic.toml", BaseSHA256: fsha,
		Tolerance: compare.DefaultTolerance, ToleranceName: "builtin",
		Version: "sil test",
	}
	if withHoldout {
		in.Holdout, in.HoldoutName = hold, "holdout.ndjson"
	}
	return in
}

func mustRender(t testing.TB, in Input) string {
	t.Helper()
	b, err := Render(in)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	return string(b)
}

var (
	dataRE    = regexp.MustCompile(`(?s)<script type="application/json" id="report-data">(.*?)</script>`)
	verdictRE = regexp.MustCompile(`(?s)<p id="verdict"[^>]*>(.*?)</p>`)
	rowRE     = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	cellRE    = regexp.MustCompile(`(?s)<t[hd][^>]*>(.*?)</t[hd]>`)
	tagRE     = regexp.MustCompile(`<[^>]*>`)
)

func plain(s string) string {
	return html.UnescapeString(strings.TrimSpace(tagRE.ReplaceAllString(s, "")))
}

// tableRows returns the cell texts of every row of the table with the given id.
func tableRows(t testing.TB, out, id string) [][]string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<table id="` + regexp.QuoteMeta(id) + `".*?</table>`).FindString(out)
	if m == "" {
		t.Fatalf("no table with id %q", id)
	}
	if i := strings.Index(m, "<tbody>"); i >= 0 { // the header row is not data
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

// rowOf is the row of the table whose first cell starts with name, or nil.
func rowOf(rows [][]string, name string) []string {
	for _, r := range rows {
		if r[0] == name || strings.HasPrefix(r[0], name+" ") {
			return r
		}
	}
	return nil
}

type plotData struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Kind     string     `json:"kind"`
	X        []*float64 `json:"x"`
	Measured []*float64 `json:"measured"`
	Model    []*float64 `json:"model"`
	Curve    []*float64 `json:"curve"`
	Residual []*float64 `json:"residual"`
}

func plotsOf(t testing.TB, out string) []plotData {
	t.Helper()
	m := dataRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatal("no report-data block")
	}
	var d struct {
		Plots []plotData `json:"plots"`
	}
	if err := json.Unmarshal([]byte(m[1]), &d); err != nil {
		t.Fatalf("report-data is not JSON: %v", err)
	}
	return d.Plots
}

func plotIDs(ps []plotData) []string {
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	return ids
}

func verdictText(t testing.TB, out string) string {
	t.Helper()
	m := verdictRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatal(`no <p id="verdict">`)
	}
	return plain(m[1])
}

// TestReportNoNetworkRefs: the report carries neither http:// nor https://, with the Arctic and the pinned
// Noctua (whose [sources] are URLs) as base, and none of the source texts is printed (SC5, T-06-16).
func TestReportNoNetworkRefs(t *testing.T) {
	in := arcticInput(t, true)
	noctua, nsha := loadFan(t, noctuaFile)
	noctuaBase := in
	noctuaBase.Base, noctuaBase.BaseName, noctuaBase.BaseSHA256 = &noctua, "noctua.toml", nsha

	for name, in := range map[string]Input{"arctic base": in, "noctua base": noctuaBase} {
		t.Run(name, func(t *testing.T) {
			out := mustRender(t, in)
			for _, bad := range []string{"http://", "https://"} {
				if strings.Contains(out, bad) {
					i := strings.Index(out, bad)
					t.Errorf("the report contains %q near %q", bad, out[max(0, i-60):min(len(out), i+60)])
				}
			}
			for _, srcs := range []map[string]string{in.Fan.Sources, in.Base.Sources} {
				for id, text := range srcs {
					if strings.Contains(out, text) {
						t.Errorf("the text of source %q is printed", id)
					}
				}
			}
			if !strings.Contains(out, "uPlot 1.6.32, MIT license:") || !strings.Contains(out, "The MIT License (MIT)") {
				t.Error("the uPlot license notice is not kept in an HTML comment")
			}
			if !strings.Contains(out, "var uPlot=function()") || strings.Contains(out, "leeoniya/uPlot") {
				t.Error("uPlot is not inlined, or its banner comment is still there")
			}
			if len(in.Fan.Sources) == 0 || len(in.Base.Sources) == 0 {
				t.Fatal("the fixtures carry no [sources]: the leak check proves nothing")
			}
		})
	}
}

// TestReportNoVerdictWithoutHoldout: no hold-out recording, no verdict, no hold-out plots (D-18).
func TestReportNoVerdictWithoutHoldout(t *testing.T) {
	out := mustRender(t, arcticInput(t, false))
	if got := verdictText(t, out); got != "no verdict" {
		t.Errorf("verdict = %q, want \"no verdict\"", got)
	}
	for _, p := range plotsOf(t, out) {
		if strings.HasPrefix(p.ID, "holdout_") {
			t.Errorf("plot %s without a hold-out recording", p.ID)
		}
	}
	if strings.Contains(out, `id="metrics"`) {
		t.Error("a metric table without a verdict")
	}
}

// TestReportFailingVerdict: a fan with tau_up doubled fails the hold-out, and the failing metrics are
// named in rows marked as failed.
func TestReportFailingVerdict(t *testing.T) {
	in := arcticInput(t, true)
	mutant := in.Fan.Clone()
	mutant.TauUp *= 2
	in.Fan = mutant

	b, verdict, err := RenderWithVerdict(in)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	if verdict == nil || verdict.Pass {
		t.Fatalf("verdict = %+v, want a failing one", verdict)
	}
	if got := verdictText(t, out); got != "FAIL" {
		t.Errorf("verdict text = %q, want FAIL", got)
	}
	rows := tableRows(t, out, "metrics")
	failing := 0
	for _, m := range verdict.Metrics {
		if m.Pass {
			continue
		}
		failing++
		r := rowOf(rows, m.Name)
		if r == nil {
			t.Errorf("failing metric %s has no row", m.Name)
			continue
		}
		if r[len(r)-1] != "FAIL" {
			t.Errorf("row of %s says %q, want FAIL", m.Name, r[len(r)-1])
		}
	}
	if n := strings.Count(out, `<tr class="fail">`); n != failing {
		t.Errorf("%d failing rows, want %d", n, failing)
	}
}

// TestReportDeterministic: two renders are the same bytes, and nothing of the machine is in them (D-21).
func TestReportDeterministic(t *testing.T) {
	in := arcticInput(t, true)
	a, b := mustRender(t, in), mustRender(t, in)
	if len(a) < 50_000 {
		t.Fatalf("the report is only %d bytes: it should hold the inlined uPlot", len(a))
	}
	if a != b {
		t.Fatal("two renders of the same inputs differ")
	}
	if fixtureDir == "" || in.Fit.File == "" || !strings.HasPrefix(in.Fit.File, fixtureDir) {
		t.Fatalf("the fixture recording %q is not in the fixture dir %q: the check below proves nothing", in.Fit.File, fixtureDir)
	}
	for _, leak := range []string{fixtureDir, os.TempDir(), in.Fit.File, in.Holdout.File} {
		if strings.Contains(a, leak) {
			t.Errorf("the report contains the path %q", leak)
		}
	}
	if host, err := os.Hostname(); err == nil && len(host) >= 4 && strings.Contains(a, host) {
		t.Errorf("the report contains the host name %q", host)
	}
	if home, err := os.UserHomeDir(); err == nil && len(home) >= 4 && strings.Contains(a, home) {
		t.Errorf("the report contains the home directory %q", home)
	}
	if bad := regexp.MustCompile(`\b20\d\d-\d\d-\d\d`).FindString(a); bad != "" {
		t.Errorf("the report contains a date: %q", bad)
	}
}

// TestReportEscapes: file-derived names are escaped and a URL in a name cannot load anything or break the
// no-http check (T-06-15, decision NOLINK).
func TestReportEscapes(t *testing.T) {
	in := arcticInput(t, true)
	const evil = `<script>alert(1)</script> https://x`
	in.Fan = in.Fan.Clone()
	in.Fan.Name = evil
	base := in.Fan.Clone()
	base.Name = evil
	in.Base = &base
	in.FanName, in.BaseName, in.FitName = evil, evil, evil
	out := mustRender(t, in)
	if !strings.Contains(out, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("the name is not escaped")
	}
	if strings.Contains(out, "<script>alert") {
		t.Error("the raw script tag of the name is in the report")
	}
	for _, bad := range []string{"http://", "https://"} {
		if strings.Contains(out, bad) {
			t.Errorf("the report contains %q", bad)
		}
	}
	if !strings.Contains(out, "https:⁠//x") {
		t.Error("the URL in the name is not broken up by a word joiner")
	}
}

// TestReportStructure: the plots, the parameter table and the verdict table of an Arctic run with a
// hold-out recording (D-19, D-28, D-31).
func TestReportStructure(t *testing.T) {
	in := arcticInput(t, true)
	out := mustRender(t, in)

	want := []string{"sweep_up", "sweep_down", "step", "startstop", "whole", "holdout_sweep_up", "holdout_sweep_down", "holdout_step", "holdout_startstop", "holdout_whole"}
	plots := plotsOf(t, out)
	if got := plotIDs(plots); !slices.Equal(got, want) {
		t.Errorf("plot ids = %v, want %v", got, want)
	}
	for _, p := range plots {
		if len(p.X) == 0 || len(p.Measured) != len(p.X) || len(p.Model) != len(p.X) {
			t.Errorf("plot %s: x %d, measured %d, model %d", p.ID, len(p.X), len(p.Measured), len(p.Model))
		}
	}

	if got := verdictText(t, out); got != "PASS" {
		t.Fatalf("verdict = %q, want PASS", got)
	}
	rows := tableRows(t, out, "metrics")
	for _, name := range []string{"start_duty", "stop_duty"} {
		r := rowOf(rows, name)
		// name, value, unit, limit, floor, k, repeatability, result
		if r == nil || r[2] != "duty" || r[3] != "0.020" {
			t.Errorf("%s row = %v, want unit duty and limit 0.020", name, r)
		}
	}
	for _, name := range []string{"start_duty_rms", "stop_duty_rms", "rms_windowed", "start_latency"} {
		if rowOf(rows, name) == nil {
			t.Errorf("no %s row", name)
		}
	}
	near := rowOf(rows, "steady_up_0.12")
	nearFloor := fmt.Sprintf("%.1f", compare.DefaultTolerance.Steady.NearFloorRPM)
	if near == nil || !strings.Contains(near[0], "threshold-adjacent (D-31)") || near[4] != nearFloor {
		t.Errorf("steady_up_0.12 row = %v, want the D-31 mark and floor %s", near, nearFloor)
	}
	if far := rowOf(rows, "steady_up_0.35"); far == nil || strings.Contains(far[0], "threshold-adjacent") {
		t.Errorf("steady_up_0.35 row = %v, want no mark", far)
	}
	for _, r := range tableRows(t, out, "skipped") {
		if strings.HasPrefix(r[0], "steady_") {
			t.Errorf("skipped holds %v: every sweep point is scored (D-31)", r)
		}
	}

	params := tableRows(t, out, "parameters")
	if len(params) != len(model.ValuePaths) {
		t.Errorf("%d parameter rows, want %d", len(params), len(model.ValuePaths))
	}
	for i, r := range params {
		if i < len(model.ValuePaths) && r[0] != model.ValuePaths[i] {
			t.Errorf("parameter row %d = %s, want %s", i, r[0], model.ValuePaths[i])
		}
	}

	inputs := tableRows(t, out, "inputs")
	for label, val := range map[string]string{
		"fit recording sha256": in.Fit.SHA256, "hold-out recording sha256": in.Holdout.SHA256,
		"fan sha256": in.FanSHA256, "base sha256": in.BaseSHA256, "tolerance sha256": "builtin",
		"fit plan": "default (102 segments)", "fit sample period": "100 ms", "fit seed": "21", "hold-out seed": "22",
		"sil version": "sil test", "fit recording": "fit.ndjson",
	} {
		if r := rowOf(inputs, label); r == nil || r[1] != val {
			t.Errorf("inputs row %q = %v, want %q", label, r, val)
		}
	}
	for _, p := range plots {
		if strings.ContainsAny(p.Title, "<>") {
			t.Errorf("plot title %q", p.Title)
		}
	}
	if !strings.Contains(out, `data-plot="sweep_up"`) || !strings.Contains(out, "<noscript>") {
		t.Error("no chart container for sweep_up, or no noscript note")
	}
	for _, p := range plots {
		for _, series := range [][]*float64{p.X, p.Measured, p.Model} {
			for _, v := range series {
				if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
					t.Fatalf("plot %s holds a non-finite number", p.ID)
				}
			}
		}
	}
}

// ---- Task 2: residuals, the unobservable list, base versus fitted, decimation, golden bytes --------------

var update = flag.Bool("update", false, "rewrite testdata/report.golden.html")

// miniPlan has the four roles fit needs and lasts 99 s.
func miniPlan() recording.Plan { return miniPlanRest(10) }

// miniPlanRest is miniPlan with a rest of the given length after the sweep down: a fan that never stops
// needs a rest long enough for its coast to settle on the floor before fit calls it a floor.
func miniPlanRest(rest float64) recording.Plan {
	var s []recording.Segment
	add := func(role string, duty, dwell float64) {
		s = append(s, recording.Segment{Role: role, Duty: duty, DwellS: dwell})
	}
	add(recording.RoleRest, 0, 3)
	for _, d := range []float64{0.08, 0.10, 0.12} {
		add(recording.RoleRampUp, d, 4)
	}
	add(recording.RoleTop, 1.0, 16)
	add(recording.RoleSweepDown, 0.6, 8)
	add(recording.RoleSweepDown, 0.3, 8)
	add(recording.RoleRest, 0, rest)
	add(recording.RoleSweepUp, 0.3, 8)
	add(recording.RoleSweepUp, 0.6, 8)
	for _, d := range []float64{0.12, 0.10, 0.08, 0.06, 0.04} {
		add(recording.RoleRampDown, d, 4)
	}
	add(recording.RoleRest, 0, 6)
	return recording.Plan{Name: "mini", Segments: s}
}

// finite reports the value of a nullable JSON number and whether it is there.
func finite(p *float64) (float64, bool) {
	if p == nil {
		return 0, false
	}
	return *p, true
}

// TestReportResiduals: every plot has a residual series as long as its x array, equal to measured minus
// model, and null where either side is missing (D-19).
func TestReportResiduals(t *testing.T) {
	out := mustRender(t, arcticInput(t, true))
	plots := plotsOf(t, out)
	if len(plots) != 10 {
		t.Fatalf("%d plots, want 10", len(plots))
	}
	for _, p := range plots {
		if len(p.Residual) != len(p.X) || len(p.X) == 0 {
			t.Errorf("plot %s: residual %d, x %d", p.ID, len(p.Residual), len(p.X))
			continue
		}
		nonZero := false
		for i := range p.X {
			m, mok := finite(p.Measured[i])
			mo, ok := finite(p.Model[i])
			r, rok := finite(p.Residual[i])
			switch {
			case mok && ok != rok, mok != ok && rok:
				t.Errorf("plot %s point %d: measured %v model %v residual %v", p.ID, i, p.Measured[i], p.Model[i], p.Residual[i])
			case mok && ok && math.Abs(r-(m-mo)) > 0.11:
				t.Errorf("plot %s point %d: residual %g, measured - model = %g", p.ID, i, r, m-mo)
			}
			if rok && r != 0 {
				nonZero = true
			}
		}
		if !nonZero {
			t.Errorf("plot %s: every residual is 0: the recording has noise, the strip is not computed", p.ID)
		}
	}
	for _, want := range []string{`class="resid" data-plot="sweep_up"`, `class="resid" data-plot="holdout_startstop"`} {
		if !strings.Contains(out, want) {
			t.Errorf("no residual container %q", want)
		}
	}
}

// TestReportDecimatesLongPlots: a plot of more than 5,000 points is reduced to at most 5,000, every series
// of it by the same indexes (T-06-17).
func TestReportDecimatesLongPlots(t *testing.T) {
	fan, fsha, _, _ := arcticFixtures(t)
	var segs []recording.Segment
	segs = append(segs, recording.Segment{Role: recording.RoleRest, Duty: 0, DwellS: 5})
	for i := 0; i < 5; i++ {
		segs = append(segs,
			recording.Segment{Role: recording.RoleStep, Duty: 0.3, DwellS: 300},
			recording.Segment{Role: recording.RoleStep, Duty: 0.8, DwellS: 300})
	}
	long := record(t, fan, recording.Plan{Name: "long", Segments: segs}, 23, "arctic-long")
	out := mustRender(t, Input{Fan: fan, FanName: "arctic.toml", FanSHA256: fsha, Fit: long, FitName: "long.ndjson", Version: "sil test"})
	var step *plotData
	for _, p := range plotsOf(t, out) {
		if p.ID == "step" {
			step = &p
		}
	}
	if step == nil {
		t.Fatal("no step plot")
	}
	if n := len(step.X); n > 5000 || n < 4000 {
		t.Errorf("the step plot has %d points, want 4000..5000 (6000 windows were measured)", n)
	}
	if len(step.Measured) != len(step.X) || len(step.Model) != len(step.X) || len(step.Residual) != len(step.X) {
		t.Errorf("series lengths differ: x %d measured %d model %d residual %d", len(step.X), len(step.Measured), len(step.Model), len(step.Residual))
	}
	for i := 1; i < len(step.X); i++ {
		if *step.X[i] < *step.X[i-1] {
			t.Fatalf("x is not ascending at %d", i)
		}
	}
}

// pointRows returns the rows of the unobservable table keyed by path.
func unobservable(t testing.TB, out string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, r := range tableRows(t, out, "unobservable") {
		if len(r) == 2 {
			m[r[0]] = r[1]
		}
	}
	return m
}

// TestReportUnobservableList: the unobservable section lists what the fan file says it could not observe,
// with the reason (D-10, D-27).
func TestReportUnobservableList(t *testing.T) {
	arcticFan, asha := loadFan(t, arcticFile)
	noctua, nsha := loadFan(t, noctuaFile)
	mini := record(t, arcticFan, miniPlan(), fitSeed, "arctic-mini")

	t.Run("a fit without a base has no ppr and no datasheet values", func(t *testing.T) {
		res, err := fit.Run(mini, fit.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Params.Datasheet != nil {
			t.Fatal("the fit without a base has a [datasheet]: the premise of D-27 is gone")
		}
		out := mustRender(t, Input{Fan: res.Params, FanName: "fitted.toml", FanSHA256: "f", Fit: mini, FitName: "mini.ndjson", Version: "sil test"})
		got := unobservable(t, out)
		for path, want := range map[string]string{
			"tach.ppr":              "ppr is not observable from pulse counts",
			"datasheet.airflow_m3h": "airflow and power are not observable from tach counts on Rev 3.3",
			"datasheet.power_w":     "airflow and power are not observable from tach counts on Rev 3.3",
			"datasheet.ref_rpm":     "airflow and power are not observable from tach counts on Rev 3.3",
		} {
			if !strings.Contains(got[path], want) {
				t.Errorf("%s: reason %q, want it to contain %q", path, got[path], want)
			}
		}
		if _, ok := got["curve.up"]; ok {
			t.Error("curve.up is measured and listed as unobservable")
		}
		// every path fit wrote as unobservable is listed, in registry order
		var listed []string
		for _, r := range tableRows(t, out, "unobservable") {
			listed = append(listed, r[0])
		}
		var want []string
		for _, f := range res.Unobservable {
			want = append(want, f.Path)
		}
		if !slices.Equal(listed, want) {
			t.Errorf("listed %v, fit found %v", listed, want)
		}
	})

	t.Run("a flat parameter shows why", func(t *testing.T) {
		res, err := fit.Run(mini, fit.Options{Base: &arcticFan})
		if err != nil {
			t.Fatal(err)
		}
		out := mustRender(t, Input{Fan: res.Params, FanName: "fitted.toml", FanSHA256: "f", Fit: mini, FitName: "mini.ndjson",
			Base: &arcticFan, BaseName: "arctic.toml", BaseSHA256: asha, Version: "sil test"})
		got := unobservable(t, out)
		flat := 0
		for _, f := range res.Unobservable {
			if strings.HasPrefix(f.Path, "tach.") || strings.HasPrefix(f.Path, "datasheet.") {
				continue
			}
			flat++
			// either fit.Identify's own flat reason, or the sentence that says the fit decided; never the
			// old wording that quoted the probe's deltas as if the value were pinned down
			if !strings.Contains(got[f.Path], "noise variances") && !strings.Contains(got[f.Path], "the fit marked "+f.Path+" unobservable") {
				t.Errorf("%s: reason %q, want the identifiability reason or the fit-marked sentence", f.Path, got[f.Path])
			}
			if strings.Contains(got[f.Path], "moving that value alone") {
				t.Errorf("%s: reason %q quotes the probe's deltas", f.Path, got[f.Path])
			}
		}
		if flat == 0 {
			t.Fatal("the 99 s plan leaves no flat parameter: the test proves nothing")
		}
	})

	t.Run("a value the fit marked unobservable but a probe finds bracketed says the fit decided", func(t *testing.T) {
		// stop.duty of the shipped Arctic is pinned by the default plan; marking it unobservable by hand
		// reproduces the seed 28 case: the fit's reason (a threshold scan or profile) is not one the probe
		// of the kept value repeats, so the probe sees a bracketed value.
		fan, _, fitRec, _ := arcticFixtures(t)
		marked := fan.Clone()
		found := false
		for i := range marked.Provenance {
			if marked.Provenance[i].Path == "stop.duty" {
				marked.Provenance[i].Kind = model.KindUnobservable
				found = true
			}
		}
		if !found {
			t.Fatal("the shipped Arctic has no stop.duty provenance entry")
		}
		out := mustRender(t, Input{Fan: marked, FanName: "marked.toml", FanSHA256: "m", Fit: fitRec, FitName: "fit.ndjson",
			Version: "sil test"})
		got := unobservable(t, out)["stop.duty"]
		if !strings.HasPrefix(got, "the fit marked stop.duty unobservable") {
			t.Errorf("stop.duty reason %q does not start with the fit-marked sentence", got)
		}
		for _, bad := range []string{"noise variances", "moving that value alone", "does not pin"} {
			if strings.Contains(got, bad) {
				t.Errorf("stop.duty reason %q contains %q", got, bad)
			}
		}
	})

	t.Run("a fan that never stops has no start or coast", func(t *testing.T) {
		rec := record(t, noctua, miniPlanRest(40), fitSeed, "noctua-mini")
		res, err := fit.Run(rec, fit.Options{Base: &noctua})
		if err != nil {
			t.Fatal(err)
		}
		out := mustRender(t, Input{Fan: res.Params, FanName: "fitted.toml", FanSHA256: "f", Fit: rec, FitName: "mini.ndjson",
			Base: &noctua, BaseName: "noctua.toml", BaseSHA256: nsha, Version: "sil test"})
		got := unobservable(t, out)
		for _, path := range []string{"start.duty", "start.delay_s", "dynamics.coast_tau_s"} {
			if !strings.Contains(got[path], "a fan that never stops has no start or coast to observe") {
				t.Errorf("%s: reason %q", path, got[path])
			}
		}
	})

	t.Run("a fully assumed library fan lists nothing", func(t *testing.T) {
		out := mustRender(t, arcticInput(t, false))
		if rows := unobservable(t, out); len(rows) != 0 {
			t.Errorf("the shipped Arctic lists %v as unobservable", rows)
		}
	})
}

// TestReportBaseVsFitted: with a base the report has one row per value present in either file, reading
// "<base kind> <value> -> <fitted kind> <value>", or "<kind> <value> (copied)" when nothing changed.
func TestReportBaseVsFitted(t *testing.T) {
	in := arcticInput(t, false)
	fitted := in.Fan.Clone()
	fitted.TauUp = 1.03
	fitted.Measured = &model.Measured{Tolerance: "unverified"}
	for i, e := range fitted.Provenance {
		if e.Path == "dynamics.tau_up_s" {
			fitted.Provenance[i].Kind = model.KindMeasured
		}
	}
	fitted.Provenance = append(fitted.Provenance, model.ProvEntry{Path: "measured.tolerance", Kind: model.KindAssumed})
	in.Fan = fitted

	out := mustRender(t, in)
	rows := tableRows(t, out, "basefit")
	for path, want := range map[string]string{
		"dynamics.tau_up_s":    "assumed 1 -> measured 1.03",
		"dynamics.tau_down_s":  "assumed 2.5 (copied)",
		"datasheet.ref_rpm":    "datasheet 1800 (copied)",
		"measured.tolerance":   "absent -> assumed unverified",
		"tach.ppr":             "assumed 2 (copied)",
		"curve.up":             "assumed 0.05:200 0.1:300 0.2:480 0.4:820 0.6:1150 0.8:1480 1:1800 (copied)",
		"dynamics.coast_tau_s": "assumed 6 (copied)",
	} {
		r := rowOf(rows, path)
		if r == nil || r[1] != want {
			t.Errorf("%s row = %v, want %q", path, r, want)
		}
	}
	for i, r := range rows {
		if i > 0 && slices.Index(model.ValuePaths, r[0]) <= slices.Index(model.ValuePaths, rows[i-1][0]) {
			t.Errorf("rows are not in registry order: %s after %s", r[0], rows[i-1][0])
		}
	}

	in.Base, in.BaseName, in.BaseSHA256 = nil, "", ""
	if strings.Contains(mustRender(t, in), `id="basefit"`) {
		t.Error("a base-versus-fitted table without a base")
	}
}

// TestReportPPRWarning: the D-08 warning appears when the fitted maximum rpm is more than 1.5 times (or less
// than 1/1.5 of) the base's ref_rpm, and not at exactly those ratios.
func TestReportPPRWarning(t *testing.T) {
	in := arcticInput(t, false)
	if in.Base.Datasheet == nil || in.Base.Datasheet.RefRPM != 1800 {
		t.Fatalf("the Arctic's ref_rpm is %+v, the test assumes 1800", in.Base.Datasheet)
	}
	for _, c := range []struct {
		maxRPM float64
		warn   bool
	}{{1800, false}, {2700, false}, {2701, true}, {3600, true}, {1200, false}, {1199, true}, {900, true}} {
		fan := in.Fan.Clone()
		scale := c.maxRPM / 1800
		for _, curve := range []model.Curve{fan.Curve.Up, fan.Curve.Down} {
			for i := range curve {
				curve[i].RPM *= scale
			}
		}
		fan.MaxRPM = c.maxRPM
		in2 := in
		in2.Fan = fan
		out := mustRender(t, in2)
		items := tableRows(t, out, "warnings")
		warned := false
		for _, r := range items {
			if strings.Contains(r[0], "check tach.ppr") {
				warned = true
			}
		}
		if warned != c.warn {
			t.Errorf("fitted max %g rpm against ref_rpm 1800: warning %v, want %v (%v)", c.maxRPM, warned, c.warn, items)
		}
	}
}

// TestDecimate: min/max buckets keep at most 5,000 points, the first, the last and the extremes of every
// bucket, and series up to 5,000 points are untouched (T-06-17, D-20).
func TestDecimate(t *testing.T) {
	series := func(n int) (xs, ys []float64) {
		for i := 0; i < n; i++ {
			xs = append(xs, float64(i)*0.5)
			// a slow wave with a distinct spike up and down in every stretch, so each bucket has its own extremes
			y := 1000 + 400*math.Sin(float64(i)/300) + float64(i%7)
			if i%101 == 50 {
				y += 300
			}
			if i%97 == 40 {
				y -= 300
			}
			ys = append(ys, y)
		}
		return
	}
	for _, n := range []int{0, 1, 2, 3000, 4999, 5000} {
		xs, ys := series(n)
		ox, oy := decimate(xs, ys)
		if !slices.Equal(ox, xs) || !slices.Equal(oy, ys) {
			t.Errorf("%d points were changed", n)
		}
	}
	for _, n := range []int{5001, 7777, 12000} {
		xs, ys := series(n)
		ox, oy := decimate(xs, ys)
		if len(ox) != len(oy) || len(ox) > 5000 || len(ox) < 4000 {
			t.Fatalf("%d points became %d x and %d y values", n, len(ox), len(oy))
		}
		if ox[0] != xs[0] || oy[0] != ys[0] || ox[len(ox)-1] != xs[n-1] || oy[len(oy)-1] != ys[n-1] {
			t.Errorf("%d points: the first or the last point is gone", n)
		}
		if !slices.IsSorted(ox) {
			t.Errorf("%d points: x is not ascending", n)
		}
		for i, x := range ox { // every kept point is a point of the input
			if j := int(x / 0.5); xs[j] != x || ys[j] != oy[i] {
				t.Fatalf("%d points: kept point %d is not an input point", n, i)
			}
		}
		for b, bk := range bucketBounds(n, 5000) {
			lo, hi := math.Inf(1), math.Inf(-1)
			for _, y := range ys[bk[0]:bk[1]] {
				lo, hi = math.Min(lo, y), math.Max(hi, y)
			}
			gotLo, gotHi := math.Inf(1), math.Inf(-1)
			for i, x := range ox {
				if j := int(x / 0.5); j >= bk[0] && j < bk[1] {
					gotLo, gotHi = math.Min(gotLo, oy[i]), math.Max(gotHi, oy[i])
				}
			}
			if gotLo != lo || gotHi != hi {
				t.Fatalf("%d points, bucket %d [%d,%d): kept min %g max %g, bucket has %g and %g", n, b, bk[0], bk[1], gotLo, gotHi, lo, hi)
			}
		}
		ox2, oy2 := decimate(xs, ys)
		if !slices.Equal(ox, ox2) || !slices.Equal(oy, oy2) {
			t.Errorf("%d points: two calls differ", n)
		}
	}
	// gaps (NaN) neither panic nor move the first and last points
	xs, ys := series(9000)
	for i := 100; i < 400; i++ {
		ys[i] = math.NaN()
	}
	ox, oy := decimate(xs, ys)
	if len(ox) > 5000 || ox[0] != xs[0] || ox[len(ox)-1] != xs[8999] || len(oy) != len(ox) {
		t.Errorf("a series with gaps: %d points, first %g last %g", len(ox), ox[0], ox[len(ox)-1])
	}
}

// goldenInput is the fixed short input of the golden file: the 44-segment, 171 s plan of
// testdata/report-short-plan.toml on the Arctic, fit recording seed 21, hold-out recording seed 22 (D-30),
// fan = base = the shipped Arctic, tolerance the built-in one.
func goldenInput(t testing.TB) Input {
	t.Helper()
	plan, err := measure.LoadPlanFile(shortPlan, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	fan, fsha := loadFan(t, arcticFile)
	return Input{
		Fan: fan, FanName: "arctic.toml", FanSHA256: fsha,
		Fit: record(t, fan, plan, fitSeed, "short-fit"), FitName: "fit.ndjson",
		Holdout: record(t, fan, plan, holdSeed, "short-hold"), HoldoutName: "holdout.ndjson",
		Base: &fan, BaseName: "arctic.toml", BaseSHA256: fsha,
		Tolerance: compare.DefaultTolerance, ToleranceName: "builtin", Version: "sil test",
	}
}

// TestReportGolden pins the bytes of one short report (D-21). `go test ./internal/analyze/report/ -run
// TestReportGolden -update` rewrites the file; review the diff before committing it.
func TestReportGolden(t *testing.T) {
	in := goldenInput(t)

	segs := in.Fit.Header.Plan.Segments
	total, groups := 0.0, map[string]int{}
	for _, s := range segs {
		total += s.DwellS
		if s.Role == recording.RoleRepeat {
			groups[s.Group]++
		}
	}
	if len(segs) != 44 || total != 171 || len(groups) != 3 || groups["pass1"] != 2 || groups["pass2"] != 2 || groups["pass3"] != 2 {
		t.Fatalf("the golden plan has %d segments, %g s, repeat groups %v; want 44, 171 and pass1..pass3 with two each", len(segs), total, groups)
	}

	b, verdict, err := RenderWithVerdict(in)
	if err != nil {
		t.Fatal(err)
	}
	if verdict == nil || verdict.Repeatability.Source != compare.SourceRepeatBlock || verdict.Repeatability.Pairs != 3 {
		t.Fatalf("repeatability = %+v, want repeat_block with 3 pairs (D-32)", verdict)
	}
	if !verdict.Pass {
		t.Errorf("the golden verdict is FAIL: %v", verdict.Metrics)
	}
	if len(b) > 300<<10 {
		t.Errorf("the golden report is %d bytes, want under 300 KiB", len(b))
	}

	const golden = "testdata/report.golden.html"
	if *update {
		if err := os.WriteFile(golden, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(b, want) {
		i := 0
		for i < len(b) && i < len(want) && b[i] == want[i] {
			i++
		}
		line := 1 + bytes.Count(b[:i], []byte("\n"))
		t.Fatalf("the report differs from %s at byte %d (line %d): got %q, want %q; run with -update after reviewing", golden, i, line,
			b[i:min(len(b), i+80)], want[i:min(len(want), i+80)])
	}
}
