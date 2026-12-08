// Package report renders the self-contained report.html of `sil fan-analyze report` (ANLZ-06): measured
// against model for the sweeps, steps and the start and stop of a fit recording (and of a hold-out
// recording), the fitted parameters with their provenance, what could not be observed, and the verdict.
//
// The report reruns the replay and the verdict itself, through the same replay.Run and compare.Verify the
// verify verb uses, so what it shows always matches its inputs. It is one file: the vendored uPlot is
// inlined from ui.FS(), and the page holds no network reference, no host data and no time (D-21): two renders
// of the same inputs are the same bytes. Every list is built from slices in a fixed order, never from map
// iteration.
//
// report imports the analyze packages, replay, model and ui; never engine or supervisor.
package report

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/fit"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
	"github.com/zeroflow/esphome-sil/internal/replay"
	"github.com/zeroflow/esphome-sil/ui"
)

//go:embed report.html.tmpl
var pageTemplate string

//go:embed report.js
var reportJS string

//go:embed report.css
var reportCSS string

// Input is everything a report is made of. Every *Name is a file base name chosen by the caller: the report
// never sees a path. Holdout and Base are optional; without a Holdout the report has no verdict. A zero
// Tolerance means compare.DefaultTolerance.
type Input struct {
	Fan                  model.Params
	FanName, FanSHA256   string
	Fit                  *recording.Recording
	FitName              string
	Holdout              *recording.Recording
	HoldoutName          string
	Base                 *model.Params
	BaseName, BaseSHA256 string
	Tolerance            compare.Tolerance
	ToleranceName        string
	Version              string
}

// Render is RenderWithVerdict without the verdict.
func Render(in Input) ([]byte, error) {
	b, _, err := RenderWithVerdict(in)
	return b, err
}

// noTachError is the report's own check for a fan without a [tach] table. It is compare.ErrNoTach to
// errors.Is, so a caller maps it like the same fault found by the verdict (G-IN-03).
type noTachError struct{}

func (noTachError) Error() string        { return "report needs a fan with a [tach] table" }
func (noTachError) Is(target error) bool { return target == compare.ErrNoTach }

