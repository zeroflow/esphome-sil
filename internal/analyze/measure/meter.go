package measure

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/apiclient"
	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

// The codes of a MeterError, the registered apperr codes the command line maps them to.
const (
	CodeBoardUnreachable      = "board_unreachable"
	CodeBoardFirmwareMismatch = "board_firmware_mismatch"
	CodeMeasurementInvalid    = "measurement_invalid"
	CodePlaintextAPI          = "plaintext_api"
	CodeHandshakeRejected     = "handshake_rejected"
)

// The kinds of an Item.
const (
	ItemSamples = "samples"
	ItemEvent   = "event"
	ItemInfo    = "info"
	ItemStock   = "stock"
)

// meterStateBuffer is the capacity of the state channel of the native API connection. The Meter consumer
// drains it continuously, so it only absorbs a burst: a device that is faster than real time (the fake
// device of the tests runs a whole segment at once) or a consumer that stalls for a moment.
const meterStateBuffer = 16384

// MeterOptions tunes DialMeter; the zero value takes every default.
type MeterOptions struct {
	// StaleTimeout is how long the board may send no sample or event line before Next fails with
	// board_unreachable; default 5 s, on the injected clock.
	StaleTimeout time.Duration
	// InfoTimeout is how long DialMeter waits for the info text after subscribing; default 3 s.
	InfoTimeout time.Duration
	// ClientInfo is announced to the board; default "sil-analyze".
	ClientInfo string
}

func (o MeterOptions) withDefaults() MeterOptions {
	if o.StaleTimeout <= 0 {
		o.StaleTimeout = 5 * time.Second
	}
	if o.InfoTimeout <= 0 {
		o.InfoTimeout = 3 * time.Second
	}
	if o.ClientInfo == "" {
		o.ClientInfo = "sil-analyze"
	}
	return o
}

// MeterError is a board that cannot carry a measurement. Code is one of the Code* constants; Msg never holds
// the key, the address or the MAC of the board; Detail is extra machine-readable context (for example the
// plan segment) and may be nil.
type MeterError struct {
	Code   string
	Msg    string
	Detail map[string]any
}

func (e *MeterError) Error() string { return e.Code + ": " + e.Msg }

// Item is one decoded message of the board: Kind selects the field in use. ItemSamples carries the Records
// of one S line, ItemEvent one Event, ItemInfo the (re)published Info, ItemStock the stock reading of the
// fan port Port in RPM.
type Item struct {
	Kind    string
	Records []meterline.Record
	Event   meterline.Event
	Info    meterline.Info
	Port    int
	RPM     float32
}

// slot says what a state key stands for.
type slot struct {
	kind string
	port int // stock sensors only
}

// Meter is a session with a board running the measuring firmware: a Noise connection whose meter entities
// were found by name, the states decoded into Items in the order the board sent them. It is not safe to call
// Next from two goroutines at once; Send and Close may run next to it.
type Meter struct {
	conn   *apiclient.Conn
	clk    clock.Clock
	opt    MeterOptions
	red    redactor
	cmdKey uint32
	byKey  map[uint32]slot
	states <-chan apiproto.State

	mu       sync.Mutex // guards info and dev
	info     meterline.Info
	dev      apiproto.DeviceInfo
	dialing  bool
	pending  []Item
	lastData time.Duration // clock time of the last sample or event line
}

