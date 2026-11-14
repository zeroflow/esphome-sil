package apiclient

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"sync"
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

// noKey fails the test if err carries the pre-shared key in any form.
func noKey(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	msg := err.Error()
	for _, leak := range []string{string(testKey), base64.StdEncoding.EncodeToString(testKey), hex.EncodeToString(testKey)} {
		if strings.Contains(msg, leak) {
			t.Errorf("the key leaked into the error %q", msg)
		}
	}
}

// wantKind asserts the kind of err and that it does not leak the key.
func wantKind(t *testing.T, err error, kind string) {
	t.Helper()
	if kindOf(err) != kind {
		t.Fatalf("err = %v, want kind %s", err, kind)
	}
	noKey(t, err)
}

// waitDone waits for the connection to end.
func waitDone(t *testing.T, c *Conn, d time.Duration) {
	t.Helper()
	ctx, cancel := within(d)
	defer cancel()
	select {
	case <-c.Done():
	case <-ctx.Done():
		t.Fatalf("the connection did not end within %s", d)
	}
}

func TestConnPing(t *testing.T) {
	c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
	ctx, cancel := within(60 * time.Second)
	defer cancel()
	clk := clock.NewReal()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := c.TextCommand(ctx, 0x11111111, "I"); err != nil {
					return
				}
				// Steady write load, not a spin that starves the scheduler on one CPU.
				if err := clk.Sleep(ctx, 200*time.Microsecond); err != nil {
					return
				}
			}
		}()
	}
	defer func() {
		close(stop)
		wg.Wait()
	}()

	for i := range 100 {
		if err := sc.Ping(); err != nil {
			t.Fatalf("ping %d: %v", i, err)
		}
		pctx, pcancel := within(time.Second)
		answered := false
		for !answered {
			select {
			case m, ok := <-sc.Received():
				if !ok {
					pcancel()
					t.Fatalf("ping %d: the connection ended", i)
				}
				answered = m.Type == apiproto.PingResponse
			case <-pctx.Done():
				pcancel()
				t.Fatalf("ping %d: no PingResponse within 1s while commands are written", i)
			}
		}
		pcancel()
	}
}

func TestConnDisconnect(t *testing.T) {
	c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
	if err := sc.Send(apiproto.DisconnectRequest, nil); err != nil {
		t.Fatal(err)
	}
	if m := recv(t, sc.Received(), "disconnect answer"); m.Type != apiproto.DisconnectResponse {
		t.Fatalf("server got type %d, want DisconnectResponse", m.Type)
	}
	waitDone(t, c, budget)
	wantKind(t, c.Err(), KindClosed)
	ctx, cancel := within(budget)
	defer cancel()
	wantKind(t, c.TextCommand(ctx, 1, "x"), KindClosed)
	if _, err := c.SubscribeStates(ctx); kindOf(err) != KindClosed {
		t.Errorf("SubscribeStates after the end: %v, want closed", err)
	}
}

