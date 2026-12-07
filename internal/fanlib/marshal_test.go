package fanlib

import (
	"reflect"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/model"
)

// shippedAndFixtures are the schema 2 files whose round trip is pinned by explicit path.
var shippedAndFixtures = []string{
	"../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml",
	"../../fans/noctua-nf-a12x25-pwm.toml",
	"../../testdata/fans-v2/curve-test.toml",
	"../../testdata/fans-v2/load-test.toml",
	"../../testdata/fans-v2/s7-steady.toml",
	"../../testdata/fans-v2/startstop-test.toml",
}

const provBlock = `
[provenance]
"stop.duty" = "assumed"
"start.duty" = "assumed"
"start.delay_s" = "assumed"
"dynamics.tau_up_s" = "assumed"
"dynamics.tau_down_s" = "assumed"
"dynamics.coast_tau_s" = "assumed"
"curve.up" = "assumed"
`

// literalCase is a Params built by Parse of a literal TOML, so every derived field is canonical.
type literalCase struct{ name, toml string }

func literalCases() []literalCase {
	const head = "schema = 2\nname = \"Literal fan\"\n\n[stop]\nduty = 0.05\n\n[start]\nduty = 0.10\ndelay_s = 0.4\n\n" +
		"[dynamics]\ntau_up_s = 1.0\ntau_down_s = 2.5\ncoast_tau_s = 6.0\n\n"
	const up = "[curve.up]\nduty = [0.05, 0.20, 1.00]\nrpm = [200, 480, 1800]\n\n"
	const down = "[curve.down]\nduty = [0.05, 0.20, 1.00]\nrpm = [200, 450, 1800]\n\n"
	const tach = "[tach]\nppr = 2\nnoise_rpm = 20.5\n\n"
	const ds = "[datasheet]\nairflow_m3h = 95.7\npower_w = 1.2\nref_rpm = 1800\n\n"
	const meas = "[measured]\ndate = \"synthetic\"\nboard = \"fake\"\nesphome = \"none\"\nrecording_sha256 = \"abc123\"\ntolerance = \"unverified\"\n\n"
	full := provBlock + "\"curve.down\" = \"measured\"\n\"tach.ppr\" = \"assumed\"\n\"tach.noise_rpm\" = \"measured\"\n" +
		"\"datasheet.airflow_m3h\" = \"assumed\"\n\"datasheet.power_w\" = \"assumed\"\n\"datasheet.ref_rpm\" = \"assumed\"\n" +
		"\"measured.tolerance\" = \"assumed\"\n"
	return []literalCase{
		{"all tables", head + up + down + tach + ds + meas + full},
		{"measured only", head + up + meas + provBlock + "\"measured.tolerance\" = \"assumed\"\n"},
		{"no curve.down", head + up + tach + provBlock + "\"tach.ppr\" = \"unobservable\"\n\"tach.noise_rpm\" = \"measured\"\n"},
		{"no tach", head + up + down + provBlock + "\"curve.down\" = \"measured\"\n"},
		{"no datasheet", head + up + down + tach + provBlock + "\"curve.down\" = \"measured\"\n\"tach.ppr\" = \"assumed\"\n\"tach.noise_rpm\" = \"measured\"\n"},
		{"never stops", strings.Replace(head, "duty = 0.05", "duty = 0.0", 1) +
			"[curve.up]\nduty = [0.0, 0.20, 1.00]\nrpm = [450, 450, 2000]\n\n" +
			"[curve.down]\nduty = [0.0, 0.20, 1.00]\nrpm = [450, 450, 2000]\n\n" + tach + provBlock +
			"\"curve.down\" = \"assumed\"\n\"tach.ppr\" = \"assumed\"\n\"tach.noise_rpm\" = \"assumed\"\n"},
		{"delay 0.412 and sources", strings.Replace(strings.Replace(head, "delay_s = 0.4", "delay_s = 0.412", 1), "[stop]",
			"[sources]\nbench = \"the \\\"bench\\\" note with a back\\\\slash\"\nzeta = \"z\"\n\n[stop]", 1) + up +
			strings.Replace(provBlock, "\"curve.up\" = \"assumed\"", "\"curve.up\" = \"measured:bench\"", 1)},
		{"awkward floats", strings.Replace(strings.Replace(head, "tau_up_s = 1.0", "tau_up_s = 0.1", 1), "tau_down_s = 2.5", "tau_down_s = 0.30000000000000004", 1) +
			"[curve.up]\nduty = [0.0, 0.07, 1.0]\nrpm = [0, 1234.5678, 100000]\n\n" + provBlock},
	}
}