// RenderWithVerdict renders the report and returns the verdict it shows (nil without a hold-out recording).
// It needs a fan with a [tach] table and a fit recording.
func RenderWithVerdict(in Input) ([]byte, *compare.Verdict, error) {
	switch {
	case in.Fit == nil:
		return nil, nil, errors.New("report needs a fit recording")
	case in.Fan.Tach.PPR <= 0:
		return nil, nil, noTachError{}
	}
	if in.Tolerance == (compare.Tolerance{}) {
		in.Tolerance = compare.DefaultTolerance
	}
	assets, err := loadAssets()
	if err != nil {
		return nil, nil, err
	}

	v := &view{Title: "fan-analyze report: " + noLinkText(in.Fan.Name)}
	var verdict *compare.Verdict
	if in.Holdout != nil {
		vd, err := compare.Verify(in.Holdout, in.Fan, in.FanSHA256, in.Tolerance)
		if err != nil {
			return nil, nil, fmt.Errorf("report: the verdict: %w", err)
		}
		verdict = &vd
	}
	v.addVerdict(verdict)
	v.addWarnings(in, verdict)
	v.addInputs(in)
	v.addParameters(in.Fan)
	v.Unobservable = unobservableRows(in)
	if in.Base != nil {
		v.HasBase, v.BaseVsFitted = true, baseVsFitted(*in.Base, in.Fan)
	}

	data := dataBlock{Plots: []plotJSON{}, Steady: []steadyJSON{}, Steps: []stepsJSON{}, Resp: []respJSON{}}
	groups := []struct {
		prefix, title string
		rec           *recording.Recording
	}{{"", "Fit recording", in.Fit}, {"holdout_", "Hold-out recording", in.Holdout}}
	for _, g := range groups {
		if g.rec == nil {
			continue
		}
		grp := plotGroup{Title: fmt.Sprintf("%s (plan %s)", g.title, noLinkText(g.rec.Header.Plan.Name)), Prefix: g.prefix}
		s := newSide(g.rec, in.Fan)
		for _, p := range buildPlots(s, in.Fan, g.prefix, g.title) {
			data.Plots = append(data.Plots, p.json)
			grp.Plots = append(grp.Plots, plotRef{ID: p.json.ID, Title: p.json.Title})
		}
		if st := s.steadyPlot(in.Fan); st != nil {
			st.ID = g.prefix + "steady"
			data.Steady = append(data.Steady, *st)
			grp.SteadyID = st.ID
		}
		traces := s.stepTraces(in.Fan.Tach.NoiseRPM)
		if st, rp := stepsPlot(traces); st != nil {
			st.ID, rp.ID = g.prefix+"steps", g.prefix+"resp"
			data.Steps, data.Resp = append(data.Steps, *st), append(data.Resp, *rp)
			grp.StepsID, grp.RespID = st.ID, rp.ID
		}
		for _, t := range traces {
			if t.leftOut == "" {
				grp.StepsDrawn++
				continue
			}
			grp.LeftOut = append(grp.LeftOut, kv3{fmt.Sprint(t.seg + 1), compact(t.fromDuty) + " -> " + compact(t.toDuty), t.because})
		}
		grp.Worst = s.worstSegments(g.prefix + "whole")
		v.Groups = append(v.Groups, grp)
	}
	blob, err := json.Marshal(data) // escapes <, > and & so the block cannot end its script element
	if err != nil {
		return nil, nil, fmt.Errorf("report: plot data: %w", err)
	}
	v.Data = template.JS(blob)
	v.UPlot, v.License, v.CSS, v.ReportJS = assets.js, assets.license, assets.css+"\n"+template.CSS(reportCSS), template.JS(reportJS)

	tmpl, err := template.New("report").Parse(pageTemplate)
	if err != nil {
		return nil, nil, fmt.Errorf("report: template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, v); err != nil {
		return nil, nil, fmt.Errorf("report: render: %w", err)
	}
	out := buf.Bytes()
	// The last line of defence of SC5: whatever got into the page, a network reference is an error.
	for _, bad := range []string{"http://", "https://"} {
		if bytes.Contains(out, []byte(bad)) {
			return nil, nil, fmt.Errorf("report: the page would contain %q", bad)
		}
	}
	return out, verdict, nil
}

// noLinkText puts a word joiner (U+2060) after the colon of every "://" in a user-supplied string, so a name
// that holds a URL can neither be followed nor break the no-http check (decision NOLINK). It is applied to
// every display string that comes from a file; [sources] texts are never printed at all.
func noLinkText(s string) string { return strings.ReplaceAll(s, "://", ":⁠//") }

// ---- inlined assets -------------------------------------------------------------------------------

type assets struct {
	js      template.JS
	css     template.CSS
	license template.HTML
}

var bannerRE = regexp.MustCompile(`(?s)^\s*/\*!.*?\*/\s*`)
var versionRE = regexp.MustCompile(`\(v(\d+\.\d+\.\d+)\)`)

// loadAssets reads the vendored uPlot from ui.FS() and prepares it for inlining: the leading banner comment
// (the one place the file names a URL) is removed, the MIT notice goes into an HTML comment. It refuses a
// script that could end its element or hold a network reference (T-06-18).
func loadAssets() (assets, error) {
	jsBytes, err := fs.ReadFile(ui.FS(), "vendor/uPlot.iife.min.js")
	if err != nil {
		return assets{}, fmt.Errorf("report: %w", err)
	}
	cssBytes, err := fs.ReadFile(ui.FS(), "vendor/uPlot.min.css")
	if err != nil {
		return assets{}, fmt.Errorf("report: %w", err)
	}
	licBytes, err := fs.ReadFile(ui.FS(), "vendor/LICENSE.uplot")
	if err != nil {
		return assets{}, fmt.Errorf("report: %w", err)
	}
	src := string(jsBytes)
	version := "unknown version"
	if m := versionRE.FindStringSubmatch(src); m != nil {
		version = m[1]
	}
	js := bannerRE.ReplaceAllString(src, "")
	if js == src {
		return assets{}, errors.New("report: the vendored uPlot has no leading banner comment to strip")
	}
	if strings.Contains(js, "http") || strings.Contains(strings.ToLower(js), "</script") {
		return assets{}, errors.New("report: the vendored uPlot holds a network reference or a script end tag")
	}
	css := string(cssBytes)
	if strings.Contains(css, "http") || strings.Contains(strings.ToLower(css), "</style") {
		return assets{}, errors.New("report: the vendored uPlot css holds a network reference or a style end tag")
	}
	lic := strings.TrimSpace(string(licBytes))
	if strings.Contains(lic, "--") || strings.Contains(lic, "://") {
		return assets{}, errors.New("report: the uPlot license text cannot go into an HTML comment")
	}
	return assets{
		js:      template.JS(js),
		css:     template.CSS(css),
		license: template.HTML("<!-- uPlot " + version + ", MIT license:\n" + lic + "\n-->"),
	}, nil
}

// ---- number formatting ----------------------------------------------------------------------------

// Fixed formatting (D-21): rpm one decimal, seconds three, duty and fractions three.
const (
	decRPM  = 1
	decSec  = 3
	decDuty = 3
)

// fixed formats v with dec decimals and never prints a negative zero.
func fixed(v float64, dec int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "n/a"
	}
	s := strconv.FormatFloat(v, 'f', dec, 64)
	if strings.HasPrefix(s, "-") && strings.Trim(s, "-0.") == "" {
		s = s[1:]
	}
	return s
}

