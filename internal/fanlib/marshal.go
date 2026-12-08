package fanlib

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"github.com/zeroflow/esphome-sil/internal/model"
)

// Marshal writes p as a schema 2 fan file: the one fan.toml writer. The text comes from a template
// (marshalTemplate) in the table order of the shipped files, every value line ends with a comment naming
// its provenance kind, and [provenance] lists the entries of p.Provenance in order. Floats are printed
// with strconv.FormatFloat(x, 'g', -1, 64), the shortest text that parses back to the same bits.
//
// Marshal is only a printer: it does not correct p. Its output is parsed with Parse before it is
// returned, so it never hands out bytes the strict loader would refuse, and a Params that breaks a
// loader rule (a provenance entry for an absent value, a name that is empty) is returned as the loader's
// located error with no bytes. Strings are written as TOML basic strings with backslash and double quote
// escaped; a string with a control character is refused, so no text can end a line, open a table or
// break out of a comment (T-06-08).
func Marshal(p model.Params) ([]byte, error) {
	if p.Schema != 2 {
		return nil, fmt.Errorf("fanlib.Marshal writes schema 2 only (Params.Schema is %d)", p.Schema)
	}
	d, err := newMarshalData(p)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := marshalTemplate.Execute(&buf, d); err != nil {
		return nil, fmt.Errorf("fanlib.Marshal: %w", err)
	}
	out := buf.Bytes()
	if _, err := Parse("fanlib.Marshal output", out); err != nil {
		return nil, err
	}
	return out, nil
}

// val is one printed value and the comment that ends its line ("" or "  # <kind>").
type val struct{ V, C string }

type kv struct{ K, V string }

// marshalData is what the template prints: preformatted strings, no arithmetic in the template.
type marshalData struct {
	Name      string
	Sources   []kv
	StopDuty  val
	StartDuty val
	StartDly  val
	TauUp     val
	TauDown   val
	CoastTau  val
	HasTau2   bool
	Tau2      val
	HasLagExp bool
	LagExp    val

	UpDuty, UpRPM     val
	HasDown           bool
	DownDuty, DownRPM val

	HasTach     bool
	PPR, Noise  val
	HasDatasht  bool
	Air, Pw, Rf val

	HasMeasured                          bool
	MDate, MBoard, MESPHome, MSHA, MTolr val

	Prov []kv
}

