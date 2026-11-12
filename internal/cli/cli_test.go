package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/alecthomas/kong"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/events"
	"github.com/zeroflow/esphome-sil/internal/instance"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const secretKey = "c2VjcmV0LWtleS1mb3ItdGhlLXRlc3Q="

var testClock = clock.NewReal()

// cliEnv points the XDG directories at fresh temp dirs (short, so the unix
// socket paths stay below sun_path) and unsets SIL_INSTANCE.
func cliEnv(t *testing.T) {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "silcli-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(root, "run"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv(envInstance, "")
}

// result is one captured invocation.
type result struct {
	stdout, stderr string
	exit           int
}

// run drives Execute and fails the test unless stdout is exactly one JSON
// value (or empty for --help, which prints to stderr).
func run(t *testing.T, args ...string) result {
	t.Helper()
	var so, se bytes.Buffer
	exit := Execute(args, &so, &se)
	r := result{so.String(), se.String(), exit}
	dec := json.NewDecoder(strings.NewReader(r.stdout))
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("sil %v: stdout is not a JSON value (exit %d): %v\nstdout: %q\nstderr: %q", args, exit, err, r.stdout, r.stderr)
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		t.Fatalf("sil %v: stdout holds more than one JSON value: %q", args, r.stdout)
	}
	return r
}

// object decodes stdout into a map.
func (r result) object(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &m); err != nil {
		t.Fatalf("stdout is not a JSON object: %v: %q", err, r.stdout)
	}
	return m
}

// errCode returns error.code, or "" when stdout is not an error object.
func (r result) errCode(t *testing.T) string {
	t.Helper()
	e, _ := r.object(t)["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

// detail returns error.detail.
func (r result) detail(t *testing.T) map[string]any {
	t.Helper()
	e, _ := r.object(t)["error"].(map[string]any)
	d, _ := e["detail"].(map[string]any)
	return d
}

// fakeControl is the control.Control a supervisor would be: it records what
// the CLI asked and answers canned values.
type fakeControl struct {
	control.Control // later additions to the interface compile without touching this fake
	mu              sync.Mutex
	calls           []string
	sim             []control.SimRestartRequest
	press           []control.PressRequest
	sets            []control.SetRequest
	fans            control.FansResult
	history         []control.HistoryRequest
	edges           []bool
	downReqs        []control.DownRequest
	status          control.Status
	err             error
	onDown          func() // runs when a down request arrives (e.g. to end the stand-in supervisor)
	// watch, when set, is the Watch handler; watchKinds records the kinds each watch asked for.
	watch      func(ctx context.Context, send func(any) error) error
	watchKinds [][]string
	// logs is the canned answer of Logs; follow, when set, is the FollowLogs handler.
	logs       control.LogsResult
	logsReqs   []control.LogsRequest
	followLogs func(ctx context.Context, send func(any) error) error
	// The fault operations record their requests and answer faultRes / faultsRes.
	faultSets   []control.FaultSetRequest
	faultClears []control.FaultClearRequest
	faultRes    control.FaultResult
	faultsRes   control.FaultsResult
}

func (f *fakeControl) record(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	return f.err
}

func (f *fakeControl) Status(context.Context) (control.Status, error) {
	return f.status, f.record("status")
}

func (f *fakeControl) Down(context.Context) (control.DownResult, error) {
	if f.onDown != nil {
		f.onDown()
	}
	return control.DownResult{}, f.record("down")
}

func (f *fakeControl) SimRestart(_ context.Context, r control.SimRestartRequest) (control.Status, error) {
	f.mu.Lock()
	f.sim = append(f.sim, r)
	f.mu.Unlock()
	return f.status, f.record("sim.restart")
}

func (f *fakeControl) FwRestart(context.Context) (control.Status, error) {
	return f.status, f.record("fw.restart")
}

func (f *fakeControl) Press(_ context.Context, id string, r control.PressRequest) (control.PressResult, error) {
	f.mu.Lock()
	f.press = append(f.press, r)
	f.mu.Unlock()
	return control.PressResult{Button: id, Action: "press", HoldMS: r.HoldMS, TDownUS: 5, TUpUS: 5 + r.HoldMS*1000}, f.record("press." + id)
}

func (f *fakeControl) SetButton(_ context.Context, id string, down bool, r control.DownRequest) (control.PressResult, error) {
	f.mu.Lock()
	f.edges = append(f.edges, down)
	f.downReqs = append(f.downReqs, r)
	f.mu.Unlock()
	action := "up"
	if down {
		action = "down"
	}
	res := control.PressResult{Button: id, Action: action, Level: down}
	if r.MaxHoldMS != nil {
		res.MaxHoldMS = *r.MaxHoldMS
	}
	return res, f.record(action + "." + id)
}

func (f *fakeControl) Set(_ context.Context, r control.SetRequest) (control.SetResult, error) {
	f.mu.Lock()
	f.sets = append(f.sets, r)
	f.mu.Unlock()
	applied := map[string]any{}
	for k, raw := range r.Values {
		var v float64
		_ = json.Unmarshal(bytes.Trim(raw, `"`), &v)
		applied[k] = v
	}
	return control.SetResult{Applied: applied}, f.record("set")
}

func (f *fakeControl) Fans(context.Context) (control.FansResult, error) {
	return f.fans, f.record("fans")
}

func (f *fakeControl) History(_ context.Context, r control.HistoryRequest) (control.HistoryResult, error) {
	f.mu.Lock()
	f.history = append(f.history, r)
	f.mu.Unlock()
	return control.HistoryResult{Seq: 4, T: 300000, WindowS: 60, Samples: []events.Event{{T: 300000, K: events.SampleKind, Seq: 4}}}, f.record("history")
}

func (f *fakeControl) Watch(ctx context.Context, r control.WatchRequest, send func(any) error) error {
	f.mu.Lock()
	f.watchKinds = append(f.watchKinds, r.Kinds)
	watch := f.watch
	f.mu.Unlock()
	f.record("watch")
	if watch == nil {
		return nil
	}
	return watch(ctx, send)
}

func (f *fakeControl) Logs(_ context.Context, r control.LogsRequest) (control.LogsResult, error) {
	f.mu.Lock()
	f.logsReqs = append(f.logsReqs, r)
	f.mu.Unlock()
	return f.logs, f.record("logs")
}

func (f *fakeControl) FollowLogs(ctx context.Context, r control.LogsRequest, send func(any) error) error {
	f.mu.Lock()
	f.logsReqs = append(f.logsReqs, r)
	follow := f.followLogs
	f.mu.Unlock()
	f.record("logs.follow")
	if follow == nil {
		return nil
	}
	return follow(ctx, send)
}

func (f *fakeControl) SetFault(_ context.Context, r control.FaultSetRequest) (control.FaultResult, error) {
	f.mu.Lock()
	f.faultSets = append(f.faultSets, r)
	f.mu.Unlock()
	return f.faultRes, f.record("fault.set")
}

func (f *fakeControl) ClearFault(_ context.Context, r control.FaultClearRequest) (control.FaultResult, error) {
	f.mu.Lock()
	f.faultClears = append(f.faultClears, r)
	f.mu.Unlock()
	return f.faultRes, f.record("fault.clear")
}

func (f *fakeControl) Faults(context.Context) (control.FaultsResult, error) {
	return f.faultsRes, f.record("faults")
}

func (f *fakeControl) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func readyStatus(name string) control.Status {
	return control.Status{
		Schema: control.SchemaVersion, Instance: name, Phase: control.PhaseReady,
		API:   control.APIStatus{DeviceName: "sil-" + name, MAC: "02:00:00:00:00:01", Host: "127.0.0.1", Port: 6054, Key: secretKey, Ready: true},
		Ports: []control.PortStatus{{Port: 1, Fan: "arctic-p12-pwm-pst", Duty: 0.4, RPM: 1200, State: "running"}},
	}
}

// supervisorProc starts a process that looks like `sil serve <name>` to
// instance.ProcessAlive (argv[0] is "sil", the arguments carry `serve <name>`)
// and registers its removal.
func supervisorProc(t *testing.T, name string) int {
	t.Helper()
	cmd := exec.Command("bash", "-c", `exec -a sil bash -c 'sleep 120 & wait' serve "$1"`, "bash", name)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the stand-in supervisor: %v", err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	// Wait for the exec: until then the cmdline is the launcher's, not sil's.
	ctx, cancel := clock.WithTimeout(context.Background(), testClock, 5*time.Second)
	defer cancel()
	for !instance.ProcessAlive(instance.RunFile{PID: cmd.Process.Pid}, name) {
		if err := testClock.Sleep(ctx, 5*time.Millisecond); err != nil {
			t.Fatalf("the stand-in supervisor for %s never became `sil serve %s`", name, name)
		}
	}
	return cmd.Process.Pid
}

// deadPID returns the PID of a process that has already exited.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func writeRun(t *testing.T, name string, pid int) instance.Paths {
	t.Helper()
	p, err := instance.PathsFor(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := instance.WriteRunFile(p, instance.RunFile{
		Schema: 1, Instance: name, PID: pid, RunDir: p.RunDir, APISock: p.APISock(), BusSock: p.BusSock(),
	}); err != nil {
		t.Fatal(err)
	}
	return p
}

// liveInstance registers a running instance: a live stand-in supervisor
// process and run.json. With serve it also serves fc on the control socket via
// control.Serve.
func liveInstance(t *testing.T, name string, fc *fakeControl) instance.Paths {
	t.Helper()
	p := writeRun(t, name, supervisorProc(t, name))
	if fc == nil {
		return p
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- control.Serve(ctx, p.APISock(), control.NewHandler(fc)) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	waitSocket(t, p.APISock())
	return p
}

func waitSocket(t *testing.T, path string) {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), testClock, 5*time.Second)
	defer cancel()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if err := testClock.Sleep(ctx, 10*time.Millisecond); err != nil {
			t.Fatalf("control socket %s never appeared", path)
		}
	}
}