// byUnit formats a verdict value by its unit.
func byUnit(v float64, unit string) string {
	if unit == "rpm" {
		return fixed(v, decRPM)
	}
	return fixed(v, decSec) // seconds, duty and fractions are all three decimals
}

// compact is the shortest decimal that reads back as v: 1 prints as "1", 1.03 as "1.03".
func compact(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// jsonNums renders a series as a JSON array with fixed decimals; a number that is not finite is null.
func jsonNums(vs []float64, dec int) json.RawMessage {
	b := make([]byte, 0, len(vs)*8+2)
	b = append(b, '[')
	for i, v := range vs {
		if i > 0 {
			b = append(b, ',')
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			b = append(b, "null"...)
		} else {
			b = append(b, fixed(v, dec)...)
		}
	}
	return append(b, ']')
}

// ---- plots ----------------------------------------------------------------------------------------

type dataBlock struct {
	Plots  []plotJSON   `json:"plots"`
	Steady []steadyJSON `json:"steady"`
	Steps  []stepsJSON  `json:"steps"`
	Resp   []respJSON   `json:"resp"`
}

// plotJSON is one chart of the data block. X is shared by every series of the plot.
type plotJSON struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Kind     string          `json:"kind"`
	XLabel   string          `json:"xlabel"`
	YLabel   string          `json:"ylabel"`
	X        json.RawMessage `json:"x"`
	Measured json.RawMessage `json:"measured"`
	Model    json.RawMessage `json:"model"`
	Curve    json.RawMessage `json:"curve,omitempty"`
	Residual json.RawMessage `json:"residual"`
}

type builtPlot struct{ json plotJSON }

// side is the measured and the replayed counts of one recording on the measured sample times.
type side struct {
	rec      *recording.Recording
	measured estimate.Counts
	replayed estimate.Counts
	ppr      int
}

// newSide replays the recording's script through the noise-free fan, exactly as compare.Verify does, and
// puts both through the one estimator. A recording entered running is replayed from the hold at EntryDuty
// (measure.ReplayEntry), so the plots show what verify judged.
func newSide(rec *recording.Recording, fan model.Params) side {
	clone := fan.Clone()
	clone.Tach.NoiseRPM = 0
	measured := estimate.FromSamples(rec.Samples)
	trace := replay.Run(clone, rec.Script(), replay.Options{
		Port: rec.Header.Port, Tick: model.Tick, End: rec.End(), CountsOnly: true,
		Entry: measure.ReplayEntry(measured, rec.Spans(), fan.Tach.PPR),
	})
	return side{
		rec: rec, measured: measured, ppr: fan.Tach.PPR,
		replayed: estimate.FromPulses(trace.Pulses, trace.Tick, rec.Origin()).Resample(measured.T),
	}
}

// rates is the measured and replayed rate over a window, NaN where the window is outside the counts.
func (s side) rates(w estimate.Window) (measured, replayed float64) {
	measured, replayed = math.NaN(), math.NaN()
	if v, ok := estimate.Rate(s.measured, w.From, w.To, s.ppr); ok {
		measured = v
	}
	if v, ok := estimate.Rate(s.replayed, w.From, w.To, s.ppr); ok {
		replayed = v
	}
	return
}

// tailNominal is the length of the window a sweep point is read over (06-04's shared clamp applies).
const tailNominal = 5 * time.Second