func TestConnClose(t *testing.T) {
	t.Run("sends a DisconnectRequest and waits for the answer", func(t *testing.T) {
		clk := clock.NewReal()
		c, _, sc := dialMeter(t, Options{RequestTimeout: 3 * time.Second}, apitest.ServerOptions{})
		start := clk.Now()
		if err := c.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if took := clk.Now() - start; took > 2500*time.Millisecond {
			t.Errorf("Close took %s although the board answered", took)
		}
		if m := recv(t, sc.Received(), "disconnect request"); m.Type != apiproto.DisconnectRequest {
			t.Errorf("server got type %d, want DisconnectRequest", m.Type)
		}
		select {
		case <-c.Done():
		default:
			t.Error("Done is not closed after Close")
		}
		wantKind(t, c.Err(), KindClosed)
	})
	t.Run("a second call returns nil", func(t *testing.T) {
		c, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{})
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		if err := c.Close(); err != nil {
			t.Errorf("second Close: %v", err)
		}
	})
	t.Run("concurrent calls", func(t *testing.T) {
		c, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{})
		var wg sync.WaitGroup
		for range 5 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := c.Close(); err != nil {
					t.Errorf("Close: %v", err)
				}
			}()
		}
		wg.Wait()
	})
	t.Run("waits at most RequestTimeout for a silent peer", func(t *testing.T) {
		clk := clock.NewReal()
		c, _, _ := dialMeter(t, Options{RequestTimeout: 300 * time.Millisecond}, apitest.ServerOptions{NoDisconnectAnswer: true})
		start := clk.Now()
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		took := clk.Now() - start
		if took < 250*time.Millisecond || took > 3*time.Second {
			t.Errorf("Close took %s, want about 300ms", took)
		}
	})
	t.Run("while a read is blocked", func(t *testing.T) {
		c, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{})
		done := make(chan error, 1)
		go func() { done <- c.Close() }()
		if err := recv(t, done, "Close"); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	t.Run("after the peer closed", func(t *testing.T) {
		c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
		sc.Close()
		waitDone(t, c, budget)
		wantKind(t, c.Err(), KindClosed)
		if err := c.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
}

func TestConnRefuses(t *testing.T) {
	dial := func(so apitest.ServerOptions, key []byte, o Options) error {
		so.Name, so.MAC = "meter", "02aaaaaaaa01"
		srv := apitest.NewServer(t, testKey, so)
		ctx, cancel := within(budget)
		defer cancel()
		c, err := Dial(ctx, srv.Addr(), key, clock.NewReal(), o)
		if err == nil {
			_ = c.Close()
		}
		return err
	}
	t.Run("plaintext API", func(t *testing.T) {
		wantKind(t, dial(apitest.ServerOptions{Plaintext: true}, testKey, Options{}), KindPlaintextAPI)
	})
	t.Run("rejected handshake", func(t *testing.T) {
		wantKind(t, dial(apitest.ServerOptions{RejectHandshake: true}, testKey, Options{}), KindHandshakeRejected)
	})
	t.Run("wrong key", func(t *testing.T) {
		wrong := []byte("ffffffffffffffffffffffffffffffff")
		err := dial(apitest.ServerOptions{}, wrong, Options{})
		wantKind(t, err, KindHandshakeRejected)
		if strings.Contains(err.Error(), string(wrong)) {
			t.Errorf("the key leaked into %q", err)
		}
	})
	t.Run("short key", func(t *testing.T) {
		wantKind(t, dial(apitest.ServerOptions{}, []byte("short"), Options{}), KindProtocol)
	})
	t.Run("closed port", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		ln.Close()
		ctx, cancel := within(budget)
		defer cancel()
		_, err = Dial(ctx, addr, testKey, clock.NewReal(), Options{})
		wantKind(t, err, KindDial)
	})
	t.Run("silent peer times out", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				defer c.Close()
			}
		}()
		ctx, cancel := within(budget)
		defer cancel()
		_, err = Dial(ctx, ln.Addr().String(), testKey, clock.NewReal(), Options{DialTimeout: 300 * time.Millisecond})
		wantKind(t, err, KindTimeout)
	})
	t.Run("cancelled context", func(t *testing.T) {
		srv := apitest.NewServer(t, testKey, apitest.ServerOptions{Name: "meter", MAC: "02aaaaaaaa01"})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := Dial(ctx, srv.Addr(), testKey, clock.NewReal(), Options{}); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	})

	violations := []struct {
		name string
		o    Options
		so   apitest.ServerOptions
		act  func(t *testing.T, c *Conn, sc *apitest.ServerConn)
	}{
		{"length field beyond the frame", Options{}, apitest.ServerOptions{}, func(t *testing.T, c *Conn, sc *apitest.ServerConn) {
			// TextSensorState (27) declaring 100 bytes in a frame that holds 2.
			if err := sc.SendPlain([]byte{0x00, 0x1b, 0x00, 0x64, 1, 2}); err != nil {
				t.Fatal(err)
			}
		}},
		{"message over MaxMessage", Options{MaxMessage: 64}, apitest.ServerOptions{}, func(t *testing.T, c *Conn, sc *apitest.ServerConn) {
			if err := sc.Send(1000, make([]byte, 100)); err != nil {
				t.Fatal(err)
			}
		}},
		{"5000 byte entity name", Options{}, apitest.ServerOptions{
			Entities: []apiproto.Entity{{Kind: apiproto.KindText, Key: 1, ObjectID: "x", Name: strings.Repeat("n", 5000)}},
		}, func(t *testing.T, c *Conn, sc *apitest.ServerConn) {
			ctx, cancel := within(budget)
			defer cancel()
			_, err := c.Entities(ctx)
			wantKind(t, err, KindProtocol)
		}},
		{"full states buffer", Options{StateBuffer: 2}, apitest.ServerOptions{}, func(t *testing.T, c *Conn, sc *apitest.ServerConn) {
			ctx, cancel := within(budget)
			defer cancel()
			if _, err := c.SubscribeStates(ctx); err != nil {
				t.Fatal(err)
			}
			for i := range 10 {
				// The client ends the connection at the third state; later sends may fail.
				_ = sc.Send(apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(2, "s"+string(rune('a'+i)), false))
			}
		}},
	}
	for _, v := range violations {
		t.Run(v.name, func(t *testing.T) {
			c, _, sc := dialMeter(t, v.o, v.so)
			v.act(t, c, sc)
			waitDone(t, c, 2*time.Second)
			wantKind(t, c.Err(), KindProtocol)
		})
	}

	t.Run("a full states buffer keeps what it holds and closes the channel", func(t *testing.T) {
		c, _, sc := dialMeter(t, Options{StateBuffer: 2}, apitest.ServerOptions{})
		ctx, cancel := within(budget)
		defer cancel()
		states, err := c.SubscribeStates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 10 {
			_ = sc.Send(apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(2, string(rune('a'+i)), false))
		}
		waitDone(t, c, 2*time.Second)
		var got []string
		for st := range states {
			got = append(got, st.Text)
		}
		if strings.Join(got, "") != "ab" {
			t.Errorf("buffered states = %v, want a and b (no silent drop in between)", got)
		}
	})
}

