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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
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

// fileDoc is one parsed firmware file.
type fileDoc struct {
	name string
	root *yaml.Node // the top-level mapping
}

// parseFirmware parses the texts into yaml.Node trees. The custom tags (!secret, !include, !lambda,
// !env_var) stay as tagged scalars.
func parseFirmware(texts map[string]string) ([]fileDoc, error) {
	var docs []fileDoc
	for _, name := range []string{commonFile, c6File} {
		var n yaml.Node
		if err := yaml.Unmarshal([]byte(texts[name]), &n); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if n.Kind != yaml.DocumentNode || len(n.Content) != 1 || n.Content[0].Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s: not a YAML mapping", name)
		}
		docs = append(docs, fileDoc{name: name, root: n.Content[0]})
	}
	return docs, nil
}

// mget returns the value of key in a mapping node, or nil.
func mget(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// mpath follows a chain of mapping keys.
func mpath(n *yaml.Node, keys ...string) *yaml.Node {
	for _, k := range keys {
		n = mget(n, k)
	}
	return n
}

// mcount counts the entries of a mapping with the given key (duplicates are legal for a Node tree).
func mcount(n *yaml.Node, key string) int {
	c := 0
	if n != nil && n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				c++
			}
		}
	}
	return c
}

// items returns the elements of a sequence node.
func items(n *yaml.Node) []*yaml.Node {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	return n.Content
}

// walkKeys calls fn for every mapping entry at any depth.
func walkKeys(n *yaml.Node, fn func(k, v *yaml.Node)) {
	if n == nil {
		return
	}
	switch n.Kind {
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, c := range n.Content {
			walkKeys(c, fn)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			fn(n.Content[i], n.Content[i+1])
			walkKeys(n.Content[i+1], fn)
		}
	}
}

func isTrue(n *yaml.Node) bool {
	if n == nil || n.Kind != yaml.ScalarNode {
		return false
	}
	switch strings.ToLower(n.Value) {
	case "true", "yes", "on":
		return true
	}
	return false
}

func isFalse(n *yaml.Node) bool {
	if n == nil || n.Kind != yaml.ScalarNode {
		return false
	}
	switch strings.ToLower(n.Value) {
	case "false", "no", "off":
		return true
	}
	return false
}

func scalarOf(n *yaml.Node) string {
	if n == nil {
		return "missing"
	}
	if n.Kind != yaml.ScalarNode {
		return "a non-scalar value"
	}
	return n.Value
}

// pinNumber reads a pin given as GPIO18, 18, or a mapping with number: and allow_other_uses:.
func pinNumber(n *yaml.Node) (num int, allowOther bool, ok bool) {
	if n == nil {
		return 0, false, false
	}
	if n.Kind == yaml.MappingNode {
		allowOther = isTrue(mget(n, "allow_other_uses"))
		n = mget(n, "number")
		if n == nil {
			return 0, allowOther, false
		}
	}
	if n.Kind != yaml.ScalarNode {
		return 0, allowOther, false
	}
	v, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(n.Value), "GPIO"))
	if err != nil {
		return 0, allowOther, false
	}
	return v, allowOther, true
}

// report collects violations.
type report struct{ out []string }

// at records a violation at a node (its line is appended).
func (r *report) at(f fileDoc, n *yaml.Node, format string, args ...any) {
	msg := f.name + ": " + fmt.Sprintf(format, args...)
	if n != nil {
		msg += fmt.Sprintf(" (line %d)", n.Line)
	}
	r.out = append(r.out, msg)
}

// global records a violation that belongs to no single file.
func (r *report) global(format string, args ...any) {
	r.out = append(r.out, fmt.Sprintf(format, args...))
}

// requireAt demands that path exists in at least one file and that every file that has it satisfies
// ok. It covers both the package file and the platform file, whichever of them sets the key.
func requireAt(r *report, docs []fileDoc, path []string, want string, ok func(*yaml.Node) bool) {
	dotted := strings.Join(path, ".")
	found := false
	for _, d := range docs {
		n := mpath(d.root, path...)
		if n == nil {
			continue
		}
		found = true
		if !ok(n) {
			r.at(d, n, "%s = %s, want %s", dotted, scalarOf(n), want)
		}
	}
	if !found {
		r.global("%s missing in %s and %s, want %s", dotted, commonFile, c6File, want)
	}
}

