package meterline

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// vectorRow is one non-comment row of analyze/firmware/vectors/meter_lines.tsv.
type vectorRow struct {
	name, kind, line, expect string
}

// repoRoot walks up from the test's working directory to the directory with go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}

// unescapePct turns %HH into the byte; a % without two hex digits is a bug in the vector file.
func unescapePct(t *testing.T, s string) string {
	t.Helper()
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			sb.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			t.Fatalf("bad %%-escape at %d in vector line %q", i, s)
		}
		b, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			t.Fatalf("bad %%-escape at %d in vector line %q", i, s)
		}
		sb.WriteByte(byte(b))
		i += 2
	}
	return sb.String()
}

func loadVectors(t *testing.T) []vectorRow {
	t.Helper()
	path := filepath.Join(repoRoot(t), "analyze", "firmware", "vectors", "meter_lines.tsv")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []vectorRow
	seen := map[string]bool{}
	for n, ln := range strings.Split(string(raw), "\n") {
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		cols := strings.Split(ln, "\t")
		if len(cols) != 4 {
			t.Fatalf("%s:%d: want 4 tab-separated columns, got %d", path, n+1, len(cols))
		}
		r := vectorRow{cols[0], cols[1], unescapePct(t, cols[2]), cols[3]}
		if seen[r.name] {
			t.Fatalf("%s:%d: duplicate row name %q", path, n+1, r.name)
		}
		seen[r.name] = true
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		t.Fatal("no vector rows")
	}
	return rows
}

type tupleField struct {
	key, typ, val string
}

func parseTuple(t *testing.T, tuple string) []tupleField {
	t.Helper()
	var out []tupleField
	for _, part := range strings.Split(tuple, ";") {
		eq := strings.IndexByte(part, '=')
		if eq <= 0 || len(part) < eq+3 || part[eq+2] != ':' {
			t.Fatalf("bad tuple field %q in %q", part, tuple)
		}
		out = append(out, tupleField{part[:eq], part[eq+1 : eq+2], part[eq+3:]})
	}
	return out
}

// tupleInt returns the int value of field i, requiring its key and an i: type.
func tupleInt(t *testing.T, tf []tupleField, i int, key string) int64 {
	t.Helper()
	if i >= len(tf) || tf[i].key != key || tf[i].typ != "i" {
		t.Fatalf("tuple field %d: want %s=i:..., have %v", i, key, tf)
	}
	v, err := strconv.ParseInt(tf[i].val, 10, 64)
	if err != nil {
		t.Fatalf("tuple field %s: %v", key, err)
	}
	return v
}

// tupleStr returns the string value of field i, requiring its key and an s: type.
func tupleStr(t *testing.T, tf []tupleField, i int, key string) string {
	t.Helper()
	if i >= len(tf) || tf[i].key != key || tf[i].typ != "s" {
		t.Fatalf("tuple field %d: want %s=s:..., have %v", i, key, tf)
	}
	return tf[i].val
}

func tupleFloat(t *testing.T, tf []tupleField, i int, key string) float64 {
	t.Helper()
	if i >= len(tf) || tf[i].key != key || tf[i].typ != "f" {
		t.Fatalf("tuple field %d: want %s=f:..., have %v", i, key, tf)
	}
	v, err := strconv.ParseFloat(tf[i].val, 64)
	if err != nil {
		t.Fatalf("tuple field %s: %v", key, err)
	}
	return v
}

// eventFromTuple builds the Event a tuple describes, by kind, requiring the keys in line order.
func eventFromTuple(t *testing.T, tf []tupleField) Event {
	t.Helper()
	ev := Event{Kind: tupleStr(t, tf, 0, "kind")}
	n := func(i int, key string) int64 { return tupleInt(t, tf, i, key) }
	switch ev.Kind {
	case "go":
		ev.Seg, ev.T, ev.Port = int(n(1, "seg")), n(2, "t"), int(n(3, "port"))
		ev.K, ev.Max = uint32(n(4, "k")), uint32(n(5, "max"))
	case "end":
		ev.Seg, ev.T = int(n(1, "seg")), n(2, "t")
	case "fs":
		ev.Reason, ev.T = tupleStr(t, tf, 1, "reason"), n(2, "t")
	case "cfg":
		ev.SampleMS, ev.Batch, ev.T = int(n(1, "sample_ms")), int(n(2, "batch")), n(3, "t")
	case "err":
		ev.Code, ev.T = tupleStr(t, tf, 1, "code"), n(2, "t")
	case "ledc":
		ev.Port, ev.DutyReg, ev.FreqHz, ev.T = int(n(1, "port")), uint32(n(2, "duty_reg")), uint32(n(3, "freq_hz")), n(4, "t")
	default:
		t.Fatalf("tuple names unknown event kind %q", ev.Kind)
	}
	return ev
}