func TestConnNeed(t *testing.T) {
	offered := []apiproto.Entity{
		{Kind: apiproto.KindText, Key: 1, ObjectID: "meter_command", Name: "Meter Command"},
		{Kind: apiproto.KindTextSensor, Key: 2, ObjectID: "meter_info", Name: "Meter Info"},
		{Kind: apiproto.KindNumber, Key: 3, ObjectID: "zaehler", Name: "Zähler"},
	}
	t.Run("found by kind and exact name", func(t *testing.T) {
		c, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{Entities: offered})
		ctx, cancel := within(budget)
		defer cancel()
		got, err := c.Need(ctx, []Want{{apiproto.KindText, "Meter Command"}, {apiproto.KindNumber, "Zähler"}})
		if err != nil {
			t.Fatal(err)
		}
		if got["Meter Command"].Key != 1 || got["Zähler"].Key != 3 || len(got) != 2 {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("two missing names are one error", func(t *testing.T) {
		c, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{Entities: offered})
		ctx, cancel := within(budget)
		defer cancel()
		_, err := c.Need(ctx, []Want{
			{apiproto.KindText, "Meter Command"},
			{apiproto.KindNumber, "Gap Limit"},
			{apiproto.KindButton, "Reset"},
		})
		wantKind(t, err, KindMissingEntity)
		for _, part := range []string{`number "Gap Limit"`, `button "Reset"`, `text "Meter Command"`, `text_sensor "Meter Info"`, `number "Zähler"`} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("error %q lacks %s", err, part)
			}
		}
	})
	for _, c := range []struct {
		name string
		want Want
	}{
		{"a name differing only in case", Want{apiproto.KindText, "meter command"}},
		{"a trailing space", Want{apiproto.KindText, "Meter Command "}},
		{"a decomposed umlaut", Want{apiproto.KindNumber, "Za\u0308hler"}},
		{"the right name of another kind", Want{apiproto.KindTextSensor, "Meter Command"}},
	} {
		t.Run("missing: "+c.name, func(t *testing.T) {
			conn, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{Entities: offered})
			ctx, cancel := within(budget)
			defer cancel()
			_, err := conn.Need(ctx, []Want{c.want})
			wantKind(t, err, KindMissingEntity)
		})
	}
	t.Run("an empty list makes every name missing", func(t *testing.T) {
		c, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{Entities: []apiproto.Entity{}})
		ctx, cancel := within(budget)
		defer cancel()
		ents, err := c.Entities(ctx)
		if err != nil || len(ents) != 0 {
			t.Fatalf("Entities = %v, %v; want an empty list", ents, err)
		}
		_, err = c.Need(ctx, []Want{{apiproto.KindText, "Meter Command"}, {apiproto.KindTextSensor, "Meter Info"}})
		wantKind(t, err, KindMissingEntity)
		for _, part := range []string{`text "Meter Command"`, `text_sensor "Meter Info"`, "no entity"} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("error %q lacks %s", err, part)
			}
		}
	})
}

