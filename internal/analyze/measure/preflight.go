package measure

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
)

// PreflightPPR is the pulses per revolution the preflight reads rpm at (the tach convention of the board, S0).
const PreflightPPR = 2

// preflightRead is the length of one reading of the settle poll: 1 s of device time, the window the stock sensor
// and the F-07 numbers use.
const preflightRead = time.Second

// preflightNoise is the noise of one 1 s reading of this recording style (about 2 x 12.4 rpm, 07-FINDINGS F-07);
// two consecutive readings agree when they differ by no more than this or by preflightRel of the larger one.
const (
	preflightNoise = 24.8
	preflightRel   = 0.02
)

// maxPreflightRecords bounds the records one preflight keeps (30 s at 10 ms is 3000; a flood is refused).
const maxPreflightRecords = 20000

// PreflightOptions describes the preflight of a run (D-19): the board holds 100 % and the chosen port is read
// until its speed has settled, then over Window; the reading must lie in the band and every other port must
// have counted nothing.
type PreflightOptions struct {
	// Port is the fan port measured (1..4).
	Port int
	// BaseMaxRPM is the max rpm of the --base fan file (0: none). With it the band is BaseMaxRPM x (1 +/-
	// Tolerance); without it MinRPM..MaxRPM.
	BaseMaxRPM                float64
	Tolerance, MinRPM, MaxRPM float64
	// Settle is the least time at 100 % before a reading may count as settled (default 2 s); SettleMax bounds the
	// wait for it (default 30 s); Window is the reading that is judged, taken once the speed has settled (default
	// 3 s). A fan that is stopped needs about 16 s to reach full speed (07-FINDINGS F-07), so the settle is polled,
	// not a fixed time: it charges nothing to a fan that is already at speed.
	Settle, SettleMax, Window time.Duration
}

func (o PreflightOptions) withDefaults() PreflightOptions {
	if o.Settle <= 0 {
		o.Settle = 2 * time.Second
	}
	if o.SettleMax <= 0 {
		o.SettleMax = 30 * time.Second
	}
	if o.Window <= 0 {
		o.Window = 3 * time.Second
	}
	return o
}

// Band is the range of rpm the chosen port must read in, ends included.
func (o PreflightOptions) Band() [2]float64 {
	if o.BaseMaxRPM > 0 {
		// Rounded to a millionth of an rpm so that 1 - 0.30 does not print as 2029.9999999999998.
		round := func(v float64) float64 { return math.Round(v*1e6) / 1e6 }
		return [2]float64{round(o.BaseMaxRPM * (1 - o.Tolerance)), round(o.BaseMaxRPM * (1 + o.Tolerance))}
	}
	return [2]float64{o.MinRPM, o.MaxRPM}
}

// inBand reports whether rpm lies in band, ends included (a float rounding of the band's edge does not decide).
func inBand(rpm float64, band [2]float64) bool {
	eps := 1e-9 * math.Max(1, band[1])
	return rpm >= band[0]-eps && rpm <= band[1]+eps
}

// windowRPM is the rpm of a ppr 2 fan that counted dn pulses in dt.
func windowRPM(dn float64, dt time.Duration) float64 {
	return dn * 60 / (PreflightPPR * dt.Seconds())
}

// PreflightResult is what the preflight read. Others holds the pulses each port counted during the preflight
// (the index of the measured port stays 0). Pass is false when the reading is outside the band, another port
// counted, or the speed did not settle; Why then names the first reason ("settle", "band" or "others") and Msg
// all of them. Settled says the speed settled; SettleS is the device time from the start of the hold to the end
// of the 1 s reading that agreed with its predecessor, Readings the 1 s readings in rpm up to the decision.
type PreflightResult struct {
	Port     int
	RPM      float64
	Band     [2]float64
	Others   [4]int64
	Pass     bool
	Settled  bool
	SettleS  float64
	Readings []float64
	Why, Msg string
}

// PreflightSeg is the plan segment number the preflight queues its 100 % hold under (meterline.PreflightSeg).
const PreflightSeg = meterline.PreflightSeg