func scalarIs(want string) func(*yaml.Node) bool {
	return func(n *yaml.Node) bool {
		return n.Kind == yaml.ScalarNode && strings.ReplaceAll(strings.ToLower(n.Value), " ", "") == want
	}
}

// forbiddenAnywhere are keys that must not appear anywhere in either file: they would write flash,
// open a provisioning path, or pull in a component the instrument must not carry.
var forbiddenAnywhere = []string{
	"fan", "restore_mode", "on_boot",
	"globals", "captive_portal", "improv_serial", "esp32_improv", "json", "web_server", "mqtt", "http_request",
}

// forbiddenInCommon are keys the package file shared with the host twin must not hold.
var forbiddenInCommon = []string{"wifi", "ota", "esp32", "fan_meter"}

var failsafeCallRe = regexp.MustCompile(`id\(\s*\w+\s*\)\.failsafe\(\s*"disconnect"\s*\)`)

// checkFirmware parses the two YAMLs and returns every rule violation, each naming file, key path and
// expected value. Rules: MEAS-02 (no flash writes by configuration, fail-safe wiring), MEAS-03
// (measurement defaults), D-16 and D-18.
func checkFirmware(texts map[string]string) ([]string, error) {
	docs, err := parseFirmware(texts)
	if err != nil {
		return nil, err
	}
	r := &report{}
	checkForbiddenKeys(r, docs)
	checkWifiAndApi(r, docs)
	checkDisconnect(r, docs)
	checkEntityNames(r, docs)
	checkPulseCounters(r, docs)
	checkPins(r, docs)
	checkLedc(r, docs)
	checkFanMeter(r, docs)
	return r.out, nil
}

// checkForbiddenKeys: no flash-writing or provisioning component, no restore_value true, and the
// package file stays free of what only a platform file may hold.
func checkForbiddenKeys(r *report, docs []fileDoc) {
	for _, d := range docs {
		walkKeys(d.root, func(k, v *yaml.Node) {
			for _, bad := range forbiddenAnywhere {
				if k.Value == bad {
					r.at(d, k, "forbidden key %q (the firmware persists no state and has no boot automation or provisioning path)", bad)
				}
			}
			if k.Value == "restore_value" && isTrue(v) {
				r.at(d, k, "restore_value is true, want false or absent (a true value writes flash)")
			}
		})
	}
	for _, d := range docs {
		if d.name != commonFile {
			continue
		}
		walkKeys(d.root, func(k, v *yaml.Node) {
			for _, bad := range forbiddenInCommon {
				if k.Value == bad {
					r.at(d, k, "forbidden key %q (the shared package holds no platform part; a list here would be concatenated into the platform file's)", bad)
				}
			}
			if k.Value == "platform" && (v.Value == "ledc" || v.Value == "pulse_counter") {
				r.at(d, v, "forbidden platform %q (belongs to the platform file)", v.Value)
			}
		})
	}
}

// checkWifiAndApi: the Wi-Fi and API defaults that keep the measurement jitter-free and the board up.
func checkWifiAndApi(r *report, docs []fileDoc) {
	for _, d := range docs {
		if n := mpath(d.root, "wifi", "fast_connect"); isTrue(n) {
			r.at(d, n, "wifi.fast_connect = true, want false or absent")
		}
	}
	requireAt(r, docs, []string{"wifi", "power_save_mode"}, "none", scalarIs("none"))
	requireAt(r, docs, []string{"api", "batch_delay"}, "0ms", scalarIs("0ms"))
	requireAt(r, docs, []string{"api", "reboot_timeout"}, "0s", scalarIs("0s"))
	requireAt(r, docs, []string{"api", "encryption", "key"}, "a !secret key", func(n *yaml.Node) bool {
		return n.Kind == yaml.ScalarNode && n.Tag == "!secret" && n.Value != ""
	})
}

// checkDisconnect: the disconnect fail-safe fires only when no client holds a state subscription, and
// calls the meter's fail-safe.
func checkDisconnect(r *report, docs []fileDoc) {
	found := false
	for _, d := range docs {
		n := mpath(d.root, "api", "on_client_disconnected")
		if n == nil {
			continue
		}
		found = true
		cond, call := false, false
		for _, step := range items(n) {
			ifn := mget(step, "if")
			if ifn == nil {
				continue
			}
			if isTrue(mpath(ifn, "condition", "not", "api.connected", "state_subscription_only")) {
				cond = true
				for _, s := range items(mget(ifn, "then")) {
					if l := mget(s, "lambda"); l != nil && failsafeCallRe.MatchString(l.Value) {
						call = true
					}
				}
			}
		}
		if !cond {
			r.at(d, n, "api.on_client_disconnected: want an if with condition not / api.connected / state_subscription_only: true")
		}
		if cond && !call {
			r.at(d, n, "api.on_client_disconnected: want a lambda calling id(<meter>).failsafe(\"disconnect\") in that if's then")
		}
	}
	if !found {
		r.global("api.on_client_disconnected missing in %s and %s, want the disconnect fail-safe", commonFile, c6File)
	}
}

