package apiclient

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"slices"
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
		hr, err = helloExchange(nc, sess, o.ClientInfo)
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

// Close ends the connection. A second call returns nil.
func (c *Conn) Close() error {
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
		typ, payload, err := c.sess.read(c.nc)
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
			case <-c.done:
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

// Need finds the wanted entities by kind and exact name and returns them by
// name. Every missing one is reported in a single missing_entity error.
func (c *Conn) Need(ctx context.Context, want []Want) (map[string]apiproto.Entity, error) {
	ents, err := c.Entities(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]apiproto.Entity, len(want))
	for _, w := range want {
		i := slices.IndexFunc(ents, func(e apiproto.Entity) bool { return e.Kind == w.Kind && e.Name == w.Name })
		if i < 0 {
			return nil, perr(KindMissingEntity, "%s %q not found", w.Kind, w.Name)
		}
		out[w.Name] = ents[i]
	}
	return out, nil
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

// TextCommand sets the text entity with the given key.
func (c *Conn) TextCommand(ctx context.Context, key uint32, s string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.send(apiproto.TextCommandRequest, apiproto.EncodeTextCommand(key, s))
}

// Stubs of the methods beyond the tracer path; the behaviour follows.

func (c *Conn) DeviceInfo(ctx context.Context) (apiproto.DeviceInfo, error) {
	return apiproto.DeviceInfo{}, perr(KindProtocol, "not implemented")
}

func (c *Conn) SubscribeLogs(ctx context.Context, level uint32) (<-chan apiproto.Log, error) {
	return nil, perr(KindProtocol, "not implemented")
}

func (c *Conn) ButtonPress(ctx context.Context, key uint32) error {
	return perr(KindProtocol, "not implemented")
}

func (c *Conn) NumberCommand(ctx context.Context, key uint32, v float32) error {
	return perr(KindProtocol, "not implemented")
}