func TestConnStates(t *testing.T) {
	unhex := func(s string) []byte {
		b, err := hex.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	t.Run("missing, empty and every kind arrive as sent", func(t *testing.T) {
		c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
		ctx, cancel := within(budget)
		defer cancel()
		states, err := c.SubscribeStates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		sends := []struct {
			typ     uint16
			payload []byte
			want    apiproto.State
		}{
			{apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(2, "", true), apiproto.State{Kind: apiproto.KindTextSensor, Key: 2, Missing: true}},
			{apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(2, "", false), apiproto.State{Kind: apiproto.KindTextSensor, Key: 2}},
			{apiproto.SensorStateResponse, apiproto.EncodeSensorState(4, 21.5, false), apiproto.State{Kind: apiproto.KindSensor, Key: 4, Value: 21.5}},
			{apiproto.SensorStateResponse, apiproto.EncodeSensorState(4, 0, true), apiproto.State{Kind: apiproto.KindSensor, Key: 4, Missing: true}},
			{apiproto.SwitchStateResponse, unhex("0d785634121001"), apiproto.State{Kind: apiproto.KindSwitch, Key: 0x12345678, Bool: true}},
			{apiproto.NumberStateResponse, unhex("0d78563412150000003f"), apiproto.State{Kind: apiproto.KindNumber, Key: 0x12345678, Value: 0.5}},
			{apiproto.TextStateResponse, unhex("0d7856341212027879"), apiproto.State{Kind: apiproto.KindText, Key: 0x12345678, Text: "xy"}},
		}
		for _, s := range sends {
			if err := sc.Send(s.typ, s.payload); err != nil {
				t.Fatal(err)
			}
		}
		for i, s := range sends {
			if got := recv(t, states, "state"); got != s.want {
				t.Errorf("state %d = %+v, want %+v", i, got, s.want)
			}
		}
	})
	t.Run("every state arrives, in order", func(t *testing.T) {
		c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
		ctx, cancel := within(budget)
		defer cancel()
		states, err := c.SubscribeStates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		const n = 500
		for i := range n {
			if err := sc.Send(apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(uint32(i+1), "x", false)); err != nil {
				t.Fatal(err)
			}
		}
		for i := range n {
			if got := recv(t, states, "state"); got.Key != uint32(i+1) {
				t.Fatalf("state %d has key %d", i, got.Key)
			}
		}
	})
	t.Run("subscribing twice returns the same channel and asks once", func(t *testing.T) {
		c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
		ctx, cancel := within(budget)
		defer cancel()
		a, err := c.SubscribeStates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		b, err := c.SubscribeStates(ctx)
		if err != nil || a != b {
			t.Fatalf("second SubscribeStates = %v, %v", b, err)
		}
		recv(t, sc.Received(), "subscribe request")
		if err := c.ButtonPress(ctx, 1); err != nil {
			t.Fatal(err)
		}
		if m := recv(t, sc.Received(), "next message"); m.Type != apiproto.ButtonCommandRequest {
			t.Errorf("server got type %d after the first subscribe, want the button command", m.Type)
		}
	})
	t.Run("the channel closes when the connection ends", func(t *testing.T) {
		c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
		ctx, cancel := within(budget)
		defer cancel()
		states, err := c.SubscribeStates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		sc.Close()
		waitDone(t, c, budget)
		ctx2, cancel2 := within(budget)
		defer cancel2()
		select {
		case _, ok := <-states:
			if ok {
				t.Error("unexpected state")
			}
		case <-ctx2.Done():
			t.Error("the states channel stayed open")
		}
	})
}

func TestConnCommands(t *testing.T) {
	c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
	ctx, cancel := within(budget)
	defer cancel()
	golden := []struct {
		name string
		call func() error
		typ  uint16
		hex  string
	}{
		{"number", func() error { return c.NumberCommand(ctx, 0x12345678, 0.5) }, apiproto.NumberCommandRequest, "0d78563412150000003f"},
		{"button", func() error { return c.ButtonPress(ctx, 0x12345678) }, apiproto.ButtonCommandRequest, "0d78563412"},
		{"text", func() error { return c.TextCommand(ctx, 0x12345678, "Q,1,0.5,6000") }, apiproto.TextCommandRequest, "0d78563412120c512c312c302e352c36303030"},
		{"subscribe logs", func() error { _, err := c.SubscribeLogs(ctx, 5); return err }, apiproto.SubscribeLogsRequest, "0805"},
	}
	for _, g := range golden {
		t.Run(g.name, func(t *testing.T) {
			if err := g.call(); err != nil {
				t.Fatal(err)
			}
			m := recv(t, sc.Received(), g.name)
			if m.Type != g.typ || hex.EncodeToString(m.Payload) != g.hex {
				t.Errorf("server got type %d payload %x, want type %d payload %s", m.Type, m.Payload, g.typ, g.hex)
			}
		})
	}
	t.Run("text of 256 bytes is refused before sending", func(t *testing.T) {
		for _, long := range []string{strings.Repeat("x", 256), strings.Repeat("é", 128)} {
			wantKind(t, c.TextCommand(ctx, 1, long), KindProtocol)
		}
		if err := c.ButtonPress(ctx, 7); err != nil {
			t.Fatal(err)
		}
		if m := recv(t, sc.Received(), "after the refusals"); m.Type != apiproto.ButtonCommandRequest {
			t.Errorf("server got type %d, a refused text was sent", m.Type)
		}
		if c.Err() != nil {
			t.Errorf("a refused command ended the connection: %v", c.Err())
		}
	})
	t.Run("text of 255 bytes goes out, counted in bytes", func(t *testing.T) {
		for _, ok := range []string{strings.Repeat("x", 255), strings.Repeat("é", 127) + "a"} {
			if err := c.TextCommand(ctx, 1, ok); err != nil {
				t.Fatalf("255 bytes refused: %v", err)
			}
			m := recv(t, sc.Received(), "text")
			if _, s, err := apiproto.DecodeTextCommand(m.Payload); err != nil || s != ok {
				t.Errorf("server decoded %d bytes, %v", len(s), err)
			}
		}
	})
	t.Run("a cancelled context sends nothing", func(t *testing.T) {
		cctx, ccancel := context.WithCancel(context.Background())
		ccancel()
		if err := c.TextCommand(cctx, 1, "x"); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
		if err := c.ButtonPress(cctx, 1); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	})
}

func TestConnDeviceInfo(t *testing.T) {
	want := apiproto.DeviceInfo{Name: "meter", MAC: "02:AA:AA:AA:AA:01", ESPHomeVersion: "2026.10.1", CompilationTime: "Nov 14 2026", Model: "esp32-c6", FriendlyName: "Meter"}
	c, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{DeviceInfo: want})
	ctx, cancel := within(budget)
	defer cancel()
	got, err := c.DeviceInfo(ctx)
	if err != nil || got != want {
		t.Errorf("DeviceInfo = %+v, %v; want %+v", got, err, want)
	}
}

