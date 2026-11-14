package apiclient

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/flynn/noise"

	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

// The Noise transport shared by Probe and Conn: the Noise_NNpsk0 handshake as
// initiator, then encrypted messages of 2 byte big-endian type, 2 byte
// big-endian length and the payload, one message per frame.

const (
	noisePrologue = "NoiseAPIInit\x00\x00"
	keyLen        = 32

	indicatorPlaintext = 0x00
	indicatorNoise     = 0x01

	// apiMajor and apiMinor are the API version the client announces.
	apiMajor = 1
	apiMinor = 10
	// maxFramesRead is the number of messages skimmed for the HelloResponse.
	maxFramesRead = 8

	// maxFramePayload is the protocol limit of one frame (2 byte length).
	maxFramePayload = 1<<16 - 1
	// noiseOverhead is the ChaChaPoly tag appended to every encrypted frame.
	noiseOverhead = 16
)

// serverHello is the plaintext hello frame the firmware sends before the
// handshake answer.
type serverHello struct {
	name string
	mac  string
}

// session holds the two cipher states of an established handshake. Writes
// must be serialised by the caller (the nonce order is the wire order), and
// so must reads.
type session struct {
	w *noise.CipherState // client to server
	r *noise.CipherState // server to client
}

// handshake runs the Noise_NNpsk0 handshake as initiator on conn: the empty
// client hello, the first handshake message, the server hello and the
// handshake answer. It never falls back to the plaintext API: a plaintext
// answer is a plaintext_api error, a rejected or incomplete handshake a
// handshake_rejected one. The key never appears in an error.
func handshake(conn net.Conn, key []byte) (serverHello, *session, error) {
	var sh serverHello
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:           noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:               noise.HandshakeNN,
		Initiator:             true,
		Prologue:              []byte(noisePrologue),
		PresharedKey:          key,
		PresharedKeyPlacement: 0,
	})
	if err != nil {
		return sh, nil, perr(KindProtocol, "cannot set up the handshake: %v", err)
	}
	msg1, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return sh, nil, perr(KindProtocol, "cannot write the handshake message: %v", err)
	}

	// Empty client hello, then the first handshake message (leading 0x00).
	out := []byte{indicatorNoise, 0, 0}
	out = append(out, frame(append([]byte{0x00}, msg1...))...)
	if _, err := conn.Write(out); err != nil {
		return sh, nil, err
	}

	// Server hello: 0x01 name\0 mac\0 (a leading indicator 0x00 is the
	// plaintext API, which readFrame reports as plaintext_api).
	hello, err := readFrame(conn)
	if err != nil {
		return sh, nil, err
	}
	if len(hello) < 1 || hello[0] != indicatorNoise {
		return sh, nil, perr(KindProtocol, "unexpected server hello")
	}
	parts := strings.Split(string(hello[1:]), "\x00")
	if len(parts) < 2 {
		return sh, nil, perr(KindProtocol, "malformed server hello")
	}
	sh.name, sh.mac = parts[0], parts[1]

	// Handshake answer: 0x00 + noise message, or 0x01 + error text.
	hf, err := readFrame(conn)
	if err != nil {
		return sh, nil, err
	}
	if len(hf) < 1 {
		return sh, nil, perr(KindProtocol, "empty handshake frame")
	}
	if hf[0] != 0x00 {
		return sh, nil, perr(KindHandshakeRejected, "the firmware rejected the handshake: %s", strings.TrimSpace(string(hf[1:])))
	}
	_, csW, csR, err := hs.ReadMessage(nil, hf[1:])
	if err != nil || csW == nil || csR == nil {
		return sh, nil, perr(KindHandshakeRejected, "the handshake did not complete: %v", err)
	}
	return sh, &session{w: csW, r: csR}, nil
}