// DialMeter connects to addr (host:port) with the board's 32-byte key, finds the four meter entities and at
// least one stock fan speed sensor by name, subscribes to the states and waits for the info text. A board
// that offers no such entities, or whose info text is not proto 1, is board_firmware_mismatch; a board that
// cannot be reached is board_unreachable; plaintext_api and handshake_rejected keep their names. Every
// failure is a *MeterError except a cancelled ctx, which returns ctx's error. Nothing in an error names the
// address or the MAC.
func DialMeter(ctx context.Context, addr string, key []byte, clk clock.Clock, o MeterOptions) (*Meter, error) {
	o = o.withDefaults()
	m := &Meter{clk: clk, opt: o, red: newRedactor(addr), byKey: map[uint32]slot{}, dialing: true}
	conn, err := apiclient.Dial(ctx, addr, key, clk, apiclient.Options{ClientInfo: o.ClientInfo, StateBuffer: meterStateBuffer})
	if err != nil {
		return nil, m.connError(ctx, err)
	}
	m.conn = conn
	hello := conn.Hello()
	m.red = newRedactor(addr, hello.MAC, hello.ServerName, hello.Name)
	if err := m.setup(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	m.dialing = false
	m.lastData = clk.Now()
	return m, nil
}

// setup finds the entities, subscribes and reads the info text.
func (m *Meter) setup(ctx context.Context) error {
	want := []apiclient.Want{
		{Kind: apiproto.KindText, Name: meterline.EntityCommand},
		{Kind: apiproto.KindTextSensor, Name: meterline.EntitySamples},
		{Kind: apiproto.KindTextSensor, Name: meterline.EntityEvents},
		{Kind: apiproto.KindTextSensor, Name: meterline.EntityInfo},
	}
	found, err := m.conn.Need(ctx, want)
	if err != nil {
		return m.connError(ctx, err)
	}
	m.cmdKey = found[meterline.EntityCommand].Key
	m.byKey[found[meterline.EntitySamples].Key] = slot{kind: ItemSamples}
	m.byKey[found[meterline.EntityEvents].Key] = slot{kind: ItemEvent}
	m.byKey[found[meterline.EntityInfo].Key] = slot{kind: ItemInfo}

	ents, err := m.conn.Entities(ctx)
	if err != nil {
		return m.connError(ctx, err)
	}
	for port := 1; port <= meterline.Ports; port++ {
		for _, e := range ents {
			if e.Kind == apiproto.KindSensor && e.Name == meterline.EntityStock(port) {
				m.byKey[e.Key] = slot{kind: ItemStock, port: port}
			}
		}
	}
	stock := 0
	for _, s := range m.byKey {
		if s.kind == ItemStock {
			stock++
		}
	}
	if stock == 0 {
		return m.errf(CodeBoardFirmwareMismatch, nil,
			"the board offers no stock fan speed sensor (wanted at least one of sensor %q ... sensor %q), the cross-check channel of the measuring firmware",
			meterline.EntityStock(1), meterline.EntityStock(meterline.Ports))
	}

	if m.states, err = m.conn.SubscribeStates(ctx); err != nil {
		return m.connError(ctx, err)
	}
	if m.dev, err = m.conn.DeviceInfo(ctx); err != nil {
		return m.connError(ctx, err)
	}

	ictx, cancel := clock.WithTimeout(ctx, m.clk, m.opt.InfoTimeout)
	defer cancel()
	m.lastData = m.clk.Now()
	for {
		it, err := m.next(ictx)
		if err != nil {
			if ctx.Err() == nil && clock.TimedOut(ictx) {
				return m.errf(CodeBoardFirmwareMismatch, nil, "the board published no info text within %s", m.opt.InfoTimeout)
			}
			return err
		}
		if it.Kind == ItemInfo {
			return nil
		}
		m.pending = append(m.pending, it)
	}
}

// Info is the last info text the board published.
func (m *Meter) Info() meterline.Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.info
}

// DeviceInfo is what the board reported about itself when dialled. The name and MAC in it are never to be
// written into a recording, a result or a message.
func (m *Meter) DeviceInfo() apiproto.DeviceInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dev
}

// resetStale restarts the stale timer: Abort gives a silent board its whole budget to answer.
func (m *Meter) resetStale() { m.lastData = m.clk.Now() }

// HasStock reports whether the board has a stock fan speed sensor for port (the cross-check channel; the
// 07-04 firmware layout has one on port 1 only).
func (m *Meter) HasStock(port int) bool {
	for _, s := range m.byKey {
		if s.kind == ItemStock && s.port == port {
			return true
		}
	}
	return false
}

