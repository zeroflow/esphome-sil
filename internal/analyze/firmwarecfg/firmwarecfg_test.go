// Package firmwarecfg_test guards the measuring firmware of plan 07-04 without building it: build.sh's
// network, image and secrets behaviour (TestBuildScript), the fail-safe, no-flash-write and
// measurement settings of the firmware YAML (TestFirmwareConfig) and its pin table and stock
// cross-check layout (TestPinDrift). There is no non-test file: the package exists to be tested.
//
// These are regression checks of what the firmware build already holds. A rule that fails on the
// committed YAML is never weakened: the flashed firmware may differ from the safety contract, so the
// fix is a firmware change (and, for pins or the stock layout, the golden in the same change).
package firmwarecfg_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/fwbuild"
)

// repoRoot is the repository root, two levels above internal/analyze.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	return root
}

// firmwareDir is analyze/firmware of the repository.
func firmwareDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "analyze", "firmware")
}

// copyFirmware copies analyze/firmware (YAMLs, components, build.sh, secrets.example.yaml) into a temp
// directory and returns it. It never copies secrets.yaml (a maintainer's real one may exist while the
// tests run) nor build/ (firmware images).
func copyFirmware(t *testing.T) string {
	t.Helper()
	src := firmwareDir(t)
	dst := filepath.Join(t.TempDir(), "firmware")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		if d.IsDir() {
			if rel == "build" || d.Name() == "__pycache__" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if d.Name() == "secrets.yaml" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(filepath.Join(dst, rel), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
	if err != nil {
		t.Fatalf("copy %s: %v", src, err)
	}
	return dst
}

type scriptResult struct {
	stdout, stderr string
	exit           int
}

// runBuild runs build.sh of a firmware copy with a clean environment (no inherited ANALYZE_* or
// SIL_ANALYZE_CACHE), always in dry-run mode, so docker is never started.
func runBuild(t *testing.T, fwDir, cache string, env []string, args ...string) scriptResult {
	t.Helper()
	cmd := exec.Command(filepath.Join(fwDir, "build.sh"), args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"SIL_ANALYZE_CACHE=" + cache,
		"ANALYZE_DRY_RUN=1",
	}, env...)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	res := scriptResult{stdout: so.String(), stderr: se.String()}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		res.exit = ee.ExitCode()
	default:
		t.Fatalf("run build.sh: %v", err)
	}
	return res
}

// frameworksDir is the marker build.sh uses to decide whether the toolchain is cached.
func frameworksDir(cache string) string {
	return filepath.Join(cache, "cache", "idf", "frameworks")
}