func infoFromTuple(t *testing.T, tf []tupleField) Info {
	t.Helper()
	return Info{
		Proto:    int(tupleInt(t, tf, 0, "proto")),
		FW:       tupleStr(t, tf, 1, "fw"),
		SampleMS: int(tupleInt(t, tf, 2, "sample_ms")),
		Batch:    int(tupleInt(t, tf, 3, "batch")),
		Ports:    int(tupleInt(t, tf, 4, "ports")),
		MaxDuty:  uint32(tupleInt(t, tf, 5, "max_duty")),
		FSReason: tupleStr(t, tf, 6, "fs_reason"),
		FST:      tupleInt(t, tf, 7, "fs_t"),
		Drops:    uint32(tupleInt(t, tf, 8, "drops")),
	}
}

// formatCommand is the command a host line spells, when it is the one the Format* function would write
// from the same numbers; ok is false when the line is not a command the formatter reproduces.
func formatterReproduces(line string) bool {
	f := strings.Split(line, ",")
	atoi := func(s string) (int, bool) {
		v, err := strconv.Atoi(s)
		return v, err == nil
	}
	switch f[0] {
	case "X":
		return line == FormatX()
	case "I":
		return line == FormatI()
	case "Q":
		if len(f) != 5 {
			return false
		}
		seg, ok1 := atoi(f[1])
		port, ok2 := atoi(f[2])
		duty, err := strconv.ParseFloat(f[3], 64)
		dwell, ok3 := atoi(f[4])
		if !ok1 || !ok2 || !ok3 || err != nil {
			return false
		}
		got, err := FormatQ(seg, port, duty, dwell)
		return err == nil && got == line
	case "C":
		if len(f) != 3 {
			return false
		}
		ms, ok1 := atoi(f[1])
		batch, ok2 := atoi(f[2])
		if !ok1 || !ok2 {
			return false
		}
		got, err := FormatC(ms, batch)
		return err == nil && got == line
	case "D":
		if len(f) != 2 {
			return false
		}
		port, ok := atoi(f[1])
		if !ok {
			return false
		}
		got, err := FormatD(port)
		return err == nil && got == line
	}
	return false
}