// Windows of the step and start/stop plots (D-19): 1 s long, every 0.5 s.
const (
	winLen    = time.Second
	winStride = 500 * time.Millisecond
)

// buildPlots builds the five plots of one recording, in the order sweep_up, sweep_down, step, startstop,
// whole; a plot whose roles the recording's plan does not have is left out. whole is every span, the plot
// the worst-segments table links into.
func buildPlots(s side, fan model.Params, prefix, group string) []builtPlot {
	var out []builtPlot
	add := func(p *plotJSON) {
		if p != nil {
			p.ID = prefix + p.ID
			p.Title = group + ": " + p.Title
			out = append(out, builtPlot{json: *p})
		}
	}
	add(s.sweepPlot("sweep_up", recording.RoleSweepUp, "Sweep up, rate over the end of each dwell", fan.Curve.Up))
	down := fan.Curve.Down
	if len(down) == 0 {
		down = fan.Curve.Up
	}
	add(s.sweepPlot("sweep_down", recording.RoleSweepDown, "Sweep down, rate over the end of each dwell", down))
	add(s.timePlot("step", "Duty steps, 1 s rate every 0.5 s", recording.RoleStep))
	add(s.timePlot("startstop", "Start and stop, 1 s rate every 0.5 s", recording.RoleStart, recording.RoleStop))
	add(s.timePlot("whole", "Whole recording, 1 s rate every 0.5 s"))
	return out
}

// sweepPlot has one point per dwell of the role, x = the dwell's duty (ascending), the measured and replayed
// rate over estimate.Tail of the dwell, and the fan's steady-state curve at that duty. A dwell without a
// window gives null values.
func (s side) sweepPlot(id, role, title string, curve model.Curve) *plotJSON {
	type point struct{ x, meas, repl, curve float64 }
	var pts []point
	for _, sp := range s.rec.Spans() {
		if sp.Role != role {
			continue
		}
		p := point{x: sp.Duty, meas: math.NaN(), repl: math.NaN(), curve: math.NaN()}
		if w, ok := estimate.Tail(sp.From, sp.To, tailNominal); ok {
			p.meas, p.repl = s.rates(w)
		}
		if len(curve) > 0 {
			p.curve = curve.At(sp.Duty)
		}
		pts = append(pts, p)
	}
	if len(pts) == 0 {
		return nil
	}
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].x < pts[j].x })
	x, meas, repl, cur := make([]float64, len(pts)), make([]float64, len(pts)), make([]float64, len(pts)), make([]float64, len(pts))
	for i, p := range pts {
		x[i], meas[i], repl[i], cur[i] = p.x, p.meas, p.repl, p.curve
	}
	if len(curve) == 0 {
		cur = nil
	}
	return finish(&plotJSON{ID: id, Title: title, Kind: "sweep", XLabel: "duty", YLabel: "rpm"}, decDuty, x, meas, repl, cur)
}

// timePlot is the 1 s rate every 0.5 s over the spans of the roles (every span without roles), x = the window
// end in seconds from the first command. Where the spans are not adjacent a gap point with null values breaks
// the line.
func (s side) timePlot(id, title string, roles ...string) *plotJSON {
	var x, meas, repl []float64
	origin := s.rec.Origin()
	prevTo := int64(-1)
	for _, sp := range s.rec.Spans() {
		if len(roles) > 0 && !slices.Contains(roles, sp.Role) {
			continue
		}
		if prevTo >= 0 && sp.From != prevTo {
			gap := float64(prevTo-origin) / 1e6
			if n := len(x); n > 0 && gap <= x[n-1] {
				gap = x[n-1] + 0.001
			}
			x, meas, repl = append(x, gap), append(meas, math.NaN()), append(repl, math.NaN())
		}
		for _, w := range estimate.Grid(sp.From, sp.To, winLen, winStride) {
			m, r := s.rates(w)
			x, meas, repl = append(x, float64(w.To-origin)/1e6), append(meas, m), append(repl, r)
		}
		prevTo = sp.To
	}
	if len(x) == 0 {
		return nil
	}
	return finish(&plotJSON{ID: id, Title: title, Kind: "time", XLabel: "time (s)", YLabel: "rpm"}, decSec, x, meas, repl, nil)
}

