package apiclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

// Kinds of ProbeError that only the long-lived client produces.
const (
	// KindClosed: the peer or Close ended the connection.
	KindClosed = "closed"
	// KindMissingEntity: the board does not offer a wanted entity.
	KindMissingEntity = "missing_entity"
)

// maxText is the longest text command (bytes) a text entity accepts.
const maxText = 255

// Defaults of Options.
const (
	defaultDialTimeout    = 5 * time.Second
	defaultRequestTimeout = 5 * time.Second
	defaultMaxMessage     = 32768 // ESP32 MAX_MESSAGE_SIZE
	defaultStateBuffer    = 1024
	defaultClientInfo     = "sil-analyze"
)

// Options tunes Dial; the zero value takes every default.
type Options struct {
	ClientInfo     string        // HelloRequest.client_info; default "sil-analyze"
	DialTimeout    time.Duration // connect, handshake and hello; default 5 s
	RequestTimeout time.Duration // one request/answer round, one write, Close; default 5 s
	MaxMessage     int           // longest message accepted; default 32768
	StateBuffer    int           // capacity of the states channel; default 1024
}

func (o Options) withDefaults() Options {
	if o.ClientInfo == "" {
		o.ClientInfo = defaultClientInfo
	}
	if o.DialTimeout <= 0 {
		o.DialTimeout = defaultDialTimeout
	}
	if o.RequestTimeout <= 0 {
		o.RequestTimeout = defaultRequestTimeout
	}
	if o.MaxMessage <= 0 {
		o.MaxMessage = defaultMaxMessage
	}
	if o.StateBuffer <= 0 {
		o.StateBuffer = defaultStateBuffer
	}
	return o
}

// Want names an entity a caller needs: its kind (apiproto.Kind*) and its
// exact name.
type Want struct {
	Kind string
	Name string
}

const (
	listNone = iota
	listRequested
	listDone
)

// Conn is a long-lived Noise-encrypted native API connection. One reader
// goroutine decrypts and dispatches every inbound message and answers pings
// and disconnects itself; any number of goroutines may call the methods.
// Writes are serialised by one mutex so the nonce order is the wire order.
type Conn struct {
	nc    net.Conn
	sess  *session
	clk   clock.Clock
	opt   Options
	hello Hello

	wmu sync.Mutex // encrypt and write

	done     chan struct{} // closed when the connection is over
	readFin  chan struct{} // closed when the reader goroutine has exited
	failOnce sync.Once
	err      error // set before done closes
	closing  atomic.Bool
	discResp chan struct{} // closed on the peer's DisconnectResponse
	discOnce sync.Once

	mu         sync.Mutex // guards the fields below
	readerDone bool
	listState  int
	listing    []apiproto.Entity
	listed     chan struct{} // closed when the entity list is complete
	states     chan apiproto.State
	logs       chan apiproto.Log
	diWait     chan struct{} // closed by the reader when the DeviceInfo answer arrives
	devInfo    apiproto.DeviceInfo

	diMu        sync.Mutex // one DeviceInfo request at a time
	droppedLogs atomic.Uint64
}