func TestResolveInstance(t *testing.T) {
	t.Run("positional wins over the environment and live instances", func(t *testing.T) {
		cliEnv(t)
		t.Setenv(envInstance, "from-env")
		liveInstance(t, "live", nil)
		if got, err := resolveInstance("given"); err != nil || got != "given" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("SIL_INSTANCE wins over live instances", func(t *testing.T) {
		cliEnv(t)
		t.Setenv(envInstance, "from-env")
		liveInstance(t, "live", nil)
		if got, err := resolveInstance(""); err != nil || got != "from-env" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("the single live instance", func(t *testing.T) {
		cliEnv(t)
		liveInstance(t, "only", nil)
		writeRun(t, "stale", deadPID(t)) // a dead supervisor's leftover does not count
		if got, err := resolveInstance(""); err != nil || got != "only" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("none is ambiguous with an empty candidate list", func(t *testing.T) {
		cliEnv(t)
		writeRun(t, "stale", deadPID(t))
		_, err := resolveInstance("")
		assertAmbiguous(t, err, []string{})
	})
	t.Run("several are listed sorted", func(t *testing.T) {
		cliEnv(t)
		for _, n := range []string{"e2e-b", "zeta", "e2e-a", "alpha"} {
			liveInstance(t, n, nil)
		}
		_, err := resolveInstance("")
		assertAmbiguous(t, err, []string{"alpha", "e2e-a", "e2e-b", "zeta"})
	})
}

func assertAmbiguous(t *testing.T, err error, want []string) {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "instance_ambiguous" || ae.Exit != apperr.ExitFailed {
		t.Fatalf("got %v, want Failed instance_ambiguous", err)
	}
	got, _ := ae.Detail["candidates"].([]string)
	if got == nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates %#v, want %#v", ae.Detail["candidates"], want)
	}
}

func TestNoInstanceIsAmbiguousJSON(t *testing.T) {
	cliEnv(t)
	for _, cmd := range [][]string{{"status"}, {"down"}, {"sim", "restart"}, {"fw", "restart"}} {
		r := run(t, cmd...)
		if r.exit != 1 || r.errCode(t) != "instance_ambiguous" {
			t.Fatalf("sil %v: exit %d, stdout %s", cmd, r.exit, r.stdout)
		}
		if !strings.Contains(r.stdout, `"detail":{"candidates":[]}`) {
			t.Fatalf("sil %v: want an empty candidate list in %s", cmd, r.stdout)
		}
	}
	liveInstance(t, "b", nil)
	liveInstance(t, "a", nil)
	r := run(t, "status")
	if r.exit != 1 || !strings.Contains(r.stdout, `"candidates":["a","b"]`) {
		t.Fatalf("exit %d, stdout %s", r.exit, r.stdout)
	}
}

// TestCommandsAreControlClients drives status, sim restart and fw restart
// against a fake control server only: no firmware, no supervisor.
func TestCommandsAreControlClients(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)

	r := run(t, "status", "fan")
	if r.exit != 0 || r.stderr != "" {
		t.Fatalf("status: exit %d, stderr %q, stdout %s", r.exit, r.stderr, r.stdout)
	}
	var st control.Status
	if err := json.Unmarshal([]byte(r.stdout), &st); err != nil || st.Instance != "fan" || st.API.Key != secretKey {
		t.Fatalf("status body %s (%v)", r.stdout, err)
	}
	// Field order follows the Go struct, not a map.
	if i, j := strings.Index(r.stdout, `"schema"`), strings.Index(r.stdout, `"instance"`); i != 0+len(`{`) || j < i {
		t.Fatalf("status fields are not in struct order: %s", r.stdout)
	}

	// The single live instance is found without a name; SIL_INSTANCE works too.
	if r := run(t, "status"); r.exit != 0 {
		t.Fatalf("status without a name: exit %d, %s", r.exit, r.stdout)
	}
	t.Setenv(envInstance, "fan")
	if r := run(t, "status"); r.exit != 0 {
		t.Fatalf("status via SIL_INSTANCE: exit %d, %s", r.exit, r.stdout)
	}

	if r := run(t, "sim", "restart", "--gap", "3s"); r.exit != 0 || r.object(t)["phase"] != "ready" {
		t.Fatalf("sim restart: exit %d, %s", r.exit, r.stdout)
	}
	if r := run(t, "sim", "restart"); r.exit != 0 {
		t.Fatalf("sim restart without gap: exit %d, %s", r.exit, r.stdout)
	}
	if r := run(t, "fw", "restart", "fan"); r.exit != 0 || r.object(t)["instance"] != "fan" {
		t.Fatalf("fw restart: exit %d, %s", r.exit, r.stdout)
	}

	want := []string{"status", "status", "status", "sim.restart", "sim.restart", "fw.restart"}
	if got := fc.seen(); !reflect.DeepEqual(got, want) {
		t.Fatalf("control calls %v, want %v", got, want)
	}
	if len(fc.sim) != 2 || fc.sim[0].GapS != 3 || fc.sim[1].GapS != 0 {
		t.Fatalf("sim restart requests %+v, want gap 3 then 0", fc.sim)
	}
}

func TestControlErrorsKeepTheirExitClass(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  *apperr.Error
		exit int
	}{
		{"4xx is user-fixable", apperr.Failed("bad_state", "not now", map[string]any{"k": "v"}), 1},
		{"5xx is infrastructure", apperr.Infra("resync_failed", "engine is stuck", nil), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cliEnv(t)
			fc := &fakeControl{status: readyStatus("fan"), err: tc.err}
			liveInstance(t, "fan", fc)
			for _, cmd := range [][]string{{"status", "fan"}, {"sim", "restart", "fan"}, {"fw", "restart", "fan"}} {
				r := run(t, cmd...)
				if r.exit != tc.exit || r.errCode(t) != tc.err.Code {
					t.Fatalf("sil %v: exit %d, stdout %s; want exit %d code %s", cmd, r.exit, r.stdout, tc.exit, tc.err.Code)
				}
				if tc.err.Detail != nil && r.detail(t)["k"] != "v" {
					t.Fatalf("sil %v: detail lost: %s", cmd, r.stdout)
				}
				if strings.Contains(r.stdout+r.stderr, secretKey) {
					t.Fatalf("sil %v: the API key leaked into an error path", cmd)
				}
			}
		})
	}
}

func TestStatusFailureClasses(t *testing.T) {
	t.Run("run.json with a dead PID", func(t *testing.T) {
		cliEnv(t)
		p := writeRun(t, "gone", deadPID(t))
		r := run(t, "status", "gone")
		if r.exit != 1 || r.errCode(t) != "not_running" {
			t.Fatalf("exit %d, %s", r.exit, r.stdout)
		}
		d := r.detail(t)
		if d["phase"] != "dead" || d["run_dir"] != p.RunDir || d["instance"] != "gone" {
			t.Fatalf("detail %v, want phase dead and run_dir %s", d, p.RunDir)
		}
		for _, cmd := range [][]string{{"sim", "restart", "gone"}, {"fw", "restart", "gone"}} {
			if r := run(t, cmd...); r.exit != 1 || r.errCode(t) != "not_running" || r.detail(t)["phase"] != "dead" {
				t.Fatalf("sil %v: exit %d, %s", cmd, r.exit, r.stdout)
			}
		}
	})
	t.Run("an instance that never ran", func(t *testing.T) {
		cliEnv(t)
		if r := run(t, "status", "never"); r.exit != 1 || r.errCode(t) != "not_running" {
			t.Fatalf("exit %d, %s", r.exit, r.stdout)
		}
	})
	t.Run("a live PID with an unreachable control socket", func(t *testing.T) {
		cliEnv(t)
		liveInstance(t, "mute", nil)
		for _, cmd := range [][]string{{"status", "mute"}, {"sim", "restart", "mute"}, {"fw", "restart", "mute"}} {
			if r := run(t, cmd...); r.exit != 2 || r.errCode(t) != "control_unreachable" {
				t.Fatalf("sil %v: exit %d, %s", cmd, r.exit, r.stdout)
			}
		}
	})
	t.Run("phase failed is data, exit 0", func(t *testing.T) {
		cliEnv(t)
		st := readyStatus("sick")
		st.Phase = control.PhaseFailed
		st.Error = apperr.Failed("firmware_crash_loop", "the firmware keeps crashing", nil)
		liveInstance(t, "sick", &fakeControl{status: st})
		r := run(t, "status", "sick")
		if r.exit != 0 || r.object(t)["phase"] != "failed" {
			t.Fatalf("exit %d, %s", r.exit, r.stdout)
		}
	})
}

func TestParseErrorsAreJSON(t *testing.T) {
	cliEnv(t)
	for _, args := range [][]string{
		{"status", "--bogus"},
		{"frobnicate"},
		{},
		{"up"},
		{"sim", "restart", "--gap", "soon"},
		{"--nope", "status"},
	} {
		r := run(t, args...)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Errorf("sil %v: exit %d, stdout %s; want exit 1 invalid_argument", args, r.exit, r.stdout)
		}
		if msg, _ := r.object(t)["error"].(map[string]any)["message"].(string); msg == "" {
			t.Errorf("sil %v: empty message", args)
		}
	}
}

func TestQuiet(t *testing.T) {
	cliEnv(t)
	liveInstance(t, "fan", &fakeControl{status: readyStatus("fan")})
	for _, args := range [][]string{{"--quiet", "status", "fan"}, {"status", "fan", "--quiet"}} {
		r := run(t, args...)
		if r.exit != 0 || r.stderr != "" {
			t.Fatalf("sil %v: exit %d, stderr %q", args, r.exit, r.stderr)
		}
	}
	// A failure still says what went wrong on stderr, and never the key.
	r := run(t, "--quiet", "status", "nobody")
	if r.exit != 1 || !strings.HasPrefix(r.stderr, "sil: not_running:") || strings.Contains(r.stderr, secretKey) {
		t.Fatalf("exit %d, stderr %q", r.exit, r.stderr)
	}
}

func TestHelpStaysOffStdout(t *testing.T) {
	cliEnv(t)
	var so, se bytes.Buffer
	if exit := Execute([]string{"--help"}, &so, &se); exit != 0 || so.Len() != 0 || !strings.Contains(se.String(), "Usage") {
		t.Fatalf("exit %d, stdout %q, stderr %q", exit, so.String(), se.String())
	}
}

// TestUnsafeRuntimeBaseIsRefused covers the world-reachable /tmp fallback: a
// runtime base that is not private is not trusted to name instances.
func TestUnsafeRuntimeBaseIsRefused(t *testing.T) {
	cliEnv(t)
	liveInstance(t, "fan", &fakeControl{status: readyStatus("fan")})
	base, err := runtimeBase()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range [][]string{{"status"}, {"status", "fan"}, {"fw", "restart", "fan"}, {"down", "fan"}, {"down"}} {
		if r := run(t, cmd...); r.exit != 2 || r.errCode(t) != "unsafe_runtime_dir" {
			t.Fatalf("sil %v: exit %d, %s", cmd, r.exit, r.stdout)
		}
	}
}

// TestDownDoesNotDialTheRunFileSocket: like every instance command, down dials
// the socket in the instance's own run dir; the path run.json names is never
// connected to (T-01-17).
func TestDownDoesNotDialTheRunFileSocket(t *testing.T) {
	cliEnv(t)
	own := &fakeControl{status: readyStatus("fan")}
	p := liveInstance(t, "fan", own)
	foreign := &fakeControl{status: readyStatus("fan")}
	foreignSock := filepath.Join(t.TempDir(), "elsewhere.sock")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- control.Serve(ctx, foreignSock, control.NewHandler(foreign)) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	waitSocket(t, foreignSock)
	pid := supervisorProc(t, "fan")
	own.onDown = func() { _ = syscall.Kill(-pid, syscall.SIGKILL) }
	if err := instance.WriteRunFile(p, instance.RunFile{
		Schema: 1, Instance: "fan", PID: pid, RunDir: p.RunDir,
		APISock: foreignSock, BusSock: p.BusSock(),
	}); err != nil {
		t.Fatal(err)
	}
	if r := run(t, "down", "fan"); r.exit != 0 {
		t.Fatalf("exit %d, %s", r.exit, r.stdout)
	}
	own.mu.Lock()
	defer own.mu.Unlock()
	foreign.mu.Lock()
	defer foreign.mu.Unlock()
	if len(foreign.calls) != 0 || len(own.calls) == 0 || own.calls[0] != "down" {
		t.Fatalf("own socket calls %v, run.json socket calls %v; want down on the own socket only", own.calls, foreign.calls)
	}
}

// TestRunFileDoesNotChooseTheSocket: run.json says whether an instance is live,
// the client always dials the socket in the instance's own run dir.
func TestRunFileDoesNotChooseTheSocket(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	p := liveInstance(t, "fan", fc)
	if err := instance.WriteRunFile(p, instance.RunFile{
		Schema: 1, Instance: "fan", PID: supervisorProc(t, "fan"), RunDir: p.RunDir,
		APISock: filepath.Join(t.TempDir(), "elsewhere.sock"), BusSock: p.BusSock(),
	}); err != nil {
		t.Fatal(err)
	}
	if r := run(t, "status", "fan"); r.exit != 0 || r.object(t)["instance"] != "fan" {
		t.Fatalf("exit %d, %s", r.exit, r.stdout)
	}
}

// TestPressHolds: the presets, --hold, the instance selectors and the one JSON value.
func TestPressHolds(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int64
	}{
		{[]string{"press", "usr1", "-i", "fan"}, 200},
		{[]string{"press", "usr2", "--long", "-i", "fan"}, 1500},
		{[]string{"press", "usr1", "--hold", "750ms", "--instance", "fan"}, 750},
		{[]string{"press", "usr3", "--hold", "2s", "-i", "fan"}, 2000},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			cliEnv(t)
			fc := &fakeControl{status: readyStatus("fan")}
			liveInstance(t, "fan", fc)
			r := run(t, tc.args...)
			if r.exit != 0 {
				t.Fatalf("exit %d, stdout %s", r.exit, r.stdout)
			}
			fc.mu.Lock()
			got := append([]control.PressRequest(nil), fc.press...)
			fc.mu.Unlock()
			if len(got) != 1 || got[0].HoldMS != tc.want {
				t.Fatalf("hold requests %v, want one of %d ms", got, tc.want)
			}
			var res control.PressResult
			if err := json.Unmarshal([]byte(r.stdout), &res); err != nil || res.Button != tc.args[1] || res.Action != "press" || res.HoldMS != tc.want {
				t.Fatalf("result %s (%v)", r.stdout, err)
			}
		})
	}
}