func parseLiteral(t *testing.T, c literalCase) model.Params {
	t.Helper()
	p, err := Parse(c.name, []byte(c.toml))
	if err != nil {
		t.Fatalf("literal case %q does not load: %v", c.name, err)
	}
	return p
}

func checkRoundTrip(t *testing.T, label string, p model.Params) {
	t.Helper()
	out, err := Marshal(p)
	if err != nil {
		t.Fatalf("%s: Marshal: %v", label, err)
	}
	back, err := Parse(label, out)
	if err != nil {
		t.Fatalf("%s: Parse(Marshal(p)): %v\n%s", label, err, out)
	}
	if !reflect.DeepEqual(back, p) {
		t.Errorf("%s: Parse(Marshal(p)) differs from p\n got %+v\nwant %+v\n%s", label, back, p, out)
	}
	again, err := Marshal(back)
	if err != nil {
		t.Fatalf("%s: second Marshal: %v", label, err)
	}
	if string(again) != string(out) {
		t.Errorf("%s: Marshal is not idempotent\nfirst:\n%s\nsecond:\n%s", label, out, again)
	}
}

func TestMarshalRoundTrip(t *testing.T) {
	for _, path := range shippedAndFixtures {
		t.Run(path, func(t *testing.T) {
			p, _, err := LoadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			checkRoundTrip(t, path, p)
		})
	}
	for _, c := range literalCases() {
		t.Run(c.name, func(t *testing.T) { checkRoundTrip(t, c.name, parseLiteral(t, c)) })
	}
	t.Run("literal cases carry what they claim", func(t *testing.T) {
		cs := literalCases()
		if p := parseLiteral(t, cs[0]); p.Measured == nil || p.Datasheet == nil || p.Tach.PPR != 2 || len(p.Curve.Down) == 0 {
			t.Errorf("all tables: %+v", p)
		}
		if p := parseLiteral(t, cs[2]); len(p.Curve.Down) != 0 {
			t.Errorf("no curve.down: has a down curve")
		}
		if p := parseLiteral(t, cs[3]); p.Tach.PPR != 0 {
			t.Errorf("no tach: ppr %d", p.Tach.PPR)
		}
		if p := parseLiteral(t, cs[4]); p.Datasheet != nil {
			t.Errorf("no datasheet: has one")
		}
		if p := parseLiteral(t, cs[5]); p.BelowMin != "hold" || p.MinDuty != 0 {
			t.Errorf("never stops: %+v", p)
		}
		if p := parseLiteral(t, cs[6]); p.StartDelay.Milliseconds() != 412 || p.Sources["bench"] != `the "bench" note with a back\slash` {
			t.Errorf("delay and sources: %v %v", p.StartDelay, p.Sources)
		}
	})
}

func TestMarshalIdempotent(t *testing.T) {
	for _, path := range shippedAndFixtures {
		p, _, err := LoadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		a, err := Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		back, err := Parse(path, a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Marshal(back)
		if err != nil {
			t.Fatal(err)
		}
		if string(a) != string(b) {
			t.Errorf("%s: Marshal(Parse(Marshal(p))) != Marshal(p)", path)
		}
		c, _ := Marshal(p)
		if string(a) != string(c) {
			t.Errorf("%s: two Marshal calls differ", path)
		}
	}
}

func TestMarshalRefuses(t *testing.T) {
	base := parseLiteral(t, literalCases()[0])
	for _, c := range []struct {
		name string
		mod  func(p *model.Params)
		want string
	}{
		{"schema 1", func(p *model.Params) { p.Schema = 1 }, "schema 2"},
		{"schema 0", func(p *model.Params) { p.Schema = 0 }, "schema 2"},
		{"newline in name", func(p *model.Params) { p.Name = "a\nb" }, "control"},
		{"escape in name", func(p *model.Params) { p.Name = "a\x1b[31mb" }, "control"},
		{"tab in a source text", func(p *model.Params) { p.Sources = map[string]string{"s": "a\tb"} }, "control"},
		{"newline in a source id", func(p *model.Params) { p.Sources = map[string]string{"a\nb": "x"} }, "control"},
		{"control in measured", func(p *model.Params) { p.Measured.Board = "fa\x00ke" }, "control"},
		{"control in a provenance kind", func(p *model.Params) { p.Provenance[0].Kind = "assumed\n[stop]" }, "control"},
		{"provenance names an absent value", func(p *model.Params) {
			p.Datasheet = nil
		}, "datasheet"},
		{"empty name", func(p *model.Params) { p.Name = "" }, "name"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := base.Clone()
			c.mod(&p)
			out, err := Marshal(p)
			if err == nil {
				t.Fatalf("Marshal accepted it:\n%s", out)
			}
			if out != nil {
				t.Errorf("Marshal returned bytes with its error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %q does not mention %q", err, c.want)
			}
		})
	}
	t.Run("quote and backslash in the name are escaped, not injected", func(t *testing.T) {
		p := base.Clone()
		p.Name = `evil" \ name`
		out, err := Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		back, err := Parse("x", out)
		if err != nil || back.Name != p.Name {
			t.Errorf("name %q came back as %q (%v)", p.Name, back.Name, err)
		}
	})
}