// Dial connects to addr (host:port), runs the Noise handshake with the raw
// 32-byte pre-shared key and the Hello exchange, and starts the reader. There
// is no plaintext fallback. A cancelled ctx returns ctx's error; every other
// failure is a *ProbeError.
func Dial(ctx context.Context, addr string, key []byte, clk clock.Clock, o Options) (*Conn, error) {
	if len(key) != keyLen {
		return nil, perr(KindProtocol, "the API key must decode to %d bytes", keyLen)
	}
	o = o.withDefaults()
	dctx, cancel := clock.WithTimeout(ctx, clk, o.DialTimeout)
	defer cancel()

	nc, err := (&net.Dialer{}).DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, classifyWithin(ctx, dctx, err, KindDial, o.DialTimeout)
	}
	// Cancellation (or the dial budget) unblocks reads and writes.
	stop := context.AfterFunc(dctx, func() { _ = nc.Close() })
	_ = nc.SetDeadline(clk.Deadline(o.DialTimeout))

	sh, sess, err := handshake(nc, key)
	var hr apiproto.Hello
	if err == nil {
		hr, err = helloExchange(nc, sess, o.ClientInfo, o.MaxMessage)
	}
	if err == nil && !stop() {
		err = dctx.Err() // the budget ended while the exchange finished
	}
	if err != nil {
		stop()
		_ = nc.Close()
		return nil, classifyWithin(ctx, dctx, err, KindProtocol, o.DialTimeout)
	}
	_ = nc.SetDeadline(time.Time{}) // the device's keepalive governs a dead link

	c := &Conn{
		nc:   nc,
		sess: sess,
		clk:  clk,
		opt:  o,
		hello: Hello{
			ServerName: sh.name, MAC: sh.mac,
			APIMajor: hr.Major, APIMinor: hr.Minor,
			ServerInfo: hr.ServerInfo, Name: hr.Name,
		},
		done:     make(chan struct{}),
		readFin:  make(chan struct{}),
		discResp: make(chan struct{}),
		listed:   make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

// Hello is what the firmware reported while connecting.
func (c *Conn) Hello() Hello { return c.hello }

// Done is closed when the connection is over, whatever the reason.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is nil while the connection is open and the reason it ended afterwards:
// a *ProbeError of kind closed when the peer or Close ended it.
func (c *Conn) Err() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}

// fail ends the connection with err; only the first call counts.
func (c *Conn) fail(err error) {
	c.failOnce.Do(func() {
		c.err = err
		close(c.done)
		_ = c.nc.Close()
	})
}

func (c *Conn) isDone() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// Close tells the board it is leaving (DisconnectRequest), waits at most
// Options.RequestTimeout for the answer and closes the connection, so the
// board sees a clean disconnect. A second call returns nil once the first has
// finished.
func (c *Conn) Close() error {
	if !c.closing.CompareAndSwap(false, true) {
		<-c.readFin
		return nil
	}
	if !c.isDone() && c.send(apiproto.DisconnectRequest, nil) == nil {
		rctx, cancel := clock.WithTimeout(context.Background(), c.clk, c.opt.RequestTimeout)
		select {
		case <-c.discResp:
		case <-c.done:
		case <-rctx.Done():
		}
		cancel()
	}
	c.fail(perr(KindClosed, "the connection was closed by the client"))
	<-c.readFin
	return nil
}

// send encrypts and writes one message under the write mutex. A failed write
// leaves the encrypted stream in an unknown state, so it ends the connection.
func (c *Conn) send(typ uint16, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.isDone() {
		return c.err
	}
	_ = c.nc.SetWriteDeadline(c.clk.Deadline(c.opt.RequestTimeout))
	if err := c.sess.write(c.nc, typ, payload); err != nil {
		e := c.ioErr(err)
		c.fail(e)
		return e
	}
	return nil
}

// ioErr maps a transport failure to a *ProbeError.
func (c *Conn) ioErr(err error) error {
	var pe *ProbeError
	switch {
	case errors.As(err, &pe):
		return pe
	case errors.Is(err, os.ErrDeadlineExceeded):
		return perr(KindTimeout, "the board did not take the data within %s", c.opt.RequestTimeout)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed):
		return perr(KindClosed, "the board closed the connection")
	default:
		return perr(KindClosed, "the connection failed: %s", scrub(err))
	}
}

// await waits for ready, the end of the connection, ctx or the request
// budget.
func (c *Conn) await(ctx context.Context, ready <-chan struct{}) error {
	rctx, cancel := clock.WithTimeout(ctx, c.clk, c.opt.RequestTimeout)
	defer cancel()
	select {
	case <-ready:
		return nil
	case <-c.done:
		select {
		case <-ready:
			return nil
		default:
		}
		return c.err
	case <-rctx.Done():
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return perr(KindTimeout, "no answer within %s", c.opt.RequestTimeout)
	}
}

// readLoop is the reader goroutine.
func (c *Conn) readLoop() {
	defer close(c.readFin)
	defer c.readerExit()
	for {
		typ, payload, err := c.sess.read(c.nc, c.opt.MaxMessage)
		if err != nil {
			c.fail(c.ioErr(err))
			return
		}
		if err := c.dispatch(typ, payload); err != nil {
			c.fail(err)
			return
		}
		if c.isDone() {
			return
		}
	}
}

