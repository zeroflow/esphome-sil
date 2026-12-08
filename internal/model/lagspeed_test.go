package model

import (
	"math"
	"testing"
)

// lagSpeedFan is ssNoDelay with one lag (tau_up 2 s, tau_down 3 s at full speed) that grows at low speed with
// exponent k.
func lagSpeedFan(k float64) Params {
	p := ssNoDelay()
	p.TauUp, p.TauDown, p.LagSpeedExp = 2, 3, k
	return p
}

func TestLagFactor(t *testing.T) {
	p := lagSpeedFan(0.5)
	lo, hi := p.MinRPM, p.MaxRPM
	if lo <= 0 || hi <= lo {
		t.Fatalf("test fan extremes %v..%v", lo, hi)
	}
	for _, c := range []struct{ r, want float64 }{
		{hi, 1},
		{2 * hi, 1}, // clamped to MaxRPM
		{lo, math.Sqrt(hi / lo)},
		{0, math.Sqrt(hi / lo)}, // clamped to MinRPM
		{(lo + hi) / 2, math.Sqrt(hi / ((lo + hi) / 2))},
	} {
		if got := p.lagFactor(c.r); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("lagFactor(%v) = %v, want %v", c.r, got, c.want)
		}
	}
	p.LagSpeedExp = 0
	if got := p.lagFactor(lo); got != 1 {
		t.Errorf("k 0: lagFactor = %v, want 1", got)
	}
}

// TestLagSpeedFollowsTheODE steps a one-lag fan with k > 0 at model.Tick and compares it with an RK4 solution
// of r' = (T - r) / (tau * (max/r)^k): the lag evaluated once per 10 ms step stays within 1 rpm of the ODE.
func TestLagSpeedFollowsTheODE(t *testing.T) {
	const k = 0.6
	p := lagSpeedFan(k)
	for _, c := range []struct {
		name       string
		r0, target float64
		tau        float64
	}{
		{"rise from the low band", p.MinRPM, p.MaxRPM * 0.9, p.TauUp},
		{"fall into the low band", p.MaxRPM, p.MinRPM * 1.1, p.TauDown},
	} {
		t.Run(c.name, func(t *testing.T) {
			duty := 0.0
			for d := 0.0; d <= 1; d += 0.0005 { // the duty whose up or down target is c.target
				if c.target > c.r0 && math.Abs(p.upCurve().At(d)-c.target) < 1 ||
					c.target < c.r0 && math.Abs(p.downCurve().At(d)-c.target) < 1 {
					duty = d
					break
				}
			}
			if duty == 0 {
				t.Fatal("no duty for the target")
			}
			s := State{Running: true, RPM: c.r0, LastDuty: 1, Falling: false}
			if c.target > c.r0 {
				s.LastDuty = 0
			}
			target := p.upCurve().At(duty)
			if c.target < c.r0 {
				target = p.downCurve().At(duty)
			}
			const sec = 15.0
			s = stepN(p, s, duty, Tick, int(sec/Tick.Seconds()))
			r := c.r0
			const h = 1e-3
			f := func(r float64) float64 { return (target - r) / (c.tau * p.lagFactor(r)) }
			for i := 0; i < int(sec/h); i++ {
				k1 := f(r)
				k2 := f(r + h/2*k1)
				k3 := f(r + h/2*k2)
				k4 := f(r + h*k3)
				r += h / 6 * (k1 + 2*k2 + 2*k3 + k4)
			}
			if math.Abs(s.RPM-r) > 1 {
				t.Errorf("stepped rpm %.2f, ODE %.2f", s.RPM, r)
			}
		})
	}
}

// TestLagSpeedSlowsTheLowBand: with k > 0 a rise out of the low band takes longer to half its step than an equal
// rise near full speed; with k = 0 both take the same time. A stopped fan's coast does not depend on k.
func TestLagSpeedSlowsTheLowBand(t *testing.T) {
	t50 := func(p Params, r0, r1 float64) float64 {
		s := State{Running: true, RPM: r0, Drive: r0}
		duty := 0.0
		for d := 0.0; d <= 1; d += 0.0005 {
			if p.upCurve().At(d) >= r1 {
				duty = d
				break
			}
		}
		target := p.upCurve().At(duty)
		for i := 1; i < 100000; i++ {
			s = Step(p, s, duty, Tick)
			if s.RPM >= (r0+target)/2 {
				return float64(i) * Tick.Seconds()
			}
		}
		return math.Inf(1)
	}
	lo, hi := ssFan.MinRPM, ssFan.MaxRPM
	span := (hi - lo) / 4
	for _, c := range []struct {
		k    float64
		slow bool
	}{{0, false}, {0.8, true}} {
		p := lagSpeedFan(c.k)
		low, high := t50(p, lo, lo+span), t50(p, hi-span-1, hi-1)
		if c.slow && !(low > 1.3*high) || !c.slow && math.Abs(low-high) > 0.02 {
			t.Errorf("k %v: t50 low band %.2f s, high band %.2f s", c.k, low, high)
		}
	}
	a, b := lagSpeedFan(0), lagSpeedFan(0.8)
	sa, sb := State{Running: true, RPM: hi}, State{Running: true, RPM: hi}
	sa = stepN(a, sa, 0, Tick, 300)
	sb = stepN(b, sb, 0, Tick, 300)
	if sa != sb {
		t.Errorf("coast differs with k: %+v vs %+v", sa, sb)
	}
}