func TestMarshalComments(t *testing.T) {
	p, _, err := LoadFile("../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml")
	if err != nil {
		t.Fatal(err)
	}
	out, err := Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(out), "\n")
	if !strings.HasPrefix(lines[0], "# Written by sil fan-analyze fit") {
		t.Errorf("first line %q is not the header comment", lines[0])
	}
	kinds := map[string]string{}
	for _, e := range p.Provenance {
		kinds[e.Path] = e.Kind
	}
	valueKeys := map[string]string{
		"duty": "", "delay_s": "", "tau_up_s": "", "tau_down_s": "", "coast_tau_s": "",
		"rpm": "", "ppr": "", "noise_rpm": "", "airflow_m3h": "", "power_w": "", "ref_rpm": "",
	}
	table, seen := "", 0
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			table = strings.Trim(l, "[]")
			continue
		}
		key, _, ok := strings.Cut(l, " = ")
		if !ok || table == "provenance" || table == "sources" {
			continue
		}
		if _, isValue := valueKeys[key]; !isValue {
			continue
		}
		path := table + "." + key
		if table == "curve.up" || table == "curve.down" {
			path = table
		}
		want := kinds[path]
		if !strings.HasSuffix(l, "  # "+want) {
			t.Errorf("value line %q does not end with %q", l, "  # "+want)
		}
		seen++
	}
	if seen < 14 {
		t.Errorf("checked only %d value lines", seen)
	}
	// The provenance block is in model.ValuePaths order.
	var got []string
	in := false
	for _, l := range lines {
		if l == "[provenance]" {
			in = true
			continue
		}
		if in && strings.HasPrefix(l, `"`) {
			got = append(got, strings.Trim(strings.SplitN(l, `"`, 3)[1], `"`))
		}
	}
	var want []string
	for _, e := range p.Provenance {
		want = append(want, e.Path)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("provenance order %v, want %v", got, want)
	}
}

func TestMeasuredLoads(t *testing.T) {
	const record = "[measured]\ndate = \"2026-11-10\"\nboard = \"rev33\"\nesphome = \"2026.10.1\"\nrecording_sha256 = \"abc123\"\ntolerance = \"0.05\"\n"
	body := strings.Replace(v2base, "\n[provenance]", "\n"+record+"\n[provenance]", 1) + "\"measured.tolerance\" = \"measured\"\n"
	p, err := Parse("measured", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := &model.Measured{Date: "2026-11-10", Board: "rev33", ESPHome: "2026.10.1", RecordingSHA256: "abc123", Tolerance: "0.05"}
	if !reflect.DeepEqual(p.Measured, want) {
		t.Errorf("Measured %+v, want %+v", p.Measured, want)
	}
	if c := p.Clone(); c.Measured == p.Measured || !reflect.DeepEqual(c.Measured, p.Measured) {
		t.Errorf("Clone does not deep-copy Measured")
	}
	plain, err := Parse("v2base", []byte(v2base))
	if err != nil || plain.Measured != nil {
		t.Errorf("a file without [measured]: Measured %v, err %v", plain.Measured, err)
	}
}