// readerExit closes the channels handed to callers.
func (c *Conn) readerExit() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readerDone = true
	if c.states != nil {
		close(c.states)
	}
	if c.logs != nil {
		close(c.logs)
	}
}

// dispatch handles one inbound message; a non-nil error ends the connection.
func (c *Conn) dispatch(typ uint16, payload []byte) error {
	switch {
	case typ == apiproto.PingRequest:
		return c.send(apiproto.PingResponse, nil)
	case typ == apiproto.DisconnectRequest:
		_ = c.send(apiproto.DisconnectResponse, nil)
		return perr(KindClosed, "the board ended the connection")
	case typ == apiproto.DisconnectResponse:
		if !c.closing.Load() {
			return perr(KindClosed, "the board ended the connection")
		}
		c.discOnce.Do(func() { close(c.discResp) })
	case apiproto.IsListEntity(typ):
		e, err := apiproto.DecodeEntity(typ, payload)
		if err != nil {
			return perr(KindProtocol, "malformed entity description: %v", err)
		}
		c.mu.Lock()
		if c.listState == listRequested {
			c.listing = append(c.listing, e)
		}
		c.mu.Unlock()
	case typ == apiproto.ListEntitiesDoneResponse:
		c.mu.Lock()
		if c.listState == listRequested {
			c.listState = listDone
			close(c.listed)
		}
		c.mu.Unlock()
	case apiproto.IsState(typ):
		st, err := apiproto.DecodeState(typ, payload)
		if err != nil {
			return perr(KindProtocol, "malformed state message: %v", err)
		}
		c.mu.Lock()
		ch := c.states
		c.mu.Unlock()
		if ch != nil {
			select {
			case ch <- st:
			default:
				// The measurement layer counts on seeing every state or
				// failing: a full buffer ends the connection, nothing is dropped.
				return perr(KindProtocol, "the state buffer of %d is full: the reader of the states channel is too slow", cap(ch))
			}
		}
	case typ == apiproto.DeviceInfoResponse:
		d, err := apiproto.DecodeDeviceInfo(payload)
		if err != nil {
			return perr(KindProtocol, "malformed device info: %v", err)
		}
		c.mu.Lock()
		if c.diWait != nil {
			c.devInfo = d
			close(c.diWait)
			c.diWait = nil
		}
		c.mu.Unlock()
	case typ == apiproto.SubscribeLogsResponse:
		l, err := apiproto.DecodeLog(payload)
		if err != nil {
			return perr(KindProtocol, "malformed log message: %v", err)
		}
		c.mu.Lock()
		ch := c.logs
		c.mu.Unlock()
		if ch != nil {
			select {
			case ch <- l:
			default:
				c.droppedLogs.Add(1) // logs are diagnostics: never worth ending a measurement
			}
		}
	}
	return nil
}

// Entities lists the board's entities. The list is requested on the first
// call and kept; later calls return the same list.
func (c *Conn) Entities(ctx context.Context) ([]apiproto.Entity, error) {
	c.mu.Lock()
	first := c.listState == listNone
	if first {
		c.listState = listRequested
	}
	c.mu.Unlock()
	if first {
		if err := c.send(apiproto.ListEntitiesRequest, nil); err != nil {
			return nil, err
		}
	}
	if err := c.await(ctx, c.listed); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.listing), nil
}

// Need finds the wanted entities by kind and exact name (case-sensitive
// UTF-8 bytes, no normalisation, no trimming) and returns them by name, so
// the names in want must be unique. Every missing one is reported in a single
// missing_entity error that also lists what the board offered.
func (c *Conn) Need(ctx context.Context, want []Want) (map[string]apiproto.Entity, error) {
	for i, w := range want {
		if slices.ContainsFunc(want[:i], func(o Want) bool { return o.Name == w.Name }) {
			return nil, perr(KindProtocol, "Need: the name %q is wanted twice", w.Name)
		}
	}
	ents, err := c.Entities(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]apiproto.Entity, len(want))
	var missing []Want
	for _, w := range want {
		i := slices.IndexFunc(ents, func(e apiproto.Entity) bool { return e.Kind == w.Kind && e.Name == w.Name })
		if i < 0 {
			missing = append(missing, w)
			continue
		}
		out[w.Name] = ents[i]
	}
	if len(missing) > 0 {
		return nil, missingError(missing, ents)
	}
	return out, nil
}

