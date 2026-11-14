// Package apitest is an in-process fake of the firmware's Noise-encrypted
// native API for tests. It is a test helper: import it only from _test.go
// files and from internal/analyze/meterfake.
//
// The server speaks the responder side of Noise_NNpsk0 with the key it is
// given, answers the Hello, ListEntities and DeviceInfo requests from
// ServerOptions and hands every other decrypted message to the test through
// ServerConn.Received. It encodes and decodes with internal/apiclient/apiproto,
// the same codec as the client; apiproto's golden test is what keeps both from
// agreeing on a wrong field number.
//
// It reads no clock: nothing here times out. Tests bound their waits with the
// injected clock themselves, and the server closes everything when the test
// ends.
package apitest

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"testing"

	"github.com/flynn/noise"

	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
)

const noisePrologue = "NoiseAPIInit\x00\x00"

// ServerOptions describes the fake device.
type ServerOptions struct {
	Name            string // server hello name and HelloResponse.name
	MAC             string // server hello MAC, as the firmware prints it
	Entities        []apiproto.Entity
	DeviceInfo      apiproto.DeviceInfo
	Plaintext       bool // answer the plaintext API indicator instead of Noise
	RejectHandshake bool // answer the handshake with an error frame

	NoDisconnectAnswer bool // do not answer a DisconnectRequest (a silent peer)
	HoldEntities       bool // forward ListEntitiesRequest to Received instead of answering it
}

// Message is one decrypted message received from the client.
type Message struct {
	Type    uint16
	Payload []byte
}

// Server is a listening fake device.
type Server struct {
	t     testing.TB
	key   []byte
	opt   ServerOptions
	ln    net.Listener
	conns chan *ServerConn

	mu     sync.Mutex
	raw    []net.Conn
	sconns []*ServerConn
	closed bool
	wg     sync.WaitGroup
}

// NewServer listens on 127.0.0.1:0 and closes everything on t.Cleanup.
func NewServer(t testing.TB, key []byte, o ServerOptions) *Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{t: t, key: append([]byte(nil), key...), opt: o, ln: ln, conns: make(chan *ServerConn, 16)}
	s.wg.Add(1)
	go s.acceptLoop()
	t.Cleanup(s.close)
	return s
}

// Addr is the host:port the server listens on.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Conns delivers every client connection once its handshake has completed.
func (s *Server) Conns() <-chan *ServerConn { return s.conns }

func (s *Server) close() {
	s.mu.Lock()
	s.closed = true
	raw, sconns := s.raw, s.sconns
	s.mu.Unlock()
	_ = s.ln.Close()
	for _, c := range raw {
		_ = c.Close()
	}
	for _, sc := range sconns {
		sc.Close() // also frees a loop blocked on a full Received buffer
	}
	s.wg.Wait()
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = c.Close()
			return
		}
		s.raw = append(s.raw, c)
		s.mu.Unlock()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer c.Close()
			s.serve(c)
		}()
	}
}

// ServerConn is the server side of one client connection.
type ServerConn struct {
	c        net.Conn
	csR, csW *noise.CipherState
	wmu      sync.Mutex
	received chan Message
	quit     chan struct{}
	once     sync.Once
}

// Received delivers every message the server did not answer itself. It is
// closed when the connection ends.
func (sc *ServerConn) Received() <-chan Message { return sc.received }

// Send encrypts and writes one message to the client.
func (sc *ServerConn) Send(msgType uint16, payload []byte) error {
	plain := make([]byte, 4, 4+len(payload))
	binary.BigEndian.PutUint16(plain[0:], msgType)
	binary.BigEndian.PutUint16(plain[2:], uint16(len(payload)))
	return sc.SendPlain(append(plain, payload...))
}

// SendPlain encrypts plain as it is (type, length and payload are the
// caller's) and writes it as one frame. Tests use it to inject a message
// whose length field lies.
func (sc *ServerConn) SendPlain(plain []byte) error {
	sc.wmu.Lock()
	defer sc.wmu.Unlock()
	ct, err := sc.csW.Encrypt(nil, nil, plain)
	if err != nil {
		return err
	}
	_, err = sc.c.Write(frame(ct))
	return err
}

// Ping sends a PingRequest.
func (sc *ServerConn) Ping() error { return sc.Send(apiproto.PingRequest, nil) }

// Close closes the connection; it is safe to call more than once.
func (sc *ServerConn) Close() {
	sc.once.Do(func() {
		close(sc.quit)
		_ = sc.c.Close()
	})
}

