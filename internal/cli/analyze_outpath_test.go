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

// outFixture is a directory of one-byte dummy inputs: the refusal precedes every read, so no input has to be
// valid.
type outFixture struct {
	dir   string
	files map[string]string // role -> path
}

func newOutFixture(t *testing.T) outFixture {
	t.Helper()
	f := outFixture{dir: t.TempDir(), files: map[string]string{}}
	for role, name := range map[string]string{
		"fan": "fan.toml", "plan": "plan.toml", "recording": "recording.ndjson", "fit": "fit.ndjson",
		"holdout": "holdout.ndjson", "base": "base.toml", "tolerance": "tolerance.toml",
	} {
		p := filepath.Join(f.dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		f.files[role] = p
	}
	return f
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

	// verb args, the input --out collides with, and its role: one row per verb and input role
	f := newOutFixture(t)
	simArgs := func(extra ...string) []string {
		return append([]string{"fan-analyze", "simulate", f.files["fan"], "--seed", "1"}, extra...)
	}
	repArgs := func(extra ...string) []string {
		return append([]string{"fan-analyze", "report", f.files["fan"], "--fit", f.files["fit"], "--holdout", f.files["holdout"],
			"--base", f.files["base"], "--tolerance", f.files["tolerance"]}, extra...)
	}
	for _, c := range []struct {
		name string
		args []string
		out  string
		role string
	}{
		{"simulate fan", simArgs(), f.files["fan"], "fan"},
		{"simulate plan", simArgs("--plan", f.files["plan"]), f.files["plan"], "plan"},
		{"fit base", []string{"fan-analyze", "fit", f.files["recording"], "--base", f.files["base"]}, f.files["base"], "base"},
		{"report fan", repArgs(), f.files["fan"], "fan"},
		{"report fit", repArgs(), f.files["fit"], "fit"},
		{"report holdout", repArgs(), f.files["holdout"], "holdout"},
		{"report base", repArgs(), f.files["base"], "base"},
		{"report tolerance", repArgs(), f.files["tolerance"], "tolerance"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := run(t, append(c.args, "--out", c.out)...)
			assertRefusedOutIsInput(t, r, c.out, c.out, c.role, []byte("x"))
		})
	}

	rec := f.files["recording"]
	fitArgs := func(out string, extra ...string) []string {
		return append([]string{"fan-analyze", "fit", rec, "--out", out}, extra...)
	}
	t.Run("symlink to the recording", func(t *testing.T) {
		link := filepath.Join(f.dir, "link.ndjson")
		if err := os.Symlink(rec, link); err != nil {
			t.Fatal(err)
		}
		assertRefusedOutIsInput(t, run(t, fitArgs(link)...), link, rec, "recording", []byte("x"))
	})
	t.Run("hard link to the recording", func(t *testing.T) {
		hard := filepath.Join(f.dir, "hard.ndjson")
		if err := os.Link(rec, hard); err != nil {
			t.Fatal(err)
		}
		assertRefusedOutIsInput(t, run(t, fitArgs(hard)...), hard, rec, "recording", []byte("x"))
	})
	t.Run("another spelling of the path", func(t *testing.T) {
		spelled := f.dir + "/./recording.ndjson"
		assertRefusedOutIsInput(t, run(t, fitArgs(spelled)...), spelled, rec, "recording", []byte("x"))
	})
	t.Run("--force-library does not bypass it", func(t *testing.T) {
		assertRefusedOutIsInput(t, run(t, fitArgs(rec, "--force-library")...), rec, rec, "recording", []byte("x"))
	})

	notRefused := func(t *testing.T, r result) {
		t.Helper()
		if c := r.errCode(t); c == "input_write_refused" {
			t.Errorf("refused although --out is not an input: %s", r.stdout)
		}
	}
	t.Run("the same base name in another directory passes the check", func(t *testing.T) {
		other := t.TempDir()
		out := filepath.Join(other, "recording.ndjson")
		if err := os.WriteFile(out, []byte("y"), 0o644); err != nil {
			t.Fatal(err)
		}
		notRefused(t, run(t, fitArgs(out)...))
		if got, _ := os.ReadFile(rec); string(got) != "x" {
			t.Errorf("the recording changed: %q", got)
		}
	})
	t.Run("an out that does not exist yet passes the check", func(t *testing.T) {
		notRefused(t, run(t, fitArgs(filepath.Join(t.TempDir(), "new.toml"))...))
	})
	t.Run("the built-in plan name is not an input", func(t *testing.T) {
		wd := t.TempDir()
		t.Chdir(wd)
		if err := os.WriteFile(filepath.Join(wd, "holdout"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		notRefused(t, run(t, simArgs("--plan", "holdout", "--out", "holdout")...))
	})

	// G-IN-04: ResolvePlan reads a --plan only when it ends in .toml or holds a path separator
	// (measure.IsPlanFile). `foo` is an unknown plan name that is never read, so it is plan_invalid with or
	// without --out foo, never input_write_refused; `./foo.toml` is read and stays refused.
	t.Run("an unknown plan name is plan_invalid also when --out has its name", func(t *testing.T) {
		fan := arcticFanAbs(t) // before the working directory changes
		wd := t.TempDir()
		t.Chdir(wd)
		if err := os.WriteFile(filepath.Join(wd, "foo"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		args := func(extra ...string) []string {
			return append([]string{"fan-analyze", "simulate", fan, "--seed", "1", "--plan", "foo"}, extra...)
		}
		without := run(t, args("--out", "elsewhere.ndjson")...)
		with := run(t, args("--out", "foo")...)
		for name, r := range map[string]result{"without --out foo": without, "with --out foo": with} {
			if r.exit != 1 || r.errCode(t) != "plan_invalid" {
				t.Errorf("%s: exit %d code %q, want 1 plan_invalid: %s", name, r.exit, r.errCode(t), r.stdout)
			}
		}
		if got, _ := os.ReadFile(filepath.Join(wd, "foo")); string(got) != "x" {
			t.Errorf("foo changed: %q", got)
		}
	})
	t.Run("a plan path is an input of --out", func(t *testing.T) {
		fan := arcticFanAbs(t)
		wd := t.TempDir()
		t.Chdir(wd)
		if err := os.WriteFile(filepath.Join(wd, "foo.toml"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "simulate", fan, "--seed", "1", "--plan", "./foo.toml", "--out", "./foo.toml")
		assertRefusedOutIsInput(t, r, "./foo.toml", "./foo.toml", "plan", []byte("x"))
	})
}

// arcticFanAbs is the shipped Arctic profile by absolute path, for tests that change the working directory.
func arcticFanAbs(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(arcticFan)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