// finish computes the residual (measured minus model, NaN where either is missing), decimates every series
// of the plot by the same indexes when it is longer than maxPoints, and renders the series with their fixed
// decimals. cur may be nil.
func finish(p *plotJSON, xDec int, x, meas, repl, cur []float64) *plotJSON {
	res := make([]float64, len(x))
	for i := range res {
		res[i] = meas[i] - repl[i] // NaN when either side is
	}
	if len(x) > maxPoints {
		idx := decimateIdx(meas, maxPoints)
		pick := func(src []float64) []float64 {
			if src == nil {
				return nil
			}
			out := make([]float64, len(idx))
			for k, i := range idx {
				out[k] = src[i]
			}
			return out
		}
		x, meas, repl, cur, res = pick(x), pick(meas), pick(repl), pick(cur), pick(res)
	}
	p.X, p.Measured, p.Model, p.Residual = jsonNums(x, xDec), jsonNums(meas, decRPM), jsonNums(repl, decRPM), jsonNums(res, decRPM)
	if cur != nil {
		p.Curve = jsonNums(cur, decRPM)
	}
	return p
}

// ---- the page -------------------------------------------------------------------------------------

type kv struct{ K, V string }

type metricRow struct {
	Class, Name, Mark                    string
	Value, Unit, Limit, Floor, K, Rep, R string
}

type plotRef struct{ ID, Title string }

type plotGroup struct {
	Title, Prefix             string
	Plots                     []plotRef
	SteadyID, StepsID, RespID string
	StepsDrawn                int
	LeftOut                   []kv3
	Worst                     []worstRow
}

type view struct {
	Title    string
	License  template.HTML
	CSS      template.CSS
	UPlot    template.JS
	ReportJS template.JS
	Data     template.JS

	Verdict      string // PASS, FAIL or "no verdict"
	VerdictClass string
	VerdictNotes []string
	HasMetrics   bool
	Metrics      []metricRow
	Skipped      []kv
	Repeat       string

	Warnings     []string
	Inputs       []kv
	Parameters   []kv3
	Unobservable []kv
	BaseVsFitted []kv
	HasBase      bool
	Groups       []plotGroup
}

// kv3 is a row of three cells.
type kv3 struct{ A, B, C string }

// addVerdict fills the verdict section: PASS or FAIL with one row per metric in verdict order, or the words
// "no verdict" (D-18).
func (v *view) addVerdict(vd *compare.Verdict) {
	if vd == nil {
		v.Verdict, v.VerdictClass = "no verdict", "none"
		v.VerdictNotes = []string{"No hold-out recording was given, so there is nothing to judge the fan against. Give --holdout to get a verdict."}
		return
	}
	v.HasMetrics = true
	failing := 0
	var names []string
	for _, m := range vd.Metrics {
		row := metricRow{
			Class: "pass", Name: noLinkText(m.Name), Value: byUnit(m.Value, m.Unit), Unit: m.Unit,
			Limit: byUnit(m.Limit, m.Unit), Floor: byUnit(m.Floor, m.Unit), K: compact(m.K), Rep: byUnit(m.Repeatability, m.Unit), R: "pass",
		}
		if m.NearThreshold {
			row.Mark = "threshold-adjacent (D-31)"
		}
		if !m.Pass {
			row.Class, row.R = "fail", "FAIL"
			failing++
			names = append(names, m.Name)
		}
		v.Metrics = append(v.Metrics, row)
	}
	if vd.Pass {
		v.Verdict, v.VerdictClass = "PASS", "pass"
		v.VerdictNotes = append(v.VerdictNotes, fmt.Sprintf("All %d metrics are within their limits.", len(vd.Metrics)))
	} else {
		v.Verdict, v.VerdictClass = "FAIL", "fail"
		v.VerdictNotes = append(v.VerdictNotes, fmt.Sprintf("%d of %d metrics exceed their limit: %s.", failing, len(vd.Metrics), strings.Join(names, ", ")))
	}
	for _, sk := range vd.Skipped {
		v.Skipped = append(v.Skipped, kv{noLinkText(sk.Name), noLinkText(sk.Reason)})
	}
	r := vd.Repeatability
	v.Repeat = fmt.Sprintf("source %s, %d pairs of passes; steady %s rpm, rms %s rpm, t90 %s s",
		r.Source, r.Pairs, fixed(r.Steady, decRPM), fixed(r.RMS, decRPM), fixed(r.T90, decSec))
}