// An explicit --hold 0s is not silently replaced by a preset: the server rejects it.
func TestPressHoldZeroIsRejected(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	r := run(t, "press", "usr1", "--hold", "0s", "-i", "fan")
	if r.exit != 1 || r.errCode(t) != "invalid_argument" || len(fc.press) != 0 {
		t.Fatalf("exit %d, stdout %s, presses %v, want exit 1 invalid_argument and no press", r.exit, r.stdout, fc.press)
	}
}

func TestPressInstanceFromEnvAndSingleLive(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	if r := run(t, "press", "usr1"); r.exit != 0 {
		t.Fatalf("single live instance: exit %d, %s", r.exit, r.stdout)
	}
	t.Setenv(envInstance, "fan")
	if r := run(t, "press", "usr1", "--long"); r.exit != 0 {
		t.Fatalf("SIL_INSTANCE: exit %d, %s", r.exit, r.stdout)
	}
	if len(fc.press) != 2 || fc.press[0].HoldMS != 200 || fc.press[1].HoldMS != 1500 {
		t.Fatalf("hold requests %v, want 200 then 1500", fc.press)
	}
}

func TestPressDownUp(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	r := run(t, "press", "usr1", "--down", "-i", "fan")
	if r.exit != 0 || r.object(t)["action"] != "down" || r.object(t)["level"] != true {
		t.Fatalf("--down: exit %d, %s", r.exit, r.stdout)
	}
	r = run(t, "press", "usr1", "--up", "-i", "fan")
	if r.exit != 0 || r.object(t)["action"] != "up" || r.object(t)["level"] != false {
		t.Fatalf("--up: exit %d, %s", r.exit, r.stdout)
	}
	if len(fc.press) != 0 || len(fc.edges) != 2 || !fc.edges[0] || fc.edges[1] {
		t.Fatalf("presses %v, edges %v, want no press and edges [true false]", fc.press, fc.edges)
	}
}

