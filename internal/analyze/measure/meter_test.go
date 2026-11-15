package measure

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterfake"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

// TestMeterErrorRedactsBeforeClipping: a long error text whose board address straddles the 160-byte cut
// holds no part of the address, because the text is redacted before it is cut.
func TestMeterErrorRedactsBeforeClipping(t *testing.T) {
	const addr = "192.168.77.41:6053"
	m := &Meter{red: newRedactor(addr, nativeMAC)}
	for pad := 140; pad <= 160; pad++ { // every cut position inside and around the address
		text := strings.Repeat("x", pad) + addr + " and a long tail " + strings.Repeat("y", 100)
		err := m.connError(context.Background(), errors.New(text))
		me := meterError(t, err)
		for _, frag := range []string{"192.168", "168.77", "77.41", ":6053", "92.168.77.4"} {
			if strings.Contains(me.Msg, frag) {
				t.Fatalf("pad %d: message holds the address fragment %q: %s", pad, frag, me.Msg)
			}
		}
	}
}

// TestMeterStaleAfterConsumerStall (07-07 finding, point 2): the stale timer is evaluated against the clock
// whenever Next is called, not only while it waits. A consumer that stops reading for longer than the timeout
// while the board is silent is told so by its first Next after the pause, without waiting another timeout:
// the check is not lost by the pause. (What a pause does not catch up on is data the board sent before it went
// silent: the backlog is read first, and each line read restarts the timer.)
func TestMeterStaleAfterConsumerStall(t *testing.T) {
	dev := fakeDevice(t, meterfake.Options{})
	clk := clock.NewManual()
	ctx := testCtx(t, 30*time.Second)
	m, err := DialMeter(ctx, dev.Addr(), meterKey(), clk, MeterOptions{})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer m.Close()
	if _, err := NewNativeBoard(ctx, m, NativeOptions{Port: 1, Board: nativeBoard, Date: "2026-11-14", SampleMS: 100, Batch: 5}); err != nil {
		t.Fatalf("board: %v", err)
	}
	clk.Advance(30 * time.Second) // the consumer reads nothing for 30 s; the idle device sends nothing either
	for {
		if _, err := m.Next(ctx); err != nil {
			me := meterError(t, err)
			if me.Code != CodeBoardUnreachable || me.Detail["reason"] != "stale" {
				t.Fatalf("got %+v, want board_unreachable stale", me)
			}
			return
		}
	}
}
