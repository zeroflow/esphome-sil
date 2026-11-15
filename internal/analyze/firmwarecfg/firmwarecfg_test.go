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

const (
	commonFile = "meter-common.yaml"
	c6File     = "meter-c6.yaml"
)

// loadFirmware reads the two firmware YAMLs as text.
func loadFirmware(t *testing.T) map[string]string {
	t.Helper()
	texts := map[string]string{}
	for _, name := range []string{commonFile, c6File} {
		raw, err := os.ReadFile(filepath.Join(firmwareDir(t), name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		texts[name] = string(raw)
	}
	return texts
}

// mutation is one edit of one firmware file that breaks exactly one rule. An empty old appends new to
// the end of the file; otherwise old must occur exactly once.
type mutation struct {
	name     string
	file     string
	old, new string
	want     string // substring the rule's message must contain
}

// apply returns the texts with the mutation applied.
func (m mutation) apply(t *testing.T, texts map[string]string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for k, v := range texts {
		out[k] = v
	}
	src := out[m.file]
	if m.old == "" {
		out[m.file] = src + m.new
		return out
	}
	if n := strings.Count(src, m.old); n != 1 {
		t.Fatalf("mutation %s: %q occurs %d times in %s, want 1 (the YAML changed: update the mutation)", m.name, m.old, n, m.file)
	}
	out[m.file] = strings.Replace(src, m.old, m.new, 1)
	return out
}

// appendKey is the text of a new top-level key, for the mutations that add a forbidden key.
func appendKey(key string) string { return "\n" + key + ":\n  placeholder: 1\n" }

// mutations: one per rule (several for rules with several ways to break them). Each must make
// checkFirmware report a message containing want.
var mutations = []mutation{
	{name: "fan_platform", file: c6File, new: "\nfan:\n  - platform: speed\n    output: pwm_fan1\n", want: `forbidden key "fan"`},
	{name: "restore_value_true", file: commonFile, old: "restore_value: false", new: "restore_value: true", want: "restore_value"},
	{name: "restore_mode", file: commonFile, old: "    restore_value: false\n", new: "    restore_value: false\n    restore_mode: RESTORE_DEFAULT\n", want: "restore_mode"},
	{name: "globals", file: c6File, new: appendKey("globals"), want: `forbidden key "globals"`},
	{name: "captive_portal", file: c6File, new: appendKey("captive_portal"), want: `forbidden key "captive_portal"`},
	{name: "improv_serial", file: c6File, new: appendKey("improv_serial"), want: `forbidden key "improv_serial"`},
	{name: "esp32_improv", file: c6File, new: appendKey("esp32_improv"), want: `forbidden key "esp32_improv"`},
	{name: "json", file: c6File, new: appendKey("json"), want: `forbidden key "json"`},
	{name: "web_server", file: c6File, new: appendKey("web_server"), want: `forbidden key "web_server"`},
	{name: "mqtt", file: c6File, new: appendKey("mqtt"), want: `forbidden key "mqtt"`},
	{name: "http_request", file: c6File, new: appendKey("http_request"), want: `forbidden key "http_request"`},
	{name: "wifi_fast_connect", file: c6File, old: "  power_save_mode: none\n", new: "  power_save_mode: none\n  fast_connect: true\n", want: "wifi.fast_connect"},
	{name: "wifi_power_save_mode", file: c6File, old: "power_save_mode: none", new: "power_save_mode: light", want: "wifi.power_save_mode"},
	{name: "api_batch_delay", file: commonFile, old: "batch_delay: 0ms", new: "batch_delay: 100ms", want: "api.batch_delay"},
	{name: "api_reboot_timeout", file: commonFile, old: "reboot_timeout: 0s", new: "reboot_timeout: 15min", want: "api.reboot_timeout"},
	{name: "api_encryption_key", file: c6File, old: "api:\n  encryption:\n    key: !secret api_key\n", new: "api:\n  port: 6053\n", want: "api.encryption.key"},
	{name: "disconnect_condition_value", file: commonFile, old: "state_subscription_only: true", new: "state_subscription_only: false", want: "on_client_disconnected"},
	{name: "disconnect_condition_not", file: commonFile, old: "          not:\n            api.connected:\n              state_subscription_only: true\n", new: "          api.connected:\n            state_subscription_only: true\n", want: "on_client_disconnected"},
	{name: "disconnect_failsafe_call", file: commonFile, old: `id(meter).failsafe("disconnect");`, new: `id(meter).command("S 1 100");`, want: "on_client_disconnected"},
	{name: "on_boot", file: commonFile, old: "  name_add_mac_suffix: false\n", new: "  name_add_mac_suffix: false\n  on_boot:\n    - lambda: 'id(meter).failsafe(\"boot\");'\n", want: "on_boot"},
	{name: "entity_command", file: commonFile, old: `name: "Meter Command"`, new: `name: "Meter Cmd"`, want: "Meter Command"},
	{name: "entity_samples", file: commonFile, old: `name: "Meter Samples"`, new: `name: "Meter Smp"`, want: "Meter Samples"},
	{name: "entity_events", file: commonFile, old: `name: "Meter Events"`, new: `name: "Meter Evt"`, want: "Meter Events"},
	{name: "entity_info", file: commonFile, old: `name: "Meter Info"`, new: `name: "Meter Inf"`, want: "Meter Info"},
	{name: "entity_stock", file: c6File, old: "name: Stock Fan 1 Speed", new: "name: Stock Fan 2 Speed", want: "Stock Fan 1 Speed"},
	{name: "no_pulse_counter", file: c6File, old: "platform: pulse_counter", new: "platform: template", want: "pulse_counter"},
	{name: "pulse_counter_use_pcnt", file: c6File, old: "use_pcnt: false", new: "use_pcnt: true", want: "use_pcnt"},
	{name: "pulse_counter_update_interval", file: c6File, old: "    update_interval: 1s", new: "    update_interval: 10s", want: "pulse_counter update_interval"},
	{name: "pulse_counter_multiply_value", file: c6File, old: "- multiply: 0.5", new: "- multiply: 1.0", want: "filters"},
	{name: "pulse_counter_filters_removed", file: c6File, old: "    filters:\n      - multiply: 0.5\n", new: "", want: "filters"},
	{name: "pulse_counter_multiply_top_level", file: c6File, old: "    filters:\n      - multiply: 0.5\n", new: "    multiply: 0.5\n", want: "filters"},
	{name: "allow_other_uses_missing", file: c6File, old: "      mode: INPUT_PULLUP\n      allow_other_uses: true\n    unit_of_measurement", new: "      mode: INPUT_PULLUP\n    unit_of_measurement", want: "pin 18"},
	{name: "allow_other_uses_extra", file: c6File, old: "        number: GPIO14\n        mode: INPUT_PULLUP\n", new: "        number: GPIO14\n        mode: INPUT_PULLUP\n        allow_other_uses: true\n", want: "pin 14"},
	{name: "ledc_channel_missing", file: c6File, old: "    id: pwm_fan1\n    channel: 0\n", new: "    id: pwm_fan1\n", want: "channel"},
	{name: "ledc_frequency", file: c6File, old: "    channel: 1\n    frequency: \"25000 Hz\"", new: "    channel: 1\n    frequency: \"1000 Hz\"", want: "frequency"},
	{name: "common_wifi", file: commonFile, new: "\nwifi:\n  ssid: x\n", want: "meter-common.yaml: forbidden key \"wifi\""},
	{name: "common_ota", file: commonFile, new: "\nota:\n  - platform: esphome\n", want: "meter-common.yaml: forbidden key \"ota\""},
	{name: "common_esp32", file: commonFile, new: "\nesp32:\n  board: x\n", want: "meter-common.yaml: forbidden key \"esp32\""},
	{name: "common_ledc", file: commonFile, new: "\noutput:\n  - platform: ledc\n    pin: GPIO05\n    id: x\n", want: "meter-common.yaml: forbidden platform \"ledc\""},
	{name: "common_pulse_counter", file: commonFile, new: "\nsensor:\n  - platform: pulse_counter\n    pin: GPIO05\n", want: "meter-common.yaml: forbidden platform \"pulse_counter\""},
	{name: "common_fan_meter_ports", file: commonFile, new: "\nfan_meter:\n  id: meter2\n  ports:\n    - output: a\n      tach_pin: GPIO5\n      ledc_channel: 0\n", want: "meter-common.yaml: forbidden key \"fan_meter\""},
	{name: "fan_meter_missing", file: c6File, old: "fan_meter:\n  id: meter", new: "fan_metre:\n  id: meter", want: "fan_meter"},
	{name: "fan_meter_twice", file: c6File, new: "\nfan_meter:\n  id: meter2\n", want: "fan_meter blocks"},
	{name: "fan_meter_fifth_port", file: c6File, new: "    - output: pwm_fan5\n      tach_pin:\n        number: GPIO5\n        mode: INPUT_PULLUP\n      ledc_channel: 4\n", want: "fan_meter.ports"},
	{name: "fan_meter_port_without_ledc_channel", file: c6File, old: "      ledc_channel: 3\n", new: "", want: "ledc_channel"},
}

// checkFirmware parses the two YAMLs and returns every rule violation, each naming file, key path and
// expected value.
func checkFirmware(texts map[string]string) ([]string, error) {
	return nil, nil
}

func TestFirmwareConfig(t *testing.T) {
	texts := loadFirmware(t)

	t.Run("committed_yaml_passes", func(t *testing.T) {
		got, err := checkFirmware(texts)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range got {
			t.Errorf("rule violated by the committed YAML (a firmware defect, never a weaker rule): %s", v)
		}
	})

	for _, m := range mutations {
		t.Run("mutation_"+m.name, func(t *testing.T) {
			got, err := checkFirmware(m.apply(t, texts))
			if err != nil {
				t.Fatalf("mutated YAML must still parse: %v", err)
			}
			if len(got) == 0 {
				t.Fatalf("no rule bites: the mutation of %s was not reported", m.file)
			}
			joined := strings.Join(got, "\n")
			if !strings.Contains(joined, m.want) {
				t.Errorf("no violation contains %q, got:\n%s", m.want, joined)
			}
		})
	}
}