// recordingRows names a recording for the inputs table (D-19).
func recordingRows(label, name string, rec *recording.Recording) []kv {
	rows := []kv{
		{label + " recording", noLinkText(name)},
		{label + " recording sha256", rec.SHA256},
		{label + " plan", fmt.Sprintf("%s (%d segments)", noLinkText(rec.Header.Plan.Name), len(rec.Header.Plan.Segments))},
		{label + " sample period", fmt.Sprintf("%d ms", rec.Header.SampleMS)},
		{label + " board", noLinkText(rec.Header.Board)},
	}
	if rec.Header.Seed != nil {
		rows = append(rows, kv{label + " seed", strconv.FormatUint(*rec.Header.Seed, 10)})
	}
	return append(rows,
		kv{label + " tool", noLinkText(rec.Header.Tool)},
		kv{label + " gaps", strconv.Itoa(rec.Gaps)})
}

func (v *view) addInputs(in Input) {
	v.Inputs = append(v.Inputs, kv{"sil version", noLinkText(in.Version)})
	v.Inputs = append(v.Inputs, recordingRows("fit", in.FitName, in.Fit)...)
	if in.Holdout != nil {
		v.Inputs = append(v.Inputs, recordingRows("hold-out", in.HoldoutName, in.Holdout)...)
	} else {
		v.Inputs = append(v.Inputs, kv{"hold-out recording", "none"})
	}
	v.Inputs = append(v.Inputs,
		kv{"fan", noLinkText(in.Fan.Name)}, kv{"fan file", noLinkText(in.FanName)}, kv{"fan sha256", in.FanSHA256})
	if in.Base != nil {
		v.Inputs = append(v.Inputs, kv{"base file", noLinkText(in.BaseName)}, kv{"base sha256", in.BaseSHA256})
	} else {
		v.Inputs = append(v.Inputs, kv{"base file", "none"})
	}
	tolName, tolSHA := in.ToleranceName, in.Tolerance.SHA256
	if tolName == "" {
		tolName = "builtin"
	}
	if tolSHA == "" {
		tolSHA = "builtin"
	}
	prov := "no"
	if in.Tolerance.Provisional {
		prov = "yes"
	}
	v.Inputs = append(v.Inputs, kv{"tolerance", noLinkText(tolName)}, kv{"tolerance sha256", tolSHA}, kv{"tolerance provisional", prov})
}

// addParameters lists every value of the registry in model.ValuePaths order with its value and its
// provenance as kind:source (the source text itself is never printed).
func (v *view) addParameters(p model.Params) {
	for _, path := range model.ValuePaths {
		val, ok := valueText(p, path)
		if !ok {
			val = "absent"
		}
		v.Parameters = append(v.Parameters, kv3{path, val, provText(p, path)})
	}
}

// valueText is the value at a registry path as the shortest decimal, and false when the file has none.
func valueText(p model.Params, path string) (string, bool) {
	switch path {
	case "stop.duty":
		return compact(p.MinDuty), true
	case "start.duty":
		return compact(p.StartDuty), true
	case "start.delay_s":
		return compact(p.StartDelay.Seconds()), true
	case "dynamics.tau_up_s":
		return compact(p.TauUp), true
	case "dynamics.tau_down_s":
		return compact(p.TauDown), true
	case "dynamics.coast_tau_s":
		return compact(p.CoastTau), true
	case "dynamics.tau2_s":
		return compact(p.Tau2), p.Tau2 > 0 || hasProv(p, path)
	case "dynamics.lag_speed_exp":
		return compact(p.LagSpeedExp), p.LagSpeedExp > 0 || hasProv(p, path)
	case "curve.up":
		return curveText(p.Curve.Up)
	case "curve.down":
		return curveText(p.Curve.Down)
	case "tach.ppr":
		return strconv.Itoa(p.Tach.PPR), true
	case "tach.noise_rpm":
		return compact(p.Tach.NoiseRPM), true
	case "datasheet.airflow_m3h", "datasheet.power_w", "datasheet.ref_rpm":
		if p.Datasheet == nil {
			return "", false
		}
		return compact(map[string]float64{
			"datasheet.airflow_m3h": p.Datasheet.AirflowM3h, "datasheet.power_w": p.Datasheet.PowerW,
			"datasheet.ref_rpm": p.Datasheet.RefRPM}[path]), true
	case "measured.tolerance":
		if p.Measured == nil {
			return "", false
		}
		return noLinkText(p.Measured.Tolerance), true
	}
	return "", false
}