func TestPressModesAreExclusive(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	for _, args := range [][]string{
		{"press", "usr1", "--long", "--hold", "1s", "-i", "fan"},
		{"press", "usr1", "--down", "--up", "-i", "fan"},
		{"press", "usr1", "--long", "--down", "-i", "fan"},
		{"press", "usr1", "--hold", "1s", "--up", "-i", "fan"},
	} {
		r := run(t, args...)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Fatalf("sil %v: exit %d, stdout %s, want exit 1 invalid_argument", args, r.exit, r.stdout)
		}
	}
	if len(fc.seen()) != 0 {
		t.Fatalf("a parse error reached the control API: %v", fc.seen())
	}
}

func TestPressErrorsKeepTheirCode(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan"), err: apperr.Failed("button_busy", "held", map[string]any{"button": "usr1"})}
	liveInstance(t, "fan", fc)
	r := run(t, "press", "usr1", "-i", "fan")
	if r.exit != 1 || r.errCode(t) != "button_busy" || r.detail(t)["button"] != "usr1" {
		t.Fatalf("exit %d, stdout %s, want exit 1 button_busy with detail.button usr1", r.exit, r.stdout)
	}
}

// Misuse of `sil set` fails before the control API is asked.
func TestSetMisuse(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	for _, args := range [][]string{
		{"set", "-i", "fan"},
		{"set", "temperature=", "-i", "fan"},
		{"set", "=5", "-i", "fan"},
		{"set", "temperature", "-i", "fan"},
		{"set", "temperature=1", "temperature=2", "-i", "fan"},
		{"set", "temperature=1", "humidity", "-i", "fan"},
	} {
		r := run(t, args...)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Errorf("sil %v: exit %d, stdout %s, want exit 1 invalid_argument", args, r.exit, r.stdout)
		}
	}
	if len(fc.sets) != 0 {
		t.Fatalf("misuse reached the control API: %v", fc.sets)
	}
}

