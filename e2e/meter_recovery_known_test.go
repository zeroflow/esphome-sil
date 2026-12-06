//go:build sil_e2e

package e2e

import (
	"math"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/fit"
)

// TestMeterRecoveryKnownMisses pins the committed list of the opt-in host leg (no board, no sim, instant). The
// four classifier cases (a recorded run, another parameter misses, a known miss gets worse, a known miss clears)
// moved to fit.TestClassifyRecovery in 07.1-01 and run in every make check, because the classifier is shared with
// the offline twin. This test pins what is left in this package: the list the host leg carries, which is the one
// item decided at the 07.1-03 checkpoint (tach.noise_rpm, 07.1-04), and that the stop.duty provenance miss the host
// leg carried until 07.1-01 would now fail it (IN-01: the row table itself is asserted by the real run, not by
// rows typed here).
func TestMeterRecoveryKnownMisses(t *testing.T) {
	t.Run("the committed list carries the decided items", func(t *testing.T) {
		if len(knownRecoveryMisses) != 1 || knownRecoveryMisses[0].Path != "tach.noise_rpm" {
			t.Fatalf("knownRecoveryMisses carries %v, want exactly tach.noise_rpm: an entry is added only by a maintainer decision", knownRecoveryMisses)
		}
		for _, k := range knownRecoveryMisses {
			if k.WhyPrefix == "" {
				t.Fatalf("%s is carried without its kind (WhyPrefix is empty)", k.Path)
			}
		}

		// The recorded row of 07.1-04: truth 20, fitted 26.7, band 6, outside it by more than 30 %.
		row := func(fitted float64, why string) fit.Row {
			r := fit.Row{Missed: why != ""}
			r.Path, r.Truth, r.Fitted, r.Band, r.Why = "tach.noise_rpm", 20, fitted, 6, why
			return r
		}
		const recordedWhy = "more than 30 % from the truth"
		k, u, c := fit.ClassifyRecovery([]fit.Row{row(26.7, recordedWhy)}, knownRecoveryMisses)
		if len(k) != 1 || len(u) != 0 || len(c) != 0 {
			t.Fatalf("recorded row: known %v, unexpected %v, cleared %v; want it known only", k, u, c)
		}
		// Another kind of miss on the same path is not the carried item.
		k, u, _ = fit.ClassifyRecovery([]fit.Row{row(26.7, `provenance "copied", want measured: the gap is below FlatDelta`)}, knownRecoveryMisses)
		if len(k) != 0 || len(u) != 1 || !strings.Contains(u[0], "changed kind") {
			t.Fatalf("other kind: known %v, unexpected %v; want one unexpected line that names the changed kind", k, u)
		}
		// Further out than the recorded value plus the slack is unexpected: the recorded fitted is 26.7, the band 6,
		// so the known window is above the band edge 26 up to 26.7 + KnownMissSlack * 6 (about 27.3).
		edge := 26.7 + fit.KnownMissSlack*6
		k, u, _ = fit.ClassifyRecovery([]fit.Row{row(edge+0.1, recordedWhy)}, knownRecoveryMisses)
		if len(k) != 0 || len(u) != 1 || !strings.Contains(u[0], "got worse") {
			t.Fatalf("worse: known %v, unexpected %v; want one unexpected line that names the worsening", k, u)
		}
		k, u, _ = fit.ClassifyRecovery([]fit.Row{row(edge-0.1, recordedWhy)}, knownRecoveryMisses)
		if len(k) != 1 || len(u) != 0 {
			t.Fatalf("inside the slack: known %v, unexpected %v; want it known", k, u)
		}
		// The mirror on the other side of the truth (20 - 6.7) is another miss, which the earlier rule accepted.
		k, u, _ = fit.ClassifyRecovery([]fit.Row{row(20-math.Abs(26.7-20), recordedWhy)}, knownRecoveryMisses)
		if len(k) != 0 || len(u) != 1 || !strings.Contains(u[0], "changed side") {
			t.Fatalf("mirror: known %v, unexpected %v; want one unexpected line that names the changed side", k, u)
		}
		// Back inside the band reads as cleared.
		_, _, c = fit.ClassifyRecovery([]fit.Row{row(24.5, "")}, knownRecoveryMisses)
		if len(c) != 1 || c[0] != "tach.noise_rpm" {
			t.Fatalf("within band: cleared %v, want tach.noise_rpm", c)
		}

		// The 07-16 miss: the stop.duty row inside its band (the value is the base's 0.05, which is the truth) and
		// its provenance row, both missed because the path was written unobservable. It is not carried now.
		const why = `provenance "unobservable", want measured: the gap is below FlatDelta`
		sd := fit.Row{Missed: true}
		sd.Path, sd.Truth, sd.Fitted, sd.Band, sd.Why = "stop.duty", 0.05, 0.05, 0.01, why
		prov := fit.Row{Missed: true}
		prov.Path, prov.Why = "provenance:stop.duty", why
		k, u, c = fit.ClassifyRecovery([]fit.Row{sd, prov}, knownRecoveryMisses)
		if len(k) != 0 || len(c) != 0 || len(u) != 2 {
			t.Fatalf("known %v, unexpected %v, cleared %v; want the two stop.duty misses unexpected only", k, u, c)
		}
		for _, l := range u {
			if !strings.Contains(l, "stop.duty") {
				t.Fatalf("unexpected line %q does not name stop.duty", l)
			}
		}
	})
}