// Preflight checks the port before the plan runs (D-19, SC5). It queues a hold at 100 % on the chosen port
// (every other port is at 100 % as well), polls the port's 1 s readings until two consecutive ones agree (and at
// least Settle has passed), reads Window more and judges that reading against the band, then ends the hold with
// Abort, whose X holds 100 %, so the board is still at 100 % when the plan starts (a board left alone idles at
// 0 %). It uses the board's own link, not a plan: its records are not the run's (no stats, no recording). It
// returns an error only when the board or the link fails; a port that does not look right is a result with Pass
// false.
func Preflight(ctx context.Context, b *NativeBoard, o PreflightOptions) (PreflightResult, error) {
	o = o.withDefaults()
	res := PreflightResult{Port: o.Port, Band: o.Band()}
	if o.Port < 1 || o.Port > meterline.Ports {
		return res, fmt.Errorf("port %d is outside 1..%d", o.Port, meterline.Ports)
	}
	if o.Settle > o.SettleMax {
		return res, fmt.Errorf("the settle time %s is longer than its bound %s", o.Settle, o.SettleMax)
	}
	dwell := o.SettleMax + o.Window + time.Second
	dwellMS := int((dwell+10*time.Millisecond-1)/(10*time.Millisecond)) * 10
	line, err := meterline.FormatQ(PreflightSeg, o.Port, 1, dwellMS)
	if err != nil {
		return res, b.invalid(-1, "the preflight hold cannot be sent to the board: %v", err)
	}
	if err := b.m.Send(ctx, line); err != nil {
		return res, err
	}

	var (
		goT                      int64
		haveGo                   bool
		counts                   estimate.Counts
		first, last              [4]int64
		lastT                    int64
		lastSeq                  uint32
		haveRec                  bool
		read                     int // the 1 s readings made so far
		settled                  bool
		settleEnd                int64
		decided                  bool
		nrec                     int
		sec                      = preflightRead.Microseconds()
		winUS                    = o.Window.Microseconds()
		prev                     float64
		settleMaxUS, settleMinUS = o.SettleMax.Microseconds(), o.Settle.Microseconds()
		judged                   bool
		failSettle               bool
	)
	for !decided {
		it, err := b.m.Next(ctx)
		if err != nil {
			return res, err
		}
		switch it.Kind {
		case ItemEvent:
			ev := it.Event
			switch ev.Kind {
			case "go":
				if ev.Seg == PreflightSeg {
					goT, haveGo = ev.T, true
				}
			case "end":
				if ev.Seg == PreflightSeg {
					return res, b.invalid(-1, "the board ended the preflight hold before a decision (it ran %s)", dwell)
				}
			case "fs":
				if ev.Reason == "boot" {
					return res, b.restarted("it ran its boot fail-safe")
				}
				return res, b.invalid(-1, "the board ran its fail-safe (%s) during the preflight", ev.Reason)
			case "err":
				if ev.Code == "busy" {
					return res, b.invalid(-1, "the board is running a plan; it falls back to 0 %% on its own when the old client is gone")
				}
				return res, b.invalid(-1, "the board refused a command during the preflight: %s", ev.Code)
			}
		case ItemSamples:
			for _, r := range it.Records {
				if haveRec && (r.T <= lastT || r.Seq <= lastSeq) {
					return res, b.restarted("device time or sequence number went back")
				}
				haveRec, lastT, lastSeq = true, r.T, r.Seq
				if r.Seg != PreflightSeg || !haveGo || decided {
					continue
				}
				if nrec++; nrec > maxPreflightRecords {
					return res, b.invalid(-1, "the board sent more than %d records during the preflight", maxPreflightRecords)
				}
				if nrec == 1 {
					first = r.N
				}
				last = r.N
				counts.T = append(counts.T, r.T)
				counts.N = append(counts.N, float64(r.N[o.Port-1]))

				// The 1 s readings, as soon as the device time has passed their end.
				for r.T >= goT+int64(read+1)*sec && !settled {
					from, to := goT+int64(read)*sec, goT+int64(read+1)*sec
					rpm, ok := estimate.Rate(counts, from, to, PreflightPPR)
					if !ok { // the first record came after the start of this second: read from there
						rpm, ok = estimate.Rate(counts, counts.T[0], to, PreflightPPR)
					}
					if !ok {
						rpm = 0
					}
					res.Readings = append(res.Readings, rpm)
					read++
					if read >= 2 && to-goT >= settleMinUS && math.Abs(rpm-prev) <= math.Max(preflightNoise, preflightRel*math.Max(rpm, prev)) {
						settled, settleEnd = true, to
						res.Settled, res.SettleS = true, time.Duration((to-goT)*int64(time.Microsecond)).Seconds()
					}
					prev = rpm
					if !settled && to-goT >= settleMaxUS {
						failSettle = true
						break
					}
				}
				if failSettle {
					decided = true
					break
				}
				if settled && r.T >= settleEnd+winUS {
					if rpm, ok := estimate.Rate(counts, settleEnd, settleEnd+winUS, PreflightPPR); ok {
						res.RPM = rpm
					}
					judged, decided = true, true
					break
				}
			}
		}
	}

	// End the hold with X, which holds 100 % until the plan is queued, or the preflight fails.
	if err := b.Abort("preflight done"); err != nil {
		return res, b.invalid(-1, "the preflight hold could not be ended: %v", err)
	}
	for i := range res.Others {
		if i != o.Port-1 && nrec > 0 {
			res.Others[i] = last[i] - first[i]
		}
	}

	var why []string
	switch {
	case failSettle:
		res.Why = "settle"
		why = append(why, fmt.Sprintf("port %d did not settle within %s at 100 %% (1 s readings: %s rpm)", o.Port, o.SettleMax, rpmList(res.Readings)))
	case judged && !inBand(res.RPM, res.Band):
		res.Why = "band"
		why = append(why, fmt.Sprintf("port %d reads %.0f rpm at 100 %%, outside %.0f..%.0f rpm (is the fan on this port, and is it the --base fan?)", o.Port, res.RPM, res.Band[0], res.Band[1]))
	}
	for i, n := range res.Others {
		if i != o.Port-1 && n != 0 {
			if res.Why == "" {
				res.Why = "others"
			}
			why = append(why, fmt.Sprintf("port %d counted %d pulses during the preflight, but only port %d is measured", i+1, n, o.Port))
		}
	}
	res.Pass = len(why) == 0 && judged
	res.Msg = strings.Join(why, "; ")
	return res, nil
}

// rpmList renders readings for a message: at most the last 8, rounded.
func rpmList(r []float64) string {
	if len(r) > 8 {
		r = r[len(r)-8:]
	}
	parts := make([]string, len(r))
	for i, v := range r {
		parts[i] = fmt.Sprintf("%.0f", v)
	}
	return strings.Join(parts, ", ")
}
