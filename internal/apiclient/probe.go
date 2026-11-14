// Package apiclient speaks the firmware's encrypted native API. It holds two
// users of one Noise transport (transport.go): the readiness probe that `sil
// up` runs, and the long-lived client (Conn, Dial) that the measuring side
// uses to find entities by name, subscribe to states and send commands.
//
// Only the Noise_NNpsk0 API is spoken. A plaintext answer is refused (kind
// plaintext_api) and there is no fallback: the native API of a bench board is
// never unencrypted. The pre-shared key never appears in an error, a log line
// or a returned value.
//
// A bare TCP connect never counts as ready: another process, or another
// instance whose firmware kept running after losing the port race, can answer
// on the port. Only the instance's own firmware knows its key and reports its
// own name and MAC.
//
// The message codec lives in package apiproto, the in-process fake server for
// tests in package apitest.
package apiclient

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

// AttemptTimeout is the deadline of one probe attempt (dial plus exchange).
const AttemptTimeout = 2 * time.Second

// Kinds of ProbeError.
const (
	KindDial              = "dial"
	KindPlaintextAPI      = "plaintext_api"
	KindHandshakeRejected = "handshake_rejected"
	KindProtocol          = "protocol"
	KindTimeout           = "timeout"
)

// probeClientInfo is the client_info the readiness probe announces.
const probeClientInfo = "sil"

// Hello is what the firmware reported: the name and MAC of the server hello
// frame (sent before the handshake) and the HelloResponse fields.
type Hello struct {
	ServerName string // from the server hello frame
	MAC        string // from the server hello frame, as the firmware printed it
	APIMajor   uint32
	APIMinor   uint32
	ServerInfo string // HelloResponse.server_info
	Name       string // HelloResponse.name
}

// ProbeError is a failed probe attempt or client call. The key never appears
// in it.
type ProbeError struct {
	// Kind is dial|plaintext_api|handshake_rejected|protocol|timeout for the
	// probe, plus closed|missing_entity for the long-lived client.
	Kind string
	Msg  string
}

func (e *ProbeError) Error() string { return e.Kind + ": " + e.Msg }

func perr(kind, format string, args ...any) *ProbeError {
	return &ProbeError{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

// Probe performs one attempt against addr (host:port) with the raw 32-byte
// pre-shared key. The attempt has a deadline of AttemptTimeout on clk. A
// cancelled ctx returns ctx's error; every other failure is a *ProbeError.
func Probe(ctx context.Context, addr string, key []byte, clk clock.Clock) (Hello, error) {
	if len(key) != keyLen {
		return Hello{}, perr(KindProtocol, "the API key must decode to %d bytes", keyLen)
	}
	actx, cancel := clock.WithTimeout(ctx, clk, AttemptTimeout)
	defer cancel()

	conn, err := (&net.Dialer{}).DialContext(actx, "tcp", addr)
	if err != nil {
		return Hello{}, classify(ctx, actx, err, KindDial)
	}
	defer conn.Close()
	// Cancellation (or the attempt budget) unblocks reads and writes.
	defer context.AfterFunc(actx, func() { _ = conn.Close() })()
	_ = conn.SetDeadline(clk.Deadline(AttemptTimeout))

	sh, sess, err := handshake(conn, key)
	var h Hello
	if err == nil {
		h, err = helloExchange(conn, sess, probeClientInfo, maxFramePayload)
	}
	if err != nil {
		return Hello{}, classify(ctx, actx, err, KindProtocol)
	}
	h.ServerName, h.MAC = sh.name, sh.mac
	return h, nil
}

// classify maps a probe failure to ctx's error (caller cancelled), a timeout
// or a ProbeError of the given default kind.
func classify(parent, attempt context.Context, err error, kind string) error {
	return classifyWithin(parent, attempt, err, kind, AttemptTimeout)
}

func scrub(err error) string { return strings.TrimSpace(err.Error()) }

// parseHelloResponse reads fields 1 major, 2 minor (varints) and 3
// server_info, 4 name (strings) into h; other fields are skipped.
func parseHelloResponse(b []byte, h *Hello) error {
	r, err := apiproto.DecodeHelloResponse(b)
	if err != nil {
		return perr(KindProtocol, "malformed HelloResponse")
	}
	h.APIMajor, h.APIMinor, h.ServerInfo, h.Name = r.Major, r.Minor, r.ServerInfo, r.Name
	return nil
}
