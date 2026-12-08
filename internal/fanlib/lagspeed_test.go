package fanlib

import (
	"strings"
	"testing"
)

// v2lagExp is v2base with dynamics.lag_speed_exp = value and its provenance entry.
func v2lagExp(t *testing.T, value string) string {
	t.Helper()
	b := v2with(t, "coast_tau_s = 1.0\n", "coast_tau_s = 1.0\nlag_speed_exp = "+value+"\n")
	return strings.Replace(b, `"curve.up" = "assumed:test"`, `"dynamics.lag_speed_exp" = "measured"`+"\n"+`"curve.up" = "assumed:test"`, 1)
}

func TestV2LagSpeedExpLoads(t *testing.T) {
	p, err := load(v2lagExp(t, "0.45"))
	if err != nil {
		t.Fatal(err)
	}
	if p.LagSpeedExp != 0.45 {
		t.Fatalf("LagSpeedExp %v, want 0.45", p.LagSpeedExp)
	}
	checkRoundTrip(t, "lag_speed_exp", p)
	zero, err := load(v2lagExp(t, "0"))
	if err != nil || zero.LagSpeedExp != 0 {
		t.Fatalf("lag_speed_exp = 0: %+v, %v", zero.LagSpeedExp, err)
	}
	checkRoundTrip(t, "lag_speed_exp zero", zero)

	base, err := load(v2base)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "lag_speed_exp") {
		t.Fatalf("a fan without the key writes lag_speed_exp:\n%s", out)
	}
}

func TestV2LagSpeedExpRules(t *testing.T) {
	for _, c := range []struct{ name, value, msg string }{
		{"negative", "-0.1", "[0, 2]"},
		{"too large", "2.5", "[0, 2]"},
		{"nan", "nan", "finite"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := v2lagExp(t, c.value)
			wantError(t, b, "dynamics.lag_speed_exp", lineWith(t, b, "lag_speed_exp ="), c.msg)
		})
	}
	noProv := strings.Replace(v2lagExp(t, "1"), `"dynamics.lag_speed_exp" = "measured"`+"\n", "", 1)
	if _, err := load(noProv); err == nil || !strings.Contains(err.Error(), "dynamics.lag_speed_exp") {
		t.Fatalf("lag_speed_exp without provenance: %v", err)
	}
	noValue := strings.Replace(v2lagExp(t, "1"), "lag_speed_exp = 1\n", "", 1)
	if _, err := load(noValue); err == nil || !strings.Contains(err.Error(), "dynamics.lag_speed_exp") {
		t.Fatalf("provenance without lag_speed_exp: %v", err)
	}
}