func (s *Server) serve(c net.Conn) {
	// Empty client hello, then the first handshake message.
	var empty [3]byte
	if _, err := io.ReadFull(c, empty[:]); err != nil || empty != [3]byte{1, 0, 0} {
		return
	}
	in, err := readFrame(c)
	if err != nil || len(in) < 1 || in[0] != 0 {
		return
	}
	if s.opt.Plaintext {
		_, _ = c.Write([]byte{0x00, 0x00, 0x00})
		_, _ = io.Copy(io.Discard, c) // let the client read before the close
		return
	}
	_, _ = c.Write(frame(append([]byte{1}, []byte(s.opt.Name+"\x00"+s.opt.MAC+"\x00")...)))
	if s.opt.RejectHandshake {
		_, _ = c.Write(frame(append([]byte{1}, "Handshake MAC failure"...)))
		_, _ = io.Copy(io.Discard, c)
		return
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:     noise.HandshakeNN, Initiator: false,
		Prologue: []byte(noisePrologue), PresharedKey: s.key, PresharedKeyPlacement: 0,
	})
	if err != nil {
		return
	}
	if _, _, _, err := hs.ReadMessage(nil, in[1:]); err != nil {
		_, _ = c.Write(frame(append([]byte{1}, "Handshake MAC failure"...)))
		_, _ = io.Copy(io.Discard, c)
		return
	}
	msg2, csR, csW, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return
	}
	_, _ = c.Write(frame(append([]byte{0}, msg2...)))

	sc := &ServerConn{c: c, csR: csR, csW: csW, received: make(chan Message, 1024), quit: make(chan struct{})}
	defer close(sc.received)
	s.mu.Lock()
	s.sconns = append(s.sconns, sc)
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	select {
	case s.conns <- sc:
	default:
		s.t.Errorf("apitest: more than 16 unclaimed connections")
	}
	s.loop(sc)
}

// forward hands a message to Received; it reports false once the connection
// was closed.
func (sc *ServerConn) forward(typ uint16, payload []byte) bool {
	select {
	case sc.received <- Message{Type: typ, Payload: append([]byte(nil), payload...)}:
		return true
	case <-sc.quit:
		return false
	}
}

// loop answers the requests the server owns and forwards the rest.
func (s *Server) loop(sc *ServerConn) {
	for {
		enc, err := readFrame(sc.c)
		if err != nil {
			return
		}
		dec, err := sc.csR.Decrypt(nil, nil, enc)
		if err != nil || len(dec) < 4 {
			return
		}
		typ, n := binary.BigEndian.Uint16(dec[0:]), int(binary.BigEndian.Uint16(dec[2:]))
		if 4+n > len(dec) {
			return
		}
		payload := dec[4 : 4+n]
		switch typ {
		case apiproto.HelloRequest:
			_ = sc.Send(apiproto.HelloResponse, apiproto.EncodeHelloResponse(1, 19, "2026.10.1", s.opt.Name))
		case apiproto.DeviceInfoRequest:
			_ = sc.Send(apiproto.DeviceInfoResponse, apiproto.EncodeDeviceInfo(s.opt.DeviceInfo))
		case apiproto.DisconnectRequest:
			sc.forward(typ, payload)
			if !s.opt.NoDisconnectAnswer {
				_ = sc.Send(apiproto.DisconnectResponse, nil)
				return // like the device, close after the answer
			}
		case apiproto.ListEntitiesRequest:
			if s.opt.HoldEntities {
				if !sc.forward(typ, payload) {
					return
				}
				continue
			}
			for _, e := range s.opt.Entities {
				mt, b, err := apiproto.EncodeListEntity(e.Kind, e.Key, e.ObjectID, e.Name)
				if err != nil {
					s.t.Errorf("apitest: %v", err)
					return
				}
				_ = sc.Send(mt, b)
			}
			_ = sc.Send(apiproto.ListEntitiesDoneResponse, nil)
		default:
			if !sc.forward(typ, payload) {
				return
			}
		}
	}
}

// frame wraps payload as a noise frame: indicator 0x01, 2 byte big-endian
// length, payload.
func frame(payload []byte) []byte {
	out := make([]byte, 3, 3+len(payload))
	out[0] = 0x01
	binary.BigEndian.PutUint16(out[1:], uint16(len(payload)))
	return append(out, payload...)
}

func readFrame(r io.Reader) ([]byte, error) {
	var hdr [3]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	if hdr[0] != 0x01 {
		return nil, errors.New("apitest: unexpected frame indicator")
	}
	payload := make([]byte, binary.BigEndian.Uint16(hdr[1:]))
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}
