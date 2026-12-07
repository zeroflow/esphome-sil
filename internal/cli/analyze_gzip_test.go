package cli

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gzipBytes compresses b as `gzip -n -9` does: best compression, no name and no time in the header.
func gzipBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zw.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestGzipRecordingRoundTrip pins the compressed-recording requirement (p12-pro-model, fan-calibration): fit,
// verify and report on a gzip copy of r1 give byte-identical output to the plain recording. Both copies carry
// the same base name in their own directory, because the verbs name inputs by base name; the reader detects
// gzip from the magic bytes, not from the name. A copy named .ndjson.gz is read as well.
func TestGzipRecordingRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("fits r1 twice")
	}
	raw := readFile(t, calRecR1)
	dir := t.TempDir()
	plainDir, gzDir := filepath.Join(dir, "plain"), filepath.Join(dir, "gz")
	for _, d := range []string{plainDir, gzDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plain, gz := filepath.Join(plainDir, "r1.ndjson"), filepath.Join(gzDir, "r1.ndjson")
	if err := os.WriteFile(plain, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gz, gzipBytes(t, raw), 0o644); err != nil {
		t.Fatal(err)
	}

	type out struct{ fit, verify, report []byte }
	runAll := func(rec, d string) out {
		fit := filepath.Join(d, "fit.toml")
		if r := run(t, "fan-analyze", "fit", rec, "--base", calBase, "--out", fit); r.exit != 0 {
			t.Fatalf("fit %s: exit %d: %.300s %.300s", rec, r.exit, r.stdout, r.stderr)
		}
		v := run(t, "fan-analyze", "verify", calFitR1, rec)
		if v.exit != 0 && v.exit != 1 {
			t.Fatalf("verify %s: exit %d: %.300s %.300s", rec, v.exit, v.stdout, v.stderr)
		}
		page := filepath.Join(d, "report.html")
		if r := run(t, "fan-analyze", "report", calFitR1, "--fit", rec, "--out", page); r.exit != 0 {
			t.Fatalf("report %s: exit %d: %.300s %.300s", rec, r.exit, r.stdout, r.stderr)
		}
		return out{readFile(t, fit), []byte(strings.ReplaceAll(v.stdout, d, "<dir>")), readFile(t, page)}
	}
	a, b := runAll(plain, plainDir), runAll(gz, gzDir)
	if !bytes.Equal(a.fit, b.fit) {
		t.Error("fit of the gzip copy differs from the fit of the plain recording")
	}
	if !bytes.Equal(a.verify, b.verify) {
		t.Errorf("verify of the gzip copy differs:\nplain %.400s\n   gz %.400s", a.verify, b.verify)
	}
	if !bytes.Equal(a.report, b.report) {
		t.Error("report of the gzip copy differs from the report of the plain recording")
	}

	named := filepath.Join(gzDir, "r1.ndjson.gz")
	if err := os.WriteFile(named, gzipBytes(t, raw), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := run(t, "fan-analyze", "verify", calFitR1, named); v.exit != 0 && v.exit != 1 {
		t.Fatalf("verify of a .ndjson.gz file: exit %d: %.300s", v.exit, v.stdout)
	}
}