func TestMeterLineVectors(t *testing.T) {
	counts := map[string]int{}
	for _, r := range loadVectors(t) {
		counts[r.kind]++
		t.Run(r.name, func(t *testing.T) {
			switch r.kind {
			case "sample":
				tf := parseTuple(t, r.expect)
				recs, err := ParseSamples(r.line)
				if err != nil {
					t.Fatalf("ParseSamples(%q): %v", r.line, err)
				}
				if len(tf) != 8*len(recs) {
					t.Fatalf("tuple has %d fields for %d records", len(tf), len(recs))
				}
				for i, rec := range recs {
					b := 8 * i
					want := Record{
						Seq: uint32(tupleInt(t, tf, b, "seq")),
						T:   tupleInt(t, tf, b+1, "t"),
						Seg: int(tupleInt(t, tf, b+2, "seg")),
						K:   uint32(tupleInt(t, tf, b+3, "k")),
						N: [4]int64{tupleInt(t, tf, b+4, "n1"), tupleInt(t, tf, b+5, "n2"),
							tupleInt(t, tf, b+6, "n3"), tupleInt(t, tf, b+7, "n4")},
					}
					if rec != want {
						t.Fatalf("record %d = %+v, want %+v", i, rec, want)
					}
				}
				if got := FormatSamples(recs); got != r.line {
					t.Fatalf("FormatSamples = %q, want %q", got, r.line)
				}
			case "event":
				tf := parseTuple(t, r.expect)
				ev, err := ParseEvent(r.line)
				if err != nil {
					t.Fatalf("ParseEvent(%q): %v", r.line, err)
				}
				if want := eventFromTuple(t, tf); ev != want {
					t.Fatalf("event = %+v, want %+v", ev, want)
				}
				if got := FormatEvent(ev); got != r.line {
					t.Fatalf("FormatEvent = %q, want %q", got, r.line)
				}
			case "info":
				tf := parseTuple(t, r.expect)
				in, err := ParseInfo(r.line)
				if err != nil {
					t.Fatalf("ParseInfo(%q): %v", r.line, err)
				}
				if want := infoFromTuple(t, tf); in != want {
					t.Fatalf("info = %+v, want %+v", in, want)
				}
				if got := FormatInfo(in); got != r.line {
					t.Fatalf("FormatInfo = %q, want %q", got, r.line)
				}
			case "cmd_ok":
				tf := parseTuple(t, r.expect)
				var got string
				var err error
				switch cmd := tupleStr(t, tf, 0, "cmd"); cmd {
				case "Q":
					got, err = FormatQ(int(tupleInt(t, tf, 1, "seg")), int(tupleInt(t, tf, 2, "port")),
						tupleFloat(t, tf, 3, "duty"), int(tupleInt(t, tf, 4, "dwell_ms")))
				case "X":
					got = FormatX()
				case "C":
					got, err = FormatC(int(tupleInt(t, tf, 1, "sample_ms")), int(tupleInt(t, tf, 2, "batch")))
				case "I":
					got = FormatI()
				case "D":
					got, err = FormatD(int(tupleInt(t, tf, 1, "port")))
				default:
					t.Fatalf("unknown command %q", cmd)
				}
				if err != nil || got != r.line {
					t.Fatalf("Format = %q, %v, want %q", got, err, r.line)
				}
				if len(r.line) > MaxCommand {
					t.Fatalf("command is %d bytes, over %d", len(r.line), MaxCommand)
				}
			case "cmd_bad":
				// A grammar refusal is a line the Go formatter never produces. A refusal that depends on the
				// device state (an `after=` prelude: queue_full, busy) is a well-formed command the formatter
				// does produce.
				stateful := strings.Contains(r.expect, ";after=")
				if got := formatterReproduces(r.line); got == !stateful {
					t.Fatalf("formatter reproduces %q = %v, want %v (stateful refusal %v)", r.line, got, stateful, stateful)
				}
			case "bad":
				var err error
				switch {
				case strings.HasPrefix(r.name, "bad_sample_"):
					_, err = ParseSamples(r.line)
				case strings.HasPrefix(r.name, "bad_event_"):
					_, err = ParseEvent(r.line)
				case strings.HasPrefix(r.name, "bad_info_"):
					_, err = ParseInfo(r.line)
				default:
					t.Fatalf("bad row %q has no bad_sample_/bad_event_/bad_info_ prefix", r.name)
				}
				var le *LineError
				if !errors.As(err, &le) {
					t.Fatalf("parse of %q = %v, want a *LineError of kind %s", r.line, err, r.expect)
				}
				if le.Kind != r.expect {
					t.Fatalf("parse of %q refused as %s (%s), want %s", r.line, le.Kind, le.Msg, r.expect)
				}
			default:
				t.Fatalf("unknown row kind %q", r.kind)
			}
		})
	}
	if counts["bad"] < 15 {
		t.Errorf("%d bad rows, want at least 15", counts["bad"])
	}
	for _, kind := range []string{"sample", "event", "info", "cmd_ok", "cmd_bad", "bad"} {
		if counts[kind] == 0 {
			t.Errorf("no %s rows", kind)
		}
	}
}

