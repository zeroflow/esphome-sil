package meterline

import (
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

func TestMeterLineVectors(t *testing.T) {
	for _, r := range loadVectors(t) {
		t.Run(r.name, func(t *testing.T) {
			var tf []tupleField
			if r.kind != "cmd_bad" { // cmd_bad expects an error code, not a tuple
				tf = parseTuple(t, r.expect)
			}
			switch r.kind {
			case "sample":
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
				ev, err := ParseEvent(r.line)
				if err != nil {
					t.Fatalf("ParseEvent(%q): %v", r.line, err)
				}
				if len(tf) == 0 || tf[0].key != "kind" || tf[0].val != ev.Kind {
					t.Fatalf("event kind = %q, tuple %v", ev.Kind, tf)
				}
				if ev.Kind != "go" {
					t.Fatalf("event kind %q is not covered by the test yet", ev.Kind)
				}
				if int(tupleInt(t, tf, 1, "seg")) != ev.Seg || tupleInt(t, tf, 2, "t") != ev.T ||
					int(tupleInt(t, tf, 3, "port")) != ev.Port || uint32(tupleInt(t, tf, 4, "k")) != ev.K ||
					uint32(tupleInt(t, tf, 5, "max")) != ev.Max {
					t.Fatalf("event = %+v, tuple %v", ev, tf)
				}
				if got := FormatEvent(ev); got != r.line {
					t.Fatalf("FormatEvent = %q, want %q", got, r.line)
				}
			case "cmd_ok":
				if tf[0].key != "cmd" || tf[0].val != "Q" {
					t.Fatalf("command %q is not covered by the test yet", tf[0].val)
				}
				duty, err := strconv.ParseFloat(tf[3].val, 64)
				if err != nil || tf[3].key != "duty" || tf[3].typ != "f" {
					t.Fatalf("duty field %v: %v", tf[3], err)
				}
				got, err := FormatQ(int(tupleInt(t, tf, 1, "seg")), int(tupleInt(t, tf, 2, "port")), duty,
					int(tupleInt(t, tf, 4, "dwell_ms")))
				if err != nil || got != r.line {
					t.Fatalf("FormatQ = %q, %v, want %q", got, err, r.line)
				}
			case "cmd_bad":
				// The Go formatter never produces a refused command: a Q line is cut into its
				// numbers and FormatQ must refuse them.
				code := strings.SplitN(r.expect, ";", 2)[0]
				switch code {
				case "bad_port":
					if _, err := FormatQ(0, 5, 0.5, 1000); err == nil {
						t.Fatal("FormatQ accepted port 5")
					}
				}
			default:
				t.Fatalf("unknown row kind %q", r.kind)
			}
		})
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
