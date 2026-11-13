package report

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	arcticFile = "../../../fans/arctic-p12-pwm-pst.toml"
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

	want := []string{"sweep_up", "sweep_down", "step", "startstop", "holdout_sweep_up", "holdout_sweep_down", "holdout_step", "holdout_startstop"}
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
	if near == nil || !strings.Contains(near[0], "threshold-adjacent (D-31)") || near[4] != "60.0" {
		t.Errorf("steady_up_0.12 row = %v, want the D-31 mark and floor 60.0", near)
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
