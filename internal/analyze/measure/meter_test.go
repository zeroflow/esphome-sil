package measure

import (
	"context"
	"errors"
	"strings"
	"testing"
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