func TestBuildScript(t *testing.T) {
	example := []string{"ANALYZE_SECRETS=example"}

	t.Run("bridge_without_cache", func(t *testing.T) {
		fw := copyFirmware(t)
		res := runBuild(t, fw, t.TempDir(), example)
		if res.exit != 0 {
			t.Fatalf("exit %d, stderr: %s", res.exit, res.stderr)
		}
		if !strings.Contains(res.stdout, "--network bridge ") {
			t.Errorf("without the toolchain cache the build must use --network bridge, got: %s", res.stdout)
		}
	})

	t.Run("none_with_cache", func(t *testing.T) {
		fw := copyFirmware(t)
		cache := t.TempDir()
		if err := os.MkdirAll(frameworksDir(cache), 0o755); err != nil {
			t.Fatal(err)
		}
		res := runBuild(t, fw, cache, example)
		if res.exit != 0 {
			t.Fatalf("exit %d, stderr: %s", res.exit, res.stderr)
		}
		if !strings.Contains(res.stdout, "--network none ") || strings.Contains(res.stdout, "--network bridge") {
			t.Errorf("with the toolchain cache the build must use --network none only, got: %s", res.stdout)
		}
	})

	t.Run("pinned_image", func(t *testing.T) {
		fw := copyFirmware(t)
		res := runBuild(t, fw, t.TempDir(), example)
		if res.exit != 0 {
			t.Fatalf("exit %d, stderr: %s", res.exit, res.stderr)
		}
		if !strings.Contains(res.stdout, " "+fwbuild.Image+" ") {
			t.Errorf("image must equal fwbuild.Image %q, got: %s", fwbuild.Image, res.stdout)
		}
		if !strings.Contains(res.stdout, "--pull=never") {
			t.Errorf("the build must not pull (--pull=never), got: %s", res.stdout)
		}
	})

	t.Run("no_secrets_refused", func(t *testing.T) {
		fw := copyFirmware(t)
		if _, err := os.Stat(filepath.Join(fw, "secrets.yaml")); err == nil {
			t.Fatal("the temp copy must not hold secrets.yaml")
		}
		res := runBuild(t, fw, t.TempDir(), nil)
		if res.exit != 1 {
			t.Fatalf("exit %d, want 1; stdout: %s stderr: %s", res.exit, res.stdout, res.stderr)
		}
		if !strings.Contains(res.stderr, "secrets.example.yaml") {
			t.Errorf("the refusal must name secrets.example.yaml, got: %s", res.stderr)
		}
		if res.stdout != "" {
			t.Errorf("a refused build prints no docker argv, got: %s", res.stdout)
		}
	})

	t.Run("offline_check_refuses_without_cache", func(t *testing.T) {
		fw := copyFirmware(t)
		cache := t.TempDir()
		res := runBuild(t, fw, cache, example, "--offline-check")
		if res.exit != 1 {
			t.Fatalf("exit %d, want 1; stdout: %s stderr: %s", res.exit, res.stdout, res.stderr)
		}
		if !strings.Contains(res.stderr, frameworksDir(cache)) {
			t.Errorf("the refusal must name %s, got: %s", frameworksDir(cache), res.stderr)
		}
		if !strings.Contains(res.stderr, "make analyze-firmware") {
			t.Errorf("the refusal must name `make analyze-firmware`, got: %s", res.stderr)
		}
		if strings.Contains(res.stdout, "docker") || strings.Contains(res.stdout, "--network") {
			t.Errorf("a refused offline check prints no docker argv, got: %s", res.stdout)
		}
	})

	t.Run("offline_check_none_with_cache", func(t *testing.T) {
		fw := copyFirmware(t)
		cache := t.TempDir()
		if err := os.MkdirAll(frameworksDir(cache), 0o755); err != nil {
			t.Fatal(err)
		}
		res := runBuild(t, fw, cache, example, "--offline-check")
		if res.exit != 0 {
			t.Fatalf("exit %d, stderr: %s", res.exit, res.stderr)
		}
		if !strings.Contains(res.stdout, "--network none ") || strings.Contains(res.stdout, "--network bridge") {
			t.Errorf("the offline check must use --network none, got: %s", res.stdout)
		}
		if !strings.Contains(res.stdout, " compile meter-c6.yaml") {
			t.Errorf("the offline check compiles meter-c6.yaml, got: %s", res.stdout)
		}
		if !strings.Contains(res.stdout, " "+fwbuild.Image+" ") {
			t.Errorf("image must equal fwbuild.Image, got: %s", res.stdout)
		}
	})

	t.Run("no_secret_in_output", func(t *testing.T) {
		fw := copyFirmware(t)
		raw, err := os.ReadFile(filepath.Join(fw, "secrets.example.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		values := exampleSecretValues(string(raw))
		if len(values) < 4 {
			t.Fatalf("secrets.example.yaml should hold at least four values, got %v", values)
		}
		cache := t.TempDir()
		if err := os.MkdirAll(frameworksDir(cache), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{nil, {"--offline-check"}, {"--config"}} {
			res := runBuild(t, fw, cache, example, args...)
			if res.exit != 0 {
				t.Fatalf("%v: exit %d, stderr: %s", args, res.exit, res.stderr)
			}
			for _, v := range values {
				if strings.Contains(res.stdout, v) || strings.Contains(res.stderr, v) {
					t.Errorf("%v: output contains the secret value %q", args, v)
				}
			}
		}
	})
}

var exampleValueRe = regexp.MustCompile(`(?m)^[a-z_]+:\s*"([^"]+)"`)

// exampleSecretValues returns the quoted values of secrets.example.yaml.
func exampleSecretValues(text string) []string {
	var out []string
	for _, m := range exampleValueRe.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}