// hasProv reports whether p has a provenance entry for path: an optional value written as 0 is present.
func hasProv(p model.Params, path string) bool {
	for _, e := range p.Provenance {
		if e.Path == path {
			return true
		}
	}
	return false
}

// curveText lists a curve as duty:rpm points.
func curveText(c model.Curve) (string, bool) {
	if len(c) == 0 {
		return "", false
	}
	parts := make([]string, len(c))
	for i, pt := range c {
		parts[i] = compact(pt.Duty) + ":" + compact(pt.RPM)
	}
	return strings.Join(parts, " "), true
}

// provText is kind or kind:source of a path.
func provText(p model.Params, path string) string {
	for _, e := range p.Provenance {
		if e.Path == path {
			if e.Source != "" {
				return e.Kind + ":" + noLinkText(e.Source)
			}
			return e.Kind
		}
	}
	return "none"
}

// ---- decimation -----------------------------------------------------------------------------------

// maxPoints is the most points a series of the report has (D-20).
const maxPoints = 5000

// bucketBounds splits the interior points 1..n-2 of an n-point series into the (max-2)/2 buckets decimateIdx
// takes the extremes of: half-open [lo, hi) index ranges, in order, that cover the interior exactly.
func bucketBounds(n, max int) [][2]int {
	buckets := (max - 2) / 2
	interior := n - 2
	if n <= max || buckets < 1 {
		return nil
	}
	out := make([][2]int, 0, buckets)
	for b := 0; b < buckets; b++ {
		lo, hi := 1+b*interior/buckets, 1+(b+1)*interior/buckets
		if hi > lo {
			out = append(out, [2]int{lo, hi})
		}
	}
	return out
}

// decimateIdx returns the indexes a series of at most max points keeps: all of them when it has max points
// or fewer, else the first, the last, and the index of the minimum and of the maximum of ys in every bucket
// of bucketBounds (a bucket without a number keeps its first index, so a gap stays a gap). The indexes are
// ascending and at most max.
func decimateIdx(ys []float64, max int) []int {
	n := len(ys)
	if n <= max {
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}
		return idx
	}
	idx := make([]int, 0, max)
	idx = append(idx, 0)
	for _, bk := range bucketBounds(n, max) {
		imin, imax := -1, -1
		for i := bk[0]; i < bk[1]; i++ {
			if math.IsNaN(ys[i]) {
				continue
			}
			if imin < 0 || ys[i] < ys[imin] {
				imin = i
			}
			if imax < 0 || ys[i] > ys[imax] {
				imax = i
			}
		}
		switch {
		case imin < 0:
			idx = append(idx, bk[0])
		case imin == imax:
			idx = append(idx, imin)
		case imin < imax:
			idx = append(idx, imin, imax)
		default:
			idx = append(idx, imax, imin)
		}
	}
	return append(idx, n-1)
}

// decimate reduces the points (xs[i], ys[i]) to at most 5,000 by min/max buckets of ys.
func decimate(xs, ys []float64) ([]float64, []float64) {
	if len(ys) <= maxPoints {
		return xs, ys
	}
	idx := decimateIdx(ys, maxPoints)
	ox, oy := make([]float64, len(idx)), make([]float64, len(idx))
	for k, i := range idx {
		ox[k], oy[k] = xs[i], ys[i]
	}
	return ox, oy
}

// ---- warnings, unobservable values and base versus fitted -------------------------------------------

// The fixed reasons of values no recording of this board can tell.
const (
	whyNeverStops = "a fan that never stops has no start or coast to observe"
	whyDatasheet  = "airflow and power are not observable from tach counts on Rev 3.3"
)