// write encrypts one message and writes it as a single frame.
func (s *session) write(w io.Writer, typ uint16, payload []byte) error {
	if 4+len(payload)+noiseOverhead > maxFramePayload {
		return perr(KindProtocol, "a message of %d bytes does not fit one frame", len(payload))
	}
	plain := make([]byte, 4, 4+len(payload))
	binary.BigEndian.PutUint16(plain[0:], typ)
	binary.BigEndian.PutUint16(plain[2:], uint16(len(payload)))
	plain = append(plain, payload...)
	ct, err := s.w.Encrypt(nil, nil, plain)
	if err != nil {
		return perr(KindProtocol, "cannot encrypt a message: %v", err)
	}
	_, err = w.Write(frame(ct))
	return err
}

// read reads and decrypts one message. A message that declares more payload
// than its frame holds, or more than max bytes, is a protocol error.
func (s *session) read(r io.Reader, max int) (uint16, []byte, error) {
	enc, err := readFrame(r)
	if err != nil {
		return 0, nil, err
	}
	dec, err := s.r.Decrypt(nil, nil, enc)
	if err != nil {
		return 0, nil, perr(KindProtocol, "cannot decrypt a server message: %v", err)
	}
	if len(dec) < 4 {
		return 0, nil, perr(KindProtocol, "short server message")
	}
	typ, n := binary.BigEndian.Uint16(dec[0:]), int(binary.BigEndian.Uint16(dec[2:]))
	if 4+n > len(dec) {
		return 0, nil, perr(KindProtocol, "truncated server message")
	}
	if n > max {
		return 0, nil, perr(KindProtocol, "a server message of %d bytes exceeds the limit of %d", n, max)
	}
	return typ, dec[4 : 4+n], nil
}

// helloExchange sends the HelloRequest and skims at most maxFramesRead
// messages (each at most max bytes) for the HelloResponse. The returned Hello
// holds the HelloResponse fields; the caller adds the server hello frame's.
func helloExchange(conn net.Conn, s *session, info string, max int) (Hello, error) {
	if err := s.write(conn, apiproto.HelloRequest, apiproto.EncodeHelloRequest(info, apiMajor, apiMinor)); err != nil {
		return Hello{}, err
	}
	for range maxFramesRead {
		typ, payload, err := s.read(conn, max)
		if err != nil {
			return Hello{}, err
		}
		if typ != apiproto.HelloResponse {
			continue
		}
		var h Hello
		if err := parseHelloResponse(payload, &h); err != nil {
			return Hello{}, err
		}
		return h, nil
	}
	return Hello{}, perr(KindProtocol, "no HelloResponse from the server")
}

// frame wraps payload as a noise frame: indicator 0x01, 2 byte big-endian
// length, payload.
func frame(payload []byte) []byte {
	out := make([]byte, 3, 3+len(payload))
	out[0] = indicatorNoise
	binary.BigEndian.PutUint16(out[1:], uint16(len(payload)))
	return append(out, payload...)
}

// readFrame reads one noise frame: indicator 0x01, 2 byte big-endian length,
// payload. An indicator of 0x00 is the plaintext API.
func readFrame(r io.Reader) ([]byte, error) {
	var hdr [3]byte
	if _, err := io.ReadFull(r, hdr[:1]); err != nil {
		return nil, err
	}
	switch hdr[0] {
	case indicatorNoise:
	case indicatorPlaintext:
		return nil, perr(KindPlaintextAPI, "the port answers the plaintext API (no encryption)")
	default:
		return nil, perr(KindProtocol, "unexpected frame indicator 0x%02x", hdr[0])
	}
	if _, err := io.ReadFull(r, hdr[1:]); err != nil {
		return nil, err
	}
	payload := make([]byte, binary.BigEndian.Uint16(hdr[1:]))
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// classifyWithin maps a failure to ctx's error (caller cancelled), a timeout
// of the given budget or a ProbeError of the given default kind.
func classifyWithin(parent, attempt context.Context, err error, kind string, budget time.Duration) error {
	var pe *ProbeError
	if errors.As(err, &pe) {
		return pe
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	if clock.TimedOut(attempt) || errors.Is(err, os.ErrDeadlineExceeded) {
		return perr(KindTimeout, "no complete answer within %s", budget)
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return perr(KindProtocol, "the connection was closed before the exchange finished")
	}
	return perr(kind, "%s", scrub(err))
}
