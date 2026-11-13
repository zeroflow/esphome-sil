package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// assertRefusedOutIsInput checks one refused invocation: exit 1, the stable code input_write_refused, the
// detail naming out, the input and its role, the input's bytes unchanged and no temp file left behind.
func assertRefusedOutIsInput(t *testing.T, r result, out, input, role string, input0 []byte) {
	t.Helper()
	if r.exit != 1 || r.errCode(t) != "input_write_refused" {
		t.Fatalf("exit %d code %q, want 1 input_write_refused: %s", r.exit, r.errCode(t), r.stdout)
	}
	d := r.detail(t)
	if d["out"] != out || d["input"] != input || d["role"] != role {
		t.Errorf("detail %v, want out %q input %q role %q", d, out, input, role)
	}
	got, err := os.ReadFile(input)
	if err != nil {
		t.Fatalf("the input is gone: %v", err)
	}
	if string(got) != string(input0) {
		t.Errorf("the input changed: %q, want %q", got, input0)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(out), ".sil-write-*"))
	if len(left) != 0 {
		t.Errorf("temp files left behind: %v", left)
	}
}

// TestFanAnalyzeOutIsInput is W4 / WR-01: simulate, fit and report refuse an --out that is one of their own
// inputs, before any input is read, so a measurement is never destroyed by a typo.
func TestFanAnalyzeOutIsInput(t *testing.T) {
	t.Run("fit refuses --out equal to the recording", func(t *testing.T) {
		rec := filepath.Join(t.TempDir(), "rec.ndjson")
		if err := os.WriteFile(rec, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "fit", rec, "--out", rec)
		assertRefusedOutIsInput(t, r, rec, rec, "recording", []byte("x"))
	})
}