func TestFormatRefuses(t *testing.T) {
	if got, err := FormatQ(0, 1, 0.35, 15000); err != nil || got != "Q,0,1,0.35,15000" {
		t.Errorf("FormatQ(0, 1, 0.35, 15000) = %q, %v", got, err)
	}
	if got, err := FormatQ(5, 2, math.Copysign(0, -1), 10); err != nil || got != "Q,5,2,0,10" {
		t.Errorf("FormatQ with negative zero = %q, %v", got, err)
	}
	tenth, fifth := 0.1, 0.2 // variables: constant arithmetic would be exact and give 0.3
	if got, err := FormatQ(1, 1, tenth+fifth, 1000); err != nil || got != "Q,1,1,0.30000000000000004,1000" {
		t.Errorf("FormatQ(0.1+0.2 as float64) = %q, %v (the fewest digits that round-trip)", got, err)
	}
	q := []struct {
		name      string
		seg, port int
		duty      float64
		dwell     int
	}{
		{"seg negative", -1, 1, 0.5, 1000},
		{"seg 2000", 2000, 1, 0.5, 1000},
		{"port 0", 0, 0, 0.5, 1000},
		{"port 5", 0, 5, 0.5, 1000},
		{"duty NaN", 0, 1, math.NaN(), 1000},
		{"duty +Inf", 0, 1, math.Inf(1), 1000},
		{"duty negative", 0, 1, -0.01, 1000},
		{"duty over one", 0, 1, 1.0001, 1000},
		{"dwell 9", 0, 1, 0.5, 9},
		{"dwell 600001", 0, 1, 0.5, 600001},
		{"line over 64 bytes", 0, 1, 1e-300, 1000},
	}
	for _, c := range q {
		got, err := FormatQ(c.seg, c.port, c.duty, c.dwell)
		var le *LineError
		if got != "" || !errors.As(err, &le) {
			t.Errorf("FormatQ %s = %q, %v, want a refusal and no line", c.name, got, err)
		}
	}
	cases := []struct {
		name        string
		sampleMS, b int
	}{
		{"sample_ms 0", 0, 5},
		{"sample_ms 5", 5, 5},
		{"sample_ms 15", 15, 5},
		{"sample_ms 1010", 1010, 1},
		{"batch 0", 100, 0},
		{"batch 11", 100, 11},
		{"publish period over 2000 ms", 1000, 3},
	}
	for _, c := range cases {
		got, err := FormatC(c.sampleMS, c.b)
		if got != "" || err == nil {
			t.Errorf("FormatC %s = %q, %v, want a refusal and no line", c.name, got, err)
		}
	}
	if got, err := FormatC(50, 10); err != nil || got != "C,50,10" {
		t.Errorf("FormatC(50, 10) = %q, %v", got, err)
	}
	if got, err := FormatC(1000, 2); err != nil || got != "C,1000,2" {
		t.Errorf("FormatC(1000, 2) = %q, %v", got, err)
	}
	for _, port := range []int{0, 5, -1} {
		if got, err := FormatD(port); got != "" || err == nil {
			t.Errorf("FormatD(%d) = %q, %v, want a refusal", port, got, err)
		}
	}
	if got, err := FormatD(4); err != nil || got != "D,4" {
		t.Errorf("FormatD(4) = %q, %v", got, err)
	}
	if FormatX() != "X" || FormatI() != "I" {
		t.Errorf("FormatX/FormatI = %q/%q", FormatX(), FormatI())
	}
}

func TestApplied(t *testing.T) {
	if got := Applied(1024, 2047); math.Abs(got-1024.0/2047.0) > 1e-15 {
		t.Errorf("Applied(1024, 2047) = %v", got)
	}
	if Applied(5, 0) != 0 {
		t.Error("Applied with max 0 must be 0")
	}
}

func TestQuantise(t *testing.T) {
	cases := []struct {
		duty float64
		max  uint32
		want uint32
	}{
		{0, 2047, 0},
		{1, 2047, 2047},
		{0.5, 2047, 1024},
		{-0.1, 2047, 0},
		{1.5, 2047, 2047},
		{0.35, 2047, 716},
	}
	for _, c := range cases {
		if got := Quantise(c.duty, c.max); got != c.want {
			t.Errorf("Quantise(%v, %d) = %d, want %d", c.duty, c.max, got, c.want)
		}
	}
}