func missingError(missing []Want, offered []apiproto.Entity) error {
	var m, o []string
	for _, w := range missing {
		m = append(m, fmt.Sprintf("%s %q", w.Kind, w.Name))
	}
	if len(offered) == 0 {
		return perr(KindMissingEntity, "the board does not offer %s; it offers no entity", strings.Join(m, ", "))
	}
	for _, e := range offered {
		o = append(o, fmt.Sprintf("%s %q", e.Kind, e.Name))
	}
	return perr(KindMissingEntity, "the board does not offer %s; it offers %s", strings.Join(m, ", "), strings.Join(o, ", "))
}

// SubscribeStates subscribes to state changes and returns the channel they
// arrive on; it is closed when the connection ends.
func (c *Conn) SubscribeStates(ctx context.Context) (<-chan apiproto.State, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.readerDone {
		c.mu.Unlock()
		return nil, c.err
	}
	if c.states != nil {
		ch := c.states
		c.mu.Unlock()
		return ch, nil
	}
	ch := make(chan apiproto.State, c.opt.StateBuffer)
	c.states = ch
	c.mu.Unlock()
	if err := c.send(apiproto.SubscribeStatesRequest, nil); err != nil {
		return nil, err
	}
	return ch, nil
}

// TextCommand sets the text entity with the given key. The text is limited
// to 255 bytes (bytes, not characters); a longer one is refused before
// anything is sent.
func (c *Conn) TextCommand(ctx context.Context, key uint32, s string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(s) > maxText {
		return perr(KindProtocol, "a text command is limited to %d bytes, this one has %d", maxText, len(s))
	}
	return c.send(apiproto.TextCommandRequest, apiproto.EncodeTextCommand(key, s))
}

// ButtonPress presses the button entity with the given key.
func (c *Conn) ButtonPress(ctx context.Context, key uint32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.send(apiproto.ButtonCommandRequest, apiproto.EncodeButtonCommand(key))
}

// NumberCommand sets the number entity with the given key.
func (c *Conn) NumberCommand(ctx context.Context, key uint32, v float32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.send(apiproto.NumberCommandRequest, apiproto.EncodeNumberCommand(key, v))
}

// DeviceInfo asks the board for its device info.
func (c *Conn) DeviceInfo(ctx context.Context) (apiproto.DeviceInfo, error) {
	if err := ctx.Err(); err != nil {
		return apiproto.DeviceInfo{}, err
	}
	c.diMu.Lock()
	defer c.diMu.Unlock()
	ready := make(chan struct{})
	c.mu.Lock()
	c.diWait = ready
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.diWait = nil
		c.mu.Unlock()
	}()
	if err := c.send(apiproto.DeviceInfoRequest, nil); err != nil {
		return apiproto.DeviceInfo{}, err
	}
	if err := c.await(ctx, ready); err != nil {
		return apiproto.DeviceInfo{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.devInfo, nil
}

// SubscribeLogs asks the board to stream its log at level (5 is DEBUG) and
// returns the channel the lines arrive on; it is closed when the connection
// ends. Logs are diagnostics: when the consumer is too slow a line is dropped
// and counted (DroppedLogs) instead of ending the connection. A second call
// changes the level and returns the same channel.
func (c *Conn) SubscribeLogs(ctx context.Context, level uint32) (<-chan apiproto.Log, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.readerDone {
		c.mu.Unlock()
		return nil, c.err
	}
	if c.logs == nil {
		c.logs = make(chan apiproto.Log, c.opt.StateBuffer)
	}
	ch := c.logs
	c.mu.Unlock()
	if err := c.send(apiproto.SubscribeLogsRequest, apiproto.EncodeSubscribeLogs(level, false)); err != nil {
		return nil, err
	}
	return ch, nil
}

// DroppedLogs is the number of log lines dropped because the consumer of the
// SubscribeLogs channel was too slow.
func (c *Conn) DroppedLogs() uint64 { return c.droppedLogs.Load() }