// quote renders s as a TOML basic string. A control character makes it fail.
func quote(s string) (string, error) {
	if hasControl(s) {
		return "", fmt.Errorf("fanlib.Marshal: %q holds a control character", s)
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`, nil
}

func num(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

func numList(xs []float64) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = num(x)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// newMarshalData formats every value of p. It refuses a string with a control character.
func newMarshalData(p model.Params) (marshalData, error) {
	var d marshalData
	var err error
	str := func(s string) string {
		if err != nil {
			return ""
		}
		var q string
		q, err = quote(s)
		return q
	}
	d.Name = str(p.Name)

	ids := make([]string, 0, len(p.Sources))
	for id := range p.Sources {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		key := id
		if !sourceID.MatchString(id) {
			key = str(id) // a quoted key can never end the line; the loader refuses the id itself
		}
		d.Sources = append(d.Sources, kv{key, str(p.Sources[id])})
	}

	kinds := map[string]string{}
	for _, e := range p.Provenance {
		if hasControl(e.Kind) || hasControl(e.Source) || hasControl(e.Path) {
			return d, fmt.Errorf("fanlib.Marshal: provenance entry %q holds a control character", e.Path)
		}
		kinds[e.Path] = e.Kind
	}
	v := func(path, text string) val {
		if k := kinds[path]; k != "" {
			return val{text, "  # " + k}
		}
		return val{text, ""}
	}

	d.StopDuty = v("stop.duty", num(p.MinDuty))
	d.StartDuty = v("start.duty", num(p.StartDuty))
	d.StartDly = v("start.delay_s", num(p.StartDelay.Seconds()))
	d.TauUp = v("dynamics.tau_up_s", num(p.TauUp))
	d.TauDown = v("dynamics.tau_down_s", num(p.TauDown))
	d.CoastTau = v("dynamics.coast_tau_s", num(p.CoastTau))
	if p.Tau2 > 0 || kinds["dynamics.tau2_s"] != "" { // optional: absent means one lag
		d.HasTau2 = true
		d.Tau2 = v("dynamics.tau2_s", num(p.Tau2))
	}
	if p.LagSpeedExp > 0 || kinds["dynamics.lag_speed_exp"] != "" { // optional: absent means lags independent of speed
		d.HasLagExp = true
		d.LagExp = v("dynamics.lag_speed_exp", num(p.LagSpeedExp))
	}

	curve := func(path string, c model.Curve) (duty, rpm val) {
		ds, rs := make([]float64, len(c)), make([]float64, len(c))
		for i, pt := range c {
			ds[i], rs[i] = pt.Duty, pt.RPM
		}
		return v(path, numList(ds)), v(path, numList(rs))
	}
	d.UpDuty, d.UpRPM = curve("curve.up", p.Curve.Up)
	if len(p.Curve.Down) > 0 {
		d.HasDown = true
		d.DownDuty, d.DownRPM = curve("curve.down", p.Curve.Down)
	}
	if p.Tach.PPR > 0 {
		d.HasTach = true
		d.PPR = v("tach.ppr", strconv.Itoa(p.Tach.PPR))
		d.Noise = v("tach.noise_rpm", num(p.Tach.NoiseRPM))
	}
	if s := p.Datasheet; s != nil {
		d.HasDatasht = true
		d.Air = v("datasheet.airflow_m3h", num(s.AirflowM3h))
		d.Pw = v("datasheet.power_w", num(s.PowerW))
		d.Rf = v("datasheet.ref_rpm", num(s.RefRPM))
	}
	if m := p.Measured; m != nil {
		d.HasMeasured = true
		d.MDate = val{V: str(m.Date)}
		d.MBoard = val{V: str(m.Board)}
		d.MESPHome = val{V: str(m.ESPHome)}
		d.MSHA = val{V: str(m.RecordingSHA256)}
		d.MTolr = v("measured.tolerance", str(m.Tolerance))
	}
	for _, e := range p.Provenance {
		text := e.Kind
		if e.Source != "" {
			text += ":" + e.Source
		}
		d.Prov = append(d.Prov, kv{str(e.Path), str(text)})
	}
	if err != nil {
		return d, err
	}
	return d, nil
}

// marshalTemplate is the layout of a written fan file: the table order and comment style of the shipped
// library files. Every value line is "key = value" plus its provenance comment.
var marshalTemplate = template.Must(template.New("fan.toml").Parse(`# Written by sil fan-analyze fit; review it and its report before promoting it into the library (D-09).
# Every value carries a provenance entry in [provenance].
schema = 2
name = {{.Name}}
{{- if .Sources}}

[sources]
{{- range .Sources}}
{{.K}} = {{.V}}
{{- end}}
{{- end}}

[stop]
duty = {{.StopDuty.V}}{{.StopDuty.C}}

[start]
duty = {{.StartDuty.V}}{{.StartDuty.C}}
delay_s = {{.StartDly.V}}{{.StartDly.C}}

[dynamics]
tau_up_s = {{.TauUp.V}}{{.TauUp.C}}
tau_down_s = {{.TauDown.V}}{{.TauDown.C}}
coast_tau_s = {{.CoastTau.V}}{{.CoastTau.C}}
{{- if .HasTau2}}
tau2_s = {{.Tau2.V}}{{.Tau2.C}}
{{- end}}
{{- if .HasLagExp}}
lag_speed_exp = {{.LagExp.V}}{{.LagExp.C}}
{{- end}}

[curve.up]
duty = {{.UpDuty.V}}{{.UpDuty.C}}
rpm = {{.UpRPM.V}}{{.UpRPM.C}}
{{- if .HasDown}}

[curve.down]
duty = {{.DownDuty.V}}{{.DownDuty.C}}
rpm = {{.DownRPM.V}}{{.DownRPM.C}}
{{- end}}
{{- if .HasTach}}

[tach]
ppr = {{.PPR.V}}{{.PPR.C}}
noise_rpm = {{.Noise.V}}{{.Noise.C}}
{{- end}}
{{- if .HasDatasht}}

[datasheet]
airflow_m3h = {{.Air.V}}{{.Air.C}}
power_w = {{.Pw.V}}{{.Pw.C}}
ref_rpm = {{.Rf.V}}{{.Rf.C}}
{{- end}}
{{- if .HasMeasured}}

[measured]
date = {{.MDate.V}}
board = {{.MBoard.V}}
esphome = {{.MESPHome.V}}
recording_sha256 = {{.MSHA.V}}
tolerance = {{.MTolr.V}}{{.MTolr.C}}
{{- end}}

[provenance]
{{- range .Prov}}
{{.K}} = {{.V}}
{{- end}}
`))
