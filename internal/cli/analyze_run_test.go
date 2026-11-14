package cli

import (
	"encoding/base64"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterfake"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	// fakeName and fakeMAC are what the fake measuring device calls itself; none of them may reach a
	// recording, a result or a message (D-02).
	fakeName = "bench-labcar-e41c7a"
	fakeMAC  = "DE:AD:BE:EF:12:34"
)

// benchKey is a 32-byte board key for the tests.
func benchKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(0xA0 + i)
	}
	return k
}

// writeBenchKey writes the base64 key line to a file in dir and returns its path.
func writeBenchKey(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "bench.key")
	if err := os.WriteFile(p, []byte(base64.StdEncoding.EncodeToString(benchKey())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// arcticParams loads the Arctic P12 fan file.
func arcticParams(t *testing.T) model.Params {
	t.Helper()
	p, _, err := fanlib.LoadFile(arcticFan)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// newFakeMeter starts a fake measuring device for the Arctic fan with the tracer seed.
func newFakeMeter(t *testing.T, o meterfake.Options) *meterfake.Device {
	t.Helper()
	if o.Name == "" {
		o.Name = fakeName
	}
	if o.MAC == "" {
		o.MAC = fakeMAC
	}
	return meterfake.New(t, arcticParams(t), 21, benchKey(), o)
}

// noLeak fails the test when any of texts holds the address, the host, the MAC or the name of the fake
// device, or the key.
func noLeak(t *testing.T, dev *meterfake.Device, texts ...string) {
	t.Helper()
	host, _, _ := net.SplitHostPort(dev.Addr())
	secrets := []string{dev.Addr(), host + ":", fakeMAC, strings.ToLower(fakeMAC), fakeName,
		base64.StdEncoding.EncodeToString(benchKey())}
	for _, text := range texts {
		for _, s := range secrets {
			if strings.Contains(text, s) {
				t.Errorf("output holds %q: %.300s", s, text)
			}
		}
	}
}

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// TestFanAnalyzeRunTracer is the first real path of Phase 7 (D-09): run measures the holdout plan on the
// fake measuring device through the native API client, the Meter session and the NativeBoard behind the
// Board seam, and the recording it writes is read back by recording.ReadFile and judged by verify.
func TestFanAnalyzeRunTracer(t *testing.T) {
	dir := t.TempDir()
	dev := newFakeMeter(t, meterfake.Options{})
	key := writeBenchKey(t, dir)
	out := filepath.Join(dir, "rec.ndjson")

	r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--port", "1", "--plan", "holdout", "--key-file", key, "--out", out)
	if r.exit != 0 {
		t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	o := r.object(t)
	for k, want := range map[string]any{
		"out": out, "plan": "holdout", "segments": float64(97), "samples": float64(11350), "holes": float64(0),
		"duration_s": float64(1135), "sample_ms": float64(100), "batch": float64(5), "port": float64(1),
		"board": "wifi-fancontroller-rev4.0b", "esphome": "2026.10.1", "fw": "fake-0.1",
	} {
		if o[k] != want {
			t.Errorf("%s = %v, want %v", k, o[k], want)
		}
	}
	if s, _ := o["recording_sha256"].(string); len(s) != 64 {
		t.Errorf("recording_sha256 = %q", s)
	}
	if !strings.Contains(r.stderr, "run: wrote "+out) {
		t.Errorf("stderr %q has no summary line", r.stderr)
	}

	rec, err := recording.ReadFile(out)
	if err != nil {
		t.Fatalf("the recording does not read back: %v", err)
	}
	h := rec.Header
	if h.Board != "wifi-fancontroller-rev4.0b" || h.Port != 1 || h.SampleMS != 100 || h.Seed != nil || h.ESPHome != "2026.10.1" {
		t.Errorf("header = %+v", h)
	}
	if !isoDate.MatchString(h.Date) {
		t.Errorf("header date %q is not a day", h.Date)
	}
	if len(rec.Cmds) != 97 || len(rec.Samples) != 11350 || rec.Gaps != 0 {
		t.Errorf("%d cmds, %d samples, %d gaps", len(rec.Cmds), len(rec.Samples), rec.Gaps)
	}

	v := run(t, "fan-analyze", "verify", arcticFan, out)
	if v.exit != 0 && v.exit != 1 {
		t.Fatalf("verify exit %d: %s %s", v.exit, v.stdout, v.stderr)
	}

	noLeak(t, dev, r.stdout, r.stderr, string(readFile(t, out)), v.stdout, v.stderr)
}
