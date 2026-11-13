package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFanAnalyzeRecordingRefused drives the reader's refusals through verify: a recording that breaks an
// ordering rule is recording_invalid at its line (exit 2), a path that cannot be read is
// recording_unreadable (exit 2).
func TestFanAnalyzeRecordingRefused(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.ndjson")
	if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--out", good); r.exit != 0 {
		t.Fatalf("simulate: exit %d: %s", r.exit, r.stdout)
	}
	lines := strings.Split(string(readFile(t, good)), "\n")

	t.Run("n smaller than the previous line is recording_invalid at that line", func(t *testing.T) {
		// Lines 8 and 9 are samples of the opening rest (n 0); a count of 5 on line 8 makes line 9 decrease.
		if !strings.Contains(lines[7], `"n":0`) || !strings.Contains(lines[8], `"n":0`) {
			t.Fatalf("lines 8 and 9 are not samples at n 0: %q %q", lines[7], lines[8])
		}
		bad := filepath.Join(dir, "n.ndjson")
		edited := append([]string(nil), lines...)
		edited[7] = strings.Replace(edited[7], `"n":0`, `"n":5`, 1)
		if err := os.WriteFile(bad, []byte(strings.Join(edited, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, bad)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if d := r.detail(t); d["line"] != float64(9) || d["file"] != bad {
			t.Errorf("detail = %v, want line 9 of %s", d, bad)
		}
		if !strings.Contains(r.stderr, bad+":9:") {
			t.Errorf("stderr %q lacks %s:9:", r.stderr, bad)
		}
	})

	t.Run("a truncated recording is recording_invalid at its last line", func(t *testing.T) {
		bad := filepath.Join(dir, "cut.ndjson")
		if err := os.WriteFile(bad, []byte(strings.Join(lines[:200], "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, bad)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" || r.detail(t)["line"] != float64(200) {
			t.Fatalf("exit %d code %q detail %v: %s", r.exit, r.errCode(t), r.detail(t), r.stdout)
		}
	})

	t.Run("a directory is recording_unreadable", func(t *testing.T) {
		r := run(t, "fan-analyze", "verify", arcticFan, dir)
		if r.exit != 2 || r.errCode(t) != "recording_unreadable" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
	})
}