// Send writes a command line to the board's command entity.
func (m *Meter) Send(ctx context.Context, line string) error {
	if err := m.conn.TextCommand(ctx, m.cmdKey, line); err != nil {
		return m.connError(ctx, err)
	}
	return nil
}

// Close tells the board the client is leaving; the board then runs its fail-safe (all fans to 100 %).
func (m *Meter) Close() error { return m.conn.Close() }

// Next returns the next item the board sent, in the order it sent them. A missing or empty text state is
// skipped. It fails with board_unreachable when the connection is lost or the board sent no sample or event
// line for StaleTimeout, with measurement_invalid on a malformed line, and with ctx's error when ctx ends.
func (m *Meter) Next(ctx context.Context) (Item, error) {
	if len(m.pending) > 0 {
		it := m.pending[0]
		m.pending = m.pending[1:]
		return it, nil
	}
	return m.next(ctx)
}

func (m *Meter) next(ctx context.Context) (Item, error) {
	for {
		st, err := m.recv(ctx)
		if err != nil {
			return Item{}, err
		}
		it, ok, err := m.decode(st)
		if err != nil {
			return Item{}, err
		}
		if ok {
			return it, nil
		}
	}
}

// recv takes the next state from the connection, waiting at most until the stale deadline.
func (m *Meter) recv(ctx context.Context) (apiproto.State, error) {
	if err := ctx.Err(); err != nil { // a cancelled run does not read on through a backlog
		return apiproto.State{}, err
	}
	select {
	case st, ok := <-m.states:
		if !ok {
			return apiproto.State{}, m.lost(ctx)
		}
		return st, nil
	default:
	}
	if err := ctx.Err(); err != nil {
		return apiproto.State{}, err
	}
	remaining := m.opt.StaleTimeout - (m.clk.Now() - m.lastData)
	if remaining <= 0 {
		return apiproto.State{}, m.stale()
	}
	wctx, cancel := clock.WithTimeout(ctx, m.clk, remaining)
	defer cancel()
	select {
	case st, ok := <-m.states:
		if !ok {
			return apiproto.State{}, m.lost(ctx)
		}
		return st, nil
	case <-wctx.Done():
		if err := ctx.Err(); err != nil {
			return apiproto.State{}, err
		}
		return apiproto.State{}, m.stale()
	}
}

func (m *Meter) stale() error {
	return m.errf(CodeBoardUnreachable, map[string]any{"reason": "stale"}, "no data from the board for %s", m.opt.StaleTimeout)
}

// lost is the error once the state channel is closed: the connection ended.
func (m *Meter) lost(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.conn.Err(); err != nil {
		return m.connError(ctx, err)
	}
	return m.errf(CodeBoardUnreachable, map[string]any{"reason": "closed"}, "the connection to the board was lost")
}

// decode turns one state into an Item; ok is false for a state to skip (an entity that is not the meter's,
// a missing or empty text, a stock reading that is not a number).
func (m *Meter) decode(st apiproto.State) (it Item, ok bool, err error) {
	sl, known := m.byKey[st.Key]
	if !known {
		return Item{}, false, nil
	}
	if sl.kind == ItemStock {
		v := float64(st.Value)
		if st.Kind != apiproto.KindSensor || st.Missing || math.IsNaN(v) || math.IsInf(v, 0) {
			return Item{}, false, nil
		}
		return Item{Kind: ItemStock, Port: sl.port, RPM: st.Value}, true, nil
	}
	if st.Kind != apiproto.KindTextSensor || st.Missing || st.Text == "" {
		return Item{}, false, nil
	}
	switch sl.kind {
	case ItemSamples:
		recs, perr := meterline.ParseSamples(st.Text)
		if perr != nil {
			return Item{}, false, m.badLine("sample line", perr)
		}
		m.lastData = m.clk.Now()
		return Item{Kind: ItemSamples, Records: recs}, true, nil
	case ItemEvent:
		ev, perr := meterline.ParseEvent(st.Text)
		if perr != nil {
			return Item{}, false, m.badLine("event line", perr)
		}
		m.lastData = m.clk.Now()
		return Item{Kind: ItemEvent, Event: ev}, true, nil
	default: // ItemInfo
		in, perr := meterline.ParseInfo(st.Text)
		if perr != nil {
			if m.dialing {
				var le *meterline.LineError
				msg := perr.Error()
				if errors.As(perr, &le) {
					msg = le.Msg
				}
				return Item{}, false, m.errf(CodeBoardFirmwareMismatch, nil, "the info text of the board is not the measuring firmware's: %s", m.clip(msg))
			}
			return Item{}, false, m.badLine("info text", perr)
		}
		m.mu.Lock()
		m.info = in
		m.mu.Unlock()
		return Item{Kind: ItemInfo, Info: in}, true, nil
	}
}

