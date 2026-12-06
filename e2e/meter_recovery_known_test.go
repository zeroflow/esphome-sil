//go:build sil_e2e

package e2e

import (
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/fit"
)

// TestMeterRecoveryKnownMisses pins the committed list of the opt-in host leg (no board, no sim, instant). The
// four classifier cases (a recorded run, another parameter misses, a known miss gets worse, a known miss clears)
// moved to fit.TestClassifyRecovery in 07.1-01 and run in every make check, because the classifier is shared with
// the offline twin. This test pins what is left in this package: the list the host leg carries, which is empty
// since 07.1, and that the stop.duty provenance miss the host leg carried until then would now fail it (IN-01: the
// row table itself is asserted by the real run, not by rows typed here).
func TestMeterRecoveryKnownMisses(t *testing.T) {
	t.Run("the committed list is empty", func(t *testing.T) {
		if len(knownRecoveryMisses) != 0 {
			t.Fatalf("knownRecoveryMisses carries %v, want none: an entry is added only by a maintainer decision", knownRecoveryMisses)
		}
		// The 07-16 miss: the row inside its band (the value is the base's 0.05, which is the truth) and its
		// provenance row, both missed because the path was written unobservable.
		const why = `provenance "unobservable", want measured: the gap is below FlatDelta`
		row := fit.Row{Missed: true}
		row.Path, row.Truth, row.Fitted, row.Band, row.Why = "stop.duty", 0.05, 0.05, 0.01, why
		prov := fit.Row{Missed: true}
		prov.Path, prov.Why = "provenance:stop.duty", why
		k, u, c := fit.ClassifyRecovery([]fit.Row{row, prov}, knownRecoveryMisses)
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
