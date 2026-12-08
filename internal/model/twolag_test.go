package model

import (
	"math"
	"testing"
	"time"
)

// twoLagFan is ssNoDelay with a second lag of tau2 seconds.
func twoLagFan(tau2 float64) Params {
	p := ssNoDelay()
	p.TauUp, p.TauDown, p.Tau2 = 4, 5, tau2
	return p
}

// numeric2 integrates the two-lag ODE x' = (T-x)/tau1, r' = (x-r)/tau2 with RK4 at a 0.1 ms step for sec
// seconds and returns rpm, drive and the integral of rpm (trapezoid over the same steps).
func numeric2(tau1, tau2, r0, x0, target, sec float64) (r, x, area float64) {
	const h = 1e-4
	r, x = r0, x0
	f := func(r, x float64) (float64, float64) { return (x - r) / tau2, (target - x) / tau1 }
	n := int(math.Round(sec / h))
	for i := 0; i < n; i++ {
		k1r, k1x := f(r, x)
		k2r, k2x := f(r+h/2*k1r, x+h/2*k1x)
		k3r, k3x := f(r+h/2*k2r, x+h/2*k2x)
		k4r, k4x := f(r+h*k3r, x+h*k3x)
		nr := r + h/6*(k1r+2*k2r+2*k3r+k4r)
		x += h / 6 * (k1x + 2*k2x + 2*k3x + k4x)
		area += h * (r + nr) / 2
		r = nr
	}
	return r, x, area
}

func TestTwoLagClosedFormMatchesNumeric(t *testing.T) {
	cases := []struct {
		name                     string
		tau2, r0, x0, target, dt float64
	}{
		{"rise from rest", 1.5, 0, 0, 1200, 8},
		{"rise, drive ahead", 1.5, 600, 900, 1500, 6},
		{"fall", 1.5, 1500, 1500, 500, 10},
		{"fall, drive behind", 0.4, 1400, 1100, 700, 3},
		{"tau2 longer than tau1", 9, 300, 300, 1600, 12},
		{"equal taus", 4, 300, 300, 1600, 12},
		{"nearly equal taus", 4 * (1 + 1e-7), 300, 300, 1600, 12},
		{"short step", 1.5, 800, 1000, 1300, 0.05},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := twoLagFan(c.tau2)
			tau1 := p.TauDown
			if c.target > c.x0 {
				tau1 = p.TauUp
			}
			r, x, area, moving := segment2(p, c.r0, c.x0, c.target, c.dt)
			nr, nx, narea := numeric2(tau1, c.tau2, c.r0, c.x0, c.target, c.dt)
			if math.Abs(r-nr) > 0.1 || math.Abs(x-nx) > 0.1 {
				t.Errorf("rpm %.4f drive %.4f, numeric %.4f %.4f", r, x, nr, nx)
			}
			// 0.1 rpm held over the whole step.
			if math.Abs(area-narea) > 0.1*c.dt {
				t.Errorf("area %.4f, numeric %.4f", area, narea)
			}
			if moving != c.dt {
				t.Errorf("moving %v, want %v", moving, c.dt)
			}
		})
	}
}

func TestTwoLagEqualTauLimitIsContinuous(t *testing.T) {
	const r0, x0, target, dt = 400.0, 700.0, 1600.0, 7.0
	_, _, aEq, _ := segment2(twoLagFan(4), r0, x0, target, dt)
	rEq, _, _, _ := segment2(twoLagFan(4), r0, x0, target, dt)
	for _, rel := range []float64{1e-9, 1e-7, 1e-6, 1.1e-6, 1e-5, 1e-4} {
		for _, sgn := range []float64{-1, 1} {
			r, _, a, _ := segment2(twoLagFan(4*(1+sgn*rel)), r0, x0, target, dt)
			// The response moves by d(rpm)/d(tau2) * delta at most: well under 1 rpm per unit of rel.
			if math.Abs(r-rEq) > 2000*rel+1e-9 || math.Abs(a-aEq) > 20000*rel+1e-6 {
				t.Errorf("rel %+g: rpm %.9f area %.9f, equal %.9f %.9f", sgn*rel, r, a, rEq, aEq)
			}
		}
	}
}

func TestTwoLagStepIsSplitInvariant(t *testing.T) {
	p := twoLagFan(1.5)
	one := Step(p, Initial(p), 0.6, 3*time.Second)
	many := stepN(p, Initial(p), 0.6, tick, 300)
	if math.Abs(one.RPM-many.RPM) > 1e-6 || math.Abs(one.Drive-many.Drive) > 1e-6 {
		t.Fatalf("one step %+v, 300 steps %+v", one, many)
	}
	// The pulse integral too: revolutions over the split steps equal the one-step integral.
	_, in := advance(p, Initial(p), 0.6, 3*time.Second)
	s, sum := Initial(p), 0.0
	for i := 0; i < 300; i++ {
		var di Integral
		s, di = advance(p, s, 0.6, tick)
		sum += di.Area
	}
	if math.Abs(in.Area-sum) > 1e-6 {
		t.Fatalf("area one step %.9f, split %.9f", in.Area, sum)
	}
}

func TestTwoLagIsSShaped(t *testing.T) {
	one, two := ssNoDelay(), twoLagFan(1.5)
	one.TauUp = two.TauUp
	s1 := Step(one, Initial(one), 0.6, 500*time.Millisecond)
	s2 := Step(two, Initial(two), 0.6, 500*time.Millisecond)
	if s2.RPM >= s1.RPM/2 {
		t.Fatalf("after 0.5 s: two lags %.1f rpm, one lag %.1f: want a slow start", s2.RPM, s1.RPM)
	}
	if s1.Drive != 0 {
		t.Fatalf("a one-lag fan tracks Drive: %+v", s1)
	}
}

func TestTwoLagStoppedFanCoastsWithOneLag(t *testing.T) {
	p := twoLagFan(1.5)
	s := stepN(p, Initial(p), 0.6, tick, 1000)
	ref := ssNoDelay()
	ref.TauUp, ref.TauDown = p.TauUp, p.TauDown
	r := State{RPM: s.RPM}
	s = Step(p, s, 0, 2*time.Second)
	r = Step(ref, State{Running: true, RPM: r.RPM}, 0, 2*time.Second)
	if s.Running || math.Abs(s.RPM-r.RPM) > 1e-9 || s.Drive != s.RPM {
		t.Fatalf("coast: two-lag %+v, one-lag %+v", s, r)
	}
}