// badLine is the measurement_invalid error of a device line outside the grammar.
func (m *Meter) badLine(what string, err error) error {
	msg := err.Error()
	var le *meterline.LineError
	if errors.As(err, &le) {
		msg = le.Msg
	}
	return m.errf(CodeMeasurementInvalid, map[string]any{"reason": "malformed_line"}, "the board sent a malformed %s: %s", what, m.clip(msg))
}

// clip bounds device-controlled or network-controlled text in a message. It redacts first and cuts
// afterwards: a cut that fell inside the address would leave a fragment the redactor no longer matches.
func (m *Meter) clip(s string) string {
	const max = 160
	s = m.red.apply(s)
	if len(s) > max {
		return s[:max] + "..."
	}
	return s
}

// errf builds a MeterError with the address, host, MAC and name of the board redacted.
func (m *Meter) errf(code string, detail map[string]any, format string, a ...any) *MeterError {
	return &MeterError{Code: code, Msg: m.red.apply(fmt.Sprintf(format, a...)), Detail: detail}
}

// connError maps an error of the native API client to a MeterError; a cancelled ctx is returned as it is.
func (m *Meter) connError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if cerr := ctx.Err(); cerr != nil {
		return cerr
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var pe *apiclient.ProbeError
	if !errors.As(err, &pe) {
		return m.errf(CodeBoardUnreachable, nil, "the connection to the board failed: %s", m.clip(err.Error()))
	}
	detail := map[string]any{"kind": pe.Kind}
	switch pe.Kind {
	case apiclient.KindPlaintextAPI:
		return m.errf(CodePlaintextAPI, detail, "%s", pe.Msg)
	case apiclient.KindHandshakeRejected:
		return m.errf(CodeHandshakeRejected, detail, "%s", pe.Msg)
	case apiclient.KindMissingEntity:
		return m.errf(CodeBoardFirmwareMismatch, detail, "%s", pe.Msg)
	}
	return m.errf(CodeBoardUnreachable, detail, "%s", pe.Msg)
}

// redactor replaces what identifies a board in a message by "<device>".
type redactor struct{ r *strings.Replacer }

// RedactDevice replaces each of secrets (the address, its host part, a MAC; empty ones are ignored) in msg
// by "<device>". The command line uses it for errors that did not come from a Meter.
func RedactDevice(msg string, secrets ...string) string { return newRedactor(secrets...).apply(msg) }

func newRedactor(vals ...string) redactor {
	seen := map[string]bool{}
	var all []string
	add := func(v string) {
		if len(v) >= 3 && !seen[v] { // anything shorter would shred ordinary words in a message
			seen[v] = true
			all = append(all, v)
		}
	}
	for _, v := range vals {
		add(v)
		if host, _, err := net.SplitHostPort(v); err == nil {
			add(host)
		}
		add(strings.ToLower(v))
		add(strings.ToUpper(v))
	}
	// Longest first, so the address goes before its host part.
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && len(all[j]) > len(all[j-1]); j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	args := make([]string, 0, 2*len(all))
	for _, v := range all {
		args = append(args, v, "<device>")
	}
	return redactor{strings.NewReplacer(args...)}
}

func (r redactor) apply(s string) string {
	if r.r == nil {
		return s
	}
	return r.r.Replace(s)
}