// namesOf returns the name: scalars of the entries of a top-level list across the files.
func namesOf(docs []fileDoc, key string) map[string]bool {
	out := map[string]bool{}
	for _, d := range docs {
		for _, it := range items(mget(d.root, key)) {
			if n := mget(it, "name"); n != nil && n.Kind == yaml.ScalarNode {
				out[n.Value] = true
			}
		}
	}
	return out
}

// checkEntityNames: the entity names are the contract with the host side (meterline constants).
func checkEntityNames(r *report, docs []fileDoc) {
	want := []struct{ list, name, constant string }{
		{"text", meterline.EntityCommand, "EntityCommand"},
		{"text_sensor", meterline.EntitySamples, "EntitySamples"},
		{"text_sensor", meterline.EntityEvents, "EntityEvents"},
		{"text_sensor", meterline.EntityInfo, "EntityInfo"},
	}
	for _, w := range want {
		if !namesOf(docs, w.list)[w.name] {
			r.global("entity name %q (meterline.%s) not found under %s in %s or %s", w.name, w.constant, w.list, commonFile, c6File)
		}
	}
	ports := fanMeterPins(docs)
	for _, pc := range pulseCounters(docs) {
		num, _, ok := pinNumber(mget(pc.node, "pin"))
		port := 0
		for i, p := range ports {
			if ok && p == num {
				port = i + 1
			}
		}
		name := mget(pc.node, "name")
		if port == 0 {
			r.at(pc.doc, pc.node, "pulse_counter pin is no tach pin of a fan_meter port, want the pin of port 1..%d", len(ports))
			continue
		}
		if name == nil || name.Value != meterline.EntityStock(port) {
			r.at(pc.doc, pc.node, "pulse_counter on the tach pin of port %d: name = %s, want %q (meterline.EntityStock)", port, scalarOf(name), meterline.EntityStock(port))
		}
	}
}

type pulseCounter struct {
	doc  fileDoc
	node *yaml.Node
}

func pulseCounters(docs []fileDoc) []pulseCounter {
	var out []pulseCounter
	for _, d := range docs {
		for _, it := range items(mget(d.root, "sensor")) {
			if p := mget(it, "platform"); p != nil && p.Value == "pulse_counter" {
				out = append(out, pulseCounter{d, it})
			}
		}
	}
	return out
}

// fanMeterPins returns the tach pin number of each fan_meter port, in port order.
func fanMeterPins(docs []fileDoc) []int {
	var out []int
	for _, d := range docs {
		for _, p := range items(mpath(d.root, "fan_meter", "ports")) {
			num, _, ok := pinNumber(mget(p, "tach_pin"))
			if !ok {
				num = -1
			}
			out = append(out, num)
		}
	}
	return out
}

// checkPulseCounters: the stock cross-check counts by interrupt (no PCNT unit), applies the factor as
// the product does (a multiply filter) and reports once per second.
func checkPulseCounters(r *report, docs []fileDoc) {
	pcs := pulseCounters(docs)
	if len(pcs) == 0 {
		r.global("no pulse_counter sensor in %s or %s, want at least one stock cross-check channel", commonFile, c6File)
	}
	for _, pc := range pcs {
		if v := mget(pc.node, "use_pcnt"); !isFalse(v) {
			r.at(pc.doc, pc.node, "pulse_counter use_pcnt = %s, want false (all four PCNT units belong to fan_meter)", scalarOf(v))
		}
		if v := mget(pc.node, "update_interval"); v == nil || !scalarIs("1s")(v) {
			r.at(pc.doc, pc.node, "pulse_counter update_interval = %s, want 1s", scalarOf(v))
		}
		filters := items(mget(pc.node, "filters"))
		okFilters := len(filters) == 1 && filters[0].Kind == yaml.MappingNode && len(filters[0].Content) == 2 &&
			filters[0].Content[0].Value == "multiply"
		if okFilters {
			f, err := strconv.ParseFloat(filters[0].Content[1].Value, 64)
			okFilters = err == nil && f == 0.5
		}
		if !okFilters {
			got := fmt.Sprintf("%d entries", len(filters))
			if len(filters) == 1 && filters[0].Kind == yaml.MappingNode && len(filters[0].Content) >= 2 {
				got = fmt.Sprintf("`- %s: %s`", filters[0].Content[0].Value, scalarOf(filters[0].Content[1]))
			}
			r.at(pc.doc, pc.node, "pulse_counter filters: want exactly one entry `- multiply: 0.5` (the product's placement of the factor), got %s", got)
		}
	}
}