// addWarnings lists what to look at before promoting the fit: the D-08 ppr check against the base's ref_rpm
// and a verdict that is not a hold-out verdict.
func (v *view) addWarnings(in Input, verdict *compare.Verdict) {
	if in.Base != nil && in.Base.Datasheet != nil && in.Base.Datasheet.RefRPM > 0 {
		maxRPM := math.Max(in.Fan.Curve.Up.Max(), in.Fan.Curve.Down.Max())
		if w, bad := fit.PPRWarning(maxRPM, in.Base.Datasheet.RefRPM); bad {
			v.Warnings = append(v.Warnings, fmt.Sprintf("%s (ppr %d used, D-08)", w.Message, in.Fan.Tach.PPR))
		}
	}
	if verdict != nil && !verdict.Holdout {
		v.Warnings = append(v.Warnings, "The fan was fitted from the hold-out recording: the verdict is an in-sample check, not a hold-out verdict.")
	}
}

// provKind is the provenance kind of a path, or "none" when the file has no entry.
func provKind(p model.Params, path string) string {
	for _, e := range p.Provenance {
		if e.Path == path {
			return e.Kind
		}
	}
	return "none"
}

// unobservableRows lists, in model.ValuePaths order, every value the fan file says it could not observe
// (provenance kind unobservable) and, per D-27, the datasheet values a file without a [datasheet] table
// does not have, each with its reason. A flat parameter gets the reason of fit.Identify at the written
// values; a value the fit marked unobservable but that fit.Identify finds bracketed gets the sentence that
// the fit decided and that the probe cannot show why (never the probe's deltas, D-19); a fan that never
// stops has no start or coast.
func unobservableRows(in Input) []kv {
	fan := in.Fan
	var ids []fit.Ident
	identified := false
	identOf := func(path string) (fit.Ident, bool) {
		if !identified {
			identified = true
			ids, _ = fit.Identify(in.Fit, fan, fan.Tach.PPR) // an error leaves ids empty: the reason says less, nothing else changes
		}
		for _, id := range ids {
			if id.Path == path {
				return id, true
			}
		}
		return fit.Ident{}, false
	}
	var rows []kv
	for _, path := range model.ValuePaths {
		var reason string
		switch {
		case strings.HasPrefix(path, "datasheet.") && fan.Datasheet == nil:
			reason = whyDatasheet
		case provKind(fan, path) != model.KindUnobservable:
			continue
		case path == "tach.ppr":
			reason = fmt.Sprintf("ppr is not observable from pulse counts; %d used", fan.Tach.PPR)
		case path == "tach.noise_rpm":
			reason = fmt.Sprintf("no dwell of 14 s or more at 100 rpm or above to read the noise from; %s rpm written", compact(fan.Tach.NoiseRPM))
		case fan.BelowMin == "hold" && (path == "start.duty" || path == "start.delay_s" || path == "dynamics.coast_tau_s"):
			reason = whyNeverStops
		default:
			id, ok := identOf(path)
			switch {
			case ok && id.Flat:
				reason = id.Reason
			case ok:
				// The fit marked this value, but a probe of the kept value alone finds it bracketed. The
				// probe is not the fit's test, so its two deltas say nothing about why the fit decided so and
				// are not quoted: quoting them reads as if the recording had pinned the value down.
				reason = fmt.Sprintf("the fit marked %s unobservable, so the file keeps the base or template value; a probe of this value alone does not show why, because the fit's reason comes from a test the probe does not repeat (a threshold scan or stop profile that could not separate neighbouring ramp duties, or a value that only mattered through another unobservable value)", path)
			default:
				reason = fmt.Sprintf("the recording does not pin %s down, so the file keeps the base or template value", path)
			}
		}
		rows = append(rows, kv{path, noLinkText(reason)})
	}
	return rows
}

// baseVsFitted has one row per value of the registry present in either file: "<base kind> <value> ->
// <fitted kind> <value>", or "<kind> <value> (copied)" when kind and value are the same. A side without the
// value reads "absent".
func baseVsFitted(base, fan model.Params) []kv {
	var rows []kv
	for _, path := range model.ValuePaths {
		bv, bok := valueText(base, path)
		fv, fok := valueText(fan, path)
		if !bok && !fok {
			continue
		}
		bk, fk := provKind(base, path), provKind(fan, path)
		var text string
		switch {
		case bok && fok && bk == fk && bv == fv:
			text = fmt.Sprintf("%s %s (copied)", bk, bv)
		default:
			side := func(kind, val string, ok bool) string {
				if !ok {
					return "absent"
				}
				return kind + " " + val
			}
			text = side(bk, bv, bok) + " -> " + side(fk, fv, fok)
		}
		rows = append(rows, kv{path, text})
	}
	return rows
}