// The values travel as JSON strings exactly as typed, split at the first '='.
func TestSetSendsPairsAsTyped(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	r := run(t, "set", "humidity=40", "temperature=24.50", "-i", "fan")
	if r.exit != 0 {
		t.Fatalf("exit %d, stdout %s", r.exit, r.stdout)
	}
	if len(fc.sets) != 1 {
		t.Fatalf("set requests %v, want one", fc.sets)
	}
	got := map[string]string{}
	for k, raw := range fc.sets[0].Values {
		got[k] = string(raw)
	}
	if fmt.Sprint(got) != `map[humidity:"40" temperature:"24.50"]` {
		t.Fatalf("values %v, want the strings \"40\" and \"24.50\"", got)
	}
	if res := r.object(t); res["applied"] == nil || len(res) != 1 {
		t.Fatalf("result %s, want exactly {applied: ...}", r.stdout)
	}
	// A value with its own '=' is split at the first one and left to the server to judge.
	if r := run(t, "set", "temperature=1=2", "-i", "fan"); r.exit != 0 || string(fc.sets[1].Values["temperature"]) != `"1=2"` {
		t.Fatalf("temperature=1=2: exit %d, values %v", r.exit, fc.sets[1].Values)
	}
}

func TestSetInstanceSelection(t *testing.T) {
	cliEnv(t)
	own := &fakeControl{status: readyStatus("fan")}
	other := &fakeControl{status: readyStatus("other")}
	liveInstance(t, "fan", own)
	liveInstance(t, "other", other)
	if r := run(t, "set", "temperature=20", "-i", "other"); r.exit != 0 {
		t.Fatalf("-i other: exit %d, %s", r.exit, r.stdout)
	}
	if len(other.sets) != 1 || len(own.sets) != 0 {
		t.Fatalf("sets: other %d, fan %d, want 1 and 0", len(other.sets), len(own.sets))
	}
	if r := run(t, "set", "temperature=20"); r.exit != 1 || r.errCode(t) != "instance_ambiguous" {
		t.Fatalf("two live instances without -i: exit %d, %s, want instance_ambiguous", r.exit, r.stdout)
	}
}

// A server-side error (unknown key, range) reaches stdout unchanged with exit 1.
func TestSetServerErrorPassesThrough(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan"), err: apperr.Failed("value_out_of_range", "humidity=101 is outside 0..100", map[string]any{"key": "humidity"})}
	liveInstance(t, "fan", fc)
	r := run(t, "set", "humidity=101", "-i", "fan")
	if r.exit != 1 || r.errCode(t) != "value_out_of_range" || r.detail(t)["key"] != "humidity" {
		t.Fatalf("exit %d, stdout %s, want exit 1 value_out_of_range naming humidity", r.exit, r.stdout)
	}
}

// `sil fans` prints the instance's fan library as one JSON value, in the order the server gave it.
func TestFansPrintsTheLibrary(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan"), fans: control.FansResult{Fans: []control.FanInfo{
		{ID: "arctic-p12-pwm-pst", Name: "Arctic P12 PWM PST", MinRPM: 200, MaxRPM: 1800, BelowMin: "stop"},
		{ID: "noctua-nf-a12x25-pwm", Name: "Noctua NF-A12x25 PWM", MinRPM: 450, MaxRPM: 2000, BelowMin: "hold"},
	}}}
	liveInstance(t, "fan", fc)
	r := run(t, "fans", "-i", "fan")
	if r.exit != 0 {
		t.Fatalf("exit %d, stdout %s", r.exit, r.stdout)
	}
	if got := fc.seen(); len(got) != 1 || got[0] != "fans" {
		t.Fatalf("control calls %v, want one fans call", got)
	}
	res := r.object(t)
	list, _ := res["fans"].([]any)
	if len(res) != 1 || len(list) != 2 {
		t.Fatalf("result %s, want exactly {fans: [two entries]}", r.stdout)
	}
	second, _ := list[1].(map[string]any)
	for k, want := range map[string]any{"id": "noctua-nf-a12x25-pwm", "name": "Noctua NF-A12x25 PWM", "min_rpm": 450.0, "max_rpm": 2000.0, "below_min": "hold"} {
		if second[k] != want {
			t.Errorf("fans[1].%s = %v, want %v", k, second[k], want)
		}
	}
	if len(second) != 9 {
		t.Errorf("fans[1] = %v, want exactly id, name, min_rpm, max_rpm, below_min, schema, provenance, values, sources", second)
	}
}

// summaryFans is a schema 2 and a schema 1 fan built the way the supervisor builds them.
func summaryFans() control.FansResult {
	v2 := model.Params{
		Name: "Two", MinRPM: 300, MaxRPM: 1700, BelowMin: "stop", Schema: 2,
		Provenance: []model.ProvEntry{
			{Path: "stop.duty", Kind: model.KindDatasheet, Source: "page"},
			{Path: "start.duty", Kind: model.KindAssumed},
			{Path: "curve.up", Kind: model.KindAssumed, Source: "page"},
			{Path: "curve.down", Kind: model.KindMeasured},
		},
		Sources: map[string]string{"page": "vendor page"},
	}
	v1 := model.Params{Name: "One", MinRPM: 200, MaxRPM: 1800, BelowMin: "hold", Schema: 1}
	return control.FansResult{Fans: []control.FanInfo{control.NewFanInfo("a-two", v2), control.NewFanInfo("b-one", v1)}}
}