// checkPins: a pin used twice carries allow_other_uses at every use, a pin used once carries none.
func checkPins(r *report, docs []fileDoc) {
	type use struct {
		doc   fileDoc
		node  *yaml.Node
		allow bool
	}
	uses := map[int][]use{}
	for _, d := range docs {
		walkKeys(d.root, func(k, v *yaml.Node) {
			if k.Value != "pin" && k.Value != "tach_pin" {
				return
			}
			num, allow, ok := pinNumber(v)
			if !ok {
				r.at(d, k, "%s: unreadable pin", k.Value)
				return
			}
			uses[num] = append(uses[num], use{d, k, allow})
		})
	}
	nums := make([]int, 0, len(uses))
	for num := range uses {
		nums = append(nums, num)
	}
	sort.Ints(nums)
	for _, num := range nums {
		us := uses[num]
		for _, u := range us {
			switch {
			case len(us) > 1 && !u.allow:
				r.at(u.doc, u.node, "pin %d is used %d times, want allow_other_uses: true at every use", num, len(us))
			case len(us) == 1 && u.allow:
				r.at(u.doc, u.node, "pin %d is used once, want no allow_other_uses", num)
			}
		}
	}
}

// checkLedc: four fan PWM outputs with an explicit channel at 25 kHz (the product's setting).
func checkLedc(r *report, docs []fileDoc) {
	count := 0
	for _, d := range docs {
		for _, it := range items(mget(d.root, "output")) {
			if p := mget(it, "platform"); p == nil || p.Value != "ledc" {
				continue
			}
			count++
			id := scalarOf(mget(it, "id"))
			if ch := mget(it, "channel"); ch == nil {
				r.at(d, it, "ledc output %s: channel missing, want an explicit channel", id)
			}
			if f := mget(it, "frequency"); f == nil || !scalarIs("25000hz")(f) {
				r.at(d, it, "ledc output %s: frequency = %s, want \"25000 Hz\"", id, scalarOf(f))
			}
		}
	}
	if count != 4 {
		r.global("ledc outputs: want 4 (one per fan port), got %d", count)
	}
}

// checkFanMeter: the platform file holds exactly one fan_meter block with exactly four complete ports.
func checkFanMeter(r *report, docs []fileDoc) {
	var c6 fileDoc
	for _, d := range docs {
		if d.name == c6File {
			c6 = d
		}
	}
	if n := mcount(c6.root, "fan_meter"); n != 1 {
		r.at(c6, nil, "%d fan_meter blocks, want exactly 1", n)
		return
	}
	block := mget(c6.root, "fan_meter")
	ports := items(mget(block, "ports"))
	if len(ports) != 4 {
		r.at(c6, mget(block, "ports"), "fan_meter.ports: want exactly 4 entries, got %d", len(ports))
	}
	for i, p := range ports {
		for _, key := range []string{"output", "tach_pin", "ledc_channel"} {
			if mget(p, key) == nil {
				r.at(c6, p, "fan_meter.ports[%d]: %s missing", i, key)
			}
		}
	}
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

// goldenKeys are the lines of the pin golden, in file order. stock_ports describes the firmware only
// (the hardware package has one stock channel per port by construction).
var goldenKeys = []string{
	"pwm1", "pwm2", "pwm3", "pwm4", "tach1", "tach2", "tach3", "tach4",
	"pwm_freq", "pwm_inverted", "tach_mode", "filters.multiply", "update_interval", "stock_ports",
}

// goldenFile is the parsed pin golden: the `# key: value` comments and the `name=value` lines.
type goldenFile struct {
	path     string
	comments map[string]string
	vals     map[string]string
}

var goldenCommentRe = regexp.MustCompile(`^#\s*([a-z0-9 ()]+?):\s*(.*)$`)

// parseGolden reads the golden text; every key of goldenKeys must be present exactly once.
func parseGolden(path, text string) (*goldenFile, error) {
	g := &goldenFile{path: path, comments: map[string]string{}, vals: map[string]string{}}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "#"):
			if m := goldenCommentRe.FindStringSubmatch(line); m != nil {
				g.comments[m[1]] = m[2]
			}
		default:
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				return nil, fmt.Errorf("%s:%d: want name=value, got %q", path, i+1, line)
			}
			if _, dup := g.vals[k]; dup {
				return nil, fmt.Errorf("%s:%d: %s given twice", path, i+1, k)
			}
			g.vals[k] = v
		}
	}
	for _, k := range goldenKeys {
		if _, ok := g.vals[k]; !ok {
			return nil, fmt.Errorf("%s: line %s=... missing", path, k)
		}
	}
	for _, k := range []string{"source repo", "ref", "file", "sha256"} {
		if g.comments[k] == "" {
			return nil, fmt.Errorf("%s: comment `# %s: ...` missing", path, k)
		}
	}
	return g, nil
}

