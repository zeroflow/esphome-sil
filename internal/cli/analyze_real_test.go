package cli

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// The real recordings of 07-08 (D-11): the first Arctic P12 Pro PST LN on the Rev 4.0 board, taken with the
// bare `sil fan-analyze run` and the built-in default and holdout plans, committed byte for byte. They are
// the regression inputs of fit, verify and report on a real fan, and nothing may ever edit them.
const (
	realDir     = "../../testdata/real"
	realDefault = realDir + "/arctic-p12-default-r1.ndjson"
	realHoldout = realDir + "/arctic-p12-holdout-r1.ndjson"
	realRest60  = realDir + "/arctic-p12-rest60-r1.ndjson"
	realReadme  = realDir + "/README.md"
)

var (
	// reIPv4 and reMAC are the address shapes a recording must never carry; reKey is a 44 character base64
	// Noise key (43 characters and one padding sign); reWords are the secrets' names.
	reIPv4  = regexp.MustCompile(`\b[0-9]{1,3}(\.[0-9]{1,3}){3}\b`)
	reMAC   = regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-][0-9a-f]{2}){5}\b`)
	reKey   = regexp.MustCompile(`[A-Za-z0-9+/]{43}=`)
	reWords = regexp.MustCompile(`(?i)ssid|psk|password`)
	// reSHALine finds "<64 hex>  <file name>" in the README.
	reSHALine = regexp.MustCompile("(?m)^`?([0-9a-f]{64})`?\\s+`?([A-Za-z0-9._-]+\\.ndjson(?:\\.gz)?)`?\\s*$")
	// reGridDecimals is a metric name whose duty carries a float tail (G-WR-03): at most 3 decimals are right.
	reGridDecimals = regexp.MustCompile(`\.[0-9]{4,}`)
)

// realFixtures returns the committed recordings and fails when one of the three Phase 7 recordings is
// missing. The Phase 8 campaign recordings (arctic-p12-pro-cal-*, 08-01) sit next to them and are scanned and
// pinned by the same tests; their own pins are in analyze_cal_test.go.
func realFixtures(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(realDir + "/*.ndjson")
	if err != nil {
		t.Fatalf("testdata/real: %v", err)
	}
	gz, err := filepath.Glob(realDir + "/*.ndjson.gz") // p12-pro-model: new fixtures are committed gzipped
	if err != nil {
		t.Fatalf("testdata/real: %v", err)
	}
	files = append(files, gz...)
	have := map[string]bool{}
	for _, f := range files {
		have[f] = true
	}
	for _, f := range []string{realDefault, realHoldout, realRest60} {
		if !have[filepath.ToSlash(f)] && !have[f] {
			t.Fatalf("testdata/real lacks %s (holds %d recordings)", f, len(files))
		}
	}
	return files
}

// TestRealFixturesScrubbed pins T-07-23 and T-07-24: the committed recordings carry no device address, key,
// MAC, SSID or PSK, their header is only the fixed fields, and each file is the byte-identical copy that the
// README gives the sha256 of. The bench values are looked up only when the bench environment is set.
func TestRealFixturesScrubbed(t *testing.T) {
	readme := string(readFile(t, realReadme))
	shas := map[string]string{}
	for _, m := range reSHALine.FindAllStringSubmatch(readme, -1) {
		shas[m[2]] = m[1]
	}

	secrets := map[string]string{}
	if dev := os.Getenv("SIL_BENCH_DEVICE"); dev != "" {
		secrets["SIL_BENCH_DEVICE"] = dev
		if i := strings.LastIndex(dev, ":"); i > 0 {
			secrets["the host part of SIL_BENCH_DEVICE"] = dev[:i]
		}
	}
	if key := os.Getenv("SIL_BENCH_KEY"); key != "" {
		secrets["SIL_BENCH_KEY"] = key
	}

	for _, f := range realFixtures(t) {
		name := filepath.Base(f)
		t.Run(name, func(t *testing.T) {
			raw := readFile(t, f)
			data := raw
			if strings.HasSuffix(name, ".gz") { // scan what run wrote; the sha256 is of the committed file
				zr, err := gzip.NewReader(bytes.NewReader(raw))
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if data, err = io.ReadAll(zr); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
			s := string(data)
			for what, re := range map[string]*regexp.Regexp{"an IPv4 address": reIPv4, "a MAC address": reMAC,
				"a base64 API key": reKey, "ssid, psk or password": reWords} {
				if loc := re.FindStringIndex(s); loc != nil {
					t.Errorf("%s holds %s at byte %d", name, what, loc[0])
				}
			}
			for what, v := range secrets {
				if strings.Contains(s, v) || strings.Contains(readme, v) {
					t.Errorf("%s or the README holds %s", name, what)
				}
			}

			// the header: only the fixed fields (07-05), a board id of the documented shape, no seed.
			first, _, _ := bytes.Cut(data, []byte("\n"))
			var hdr map[string]any
			if err := json.Unmarshal(first, &hdr); err != nil {
				t.Fatalf("the first line is not a JSON object: %v", err)
			}
			allowed := map[string]bool{"k": true, "rec_schema": true, "tool": true, "board": true, "port": true,
				"sample_ms": true, "date": true, "esphome": true, "plan": true}
			for k := range hdr {
				if !allowed[k] {
					t.Errorf("header field %q is not one of the fixed fields", k)
				}
			}
			if _, has := hdr["seed"]; has {
				t.Error("a real recording has no seed field")
			}
			if b, _ := hdr["board"].(string); !boardIDRE.MatchString(b) {
				t.Errorf("header board %q does not match the board id shape", b)
			}

			want, ok := shas[name]
			if !ok {
				t.Fatalf("testdata/real/README.md has no sha256 line for %s", name)
			}
			if got := sha(raw); got != want {
				t.Errorf("sha256 of %s is %s, README says %s: a fixture is never edited", name, got, want)
			}
		})
	}

	// the README names no address or key either.
	for what, re := range map[string]*regexp.Regexp{"an IPv4 address": reIPv4, "a MAC address": reMAC, "a base64 API key": reKey} {
		if loc := re.FindStringIndex(readme); loc != nil {
			t.Errorf("README.md holds %s at byte %d", what, loc[0])
		}
	}
}

// TestRealRecordings runs the Phase 6 chain on the real recordings in every make check: fit on the default
// recording with the shipped Arctic profile as the base, verify in-sample on it and as a hold-out on the
// other, and report with --holdout. The provisional synthetic tolerance may fail a real fan (a finding,
// Phase 6 D-34): the exit is 0 or 1 (tolerance_exceeded), never 2. The numbers are pinned loosely, to the
// real fan's band, so the test guards the chain and not the model quality.
func TestRealRecordings(t *testing.T) {
	dir := t.TempDir()
	fitted := filepath.Join(dir, "fit.toml")

	r := run(t, "fan-analyze", "fit", realDefault, "--base", arcticFan, "--out", fitted)
	if r.exit != 0 {
		t.Fatalf("fit: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	p, _, err := fanlib.LoadFile(fitted)
	if err != nil {
		t.Fatalf("the fitted file does not load in the strict loader: %v", err)
	}
	// the Arctic P12 Pro PST LN reads 2018 rpm at 100 % on the bench and its datasheet says 2000 rpm.
	if p.MaxRPM < 1530 || p.MaxRPM > 2070 {
		t.Errorf("fitted max rpm = %.0f, want 1530..2070", p.MaxRPM)
	}

	for _, c := range []struct {
		name, rec string
		holdout   bool
	}{{"in-sample on the default recording", realDefault, false}, {"hold-out on the holdout recording", realHoldout, true}} {
		t.Run("verify "+c.name, func(t *testing.T) {
			v := run(t, "fan-analyze", "verify", fitted, c.rec)
			if v.exit != 0 && v.exit != 1 {
				t.Fatalf("exit %d, want 0 or 1: %s %s", v.exit, v.stdout, v.stderr)
			}
			o := v.object(t)
			// a failing verdict is the verdict object with code tolerance_exceeded
			if v.exit == 1 && o["code"] != "tolerance_exceeded" {
				t.Fatalf("exit 1 without tolerance_exceeded: %.300s", v.stdout)
			}
			if o["holdout"] != c.holdout {
				t.Errorf("holdout = %v, want %v", o["holdout"], c.holdout)
			}
			names := metricsByName(t, o)
			// the plan-named metric set (D-12, G-WR-03): no float-garbage names although the board reports
			// 11-bit quantised duties, and the whole-recording metrics are there.
			for n := range names {
				if reGridDecimals.MatchString(n) {
					t.Errorf("metric name %q carries a float tail", n)
				}
			}
			for _, n := range []string{"start_latency", "steady_bias_up", "steady_bias_down", "start_duty", "stop_duty",
				"start_duty_rms", "stop_duty_rms", "rms_windowed"} {
				if names[n] == nil {
					t.Errorf("metric %s is missing (%d metrics)", n, len(names))
				}
			}
			if len(names) < 30 {
				t.Errorf("%d metrics, want the plan grid of at least 30", len(names))
			}
			// F-01: the first rest is entered from the 100 % fail-safe and the fan stops inside it, so the
			// start is a start from rest and start_duty is scored, and passes, on both recordings.
			sd := names["start_duty"]
			if sd == nil {
				t.Fatal("start_duty is not scored")
			}
			t.Logf("start_duty value %v limit %v pass %v", sd["value"], sd["limit"], sd["pass"])
			if sd["pass"] != true {
				t.Errorf("start_duty does not pass: %v", sd)
			}
			// F-06: a t90 step the replay moves by less than t90.min_step_rpm is listed in skipped, with that reason.
			t90Skips := 0
			skips, _ := o["skipped"].([]any)
			for _, x := range skips {
				sk, _ := x.(map[string]any)
				name, _ := sk["name"].(string)
				reason, _ := sk["reason"].(string)
				if !strings.HasPrefix(name, "t90_step") {
					continue
				}
				t90Skips++
				t.Logf("skipped %s: %s", name, reason)
				if !strings.Contains(reason, "min_step_rpm") {
					t.Errorf("t90 skip %s has reason %q, want one that names t90.min_step_rpm", name, reason)
				}
			}
			if !c.holdout && t90Skips == 0 {
				t.Error("the in-sample verdict lists no skipped t90 step (steps 3 and 8 of the default plan are under min_step_rpm, F-06)")
			}
		})
	}

	t.Run("report with the hold-out is self-contained", func(t *testing.T) {
		out := filepath.Join(dir, "report.html")
		r := run(t, "fan-analyze", "report", fitted, "--fit", realDefault, "--holdout", realHoldout, "--base", arcticFan, "--out", out)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		if o := r.object(t); o["holdout"] != true {
			t.Errorf("holdout = %v, want true", o["holdout"])
		}
		s := string(readFile(t, out))
		for _, want := range []string{`id="report-data"`, "arctic-p12-holdout-r1.ndjson", "arctic-p12-default-r1.ndjson"} {
			if !strings.Contains(s, want) {
				t.Errorf("the report lacks %q", want)
			}
		}
		for _, leak := range []string{dir, "http://", "https://"} {
			if strings.Contains(s, leak) {
				t.Errorf("the report contains %q", leak)
			}
		}
	})
}

// TestRealRest60 (07.1-04): the third real recording, the default plan with a 60 s first rest, fitted against
// the shipped Arctic profile and verified in-sample. The first rest is long enough for the fan to stop, so
// start_duty is scored (not skipped) and passes. The thresholds stay unobservable with the reasons the fit
// gives (F-02, accepted as a known limit: the fan's hysteresis, about 1 %, is below the probe step of 0.03,
// so one side of each threshold cannot be probed). The failing F-04 metrics are not asserted as passing.
func TestRealRest60(t *testing.T) {
	dir := t.TempDir()
	fitted := filepath.Join(dir, "fit.toml")

	r := run(t, "fan-analyze", "fit", realRest60, "--base", arcticFan, "--out", fitted)
	if r.exit != 0 {
		t.Fatalf("fit: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	o := r.object(t)
	reasons := map[string]string{}
	unobs, _ := o["unobservable"].([]any)
	for _, x := range unobs {
		f, _ := x.(map[string]any)
		path, _ := f["path"].(string)
		reasons[path], _ = f["reason"].(string)
	}
	for _, path := range []string{"stop.duty", "start.duty"} {
		reason, ok := reasons[path]
		if !ok {
			t.Errorf("%s is not unobservable on the rest60 recording (measured: %v)", path, o["measured"])
			continue
		}
		if !strings.Contains(reason, "from one side only") || !strings.Contains(reason, "noise variances") {
			t.Errorf("%s reason %q, want the one-sided probe", path, reason)
		}
	}
	p, _, err := fanlib.LoadFile(fitted)
	if err != nil {
		t.Fatalf("the fitted file does not load in the strict loader: %v", err)
	}
	if p.MaxRPM < 1530 || p.MaxRPM > 2070 {
		t.Errorf("fitted max rpm = %.0f, want 1530..2070", p.MaxRPM)
	}
	for _, e := range p.Provenance {
		if (e.Path == "stop.duty" || e.Path == "start.duty") && e.Kind != "unobservable" {
			t.Errorf("%s provenance %q in the fan file, want unobservable", e.Path, e.Kind)
		}
	}

	v := run(t, "fan-analyze", "verify", fitted, realRest60)
	if v.exit != 0 && v.exit != 1 {
		t.Fatalf("verify: exit %d, want 0 or 1: %s %s", v.exit, v.stdout, v.stderr)
	}
	vo := v.object(t)
	if v.exit == 1 && vo["code"] != "tolerance_exceeded" {
		t.Fatalf("exit 1 without tolerance_exceeded: %.300s", v.stdout)
	}
	if vo["holdout"] != false {
		t.Errorf("holdout = %v, want false (in-sample)", vo["holdout"])
	}
	skips, _ := vo["skipped"].([]any)
	for _, x := range skips {
		sk, _ := x.(map[string]any)
		if name, _ := sk["name"].(string); name == "start_duty" {
			t.Errorf("start_duty is skipped (%v): the 60 s first rest holds a start from rest", sk["reason"])
		}
	}
	sd := metricsByName(t, vo)["start_duty"]
	if sd == nil {
		t.Fatal("start_duty is not scored on the rest60 recording")
	}
	t.Logf("start_duty value %v limit %v pass %v", sd["value"], sd["limit"], sd["pass"])
	if sd["pass"] != true {
		t.Errorf("start_duty does not pass: %v", sd)
	}
}