func TestConnLogs(t *testing.T) {
	c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{})
	ctx, cancel := within(budget)
	defer cancel()
	logs, err := c.SubscribeLogs(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.Send(apiproto.SubscribeLogsResponse, apiproto.EncodeLog(5, []byte("[D][meter:1]: hello"))); err != nil {
		t.Fatal(err)
	}
	if got := recv(t, logs, "log"); got.Level != 5 || got.Message != "[D][meter:1]: hello" {
		t.Errorf("log = %+v", got)
	}
}

func TestConnCancel(t *testing.T) {
	t.Run("cancelled during Entities, the connection stays usable", func(t *testing.T) {
		c, _, sc := dialMeter(t, Options{}, apitest.ServerOptions{HoldEntities: true})
		ctx, cancel := context.WithCancel(context.Background())
		errc := make(chan error, 1)
		go func() {
			_, err := c.Entities(ctx)
			errc <- err
		}()
		if m := recv(t, sc.Received(), "list request"); m.Type != apiproto.ListEntitiesRequest {
			t.Fatalf("server got type %d", m.Type)
		}
		cancel()
		if err := recv(t, errc, "Entities"); !errors.Is(err, context.Canceled) {
			t.Fatalf("Entities err = %v, want context.Canceled", err)
		}
		if c.Err() != nil {
			t.Fatalf("the connection ended: %v", c.Err())
		}

		// The board answers late; a new call gets the list without asking again.
		for _, e := range meterEntities {
			mt, b, err := apiproto.EncodeListEntity(e.Kind, e.Key, e.ObjectID, e.Name)
			if err != nil {
				t.Fatal(err)
			}
			if err := sc.Send(mt, b); err != nil {
				t.Fatal(err)
			}
		}
		if err := sc.Send(apiproto.ListEntitiesDoneResponse, nil); err != nil {
			t.Fatal(err)
		}
		ctx2, cancel2 := within(budget)
		defer cancel2()
		ents, err := c.Entities(ctx2)
		if err != nil || len(ents) != 2 {
			t.Fatalf("Entities = %v, %v", ents, err)
		}
		if err := c.TextCommand(ctx2, ents[0].Key, "I"); err != nil {
			t.Errorf("TextCommand: %v", err)
		}
	})
	t.Run("the request budget ends a wait with a timeout", func(t *testing.T) {
		c, _, sc := dialMeter(t, Options{RequestTimeout: 200 * time.Millisecond}, apitest.ServerOptions{HoldEntities: true})
		ctx, cancel := within(budget)
		defer cancel()
		_, err := c.Entities(ctx)
		wantKind(t, err, KindTimeout)
		recv(t, sc.Received(), "list request")
		if c.Err() != nil {
			t.Errorf("a timed out request ended the connection: %v", c.Err())
		}
	})
	t.Run("an already cancelled context", func(t *testing.T) {
		c, _, _ := dialMeter(t, Options{}, apitest.ServerOptions{})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := c.DeviceInfo(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("DeviceInfo err = %v, want context.Canceled", err)
		}
		if _, err := c.SubscribeStates(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("SubscribeStates err = %v, want context.Canceled", err)
		}
		if _, err := c.SubscribeLogs(ctx, 5); !errors.Is(err, context.Canceled) {
			t.Errorf("SubscribeLogs err = %v, want context.Canceled", err)
		}
	})
}
