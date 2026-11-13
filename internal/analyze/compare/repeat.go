package compare

import (
	"math"
	"sort"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// The two sources of a repeatability.
const (
	SourceRepeatBlock = "repeat_block"
	SourceNone        = "none"
)

// RepeatInfo is the noise of one measured value, taken from the recording's own repeat block (D-13 as
// amended by D-32), in three classes: Steady is the rpm noise of a 5 s tail rate, RMS the rpm noise of a 1 s
// window rate, T90 the noise of a measured t90 in seconds. Each is r = sqrt(mean((a-b)^2 / 2)) pooled over
// the pass pairs: Pairs is the number of pairs of passes (three for the three passes of the built-in plans).
// Source is "repeat_block", or "none" with every r 0 when the recording has fewer than two comparable
// passes.
type RepeatInfo struct {
	Steady float64 `json:"steady"`
	RMS    float64 `json:"rms"`
	T90    float64 `json:"t90"`
	Pairs  int     `json:"pairs"`
	Source string  `json:"source"`
}

// repeatGroups returns, per pass, the indexes into spans of its repeat spans. Passes are ordered by group
// name and the spans of one pass by time; a pass whose span count differs from the most common one (the
// larger on a tie) is ignored, so every kept pass pairs span by span.
func repeatGroups(spans []recording.Span) [][]int {
	by := map[string][]int{}
	for i, s := range spans {
		if s.Role == recording.RoleRepeat {
			by[s.Group] = append(by[s.Group], i)
		}
	}
	names := make([]string, 0, len(by))
	for n := range by {
		names = append(names, n)
	}
	sort.Strings(names)
	count := map[int]int{}
	for _, n := range names {
		count[len(by[n])]++
	}
	best := 0
	for c, n := range count {
		if best == 0 || n > count[best] || (n == count[best] && c > best) {
			best = c
		}
	}
	var out [][]int
	for _, n := range names {
		if len(by[n]) == best {
			out = append(out, by[n])
		}
	}
	return out
}

// repeatInfo computes the three repeatability classes of the measured series from the repeat block of
// spans (tol supplies the t90 minimum step). The three classes pair the passes position by position:
//   - steady: the 5 s tail rate of every repeat span;
//   - rms: 1 s windows at 0.5 s stride from the start of each pass, aligned by offset;
//   - t90: the t90 of every repeat span's transition from the span before it, for the spans whose measured
//     step reaches the t90 minimum step.
func repeatInfo(spans []recording.Span, measured estimate.Counts, ppr int, tol Tolerance) RepeatInfo {
	groups := repeatGroups(spans)
	if len(groups) < 2 {
		return RepeatInfo{Source: SourceNone}
	}
	steady := make([][]float64, len(groups))
	rms := make([][]float64, len(groups))
	t90 := make([][]float64, len(groups))
	for g, idx := range groups {
		for _, i := range idx {
			steady[g] = append(steady[g], tailRate(measured, spans[i], tailNominal, ppr))
			v := math.NaN()
			if i > 0 {
				if t, step, reason := t90Of(measured, spans[i-1], spans[i], ppr); reason == "" && math.Abs(step) >= tol.T90.MinStepRPM {
					v = t
				}
			}
			t90[g] = append(t90[g], v)
		}
		from, to := spans[idx[0]].From, spans[idx[len(idx)-1]].To
		rms[g] = estimate.Series(measured, estimate.Grid(from, to, windowLen, windowStride), ppr)
	}
	n := len(groups)
	return RepeatInfo{
		Steady: pooled(steady), RMS: pooled(rms), T90: pooled(t90),
		Pairs: n * (n - 1) / 2, Source: SourceRepeatBlock,
	}
}

// pooled is r = sqrt(mean((a-b)^2 / 2)) over every pair of passes (i < j) and every aligned position; a
// position that is NaN in either pass is left out. It is 0 when no position pairs up.
func pooled(v [][]float64) float64 {
	var sum float64
	var n int
	for i := 0; i < len(v); i++ {
		for j := i + 1; j < len(v); j++ {
			for k := 0; k < len(v[i]) && k < len(v[j]); k++ {
				a, b := v[i][k], v[j][k]
				if math.IsNaN(a) || math.IsNaN(b) {
					continue
				}
				sum += (a - b) * (a - b) / 2
				n++
			}
		}
	}
	if n == 0 {
		return 0
	}
	return math.Sqrt(sum / float64(n))
}
