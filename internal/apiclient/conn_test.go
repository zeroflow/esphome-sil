package apiclient

import (
	"context"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
	"github.com/zeroflow/esphome-sil/internal/apiclient/apitest"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

// budget bounds every wait of these tests through the injected clock.
const budget = 5 * time.Second

// within returns a context that ends after d on the real clock.
func within(d time.Duration) (context.Context, context.CancelFunc) {
	return clock.WithTimeout(context.Background(), clock.NewReal(), d)
}

// recv waits for one value of ch or fails the test.
func recv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	ctx, cancel := within(budget)
	defer cancel()
	select {
	case v, ok := <-ch:
		if !ok {
			t.Fatalf("%s: channel closed", what)
		}
		return v
	case <-ctx.Done():
		t.Fatalf("%s: nothing within %s", what, budget)
	}
	panic("unreachable")
}

var meterEntities = []apiproto.Entity{
	{Kind: apiproto.KindText, Key: 0x11111111, ObjectID: "meter_command", Name: "Meter Command"},
	{Kind: apiproto.KindTextSensor, Key: 0x22222222, ObjectID: "meter_info", Name: "Meter Info"},
}

// dialMeter starts a fake board offering the meter entities and dials it.
func dialMeter(t *testing.T, o Options, so apitest.ServerOptions) (*Conn, *apitest.Server, *apitest.ServerConn) {
	t.Helper()
	so.Name, so.MAC = "meter", "02aaaaaaaa01"
	if so.Entities == nil {
		so.Entities = meterEntities
	}
	srv := apitest.NewServer(t, testKey, so)
	ctx, cancel := within(budget)
	defer cancel()
	c, err := Dial(ctx, srv.Addr(), testKey, clock.NewReal(), o)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, srv, recv(t, srv.Conns(), "server connection")
}

func TestConnTracer(t *testing.T) {
	c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
	ctx, cancel := within(budget)
	defer cancel()

	if h := c.Hello(); h.ServerName != "meter" || h.MAC != "02aaaaaaaa01" || h.Name != "meter" || h.APIMajor != 1 {
		t.Errorf("hello = %+v", h)
	}
	ents, err := c.Need(ctx, []Want{
		{Kind: apiproto.KindText, Name: "Meter Command"},
		{Kind: apiproto.KindTextSensor, Name: "Meter Info"},
	})
	if err != nil {
		t.Fatalf("Need: %v", err)
	}
	cmd, info := ents["Meter Command"], ents["Meter Info"]
	if cmd.Key != 0x11111111 || info.Key != 0x22222222 {
		t.Fatalf("entities = %+v", ents)
	}

	states, err := c.SubscribeStates(ctx)
	if err != nil {
		t.Fatalf("SubscribeStates: %v", err)
	}
	if m := recv(t, sc.Received(), "subscribe request"); m.Type != apiproto.SubscribeStatesRequest || len(m.Payload) != 0 {
		t.Fatalf("server got %+v, want an empty SubscribeStatesRequest", m)
	}

	if err := sc.Send(apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(info.Key, "proto=1", false)); err != nil {
		t.Fatal(err)
	}
	st := recv(t, states, "text sensor state")
	if st.Kind != apiproto.KindTextSensor || st.Key != info.Key || st.Text != "proto=1" || st.Missing {
		t.Errorf("state = %+v", st)
	}

	if err := c.TextCommand(ctx, cmd.Key, "I"); err != nil {
		t.Fatalf("TextCommand: %v", err)
	}
	m := recv(t, sc.Received(), "text command")
	if m.Type != apiproto.TextCommandRequest {
		t.Fatalf("server got type %d, want %d", m.Type, apiproto.TextCommandRequest)
	}
	key, s, err := apiproto.DecodeTextCommand(m.Payload)
	if err != nil || key != cmd.Key || s != "I" {
		t.Errorf("command = %#x %q %v, want %#x \"I\"", key, s, err, cmd.Key)
	}
}
