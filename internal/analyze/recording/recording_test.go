package recording

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// pulsesAt is the cumulative count of a fan2-like fan at full speed: 194 pulses per second (ppr 4).
func pulsesAt(tus int64) int64 { return tus * 194 / 1_000_000 }

// build writes a valid recording of plan at sampleMS with the Writer: per segment a cmd line, then the
// samples on the absolute period grid inside (start, start+dwell], with r on every whole second.
func build(t testing.TB, h Header, plan Plan, sampleMS int) []byte {
	t.Helper()
	h.Plan = plan
	h.SampleMS = sampleMS
	var buf bytes.Buffer
	w, err := NewWriter(&buf, h)
	if err != nil {
		t.Fatal(err)
	}
	period := int64(sampleMS) * 1000
	var start, seq int64
	for i, seg := range plan.Segments {
		if err := w.Cmd(Cmd{Seg: i, T: start, Duty: seg.Duty}); err != nil {
			t.Fatal(err)
		}
		end := start + int64(math.Round(seg.DwellS*1e6))
		for ts := (start/period + 1) * period; ts <= end; ts += period {
			seq++
			s := Sample{Seq: seq, T: ts, N: pulsesAt(ts)}
			if ts%1_000_000 == 0 {
				r := 2910.0
				s.R = &r
			}
			if err := w.Sample(s); err != nil {
				t.Fatal(err)
			}
		}
		start = end
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func baseHeader() Header {
	seed := uint64(21)
	return Header{Tool: "sil test", Board: "fake", Port: 1, Seed: &seed, Date: "synthetic", ESPHome: "none"}
}

func smallPlan() Plan {
	return Plan{Name: "small", Segments: []Segment{
		{Role: RoleRest, Duty: 0, DwellS: 0.5},
		{Role: RoleTop, Duty: 1, DwellS: 0.5},
		{Role: RoleRest, Duty: 0, DwellS: 0.5},
	}}
}

// small is the valid recording every refusal case mutates, as lines (index 0 is line 1): header, cmd 0,
// samples 1..5, cmd 1, samples 6..10, cmd 2, samples 11..15; sample 10 (t 1 s) carries r.
func small(t testing.TB) []string {
	t.Helper()
	b := build(t, baseHeader(), smallPlan(), 100)
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

const (
	hdrL  = 0  // header
	cmd0L = 1  // cmd of segment 0
	s1L   = 2  // first sample (seq 1)
	s5L   = 6  // last sample of segment 0 (seq 5, t 500000)
	cmd1L = 7  // cmd of segment 1 (t 500000)
	s6L   = 8  // first sample of segment 1 (seq 6, t 600000)
	s10L  = 12 // seq 10, t 1000000, carries r
	cmd2L = 13 // cmd of segment 2 (t 1000000)
	s11L  = 14
)

func join(lines []string) string { return strings.Join(lines, "\n") + "\n" }

// set returns a copy of lines with lines[i] replaced.
func set(lines []string, i int, v string) []string {
	out := append([]string(nil), lines...)
	out[i] = v
	return out
}

// sub returns a copy of lines with old replaced by new in lines[i]; it fails the test when old is absent.
func sub(t testing.TB, lines []string, i int, old, new string) []string {
	t.Helper()
	if !strings.Contains(lines[i], old) {
		t.Fatalf("line %d %q does not contain %q", i+1, lines[i], old)
	}
	return set(lines, i, strings.Replace(lines[i], old, new, 1))
}

func TestReadRefuses(t *testing.T) {
	ok := small(t)
	if _, err := Read(strings.NewReader(join(ok)), "ok"); err != nil {
		t.Fatalf("the base recording is refused: %v", err)
	}
	cut := func(lines []string, from, to int) []string {
		return append(append([]string(nil), lines[:from]...), lines[to:]...)
	}
	hdrWith := func(old, new string) func(testing.TB) []string {
		return func(t testing.TB) []string { return sub(t, ok, hdrL, old, new) }
	}
	cases := []struct {
		name  string
		lines func(testing.TB) []string
		raw   *string // when set, the input as is
		line  int
		want  string
	}{
		{name: "empty file", raw: new(string), line: 0, want: "empty"},
		{name: "blank line", lines: func(testing.TB) []string { return set(ok, s1L+1, "") }, line: s1L + 2, want: "blank"},
		{name: "first line is a cmd", lines: func(testing.TB) []string { return ok[cmd0L:] }, line: 1, want: "header"},
		{name: "line 1 is {}", lines: func(testing.TB) []string { return set(ok, hdrL, "{}") }, line: 1, want: `no "k"`},
		{name: "line 1 is null", lines: func(testing.TB) []string { return set(ok, hdrL, "null") }, line: 1, want: `no "k"`},
		{name: "line 1 is {\"rec_schema\":1}", lines: func(testing.TB) []string { return set(ok, hdrL, `{"rec_schema":1}`) }, line: 1, want: `no "k"`},
		{name: "line 1 is {\"k\":null,...}", lines: func(testing.TB) []string { return set(ok, hdrL, `{"k":null,"rec_schema":1}`) }, line: 1, want: `no "k"`},
		{name: "second header", lines: func(testing.TB) []string {
			return append(append([]string{ok[0]}, ok[0]), ok[1:]...)
		}, line: 2, want: "second header"},
		{name: "rec_schema 2", lines: hdrWith(`"rec_schema":1`, `"rec_schema":2`), line: 1, want: "rec_schema 2"},
		{name: "rec_schema 0", lines: hdrWith(`"rec_schema":1`, `"rec_schema":0`), line: 1, want: "rec_schema 0"},
		{name: "unknown line kind", lines: func(t testing.TB) []string { return sub(t, ok, s1L+1, `"k":"s"`, `"k":"zz"`) }, line: s1L + 2, want: "unknown line kind"},
		{name: "invalid JSON", lines: func(testing.TB) []string { return set(ok, s1L+2, `{"k":"s",`) }, line: s1L + 3, want: "JSON"},
		{name: "unknown key", lines: func(t testing.TB) []string { return sub(t, ok, s1L, `"seq":1`, `"seq":1,"extra":3`) }, line: s1L + 1, want: "extra"},
		{name: "duplicate key", lines: func(t testing.TB) []string { return sub(t, ok, s1L, `"seq":1`, `"seq":1,"seq":2`) }, line: s1L + 1, want: "duplicate"},
		{name: "trailing data", lines: func(testing.TB) []string { return set(ok, s1L, ok[s1L]+`{"k":"s"}`) }, line: s1L + 1, want: "JSON"},
		{name: "missing key", lines: func(t testing.TB) []string { return sub(t, ok, s1L, `,"n":19`, ``) }, line: s1L + 1, want: `"n"`},
		{name: "empty tool", lines: hdrWith(`"tool":"sil test"`, `"tool":""`), line: 1, want: "tool"},
		{name: "board with a control character", lines: hdrWith(`"board":"fake"`, `"board":"fa\u0007ke"`), line: 1, want: "board"},
		{name: "date with a newline", lines: hdrWith(`"date":"synthetic"`, `"date":"a\nb"`), line: 1, want: "date"},
		{name: "esphome longer than 64 bytes", lines: hdrWith(`"esphome":"none"`, `"esphome":"`+strings.Repeat("v", 65)+`"`), line: 1, want: "esphome"},
		{name: "empty esphome", lines: hdrWith(`"esphome":"none"`, `"esphome":""`), line: 1, want: "esphome"},
		{name: "port 0", lines: hdrWith(`"port":1`, `"port":0`), line: 1, want: "port"},
		{name: "port 5", lines: hdrWith(`"port":1`, `"port":5`), line: 1, want: "port"},
		{name: "sample_ms 15", lines: hdrWith(`"sample_ms":100`, `"sample_ms":15`), line: 1, want: "sample period 15 ms"},
		{name: "sample_ms 10010", lines: hdrWith(`"sample_ms":100`, `"sample_ms":10010`), line: 1, want: "sample period 10010 ms"},
		{name: "seed 2^53", lines: hdrWith(`"seed":21`, `"seed":9007199254740992`), line: 1, want: "seed"},
		{name: "plan dwell 0.015", lines: hdrWith(`"dwell_s":0.5`, `"dwell_s":0.015`), line: 1, want: "segment 1"},
		{name: "plan dwell shorter than the sample period", lines: hdrWith(`"dwell_s":0.5`, `"dwell_s":0.05`), line: 1, want: "shorter than the sample period"},
		{name: "plan role unknown", lines: hdrWith(`"role":"rest"`, `"role":"nap"`), line: 1, want: "role"},
		{name: "plan duty 2", lines: hdrWith(`"duty":1`, `"duty":2`), line: 1, want: "segment 2"},
		{name: "unknown key in the header plan", lines: hdrWith(`"segments":[`, `"x":1,"segments":[`), line: 1, want: "x"},
		{name: "cmd seg is not the next", lines: func(t testing.TB) []string { return sub(t, ok, cmd1L, `"seg":1`, `"seg":2`) }, line: cmd1L + 1, want: "next segment"},
		{name: "cmd seg negative", lines: func(t testing.TB) []string { return sub(t, ok, cmd0L, `"seg":0`, `"seg":-1`) }, line: cmd0L + 1, want: "next segment"},
		{name: "more cmd lines than the plan has segments", lines: func(t testing.TB) []string {
			return append(append([]string(nil), ok...), `{"k":"cmd","seg":3,"t_us":1500000,"duty":0}`)
		}, line: len(ok) + 1, want: "segments"},
		{name: "cmd duty above 1", lines: func(t testing.TB) []string { return sub(t, ok, cmd1L, `"duty":1`, `"duty":1.5`) }, line: cmd1L + 1, want: "duty"},
		{name: "cmd duty negative", lines: func(t testing.TB) []string { return sub(t, ok, cmd1L, `"duty":1`, `"duty":-0.1`) }, line: cmd1L + 1, want: "duty"},
		{name: "cmd duty differs from the plan", lines: func(t testing.TB) []string { return sub(t, ok, cmd1L, `"duty":1`, `"duty":0.9`) }, line: cmd1L + 1, want: "differs from the plan"},
		{name: "cmd t earlier than the previous line", lines: func(t testing.TB) []string { return sub(t, ok, cmd1L, `"t_us":500000`, `"t_us":400000`) }, line: cmd1L + 1, want: "earlier"},
		{name: "cmd t negative", lines: func(t testing.TB) []string { return sub(t, ok, cmd0L, `"t_us":0`, `"t_us":-5`) }, line: cmd0L + 1, want: "negative"},
		{name: "sample t equal to the previous sample", lines: func(t testing.TB) []string { return sub(t, ok, s1L+1, `"t_us":200000`, `"t_us":100000`) }, line: s1L + 2, want: "does not increase"},
		{name: "sample t earlier than its cmd", lines: func(t testing.TB) []string {
			l := sub(t, ok, cmd1L, `"t_us":500000`, `"t_us":550000`)
			return sub(t, l, s6L, `"t_us":600000`, `"t_us":520000`)
		}, line: s6L + 1, want: "earlier"},
		{name: "seq equal to the previous", lines: func(t testing.TB) []string { return sub(t, ok, s1L+2, `"seq":3`, `"seq":2`) }, line: s1L + 3, want: "seq"},
		{name: "seq negative", lines: func(t testing.TB) []string { return sub(t, ok, s1L, `"seq":1`, `"seq":-1`) }, line: s1L + 1, want: "seq"},
		{name: "n decreases", lines: func(t testing.TB) []string { return sub(t, ok, s6L, `"n":116`, `"n":10`) }, line: s6L + 1, want: "n decreases"},
		{name: "n negative", lines: func(t testing.TB) []string { return sub(t, ok, s1L, `"n":19`, `"n":-1`) }, line: s1L + 1, want: "negative"},
		{name: "r negative", lines: func(t testing.TB) []string { return sub(t, ok, s10L, `"r":2910`, `"r":-1`) }, line: s10L + 1, want: "r "},
		{name: "r above 100000", lines: func(t testing.TB) []string { return sub(t, ok, s10L, `"r":2910`, `"r":100001`) }, line: s10L + 1, want: "r "},
		{name: "sample before the first cmd", lines: func(testing.TB) []string { return cut(ok, cmd0L, cmd0L+1) }, line: 2, want: "before the first cmd"},
		{name: "sample more than 4 h after the first cmd", lines: func(t testing.TB) []string { return sub(t, ok, s5L, `"t_us":500000`, `"t_us":14400000001`) }, line: s5L + 1, want: "4 h"},
		{name: "span without a sample", lines: func(testing.TB) []string { return cut(ok, s6L, s10L+1) }, line: cmd1L + 1, want: "no sample"},
		{name: "truncated after the second segment", lines: func(testing.TB) []string { return ok[:s6L+1] }, line: s6L + 1, want: "truncated"},
		{name: "header only", lines: func(testing.TB) []string { return ok[:1] }, line: 0, want: "no cmd"},
		{name: "header and cmd only", lines: func(testing.TB) []string { return ok[:2] }, line: 0, want: "no sample"},
	}
	if len(cases) < 26 {
		t.Fatalf("%d cases, want at least 26", len(cases))
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var in string
			if c.raw != nil {
				in = *c.raw
			} else {
				in = join(c.lines(t))
			}
			_, err := Read(strings.NewReader(in), "f.ndjson")
			var re *Error
			if !errors.As(err, &re) {
				t.Fatalf("err = %v, want a *Error", err)
			}
			if re.Line != c.line {
				t.Errorf("line = %d, want %d (%v)", re.Line, c.line, err)
			}
			if !strings.Contains(re.Msg, c.want) {
				t.Errorf("msg %q does not contain %q", re.Msg, c.want)
			}
			if c.line > 0 && !strings.HasPrefix(err.Error(), "f.ndjson:"+strconv.Itoa(c.line)+": ") {
				t.Errorf("Error() = %q, want the f.ndjson:%d: prefix", err.Error(), c.line)
			}
		})
	}
}

// TestReadCmdDutyMatchesPlan pins the boundary of the cmd-duty rule: a cmd may differ from the duty of the
// plan segment it names by cmdDutyTol (0.005) and no more. The small plan has duty 0 in segment 0 and 1 in
// segment 1.
func TestReadCmdDutyMatchesPlan(t *testing.T) {
	ok := small(t)
	cases := []struct {
		name    string
		line    int
		old     string
		duty    string
		refused bool
	}{
		{"0.995 against the plan's 1", cmd1L, `"duty":1`, `"duty":0.995`, false},
		{"0.005 against the plan's 0", cmd0L, `"duty":0`, `"duty":0.005`, false},
		{"0.9949 against the plan's 1", cmd1L, `"duty":1`, `"duty":0.9949`, true},
		{"0.0051 against the plan's 0", cmd0L, `"duty":0`, `"duty":0.0051`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Read(strings.NewReader(join(sub(t, ok, c.line, c.old, c.duty))), "f.ndjson")
			if !c.refused {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			var re *Error
			if !errors.As(err, &re) {
				t.Fatalf("err = %v, want a *Error", err)
			}
			seg := "1" // the 1-based segment the plan numbers it by: cmd0L is segment 1, cmd1L segment 2
			if c.line == cmd1L {
				seg = "2"
			}
			if re.Line != c.line+1 || !strings.Contains(re.Msg, "differs from the plan") ||
				!strings.Contains(re.Msg, "segment "+seg) {
				t.Errorf("error = %+v, want line %d and a message naming the duties and segment %s", re, c.line+1, seg)
			}
		})
	}
}

// TestSpansPlanDuty pins G-WR-03 (D-12): a recording whose cmd duties are what an 11-bit PWM applied gives
// spans whose Duty is the plan duty (names, roles and the from-rest test read it) and whose CmdDuty is the
// cmd line's duty, and the replay script keeps the cmd duty, so the model sees what was applied.
func TestSpansPlanDuty(t *testing.T) {
	plan := Plan{Name: "q", Segments: []Segment{
		{Role: RoleRest, Duty: 0, DwellS: 0.5},
		{Role: RoleStep, Duty: 0.35, DwellS: 0.5},
		{Role: RoleStep, Duty: 0.5, DwellS: 0.5},
	}}
	applied := []float64{0, 716.0 / 2047, 1024.0 / 2047}
	lines := strings.Split(strings.TrimSuffix(string(build(t, baseHeader(), plan, 100)), "\n"), "\n")
	for i, cmdLine := range []int{cmd0L, cmd1L, cmd2L} {
		old := `"duty":` + strconv.FormatFloat(plan.Segments[i].Duty, 'g', -1, 64)
		lines = sub(t, lines, cmdLine, old, `"duty":`+strconv.FormatFloat(applied[i], 'g', -1, 64))
	}
	rec, err := Read(strings.NewReader(join(lines)), "q.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	spans := rec.Spans()
	if len(spans) != 3 {
		t.Fatalf("%d spans", len(spans))
	}
	for i, sp := range spans {
		if sp.Duty != plan.Segments[i].Duty || sp.CmdDuty != applied[i] || sp.Role != plan.Segments[i].Role {
			t.Errorf("span %d = duty %v cmd duty %v role %s, want plan duty %v and cmd duty %v",
				i, sp.Duty, sp.CmdDuty, sp.Role, plan.Segments[i].Duty, applied[i])
		}
	}
	for i, c := range rec.Script() {
		if c.Duty != applied[i] {
			t.Errorf("script command %d duty = %v, want the applied %v", i, c.Duty, applied[i])
		}
	}
}

// TestReadFileKindlessHeader checks the file path of the reader: a first line without a kind is a *Error
// carrying the file's path and line 1, not a panic.
func TestReadFileKindlessHeader(t *testing.T) {
	ok := small(t)
	path := filepath.Join(t.TempDir(), "nok.ndjson")
	if err := os.WriteFile(path, []byte(join(set(ok, hdrL, "{}"))), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := ReadFile(path)
	var re *Error
	if !errors.As(err, &re) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if re.File != path || re.Line != 1 || !strings.Contains(re.Msg, `no "k"`) {
		t.Errorf("error = %+v, want file %s line 1 and no \"k\"", re, path)
	}
}

func TestReadGaps(t *testing.T) {
	ok := small(t)
	t.Run("an unbroken recording has no gap", func(t *testing.T) {
		rec, err := Read(strings.NewReader(join(ok)), "f")
		if err != nil || rec.Gaps != 0 {
			t.Fatalf("gaps = %v, err = %v", rec, err)
		}
	})
	t.Run("seq 1 2 4 7 counts 3 missing", func(t *testing.T) {
		h := baseHeader()
		h.SampleMS = 100
		h.Plan = Plan{Name: "gap", Segments: []Segment{{Role: RoleRest, DwellS: 0.4}}}
		var buf bytes.Buffer
		w, err := NewWriter(&buf, h)
		if err != nil {
			t.Fatal(err)
		}
		_ = w.Cmd(Cmd{Seg: 0, T: 0, Duty: 0})
		for i, seq := range []int64{1, 2, 4, 7} {
			_ = w.Sample(Sample{Seq: seq, T: int64(i+1) * 100000, N: int64(i)})
		}
		_ = w.Flush()
		rec, err := Read(&buf, "f")
		if err != nil {
			t.Fatal(err)
		}
		if rec.Gaps != 3 || len(rec.Samples) != 4 {
			t.Errorf("Gaps = %d with %d samples, want 3 and 4", rec.Gaps, len(rec.Samples))
		}
	})
}

func TestWriteReadRoundTrip(t *testing.T) {
	h := baseHeader()
	h.Plan = smallPlan()
	h.SampleMS = 100
	b := build(t, baseHeader(), smallPlan(), 100)
	rec, err := Read(bytes.NewReader(b), "f")
	if err != nil {
		t.Fatal(err)
	}
	h.K, h.RecSchema = "hdr", Schema
	if !reflect.DeepEqual(rec.Header, h) {
		t.Errorf("header = %+v, want %+v", rec.Header, h)
	}
	if len(rec.Cmds) != 3 || len(rec.Samples) != 15 {
		t.Fatalf("%d cmds %d samples, want 3 and 15", len(rec.Cmds), len(rec.Samples))
	}
	for i, c := range rec.Cmds {
		want := Cmd{K: "cmd", Seg: i, T: int64(i) * 500000, Duty: h.Plan.Segments[i].Duty}
		if c != want {
			t.Errorf("cmd %d = %+v, want %+v", i, c, want)
		}
	}
	var withR int
	for i, s := range rec.Samples {
		if s.K != "s" || s.Seq != int64(i+1) || s.T != int64(i+1)*100000 || s.N != pulsesAt(s.T) {
			t.Errorf("sample %d = %+v", i, s)
		}
		if s.R != nil {
			withR++
			if *s.R != 2910 || s.T != 1_000_000 {
				t.Errorf("sample %d r = %v at %d", i, *s.R, s.T)
			}
		}
	}
	if withR != 1 {
		t.Errorf("%d samples carry r, want 1", withR)
	}
}

func TestReadSHA256(t *testing.T) {
	b := build(t, baseHeader(), smallPlan(), 100)
	rec, err := Read(bytes.NewReader(b), "f")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if rec.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("SHA256 = %s, want %s", rec.SHA256, hex.EncodeToString(sum[:]))
	}
	path := filepath.Join(t.TempDir(), "r.ndjson")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	rec2, err := ReadFile(path)
	if err != nil || rec2.SHA256 != rec.SHA256 || rec2.File != path {
		t.Errorf("ReadFile = %v, %v", rec2, err)
	}
}

func TestValidatePlan(t *testing.T) {
	// the other two segments hold 10 s, as long as the longest sample period, so only the third one is tested
	seg := func(d float64) Plan {
		return Plan{Name: "p", Segments: []Segment{{Role: RoleRest, Duty: 0, DwellS: 10}, {Role: RoleStep, Duty: 0.5, DwellS: 10}, {Role: RoleRest, Duty: 0, DwellS: d}}}
	}
	t.Run("sample period boundaries", func(t *testing.T) {
		for ms, ok := range map[int]bool{
			-10: false, 0: false, 5: false, 9: false, 10: true, 11: false, 15: false, 20: true, 100: true,
			9990: true, 10000: true, 10010: false, 10020: false,
		} {
			err := ValidateSamplePeriod(ms)
			if (err == nil) != ok {
				t.Errorf("ValidateSamplePeriod(%d) = %v, want ok=%v", ms, err, ok)
			}
			if err != nil && !strings.Contains(err.Error(), "multiple of 10 ms") {
				t.Errorf("ValidateSamplePeriod(%d) message %q", ms, err)
			}
		}
	})
	t.Run("dwell boundaries", func(t *testing.T) {
		for _, c := range []struct {
			dwell float64
			ms    int
			ok    bool
		}{
			{0.005, 10, false}, {0.01, 10, true}, {0.015, 10, false}, {0.02, 10, true},
			{6.0, 100, true}, {6.005, 100, false}, {6.01, 100, true},
			{0.09, 100, false}, {0.10, 100, true}, {0.11, 100, true},
			{10, 10000, true}, {9.99, 10000, false}, {10.01, 10000, true},
			{600, 100, true}, {600.01, 100, false}, {0, 100, false}, {-1, 100, false},
			{math.NaN(), 100, false}, {math.Inf(1), 100, false},
		} {
			err := ValidatePlan(seg(c.dwell), c.ms)
			if (err == nil) != c.ok {
				t.Errorf("dwell %v at %d ms: err = %v, want ok=%v", c.dwell, c.ms, err, c.ok)
				continue
			}
			var pe *PlanRuleError
			if err != nil && (!errors.As(err, &pe) || pe.Segment != 3) {
				t.Errorf("dwell %v at %d ms: err = %#v, want a PlanRuleError of segment 3", c.dwell, c.ms, err)
			}
		}
	})
	t.Run("period 0 skips the period rules", func(t *testing.T) {
		if err := ValidatePlan(seg(0.015), 0); err == nil {
			t.Error("a dwell that is not a tick multiple is accepted at period 0")
		}
		if err := ValidatePlan(seg(0.01), 0); err != nil {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a bad period is a whole-plan error", func(t *testing.T) {
		err := ValidatePlan(seg(1), 15)
		var pe *PlanRuleError
		if !errors.As(err, &pe) || pe.Segment != 0 {
			t.Errorf("err = %#v", err)
		}
	})
	t.Run("rules", func(t *testing.T) {
		long := strings.Repeat("n", 65)
		mut := func(f func(*Plan)) Plan { p := seg(1); f(&p); return p }
		for _, c := range []struct {
			name string
			p    Plan
			seg  int
			want string
		}{
			{"empty name", mut(func(p *Plan) { p.Name = "" }), 0, "name"},
			{"long name", mut(func(p *Plan) { p.Name = long }), 0, "name"},
			{"control in name", mut(func(p *Plan) { p.Name = "a\tb" }), 0, "name"},
			{"no segments", Plan{Name: "p"}, 0, "no segments"},
			{"unknown role", mut(func(p *Plan) { p.Segments[1].Role = "nap" }), 2, "role"},
			{"duty above 1", mut(func(p *Plan) { p.Segments[1].Duty = 1.01 }), 2, "duty"},
			{"duty negative", mut(func(p *Plan) { p.Segments[0].Duty = -0.01 }), 1, "duty"},
			{"duty nan", mut(func(p *Plan) { p.Segments[0].Duty = math.NaN() }), 1, "duty"},
			{"dwell above 600", mut(func(p *Plan) { p.Segments[0].DwellS = 600.01 }), 1, "600"},
			{"group with a capital", mut(func(p *Plan) { p.Segments[0].Group = "Pass1" }), 1, "group"},
			{"group longer than 32", mut(func(p *Plan) { p.Segments[0].Group = strings.Repeat("a", 33) }), 1, "group"},
		} {
			err := ValidatePlan(c.p, 100)
			var pe *PlanRuleError
			if !errors.As(err, &pe) {
				t.Errorf("%s: err = %v, want a PlanRuleError", c.name, err)
				continue
			}
			if pe.Segment != c.seg || !strings.Contains(pe.Msg, c.want) {
				t.Errorf("%s: segment %d msg %q, want segment %d containing %q", c.name, pe.Segment, pe.Msg, c.seg, c.want)
			}
		}
		if err := ValidatePlan(mut(func(p *Plan) { p.Segments[0].Group = "pass_1" }), 100); err != nil {
			t.Errorf("group pass_1: %v", err)
		}
	})
	t.Run("segment and duration caps", func(t *testing.T) {
		n := func(k int) Plan {
			p := Plan{Name: "p"}
			for range k {
				p.Segments = append(p.Segments, Segment{Role: RoleRest, DwellS: 1})
			}
			return p
		}
		if err := ValidatePlan(n(2000), 100); err != nil {
			t.Errorf("2000 segments: %v", err)
		}
		if err := ValidatePlan(n(2001), 100); err == nil || !strings.Contains(err.Error(), "2000") {
			t.Errorf("2001 segments: %v", err)
		}
		long := func(last float64) Plan {
			p := Plan{Name: "p"}
			for range 11 {
				p.Segments = append(p.Segments, Segment{Role: RoleRest, DwellS: 600})
			}
			p.Segments = append(p.Segments, Segment{Role: RoleRest, DwellS: 590}, Segment{Role: RoleRest, DwellS: last})
			return p
		}
		if err := ValidatePlan(long(10), 10000); err != nil {
			t.Errorf("exactly 2 h: %v", err)
		}
		if err := ValidatePlan(long(10.01), 10000); err == nil || !strings.Contains(err.Error(), "2 h") {
			t.Errorf("2 h + 0.01 s: %v", err)
		}
	})
}

// genBig returns the bytes of a recording of 12 segments of 600 s at sample_ms 10 with total samples sample
// lines (the samples go on past the plan's end when total is more than 720,000), the byte offset where the
// 720,000th and the total-th sample line end, and the offset of the header line's end.
func genBig(total int) (data []byte, end720k, hdrEnd int) {
	plan := Plan{Name: "longest"}
	for range 12 {
		plan.Segments = append(plan.Segments, Segment{Role: RoleRest, Duty: 0, DwellS: 600})
	}
	var hb bytes.Buffer
	w, _ := NewWriter(&hb, Header{Tool: "sil test", Board: "fake", Port: 1, SampleMS: 10, Date: "synthetic", ESPHome: "none", Plan: plan})
	_ = w.Flush()
	data = make([]byte, 0, 50<<20)
	data = append(data, hb.Bytes()...)
	hdrEnd = len(data)
	cmd := 0
	for i := 1; i <= total; i++ {
		if (i-1)%60000 == 0 && cmd < 12 {
			data = append(data, `{"k":"cmd","seg":`...)
			data = strconv.AppendInt(data, int64(cmd), 10)
			data = append(data, `,"t_us":`...)
			data = strconv.AppendInt(data, int64(cmd)*600_000_000, 10)
			data = append(data, `,"duty":0}`+"\n"...)
			cmd++
		}
		ts := int64(i) * 10_000
		data = append(data, `{"k":"s","seq":`...)
		data = strconv.AppendInt(data, int64(i), 10)
		data = append(data, `,"t_us":`...)
		data = strconv.AppendInt(data, ts, 10)
		data = append(data, `,"n":`...)
		data = strconv.AppendInt(data, pulsesAt(ts), 10)
		if ts%1_000_000 == 0 {
			data = append(data, `,"r":2910`...)
		}
		data = append(data, "}\n"...)
		if i == 720_000 {
			end720k = len(data)
		}
	}
	return data, end720k, hdrEnd
}

func gz(t testing.TB, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestReadGzip pins transparent gzip reading: a recording and its gzip copy read to the same Recording, the
// sha256 included (it is over the decompressed bytes), from Read and from a .ndjson.gz file; the caps apply
// to the decompressed stream; a corrupt gzip stream is an *Error.
func TestReadGzip(t *testing.T) {
	b := build(t, baseHeader(), smallPlan(), 100)
	plain, err := Read(bytes.NewReader(b), "f")
	if err != nil {
		t.Fatal(err)
	}
	z, err := Read(bytes.NewReader(gz(t, b)), "f")
	if err != nil {
		t.Fatalf("gzip copy: %v", err)
	}
	if !reflect.DeepEqual(plain, z) {
		t.Errorf("the gzip copy reads differently:\nplain %+v\n   gz %+v", plain, z)
	}
	path := filepath.Join(t.TempDir(), "r.ndjson.gz")
	if err := os.WriteFile(path, gz(t, b), 0o644); err != nil {
		t.Fatal(err)
	}
	zf, err := ReadFile(path)
	if err != nil || zf.SHA256 != plain.SHA256 || !reflect.DeepEqual(zf.Samples, plain.Samples) {
		t.Errorf("ReadFile of r.ndjson.gz = %v, %v", zf, err)
	}

	hdr := string(b[:bytes.IndexByte(b, '\n')+1])
	var re *Error
	_, err = Read(bytes.NewReader(gz(t, []byte(hdr+strings.Repeat("x", 1<<20+1)+"\n"))), "f")
	if !errors.As(err, &re) || re.Line != 2 || !strings.Contains(re.Msg, "longer than 1 MiB") {
		t.Errorf("gzip of a 1 MiB + 1 line: err = %v", err)
	}
	big := hdr + strings.Repeat("x\n", (64<<20+2-len(hdr))/2)
	_, err = Read(bytes.NewReader(gz(t, []byte(big))), "f")
	if !errors.As(err, &re) || re.Line != 0 || !strings.Contains(re.Msg, "larger than 64 MiB") {
		t.Errorf("gzip of a 64 MiB + 1 stream: err = %v", err)
	}
	trunc := gz(t, b)
	_, err = Read(bytes.NewReader(trunc[:len(trunc)/2]), "f")
	if !errors.As(err, &re) || !strings.Contains(re.Msg, "gzip") {
		t.Errorf("truncated gzip: err = %v", err)
	}
}

func TestReadCaps(t *testing.T) {
	hdr := string(build(t, baseHeader(), smallPlan(), 100))
	hdr = hdr[:strings.Index(hdr, "\n")+1]

	t.Run("line cap", func(t *testing.T) {
		// at the limit the line cap does not bind: the line is refused as not JSON
		_, err := Read(strings.NewReader(hdr+strings.Repeat("x", 1<<20)+"\n"), "f")
		var re *Error
		if !errors.As(err, &re) || re.Line != 2 || strings.Contains(re.Msg, "1 MiB") {
			t.Errorf("1 MiB line: err = %v", err)
		}
		_, err = Read(strings.NewReader(hdr+strings.Repeat("x", 1<<20+1)+"\n"), "f")
		if !errors.As(err, &re) || re.Line != 2 || !strings.Contains(re.Msg, "longer than 1 MiB") {
			t.Errorf("1 MiB + 1 line: err = %v", err)
		}
		// the same without the closing newline
		_, err = Read(strings.NewReader(hdr+strings.Repeat("x", 1<<20+1)), "f")
		if !errors.As(err, &re) || re.Line != 2 || !strings.Contains(re.Msg, "longer than 1 MiB") {
			t.Errorf("1 MiB + 1 line, no newline: err = %v", err)
		}
	})

	t.Run("file cap", func(t *testing.T) {
		fill := func(total int) string {
			rest := total - len(hdr)
			return hdr + strings.Repeat("x\n", rest/2) + strings.Repeat("x", rest%2)
		}
		in := fill(64 << 20)
		if len(in) != 64<<20 {
			t.Fatalf("built %d bytes", len(in))
		}
		_, err := Read(strings.NewReader(in), "f")
		var re *Error
		if !errors.As(err, &re) || re.Line != 2 || strings.Contains(re.Msg, "64 MiB") {
			t.Errorf("64 MiB input: err = %v", err)
		}
		_, err = Read(strings.NewReader(fill(64<<20+1)), "f")
		if !errors.As(err, &re) || re.Line != 0 || !strings.Contains(re.Msg, "larger than 64 MiB") {
			t.Errorf("64 MiB + 1 input: err = %v", err)
		}
		// ReadFile refuses from the size alone
		path := filepath.Join(t.TempDir(), "big.ndjson")
		if err := os.WriteFile(path, []byte(hdr), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, 64<<20+1); err != nil {
			t.Fatal(err)
		}
		_, err = ReadFile(path)
		if !errors.As(err, &re) || re.Line != 0 || re.File != path || !strings.Contains(re.Msg, "larger than 64 MiB") {
			t.Errorf("ReadFile of a 64 MiB + 1 file: err = %v", err)
		}
	})

	t.Run("sample cap and the longest valid plan", func(t *testing.T) {
		data, end720k, hdrEnd := genBig(800_001)
		// the byte offset of the end of the 800,000th sample line is the start of the last line
		end800k := bytes.LastIndexByte(data[:len(data)-1], '\n') + 1
		// the header and 12 cmd lines are at most 1 MiB + 12 * 60 bytes; the longest plan's recording
		// (720,000 samples) is what the file cap has to hold.
		t.Logf("longest valid plan: %d samples, %d bytes (%.1f MiB), header line %d bytes", 720_000, end720k, float64(end720k)/(1<<20), hdrEnd)
		if end720k > 48<<20 {
			t.Errorf("the longest valid plan's recording is %d bytes, want at most 48 MiB", end720k)
		}
		rec, err := Read(bytes.NewReader(data[:end800k]), "f")
		if err != nil {
			t.Fatalf("800,000 samples: %v", err)
		}
		if len(rec.Samples) != 800_000 || len(rec.Cmds) != 12 {
			t.Errorf("%d samples, %d cmds", len(rec.Samples), len(rec.Cmds))
		}
		_, err = Read(bytes.NewReader(data), "f")
		var re *Error
		if !errors.As(err, &re) || re.Line != 1+12+800_001 || !strings.Contains(re.Msg, "800000") {
			t.Errorf("800,001 samples: err = %v, want the sample cap at line %d", err, 1+12+800_001)
		}
		if len(data) > 64<<20 {
			t.Errorf("800,001 samples are %d bytes: the file cap would bind first", len(data))
		}
	})

	t.Run("segment cap", func(t *testing.T) {
		plan := func(k int) Plan {
			p := Plan{Name: "many"}
			for range k {
				p.Segments = append(p.Segments, Segment{Role: RoleRest, DwellS: 1})
			}
			return p
		}
		if _, err := Read(bytes.NewReader(build(t, baseHeader(), plan(2000), 100)), "f"); err != nil {
			t.Errorf("2000 segments: %v", err)
		}
		_, err := Read(bytes.NewReader(build(t, baseHeader(), plan(2001), 100)), "f")
		var re *Error
		if !errors.As(err, &re) || re.Line != 1 || !strings.Contains(re.Msg, "2000") {
			t.Errorf("2001 segments: err = %v", err)
		}
	})

	t.Run("plan duration cap", func(t *testing.T) {
		plan := func(last float64) Plan {
			p := Plan{Name: "long"}
			for range 11 {
				p.Segments = append(p.Segments, Segment{Role: RoleRest, DwellS: 600})
			}
			p.Segments = append(p.Segments, Segment{Role: RoleRest, DwellS: 590}, Segment{Role: RoleRest, DwellS: last})
			return p
		}
		if _, err := Read(bytes.NewReader(build(t, baseHeader(), plan(10), 10000)), "f"); err != nil {
			t.Errorf("exactly 2 h: %v", err)
		}
		_, err := Read(bytes.NewReader(build(t, baseHeader(), plan(10.01), 10000)), "f")
		var re *Error
		if !errors.As(err, &re) || re.Line != 1 || !strings.Contains(re.Msg, "2 h") {
			t.Errorf("2 h + 0.01 s: err = %v", err)
		}
	})
}