func TestFansSummaryOnStderr(t *testing.T) {
	cliEnv(t)
	want := summaryFans()
	fc := &fakeControl{status: readyStatus("x"), fans: want}
	liveInstance(t, "x", fc)

	r := run(t, "fans", "-i", "x")
	if r.exit != 0 {
		t.Fatalf("exit %d, stdout %s", r.exit, r.stdout)
	}
	var got control.FansResult
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("stdout %s decodes to %+v (%v), want the fake result %+v", r.stdout, got, err, want)
	}
	if len(r.object(t)) != 1 {
		t.Errorf("stdout %s, want one top-level key", r.stdout)
	}
	lines := strings.Split(strings.TrimRight(r.stderr, "\n"), "\n")
	if len(lines) != 2 ||
		lines[0] != "a-two  Two  schema 2  measured 1 · datasheet 1 · assumed 2 · unobservable 0" ||
		lines[1] != "b-one  One  schema 1  no per-value provenance (flat v0.1.0 file)" {
		t.Errorf("stderr %q, want the two summary lines", r.stderr)
	}

	r = run(t, "fans", "--verbose", "-i", "x")
	wantVerbose := "a-two  Two  schema 2  measured 1 · datasheet 1 · assumed 2 · unobservable 0\n" +
		"    stop.duty             datasheet  page vendor page\n" +
		"    start.duty            assumed\n" +
		"    curve.up              assumed  page vendor page\n" +
		"    curve.down            measured\n" +
		"b-one  One  schema 1  no per-value provenance (flat v0.1.0 file)\n"
	if r.stderr != wantVerbose {
		t.Errorf("--verbose stderr:\n%s\nwant:\n%s", r.stderr, wantVerbose)
	}
	if len(r.object(t)) != 1 {
		t.Errorf("--verbose stdout %s, want one top-level key", r.stdout)
	}

	r = run(t, "--quiet", "fans", "--verbose", "-i", "x")
	if r.exit != 0 || r.stderr != "" {
		t.Errorf("--quiet: exit %d stderr %q, want exit 0 and nothing on stderr", r.exit, r.stderr)
	}
	if len(r.object(t)) != 1 {
		t.Errorf("--quiet stdout %s, want one top-level key", r.stdout)
	}
}

// WR-02: fan text with a control character (an escape sequence) is printed quoted, never raw.
func TestFansSummaryQuotesControlCharacters(t *testing.T) {
	cliEnv(t)
	p := model.Params{
		Name: "Evil\x1b[2J", MinRPM: 300, MaxRPM: 1700, BelowMin: "stop", Schema: 2,
		Provenance: []model.ProvEntry{{Path: "stop.duty", Kind: model.KindDatasheet, Source: "page"}},
		Sources:    map[string]string{"page": "\x1b]0;title\x07 vendor"},
	}
	flat := model.Params{Name: "Flat\x1b[31m", MinRPM: 200, MaxRPM: 1800, BelowMin: "hold", Schema: 1}
	fc := &fakeControl{status: readyStatus("x"), fans: control.FansResult{Fans: []control.FanInfo{
		control.NewFanInfo("evil", p), control.NewFanInfo("flat", flat)}}}
	liveInstance(t, "x", fc)

	r := run(t, "fans", "--verbose", "-i", "x")
	if r.exit != 0 {
		t.Fatalf("exit %d, stdout %s", r.exit, r.stdout)
	}
	if strings.ContainsAny(r.stderr, "\x1b\x07") {
		t.Errorf("stderr %q holds a raw control character", r.stderr)
	}
	for _, want := range []string{`"Evil\x1b[2J"`, `"\x1b]0;title\a vendor"`, `"Flat\x1b[31m"`} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr %q does not hold the quoted text %s", r.stderr, want)
		}
	}
}

// Prohibition (MODEL-12): a [sources] entry is plain text. `sil fans` prints a URL as given and
// never fetches or resolves it.
func TestFansNeverDereferencesSources(t *testing.T) {
	cliEnv(t)
	var hits int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
	}))
	defer srv.Close()
	p := model.Params{
		Name: "Linked", Schema: 2, BelowMin: "stop",
		Provenance: []model.ProvEntry{{Path: "stop.duty", Kind: model.KindDatasheet, Source: "page"}},
		Sources:    map[string]string{"page": srv.URL + "/datasheet.pdf"},
	}
	liveInstance(t, "x", &fakeControl{status: readyStatus("x"), fans: control.FansResult{Fans: []control.FanInfo{control.NewFanInfo("linked", p)}}})
	r := run(t, "fans", "--verbose", "-i", "x")
	if !strings.Contains(r.stderr, "datasheet  page "+srv.URL+"/datasheet.pdf") || !strings.Contains(r.stdout, srv.URL+"/datasheet.pdf") {
		t.Errorf("the source text is not printed as plain text\nstdout %s\nstderr %s", r.stdout, r.stderr)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits != 0 {
		t.Errorf("the source URL was requested %d times, want 0", hits)
	}
}

func TestFansInstanceSelection(t *testing.T) {
	cliEnv(t)
	own := &fakeControl{status: readyStatus("fan")}
	other := &fakeControl{status: readyStatus("other")}
	liveInstance(t, "fan", own)
	liveInstance(t, "other", other)
	if r := run(t, "fans", "-i", "other"); r.exit != 0 {
		t.Fatalf("-i other: exit %d, %s", r.exit, r.stdout)
	}
	if got := other.seen(); len(got) != 1 || len(own.seen()) != 0 {
		t.Fatalf("calls: other %v, fan %v, want one on other and none on fan", got, own.seen())
	}
	if r := run(t, "fans"); r.exit != 1 || r.errCode(t) != "instance_ambiguous" {
		t.Fatalf("two live instances without -i: exit %d, %s, want instance_ambiguous", r.exit, r.stdout)
	}
}

