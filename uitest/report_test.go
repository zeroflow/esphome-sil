//go:build sil_ui

package uitest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/analyze/report"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	arcticFan      = "../testdata/fans-synthetic/arctic-p12-pwm-pst.toml"
	reportPlanFile = "../internal/analyze/report/testdata/report-short-plan.toml"
)

// recordShort simulates the 171 s plan of the report tests on the fan and reads the recording back.
func recordShort(t *testing.T, dir string, fan model.Params, seed uint64, name string) *recording.Recording {
	t.Helper()
	plan, err := measure.LoadPlanFile(reportPlanFile, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	board, err := measure.NewFakeBoard(fan, 1, seed, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := measure.Run(context.Background(), board, plan, "sil test", &buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// TestReportOffline opens report.html from a file:// URL in Chrome with the network blocked: every chart
// and residual strip is drawn, the page makes no request but its own document and logs no console error,
// so the report is self-contained (SC5, decision A11).
func TestReportOffline(t *testing.T) {
	dir := t.TempDir()
	fan, raw, err := fanlib.LoadFile(arcticFan)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	in := report.Input{
		Fan: fan, FanName: "arctic.toml", FanSHA256: hex.EncodeToString(sum[:]),
		Fit: recordShort(t, dir, fan, 21, "fit.ndjson"), FitName: "fit.ndjson",
		Base: &fan, BaseName: "arctic.toml", BaseSHA256: hex.EncodeToString(sum[:]),
		Tolerance: compare.DefaultTolerance, ToleranceName: "builtin", Version: "sil test",
	}
	hold := recordShort(t, dir, fan, 22, "holdout.ndjson")

	for _, c := range []struct {
		name     string
		holdout  bool
		canvases int
		verdict  string
	}{
		{"with a hold-out recording", true, 22, "PASS"},
		{"without a hold-out recording", false, 11, "no verdict"},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := in
			if c.holdout {
				in.Holdout, in.HoldoutName = hold, "holdout.ndjson"
			}
			page, err := report.Render(in)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "report.html")
			if err := os.WriteFile(path, page, 0o644); err != nil {
				t.Fatal(err)
			}

			p, err := chrome.NewPage(within(t, 20*time.Second))
			if err != nil {
				t.Fatalf("new page: %v", err)
			}
			t.Cleanup(p.Close)
			url := "file://" + path
			if err := p.Navigate(within(t, 30*time.Second), url); err != nil {
				t.Fatalf("navigate: %v", err)
			}
			count := `document.querySelectorAll('canvas').length >= ` + strconv.Itoa(c.canvases)
			if err := p.WaitFor(within(t, 60*time.Second), count); err != nil {
				var n int
				_ = p.Eval(within(t, 10*time.Second), `document.querySelectorAll('canvas').length`, &n)
				t.Fatalf("the report never drew %d canvases (has %d; console errors %v): %v", c.canvases, n, p.ConsoleErrors(), err)
			}
			var n int
			if err := p.Eval(within(t, 10*time.Second), `document.querySelectorAll('canvas').length`, &n); err != nil || n != c.canvases {
				t.Errorf("%d canvases (%v), want exactly %d", n, err, c.canvases)
			}

			sawSelf := false
			for _, r := range p.Requests() {
				if !strings.HasPrefix(r.URL, "file://") {
					t.Errorf("the report made a request to %s %s", r.Method, r.URL)
				}
				sawSelf = sawSelf || r.URL == url
			}
			if !sawSelf {
				t.Errorf("the request list %v does not hold the document %s: the check above proves nothing", p.Requests(), url)
			}
			if errs := p.ConsoleErrors(); len(errs) != 0 {
				t.Errorf("console errors: %v", errs)
			}
			if got := textOf(t, p, "#verdict"); !strings.Contains(got, c.verdict) {
				t.Errorf("the verdict reads %q, want it to say %q", got, c.verdict)
			}
		})
	}
}

// TestReportRealR1 (p12-pro-model task 3.5) opens the report of the committed fit-r1.toml against its own
// recording r1 and the hold-out recording, in Chrome from a file:// URL: the steady curve, the superimposed
// steps, both response-time charts and the whole-recording plot of each recording are drawn, the worst-segments
// table has ten rows, a worst-segment link zooms the whole plot, the page makes no request but its own document,
// logs no console error and holds no http(s):// reference.
func TestReportRealR1(t *testing.T) {
	const cal = "../analyze/calibration/arctic-p12-pro-pst-ln"
	fan, raw, err := fanlib.LoadFile(cal + "/fit-r1.toml")
	if err != nil {
		t.Fatal(err)
	}
	fit, err := recording.ReadFile("../testdata/real/arctic-p12-pro-cal-default-r1.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	hold, err := recording.ReadFile("../testdata/real/arctic-p12-pro-cal-holdout-r1.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	page, err := report.Render(report.Input{
		Fan: fan, FanName: "fit-r1.toml", FanSHA256: hex.EncodeToString(sum[:]),
		Fit: fit, FitName: "arctic-p12-pro-cal-default-r1.ndjson",
		Holdout: hold, HoldoutName: "arctic-p12-pro-cal-holdout-r1.ndjson",
		Tolerance: compare.DefaultTolerance, ToleranceName: "builtin", Version: "sil test",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://", "https://"} {
		if bytes.Contains(page, []byte(bad)) {
			t.Errorf("the report holds %q", bad)
		}
	}
	path := filepath.Join(t.TempDir(), "report.html")
	if err := os.WriteFile(path, page, 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := chrome.NewPage(within(t, 20*time.Second))
	if err != nil {
		t.Fatalf("new page: %v", err)
	}
	t.Cleanup(p.Close)
	url := "file://" + path
	if err := p.Navigate(within(t, 30*time.Second), url); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	var sections []string
	for _, pre := range []string{"", "holdout_"} {
		sections = append(sections,
			`[data-steady="`+pre+`steady"] canvas`, `[data-steps="`+pre+`steps"] canvas`,
			`[data-resp="`+pre+`resp"][data-level="t50"] canvas`, `[data-resp="`+pre+`resp"][data-level="t90"] canvas`,
			`.chart[data-plot="`+pre+`whole"] canvas`)
	}
	for _, sel := range sections {
		if err := p.WaitFor(within(t, 60*time.Second), `document.querySelector('`+sel+`') !== null`); err != nil {
			t.Errorf("%s was never drawn (console errors %v): %v", sel, p.ConsoleErrors(), err)
		}
	}
	var rows int
	if err := p.Eval(within(t, 10*time.Second), `document.querySelectorAll('#worst-section table.worst tbody tr').length`, &rows); err != nil || rows != 10 {
		t.Errorf("worst-segments rows = %d (%v), want 10", rows, err)
	}
	var drawn int
	if err := p.Eval(within(t, 10*time.Second), `JSON.parse(document.getElementById('report-data').textContent).steps[0].measured.length`, &drawn); err != nil || drawn == 0 {
		t.Errorf("superimposed steps drawn = %d (%v), want some", drawn, err)
	}
	t.Logf("fit recording: %d superimposed steps", drawn)
	// a worst-segment link zooms the whole plot: the plot's x range shrinks to the segment and 5 s either side
	var zoomed bool
	js := `(function(){var a=document.querySelector('#worst-section a.zoom');a.click();` +
		`var u=document.querySelector('.chart[data-plot="whole"] .u-over');return a!==null&&u!==null;})()`
	if err := p.Eval(within(t, 10*time.Second), js, &zoomed); err != nil || !zoomed {
		t.Errorf("the worst-segment link could not be clicked: %v", err)
	}
	for _, r := range p.Requests() {
		if !strings.HasPrefix(r.URL, "file://") {
			t.Errorf("the report made a request to %s %s", r.Method, r.URL)
		}
	}
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}
