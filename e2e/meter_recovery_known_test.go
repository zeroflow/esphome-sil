//go:build sil_e2e

package e2e

import (
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/fit"
)

// TestMeterRecoveryKnownMisses pins how the opt-in host leg reports its carried misses (no board, no sim, instant):
// a known miss at the recorded error is "known", a known one that got worse or any other miss is unexpected, and
// a known one back inside its band is "cleared".
func TestMeterRecoveryKnownMisses(t *testing.T) {
	row := func(path string, truth, fitted, band float64, missed bool) fit.Row {
		r := fit.Row{Missed: missed}
		r.Path, r.Truth, r.Fitted, r.Band = path, truth, fitted, band
		if missed {
			r.Why = "outside"
		}
		return r
	}
	known := []knownMiss{{Path: "dynamics.coast_tau_s", Fitted: 2.53}, {Path: "tach.noise_rpm", Fitted: 0}}

	t.Run("recorded run", func(t *testing.T) {
		rows := []fit.Row{
			row("dynamics.coast_tau_s", 6, 2.53, 0.9, true),
			row("tach.noise_rpm", 20, 0, 6, true),
			row("curve.up@0.5", 985, 960, 30, false),
		}
		k, u, c := classifyRecovery(rows, known)
		if len(k) != 2 || len(u) != 0 || len(c) != 0 {
			t.Fatalf("known %d, unexpected %v, cleared %v; want 2, none, none", len(k), u, c)
		}
	})
	t.Run("another parameter misses", func(t *testing.T) {
		rows := []fit.Row{row("dynamics.coast_tau_s", 6, 2.53, 0.9, true), row("dynamics.tau_up_s", 1, 1.4, 0.15, true)}
		_, u, _ := classifyRecovery(rows, known)
		if len(u) != 1 || !strings.HasPrefix(u[0], "dynamics.tau_up_s") {
			t.Fatalf("unexpected = %v, want the tau_up_s miss only", u)
		}
	})
	t.Run("a known miss gets worse", func(t *testing.T) {
		// recorded error 3.47, band 0.9: up to 4.37 is allowed, a fit of 1.5 (error 4.5) is not
		_, u, _ := classifyRecovery([]fit.Row{row("dynamics.coast_tau_s", 6, 1.5, 0.9, true)}, known)
		if len(u) != 1 {
			t.Fatalf("unexpected = %v, want the worsened coast_tau_s", u)
		}
		k, u, _ := classifyRecovery([]fit.Row{row("dynamics.coast_tau_s", 6, 1.7, 0.9, true)}, known)
		if len(u) != 0 || len(k) != 1 {
			t.Fatalf("a known miss within recorded error plus band: known %v, unexpected %v", k, u)
		}
	})
	t.Run("a known miss clears", func(t *testing.T) {
		k, u, c := classifyRecovery([]fit.Row{row("tach.noise_rpm", 20, 19, 6, false)}, known)
		if len(k) != 0 || len(u) != 0 || len(c) != 1 {
			t.Fatalf("known %v, unexpected %v, cleared %v; want only cleared", k, u, c)
		}
	})
}