// loadGolden finds the one pin golden of the repository (pins-rev4.0b.golden for the B-sample,
// pins-rev4.0c.golden for the C-sample).
func loadGolden(t *testing.T) *goldenFile {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(firmwareDir(t), "pins-rev4.0[bc].golden"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("want exactly one analyze/firmware/pins-rev4.0[bc].golden, got %v (err %v)", matches, err)
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	g, err := parseGolden(matches[0], string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// withValue returns a copy of the golden with one line changed.
func (g *goldenFile) withValue(key, value string) *goldenFile {
	c := &goldenFile{path: g.path, comments: g.comments, vals: map[string]string{}}
	for k, v := range g.vals {
		c.vals[k] = v
	}
	c.vals[key] = value
	return c
}

// pinInfo reads a pin node: GPIO18, 18, or a mapping with number:, mode: and inverted:.
func pinInfo(n *yaml.Node) (num int, inverted bool, mode string, ok bool) {
	num, _, ok = pinNumber(n)
	if n != nil && n.Kind == yaml.MappingNode {
		inverted = isTrue(mget(n, "inverted"))
		if m := mget(n, "mode"); m != nil && m.Kind == yaml.ScalarNode {
			mode = strings.ToUpper(m.Value)
		}
	}
	return num, inverted, mode, ok
}

// ledcPin is a ledc output as the pin table sees it.
type ledcPin struct {
	pin      int
	freq     string
	inverted bool
}

// ledcByID returns the ledc outputs of a configuration by id.
func ledcByID(root *yaml.Node) (map[string]ledcPin, error) {
	out := map[string]ledcPin{}
	for _, it := range items(mget(root, "output")) {
		if p := mget(it, "platform"); p == nil || p.Value != "ledc" {
			continue
		}
		id := scalarOf(mget(it, "id"))
		num, inv, _, ok := pinInfo(mget(it, "pin"))
		if !ok {
			return nil, fmt.Errorf("ledc output %s: unreadable pin", id)
		}
		freq := strings.TrimSuffix(strings.ReplaceAll(strings.ToLower(scalarOf(mget(it, "frequency"))), " ", ""), "hz")
		out[id] = ledcPin{pin: num, freq: freq, inverted: inv}
	}
	return out, nil
}

// distinct returns the value when all agree, "none" when there is none and mixed(...) otherwise.
func distinct(vals []string) string {
	seen := map[string]bool{}
	var list []string
	for _, v := range vals {
		if !seen[v] {
			seen[v] = true
			list = append(list, v)
		}
	}
	switch len(list) {
	case 0:
		return "none"
	case 1:
		return list[0]
	}
	sort.Strings(list)
	return "mixed(" + strings.Join(list, ",") + ")"
}

// stockFilter reads a pulse_counter's filters list the way the product writes the factor: exactly one
// `- multiply: <x>` entry.
func stockFilter(pc *yaml.Node) string {
	filters := items(mget(pc, "filters"))
	if len(filters) != 1 || filters[0].Kind != yaml.MappingNode || len(filters[0].Content) != 2 || filters[0].Content[0].Value != "multiply" {
		return "no-multiply-filter"
	}
	f, err := strconv.ParseFloat(filters[0].Content[1].Value, 64)
	if err != nil {
		return "no-multiply-filter"
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func rootOf(text string) (*yaml.Node, error) {
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(text), &n); err != nil {
		return nil, err
	}
	if n.Kind != yaml.DocumentNode || len(n.Content) != 1 || n.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("not a YAML mapping")
	}
	return n.Content[0], nil
}

// firmwareTable extracts the pin table and the stock layout of meter-c6.yaml: pwm pins through the
// fan_meter ports' outputs, tach pins from the ports, and the stock channels from the pulse_counters.
func firmwareTable(c6Text string) (map[string]string, error) {
	root, err := rootOf(c6Text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c6File, err)
	}
	outs, err := ledcByID(root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c6File, err)
	}
	ports := items(mpath(root, "fan_meter", "ports"))
	if len(ports) != 4 {
		return nil, fmt.Errorf("%s: fan_meter.ports has %d entries, want 4", c6File, len(ports))
	}
	tbl := map[string]string{}
	var freqs, invs, modes, mults, intervals, stock []string
	tach := map[int]int{} // pin -> port
	for i, p := range ports {
		id := scalarOf(mget(p, "output"))
		o, ok := outs[id]
		if !ok {
			return nil, fmt.Errorf("%s: fan_meter.ports[%d].output %s is no ledc output", c6File, i, id)
		}
		num, _, mode, ok := pinInfo(mget(p, "tach_pin"))
		if !ok {
			return nil, fmt.Errorf("%s: fan_meter.ports[%d].tach_pin unreadable", c6File, i)
		}
		tbl[fmt.Sprintf("pwm%d", i+1)] = strconv.Itoa(o.pin)
		tbl[fmt.Sprintf("tach%d", i+1)] = strconv.Itoa(num)
		tach[num] = i + 1
		freqs = append(freqs, o.freq)
		invs = append(invs, strconv.FormatBool(o.inverted))
		modes = append(modes, mode)
	}
	for _, it := range items(mget(root, "sensor")) {
		if p := mget(it, "platform"); p == nil || p.Value != "pulse_counter" {
			continue
		}
		num, _, mode, ok := pinInfo(mget(it, "pin"))
		if !ok {
			return nil, fmt.Errorf("%s: pulse_counter pin unreadable", c6File)
		}
		modes = append(modes, mode)
		mults = append(mults, stockFilter(it))
		intervals = append(intervals, strings.ToLower(scalarOf(mget(it, "update_interval"))))
		if port, ok := tach[num]; ok {
			stock = append(stock, strconv.Itoa(port))
		} else {
			stock = append(stock, fmt.Sprintf("unmatched(pin%d)", num))
		}
	}
	sort.Strings(stock)
	tbl["pwm_freq"] = distinct(freqs)
	tbl["pwm_inverted"] = distinct(invs)
	tbl["tach_mode"] = distinct(modes)
	tbl["filters.multiply"] = distinct(mults)
	tbl["update_interval"] = distinct(intervals)
	tbl["stock_ports"] = strings.Join(stock, ",")
	if tbl["stock_ports"] == "" {
		tbl["stock_ports"] = "none"
	}
	return tbl, nil
}

var hwSpeedIDRe = regexp.MustCompile(`^fan([1-4])_speed$`)

// hardwareTable extracts the same table from the product hardware package: ledc outputs pwm_fan1..4 and
// pulse_counters fan1_speed..fan4_speed. It has no stock_ports.
func hardwareTable(hwText string) (map[string]string, error) {
	root, err := rootOf(hwText)
	if err != nil {
		return nil, fmt.Errorf("hardware package: %w", err)
	}
	outs, err := ledcByID(root)
	if err != nil {
		return nil, fmt.Errorf("hardware package: %w", err)
	}
	tbl := map[string]string{}
	var freqs, invs, modes, mults, intervals []string
	for n := 1; n <= 4; n++ {
		o, ok := outs[fmt.Sprintf("pwm_fan%d", n)]
		if !ok {
			return nil, fmt.Errorf("hardware package: ledc output pwm_fan%d missing", n)
		}
		tbl[fmt.Sprintf("pwm%d", n)] = strconv.Itoa(o.pin)
		freqs = append(freqs, o.freq)
		invs = append(invs, strconv.FormatBool(o.inverted))
	}
	seen := 0
	for _, it := range items(mget(root, "sensor")) {
		if p := mget(it, "platform"); p == nil || p.Value != "pulse_counter" {
			continue
		}
		m := hwSpeedIDRe.FindStringSubmatch(scalarOf(mget(it, "id")))
		if m == nil {
			continue
		}
		num, _, mode, ok := pinInfo(mget(it, "pin"))
		if !ok {
			return nil, fmt.Errorf("hardware package: pulse_counter %s pin unreadable", m[0])
		}
		seen++
		tbl["tach"+m[1]] = strconv.Itoa(num)
		modes = append(modes, mode)
		mults = append(mults, stockFilter(it))
		intervals = append(intervals, strings.ToLower(scalarOf(mget(it, "update_interval"))))
	}
	if seen != 4 {
		return nil, fmt.Errorf("hardware package: %d pulse_counters named fanN_speed, want 4", seen)
	}
	tbl["pwm_freq"] = distinct(freqs)
	tbl["pwm_inverted"] = distinct(invs)
	tbl["tach_mode"] = distinct(modes)
	tbl["filters.multiply"] = distinct(mults)
	tbl["update_interval"] = distinct(intervals)
	return tbl, nil
}

// tableDiffs names every key of keys whose value differs from the golden's.
func tableDiffs(g *goldenFile, what string, got map[string]string, keys []string) []string {
	var out []string
	for _, k := range keys {
		if got[k] != g.vals[k] {
			out = append(out, fmt.Sprintf("%s: %s has %q, %s has %q", k, what, got[k], filepath.Base(g.path), g.vals[k]))
		}
	}
	return out
}

// firmwareDiffs compares meter-c6.yaml with the golden, stock_ports included.
func firmwareDiffs(g *goldenFile, c6Text string) ([]string, error) {
	tbl, err := firmwareTable(c6Text)
	if err != nil {
		return nil, err
	}
	return tableDiffs(g, c6File, tbl, goldenKeys), nil
}

// hardwareDiffs compares the golden with the product hardware package text (stock_ports excluded).
func hardwareDiffs(g *goldenFile, ref, hwText string) ([]string, error) {
	tbl, err := hardwareTable(hwText)
	if err != nil {
		return nil, err
	}
	return tableDiffs(g, g.comments["file"]+" at ref "+ref, tbl, goldenKeys[:len(goldenKeys)-1]), nil
}

// shaDiffs compares the golden's recorded sha256 with the one of the hardware package at the ref.
func shaDiffs(g *goldenFile, ref, sha string) []string {
	if g.comments["sha256"] == sha {
		return nil
	}
	return []string{fmt.Sprintf("hardware package %s at ref %s changed: sha256 %s, %s records %s; look at the pin table again and update the golden and meter-c6.yaml together",
		g.comments["file"], ref, sha, filepath.Base(g.path), g.comments["sha256"])}
}

// pinMutation is a one-edit change of meter-c6.yaml that must show up as drift naming want.
type pinMutation struct {
	name     string
	old, new string
	want     string
}

var pinMutations = []pinMutation{
	{name: "ledc_pin", old: "pin: GPIO00", new: "pin: GPIO05", want: "pwm2"},
	{name: "ledc_frequency", old: "    channel: 2\n    frequency: \"25000 Hz\"", new: "    channel: 2\n    frequency: \"20000 Hz\"", want: "pwm_freq"},
	{name: "ledc_inverted", old: "    pin: GPIO07\n", new: "    pin:\n      number: GPIO07\n      inverted: true\n", want: "pwm_inverted"},
	{name: "tach_pin", old: "        number: GPIO14\n        mode: INPUT_PULLUP\n", new: "        number: GPIO15\n        mode: INPUT_PULLUP\n", want: "tach2"},
	{name: "tach_mode", old: "        number: GPIO20\n        mode: INPUT_PULLUP\n", new: "        number: GPIO20\n        mode: INPUT\n", want: "tach_mode"},
	{name: "stock_multiply", old: "- multiply: 0.5", new: "- multiply: 0.25", want: "filters.multiply"},
	{name: "stock_update_interval", old: "    update_interval: 1s", new: "    update_interval: 2s", want: "update_interval"},
	{name: "stock_channel_added", old: "    update_interval: 1s\n\n# The instrument", new: "    update_interval: 1s\n  - platform: pulse_counter\n    use_pcnt: false\n    pin:\n      number: GPIO14\n      mode: INPUT_PULLUP\n      allow_other_uses: true\n    id: stock_fan2_speed\n    name: Stock Fan 2 Speed\n    filters:\n      - multiply: 0.5\n    update_interval: 1s\n\n# The instrument", want: "stock_ports"},
	{name: "stock_channel_removed", old: "platform: pulse_counter", new: "platform: template", want: "stock_ports"},
}

func TestPinDrift(t *testing.T) {
	texts := loadFirmware(t)
	golden := loadGolden(t)

	t.Run("firmware_matches_golden", func(t *testing.T) {
		got, err := firmwareDiffs(golden, texts[c6File])
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range got {
			t.Errorf("%s", d)
		}
	})

	for _, m := range pinMutations {
		t.Run("mutated_yaml_"+m.name, func(t *testing.T) {
			mut := mutation{name: m.name, file: c6File, old: m.old, new: m.new}.apply(t, texts)
			got, err := firmwareDiffs(golden, mut[c6File])
			if err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 {
				t.Fatal("the mutated YAML shows no drift against the golden")
			}
			if joined := strings.Join(got, "\n"); !strings.Contains(joined, m.want) {
				t.Errorf("no drift message names %q, got:\n%s", m.want, joined)
			}
		})
	}

	t.Run("mutated_golden_pin", func(t *testing.T) {
		got, err := firmwareDiffs(golden.withValue("pwm3", "9"), texts[c6File])
		if err != nil {
			t.Fatal(err)
		}
		if joined := strings.Join(got, "\n"); !strings.Contains(joined, "pwm3") {
			t.Errorf("a changed golden pin must be reported naming pwm3, got:\n%s", joined)
		}
	})

	t.Run("mutated_golden_stock_ports", func(t *testing.T) {
		got, err := firmwareDiffs(golden.withValue("stock_ports", "1,2,3,4"), texts[c6File])
		if err != nil {
			t.Fatal(err)
		}
		if joined := strings.Join(got, "\n"); !strings.Contains(joined, "stock_ports") {
			t.Errorf("a changed stock_ports must be reported, got:\n%s", joined)
		}
	})

	t.Run("changed_hardware_package_sha", func(t *testing.T) {
		got := shaDiffs(golden, "dev", strings.Repeat("0", 64))
		if joined := strings.Join(got, "\n"); !strings.Contains(joined, "dev") || !strings.Contains(joined, "sha256") {
			t.Errorf("a changed hardware package must be reported naming the ref and sha256, got:\n%s", joined)
		}
	})

	// Against the product repository: skipped only when git, the sibling repository or both refs are
	// missing. Runs last so that a skip does not hide the local checks above.
	hw := findHardware(t, golden)
	if got := shaDiffs(golden, hw.ref, hw.sha); len(got) > 0 {
		t.Errorf("%s", strings.Join(got, "\n"))
	}
	diffs, err := hardwareDiffs(golden, hw.ref, hw.text)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diffs {
		t.Errorf("%s", d)
	}
	mutated := strings.Replace(hw.text, "number: GPIO14", "number: GPIO15", 1)
	if mutated == hw.text {
		t.Fatal("the hardware package no longer holds `number: GPIO14`; update this mutation with the golden")
	}
	diffs, err = hardwareDiffs(golden, hw.ref, mutated)
	if err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(diffs, "\n"); !strings.Contains(joined, "tach2") {
		t.Errorf("a changed hardware package pin must be reported naming tach2, got:\n%s", joined)
	}
}

// hardwarePackage is the product hardware file at the first existing ref.
type hardwarePackage struct {
	ref, sha, text string
}

// findHardware reads the golden's hardware file from the sibling product repository with git show.
func findHardware(t *testing.T, g *goldenFile) hardwarePackage {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo := filepath.Join(repoRoot(t), "..", "wifi-fancontroller")
	if st, err := os.Stat(repo); err != nil || !st.IsDir() {
		t.Skipf("sibling repository %s is missing", repo)
	}
	ref := ""
	for _, cand := range []string{"dev", "claude/feature-rev-4-0-network-modes"} {
		if exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", cand+"^{commit}").Run() == nil {
			ref = cand
			break
		}
	}
	if ref == "" {
		t.Skip("neither dev nor claude/feature-rev-4-0-network-modes exists in " + repo)
	}
	out, err := exec.Command("git", "-C", repo, "show", ref+":"+g.comments["file"]).Output()
	if err != nil {
		t.Fatalf("git show %s:%s in %s: %v", ref, g.comments["file"], repo, err)
	}
	sum := sha256.Sum256(out)
	return hardwarePackage{ref: ref, sha: hex.EncodeToString(sum[:]), text: string(out)}
}
