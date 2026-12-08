package fanlib

import (
	"strings"
	"testing"
)

// v2tau2 is v2base with dynamics.tau2_s = value and its provenance entry.
func v2tau2(t *testing.T, value string) string {
	t.Helper()
	b := v2with(t, "coast_tau_s = 1.0\n", "coast_tau_s = 1.0\ntau2_s = "+value+"\n")
	return strings.Replace(b, `"curve.up" = "assumed:test"`, `"dynamics.tau2_s" = "measured"`+"\n"+`"curve.up" = "assumed:test"`, 1)
}

func TestV2Tau2Loads(t *testing.T) {
	p, err := load(v2tau2(t, "1.25"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Tau2 != 1.25 {
		t.Fatalf("Tau2 %v, want 1.25", p.Tau2)
	}
	found := false
	for _, e := range p.Provenance {
		if e.Path == "dynamics.tau2_s" {
			found = e.Kind == "measured"
		}
	}
	if !found {
		t.Fatalf("no measured provenance for dynamics.tau2_s: %+v", p.Provenance)
	}
	checkRoundTrip(t, "tau2", p)

	zero, err := load(v2tau2(t, "0"))
	if err != nil || zero.Tau2 != 0 {
		t.Fatalf("tau2_s = 0: %+v, %v (absent or 0 means one lag)", zero.Tau2, err)
	}
	checkRoundTrip(t, "tau2 zero", zero)
}

func TestV2Tau2AbsentIsOneLag(t *testing.T) {
	p, err := load(v2base)
	if err != nil {
		t.Fatal(err)
	}
	if p.Tau2 != 0 {
		t.Fatalf("Tau2 %v without the key", p.Tau2)
	}
	out, err := Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "tau2_s") {
		t.Fatalf("a one-lag fan writes tau2_s:\n%s", out)
	}
}

func TestV2Tau2Rules(t *testing.T) {
	for _, c := range []struct{ name, value, msg string }{
		{"negative", "-0.1", ">= 0"},
		{"too long", "601", "600"},
		{"nan", "nan", "finite"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := v2tau2(t, c.value)
			wantError(t, b, "dynamics.tau2_s", lineWith(t, b, "tau2_s ="), c.msg)
		})
	}
	// A present value needs its provenance entry, and an entry needs its value.
	noProv := strings.Replace(v2tau2(t, "1"), `"dynamics.tau2_s" = "measured"`+"\n", "", 1)
	if _, err := load(noProv); err == nil || !strings.Contains(err.Error(), "dynamics.tau2_s") {
		t.Fatalf("tau2_s without provenance: %v", err)
	}
	noValue := strings.Replace(v2tau2(t, "1"), "tau2_s = 1\n", "", 1)
	if _, err := load(noValue); err == nil || !strings.Contains(err.Error(), "dynamics.tau2_s") {
		t.Fatalf("provenance without tau2_s: %v", err)
	}
}