// `sil up --fan ID` reaches lifecycle.UpOptions.Fan; without it the field stays empty (the default fan).
func TestUpFanFlagReachesUpOptions(t *testing.T) {
	parse := func(args ...string) UpCmd {
		t.Helper()
		var c CLI
		parser, err := kong.New(&c, kong.Name("sil"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parser.Parse(args); err != nil {
			t.Fatalf("parse %v: %v", args, err)
		}
		return c.Up
	}
	env := &runEnv{quiet: true}
	with := parse("up", "x", "--fan", "noctua-nf-a12x25-pwm")
	if got := with.options(env); got.Fan != "noctua-nf-a12x25-pwm" || got.Name != "x" {
		t.Fatalf("options with --fan = %+v, want Fan noctua-nf-a12x25-pwm", got)
	}
	without := parse("up", "x")
	if got := without.options(env); got.Fan != "" {
		t.Fatalf("options without --fan = %+v, want an empty Fan (the default fan)", got)
	}
}

// --seed reaches UpOptions.Seed as a pointer so that 0 and "not given" differ (D-15).
func TestUpSeedFlagReachesUpOptions(t *testing.T) {
	parse := func(args ...string) UpCmd {
		t.Helper()
		var c CLI
		parser, err := kong.New(&c, kong.Name("sil"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parser.Parse(args); err != nil {
			t.Fatalf("parse %v: %v", args, err)
		}
		return c.Up
	}
	env := &runEnv{quiet: true}
	with := parse("up", "x", "--seed", "42")
	if got := with.options(env); got.Seed == nil || *got.Seed != 42 {
		t.Fatalf("options with --seed 42: Seed = %v, want a pointer to 42", got.Seed)
	}
	without := parse("up", "x")
	if got := without.options(env); got.Seed != nil {
		t.Fatalf("options without --seed: Seed = %v, want nil (the default seed)", *got.Seed)
	}
	zero := parse("up", "x", "--seed", "0")
	if got := zero.options(env); got.Seed == nil || *got.Seed != 0 {
		t.Fatalf("options with --seed 0: Seed = %v, want a pointer to 0", got.Seed)
	}
}

// The up help names --fan and the portN.fan way to change one port later.
func TestUpHelpMentionsFan(t *testing.T) {
	var so, se bytes.Buffer
	_ = Execute([]string{"up", "--help"}, &so, &se)
	if !strings.Contains(se.String(), "--fan") || !strings.Contains(se.String(), "port") {
		t.Fatalf("up --help = %q, want --fan documented", se.String())
	}
}

func TestHistoryCommand(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	r := run(t, "history", "-i", "fan", "--window", "60s")
	if r.exit != 0 {
		t.Fatalf("exit %d, stdout %s", r.exit, r.stdout)
	}
	res := r.object(t)
	if samples, _ := res["samples"].([]any); res["seq"] != float64(4) || len(samples) != 1 {
		t.Fatalf("result %s, want the HistoryResult as one JSON value", r.stdout)
	}
	if len(fc.history) != 1 || fc.history[0].WindowS != 60 {
		t.Fatalf("history requests %v, want one with window_s 60", fc.history)
	}
	// Without --window the client leaves window_s out (HistoryPath) and the server answers its default.
	if r := run(t, "history", "-i", "fan"); r.exit != 0 || len(fc.history) != 2 || fc.history[1].WindowS != 300 {
		t.Fatalf("`sil history` without a window: exit %d, requests %v, want the default window 300", r.exit, fc.history)
	}
}

func TestHistoryWindowErrorsComeFromTheServer(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	r := run(t, "history", "-i", "fan", "--window", "301s")
	if r.exit != 1 || r.errCode(t) != "invalid_argument" || len(fc.history) != 0 {
		t.Fatalf("exit %d, stdout %s, requests %v, want exit 1 invalid_argument before the control is asked", r.exit, r.stdout, fc.history)
	}
}

func TestWatchHelpListsSample(t *testing.T) {
	var cli CLI
	parser, err := kong.New(&cli, kong.Name("sil"), kong.Writers(io.Discard, io.Discard), kong.Exit(func(code int) { panic(exitSignal(code)) }))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range parser.Model.Children {
		if c.Name == "watch" {
			if h := c.Flags; len(h) == 0 {
				t.Fatal("watch has no flags")
			}
			for _, f := range c.Flags {
				if f.Name == "kind" && !strings.Contains(f.Help, "sample") {
					t.Fatalf("watch --kind help %q does not mention the opt-in sample kind", f.Help)
				}
			}
			return
		}
	}
	t.Fatal("no watch command")
}

func TestPressDownMaxHold(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)

	r := run(t, "press", "usr1", "--down", "--max-hold", "10s", "-i", "fan")
	if r.exit != 0 || r.object(t)["action"] != "down" || r.object(t)["max_hold_ms"] != float64(10000) {
		t.Fatalf("--down --max-hold 10s: exit %d, %s, want action down and max_hold_ms 10000", r.exit, r.stdout)
	}
	if r := run(t, "press", "usr1", "--down", "-i", "fan"); r.exit != 0 || strings.Contains(r.stdout, "max_hold_ms") {
		t.Fatalf("--down: exit %d, %s, want no max_hold_ms", r.exit, r.stdout)
	}
	if len(fc.downReqs) != 2 || fc.downReqs[0].MaxHoldMS == nil || *fc.downReqs[0].MaxHoldMS != 10000 || fc.downReqs[1].MaxHoldMS != nil {
		t.Fatalf("down requests %+v, want max_hold_ms 10000 and then none", fc.downReqs)
	}
}

func TestPressMaxHoldNeedsDown(t *testing.T) {
	cliEnv(t)
	fc := &fakeControl{status: readyStatus("fan")}
	liveInstance(t, "fan", fc)
	for _, args := range [][]string{
		{"press", "usr1", "--max-hold", "1s", "-i", "fan"},
		{"press", "usr1", "--up", "--max-hold", "1s", "-i", "fan"},
		{"press", "usr1", "--long", "--max-hold", "1s", "-i", "fan"},
	} {
		r := run(t, args...)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Fatalf("sil %v: exit %d, stdout %s, want exit 1 invalid_argument", args, r.exit, r.stdout)
		}
	}
	if len(fc.seen()) != 0 {
		t.Fatalf("a misuse reached the control API: %v", fc.seen())
	}
	// --max-hold 0s reaches the server and fails there, like --hold 0s.
	r := run(t, "press", "usr1", "--down", "--max-hold", "0s", "-i", "fan")
	if r.exit != 1 || r.errCode(t) != "invalid_argument" || len(fc.downReqs) != 0 {
		t.Fatalf("--max-hold 0s: exit %d, stdout %s, requests %v, want the server's invalid_argument", r.exit, r.stdout, fc.downReqs)
	}
}

func faultFake() *fakeControl {
	return &fakeControl{
		status: readyStatus("fan"),
		faultRes: control.FaultResult{Ports: []control.PortFaults{{
			Port:    1,
			Faults:  []control.Fault{{Kind: "degraded", Params: map[string]float64{"max_rpm": 0.7, "tau": 2}}},
			Changed: []control.FaultChange{{Kind: "degraded", Action: "set"}},
		}}},
		faultsRes: control.FaultsResult{Kinds: control.NewFaultCatalog(), Ports: []control.PortFaultList{{Port: 1, Faults: []control.Fault{}}}},
	}
}

// The parameters travel as JSON strings exactly as typed, split at the first '=', and the server's
// reply is printed as the one JSON value.
func TestFaultCmdSendsParamsAsTyped(t *testing.T) {
	cliEnv(t)
	fc := faultFake()
	liveInstance(t, "fan", fc)
	r := run(t, "fault", "set", "1", "degraded", "max_rpm=0.70", "tau=2", "-i", "fan")
	if r.exit != 0 || len(fc.faultSets) != 1 {
		t.Fatalf("exit %d, stdout %s, requests %+v", r.exit, r.stdout, fc.faultSets)
	}
	got := fc.faultSets[0]
	params := map[string]string{}
	for k, raw := range got.Params {
		params[k] = string(raw)
	}
	if got.Port != 1 || got.Kind != "degraded" || !reflect.DeepEqual(params, map[string]string{"max_rpm": `"0.70"`, "tau": `"2"`}) {
		t.Errorf("request %+v params %v, want port 1 degraded with the strings as typed", got, params)
	}
	res := r.object(t)
	ports, _ := res["ports"].([]any)
	if len(res) != 1 || len(ports) != 1 || ports[0].(map[string]any)["changed"] == nil {
		t.Errorf("result %s, want the server's FaultResult", r.stdout)
	}

	// No params: none are sent, the server takes the defaults. A value with its own '=' is split at the first.
	if r := run(t, "fault", "set", "2", "stuck", "-i", "fan"); r.exit != 0 || fc.faultSets[1].Port != 2 || fc.faultSets[1].Kind != "stuck" || len(fc.faultSets[1].Params) != 0 {
		t.Errorf("fault set 2 stuck: exit %d, request %+v", r.exit, fc.faultSets[1])
	}
	if r := run(t, "fault", "set", "1", "degraded", "tau=1=2", "-i", "fan"); r.exit != 0 || string(fc.faultSets[2].Params["tau"]) != `"1=2"` {
		t.Errorf("tau=1=2: exit %d, request %+v", r.exit, fc.faultSets[2])
	}
}

// Misuse is refused before any request is sent.
func TestFaultCmdMisuse(t *testing.T) {
	cliEnv(t)
	fc := faultFake()
	liveInstance(t, "fan", fc)
	for _, args := range [][]string{
		{"fault", "set", "1", "degraded", "max_rpm"},
		{"fault", "set", "1", "degraded", "=1"},
		{"fault", "set", "1", "degraded", "max_rpm="},
		{"fault", "set", "1", "degraded", "tau=1", "tau=2"},
		{"fault", "set", "1", "degraded", "tau=1", "max_rpm"},
		{"fault", "set", "x", "stuck"},
		{"fault", "set", "1"},
		{"fault", "set"},
		{"fault", "clear", "x"},
		{"fault", "clear", "1.5"},
		{"fault", "clear", "1", "stuck", "extra"},
	} {
		r := run(t, append(args, "-i", "fan")...)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Errorf("sil %v: exit %d, stdout %s, want exit 1 invalid_argument", args, r.exit, r.stdout)
		}
	}
	if len(fc.faultSets) != 0 || len(fc.faultClears) != 0 || len(fc.seen()) != 0 {
		t.Fatalf("misuse reached the control API: sets %+v clears %+v calls %v", fc.faultSets, fc.faultClears, fc.seen())
	}
}

// The clear forms leave out what the command leaves out; port 0 reaches the server, which refuses it.
func TestFaultCmdClearForms(t *testing.T) {
	cliEnv(t)
	fc := faultFake()
	liveInstance(t, "fan", fc)
	for _, c := range []struct {
		args []string
		port *int
		kind string
	}{
		{[]string{"fault", "clear"}, nil, ""},
		{[]string{"fault", "clear", "1"}, ptr(1), ""},
		{[]string{"fault", "clear", "1", "stuck"}, ptr(1), "stuck"},
		{[]string{"fault", "clear", "0"}, ptr(0), ""},
	} {
		n := len(fc.faultClears)
		r := run(t, append(c.args, "-i", "fan")...)
		if r.exit != 0 || len(fc.faultClears) != n+1 {
			t.Errorf("sil %v: exit %d, stdout %s", c.args, r.exit, r.stdout)
			continue
		}
		got := fc.faultClears[n]
		if (got.Port == nil) != (c.port == nil) || (c.port != nil && *got.Port != *c.port) || got.Kind != c.kind {
			t.Errorf("sil %v sent port %v kind %q, want port %v kind %q", c.args, got.Port, got.Kind, c.port, c.kind)
		}
	}
}

func ptr(n int) *int { return &n }

func TestFaultCmdList(t *testing.T) {
	cliEnv(t)
	fc := faultFake()
	liveInstance(t, "fan", fc)
	r := run(t, "fault", "list", "-i", "fan")
	res := r.object(t)
	kinds, _ := res["kinds"].([]any)
	ports, _ := res["ports"].([]any)
	if r.exit != 0 || len(kinds) != len(model.FaultKinds) || len(ports) != 1 || len(res) != 2 {
		t.Fatalf("exit %d, stdout %s, want kinds and ports in one object", r.exit, r.stdout)
	}
	if !reflect.DeepEqual(fc.seen(), []string{"faults"}) {
		t.Errorf("calls %v, want one faults read", fc.seen())
	}
}

// The help goes to stderr and is read from the table: every kind, its group, and every param with its
// default and range.
func TestFaultCmdHelpListsKinds(t *testing.T) {
	cliEnv(t)
	var so, se bytes.Buffer
	if exit := Execute([]string{"fault", "set", "--help"}, &so, &se); exit != 0 || so.Len() != 0 {
		t.Fatalf("exit %d, stdout %q", exit, so.String())
	}
	help := se.String()
	for _, k := range model.FaultKinds {
		if !strings.Contains(help, k.Kind) || !strings.Contains(help, strings.ToUpper(k.Group)) {
			t.Errorf("help does not name kind %s of group %s", k.Kind, k.Group)
		}
		for _, p := range k.Params {
			want := fmt.Sprintf("%s=%g (%g..%g", p.Name, p.Default, p.Min, p.Max)
			if !strings.Contains(help, want) {
				t.Errorf("help does not state %q for %s", want, k.Kind)
			}
		}
	}
	if !strings.Contains(help, "whole number") {
		t.Error("help does not say ppr needs a whole number")
	}
}

// Every event kind the stream knows, fault included, is named in the watch help.
func TestWatchHelpNamesEveryEventKind(t *testing.T) {
	var cli CLI
	parser, err := kong.New(&cli, kong.Name("sil"), kong.Writers(io.Discard, io.Discard), kong.Exit(func(code int) { panic(exitSignal(code)) }))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range parser.Model.Children {
		if c.Name != "watch" {
			continue
		}
		for _, f := range c.Flags {
			if f.Name != "kind" {
				continue
			}
			for _, k := range events.Kinds {
				if !strings.Contains(f.Help, k) {
					t.Errorf("watch --kind help does not name %q", k)
				}
			}
			return
		}
	}
	t.Fatal("no watch --kind flag")
}

// A server error keeps its code, its exit class and its detail on the way to stdout.
func TestFaultCmdServerErrorsPassThrough(t *testing.T) {
	cliEnv(t)
	fc := faultFake()
	liveInstance(t, "fan", fc)
	for _, c := range []struct {
		err  *apperr.Error
		exit int
	}{
		{apperr.Failed("unknown_fault", "no such kind", map[string]any{"kind": "x", "known": []string{"stuck"}}), 1},
		{apperr.Failed("unknown_key", "no such key", map[string]any{"kind": "stuck", "key": "x", "known": []string{}}), 1},
		{apperr.Failed("value_out_of_range", "too big", map[string]any{"kind": "degraded", "key": "tau", "value": 11, "min": 1, "max": 10}), 1},
		{apperr.Infra("engine_failed", "restarting", map[string]any{"restarting": true}), 2},
	} {
		fc.mu.Lock()
		fc.err = c.err
		fc.mu.Unlock()
		for _, args := range [][]string{
			{"fault", "set", "1", "stuck"}, {"fault", "clear", "1"}, {"fault", "list"},
		} {
			r := run(t, append(args, "-i", "fan")...)
			if r.exit != c.exit || r.errCode(t) != c.err.Code {
				t.Errorf("sil %v with %s: exit %d, stdout %s, want exit %d", args, c.err.Code, r.exit, r.stdout, c.exit)
				continue
			}
			for k := range c.err.Detail {
				if _, ok := r.detail(t)[k]; !ok {
					t.Errorf("sil %v with %s: detail %v lost %q", args, c.err.Code, r.detail(t), k)
				}
			}
		}
	}
}
