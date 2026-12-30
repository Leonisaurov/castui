// Package websocket implements the minimal RFC 6455 client CastUI needs for
// the LG webOS SSAP adapter (text messages, masking, fragmentation,
// ping/pong/close). It uses only the standard library because the project
// prohibits dependency additions in this batch; it is intentionally small
// and has no server role.
package websocket

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	wsGUID   = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxFrame = 4 << 20 // 4 MiB bound for one message

	closeNormal       = 1000
	closeProtocol     = 1002
	closeInvalidData  = 1007
	closeMessageLarge = 1009
)

// ErrClosed is returned when the connection is closed or the peer sends a
// close frame.
var ErrClosed = errors.New("websocket: conexión cerrada")

var errFrameTooBig = errors.New("websocket: trama demasiado grande")

type protocolError struct{ msg string }

func (e *protocolError) Error() string { return "websocket: " + e.msg }

func protoErrorf(format string, args ...any) error {
	return &protocolError{msg: fmt.Sprintf(format, args...)}
}

func nonNilContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// DialOptions configures the HTTP upgrade. TLSConfig is cloned; when nil a
// verifying TLS 1.2+ client config is used. Callers opting into a different
// trust model (e.g. a TV's self-signed certificate) must say so explicitly in
// their adapter options rather than this package silently skipping checks.
type DialOptions struct {
	TLSConfig *tls.Config
}

// Conn is one upgraded WebSocket connection. Reads must be serialized by the
// caller; writes are internally serialized.
type Conn struct {
	conn      net.Conn
	br        *bufio.Reader
	writeMu   sync.Mutex
	closeOnce sync.Once
	closed    chan struct{}
}

// Dial performs the opening handshake for ws:// or wss:// rawURL.
func Dial(ctx context.Context, rawURL string, opts DialOptions) (*Conn, error) {
	ctx = nonNilContext(ctx)
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("websocket: URL inválida: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "ws" && scheme != "wss" {
		return nil, fmt.Errorf("websocket: esquema no soportado %q", u.Scheme)
	}
	host := u.Host
	if host == "" {
		return nil, fmt.Errorf("websocket: host vacío")
	}
	hostname := u.Hostname()
	port := u.Port()
	if port == "" {
		if scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	addr := net.JoinHostPort(hostname, port)

	dialer := net.Dialer{}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	conn := raw
	if scheme == "wss" {
		var cfg *tls.Config
		if opts.TLSConfig != nil {
			cfg = opts.TLSConfig.Clone()
		} else {
			cfg = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		if cfg.ServerName == "" {
			cfg.ServerName = hostname
		}
		tlsConn := tls.Client(raw, cfg)
		if err := handshakeDeadline(ctx, tlsConn); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		_ = tlsConn.SetDeadline(time.Time{})
		conn = tlsConn
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = conn.Close()
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	req := "GET " + path + " HTTP/1.1\r\n" +
		"Host: " + host + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if err := setDeadlineFromCtx(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	// Cancel a context without a deadline by waking the blocked write/read
	// with an immediate deadline; the connection is closed by the error path.
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stopCancel()
	if _, err := io.WriteString(conn, req); err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	br := bufio.NewReader(conn)
	httpReq := &http.Request{Method: "GET", URL: u, Host: host}
	resp, err := http.ReadResponse(br, httpReq)
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if ctx.Err() != nil {
		_ = resp.Body.Close()
		_ = conn.Close()
		return nil, ctx.Err()
	}
	_ = conn.SetDeadline(time.Time{})
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = resp.Body.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("websocket: upgrade rechazado: %s", resp.Status)
	}
	if !headerHasToken(resp.Header.Get("Connection"), "upgrade") ||
		!headerHasToken(resp.Header.Get("Upgrade"), "websocket") {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket: cabeceras de upgrade inválidas")
	}
	// The client offered no extensions or subprotocols; the server must not
	// select any.
	if strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Extensions")) != "" ||
		strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Protocol")) != "" {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket: el servidor seleccionó extensión/subprotocolo no ofrecido")
	}
	acceptSum := sha1.Sum([]byte(key + wsGUID))
	wantAccept := base64.StdEncoding.EncodeToString(acceptSum[:])
	if strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")) != wantAccept {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket: Sec-WebSocket-Accept no coincide")
	}
	return &Conn{conn: conn, br: br, closed: make(chan struct{})}, nil
}

func headerHasToken(header, token string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func handshakeDeadline(ctx context.Context, c net.Conn) error {
	return setDeadlineFromCtx(ctx, c)
}

func setDeadlineFromCtx(ctx context.Context, c net.Conn) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		return c.SetDeadline(dl)
	}
	return c.SetDeadline(time.Now().Add(10 * time.Second))
}

// WriteMessage sends one text message as a single masked frame.
func (c *Conn) WriteMessage(ctx context.Context, data []byte) error {
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-c.closed:
		return ErrClosed
	default:
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := setWriteDeadline(c.conn, ctx); err != nil {
		return err
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = c.conn.SetWriteDeadline(time.Now()) })
	err := func() error {
		defer stopCancel()
		select {
		case <-c.closed:
			return ErrClosed
		default:
		}
		return c.writeFrameLocked(0x1, data)
	}()
	if err != nil {
		// A failed/partial frame leaves the stream unusable; never let a
		// later write continue on a corrupted framing boundary.
		_ = c.closeConn()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	return nil
}

func setWriteDeadline(c net.Conn, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		return c.SetWriteDeadline(dl)
	}
	return c.SetWriteDeadline(time.Now().Add(10 * time.Second))
}

// writeFrameLocked writes one complete frame with the client mask bit set.
// Caller holds writeMu (except internal pong/close writes, which also hold it).
func (c *Conn) writeFrameLocked(opcode byte, payload []byte) error {
	var header [14]byte
	header[0] = 0x80 | (opcode & 0x0f) // FIN=1, no RSV
	n := len(payload)
	offset := 2
	switch {
	case n <= 125:
		header[1] = byte(n)
	case n <= 0xffff:
		header[1] = 126
		binary.BigEndian.PutUint16(header[2:4], uint16(n))
		offset = 4
	default:
		header[1] = 127
		binary.BigEndian.PutUint64(header[2:10], uint64(n))
		offset = 10
	}
	header[1] |= 0x80 // MASK
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	copy(header[offset:offset+4], mask[:])
	offset += 4
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	buf := make([]byte, 0, offset+n)
	buf = append(buf, header[:offset]...)
	buf = append(buf, masked...)
	for len(buf) > 0 {
		w, err := c.conn.Write(buf)
		if err != nil {
			return err
		}
		if w <= 0 {
			return io.ErrShortWrite
		}
		buf = buf[w:]
	}
	return nil
}

// ReadMessage reads one complete text/binary message. Control frames are
// handled internally. ctx deadline (if any) bounds the network read, and ctx
// cancellation unblocks a stalled read via an immediate deadline; on any read
// failure the connection is closed so a partially consumed frame can never be
// reused on a corrupted stream.
func (c *Conn) ReadMessage(ctx context.Context) ([]byte, error) {
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetReadDeadline(dl)
	} else {
		_ = c.conn.SetReadDeadline(time.Time{})
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = c.conn.SetReadDeadline(time.Now()) })
	defer stopCancel()

	var message []byte
	var started bool
	var textMessage bool
	for {
		fin, opcode, payload, err := c.readFrame()
		if err != nil {
			if ctx.Err() != nil {
				_ = c.closeConn()
				return nil, ctx.Err()
			}
			var pe *protocolError
			if errors.As(err, &pe) {
				return nil, c.fail(closeProtocol, err)
			}
			if errors.Is(err, errFrameTooBig) {
				return nil, c.fail(closeMessageLarge, err)
			}
			_ = c.closeConn()
			return nil, err
		}
		switch opcode {
		case 0x8: // close
			if err := c.handlePeerClose(payload); err != nil {
				return nil, err
			}
			return nil, ErrClosed
		case 0x9: // ping -> pong with same payload
			c.writeMu.Lock()
			err := c.writeFrameLocked(0xa, payload)
			c.writeMu.Unlock()
			if err != nil {
				_ = c.closeConn()
				return nil, err
			}
			continue
		case 0xa: // pong
			continue
		case 0x1, 0x2:
			if started {
				return nil, c.fail(closeProtocol, fmt.Errorf("websocket: nueva trama de datos dentro de mensaje fragmentado"))
			}
			started = true
			textMessage = opcode == 0x1
			if len(payload) > maxFrame {
				return nil, c.fail(closeMessageLarge, fmt.Errorf("websocket: mensaje demasiado grande"))
			}
			message = append(message[:0], payload...)
			if fin {
				return c.finishMessage(textMessage, message)
			}
		case 0x0:
			if !started {
				return nil, c.fail(closeProtocol, fmt.Errorf("websocket: continuación sin mensaje inicial"))
			}
			if len(message)+len(payload) > maxFrame {
				return nil, c.fail(closeMessageLarge, fmt.Errorf("websocket: mensaje demasiado grande"))
			}
			message = append(message, payload...)
			if fin {
				return c.finishMessage(textMessage, message)
			}
		default:
			return nil, c.fail(closeProtocol, fmt.Errorf("websocket: opcode no soportado 0x%x", opcode))
		}
	}
}

func (c *Conn) finishMessage(text bool, message []byte) ([]byte, error) {
	if text && !utf8.Valid(message) {
		return nil, c.fail(closeInvalidData, fmt.Errorf("websocket: texto UTF-8 inválido"))
	}
	return message, nil
}

func validCloseCode(code uint16) bool {
	switch {
	case code >= 1000 && code <= 1014:
		// 1004, 1005, 1006 and 1015 are reserved / must not appear on wire.
		switch code {
		case 1004, 1005, 1006, 1015:
			return false
		}
		return true
	case code >= 3000 && code <= 4999:
		return true
	}
	return false
}

func (c *Conn) handlePeerClose(payload []byte) error {
	if len(payload) == 1 {
		return c.fail(closeProtocol, fmt.Errorf("websocket: frame close con longitud 1"))
	}
	if len(payload) >= 2 {
		code := binary.BigEndian.Uint16(payload[:2])
		if !validCloseCode(code) {
			return c.fail(closeProtocol, fmt.Errorf("websocket: código de cierre inválido %d", code))
		}
		if len(payload) > 2 && !utf8.Valid(payload[2:]) {
			return c.fail(closeInvalidData, fmt.Errorf("websocket: motivo de cierre UTF-8 inválido"))
		}
	}
	// Echo the validated close payload once, then tear down the connection.
	c.sendClose(payload)
	_ = c.closeConn()
	return nil
}

// sendClose writes one close frame under writeMu, best-effort. Callers that
// report a protocol error ignore write failures because the connection is
// being torn down anyway.
func (c *Conn) sendClose(payload []byte) {
	select {
	case <-c.closed:
		return
	default:
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	_ = c.writeFrameLocked(0x8, payload)
}

// fail sends a close frame with code (best effort), tears the connection
// down, and returns err to the caller.
func (c *Conn) fail(code uint16, err error) error {
	var payload [2]byte
	binary.BigEndian.PutUint16(payload[:], code)
	c.sendClose(payload[:])
	_ = c.closeConn()
	return err
}

func (c *Conn) closeConn() error {
	var err error
	c.closeOnce.Do(func() {
		close(c.closed)
		err = c.conn.Close()
	})
	return err
}

func (c *Conn) readFrame() (fin bool, opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err = io.ReadFull(c.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = hdr[0]&0x80 != 0
	if hdr[0]&0x70 != 0 {
		return false, 0, nil, protoErrorf("bits RSV no soportados")
	}
	opcode = hdr[0] & 0x0f
	masked := hdr[1]&0x80 != 0
	// Client-side rule: a server MUST NOT mask frames; receiving a masked
	// frame is a protocol error (RFC 6455 §5.1).
	if masked {
		return false, 0, nil, protoErrorf("el servidor envió una trama enmascarada")
	}
	lenCode := hdr[1] & 0x7f
	length := uint64(lenCode)
	switch lenCode {
	case 126:
		var ext [2]byte
		if _, err = io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
		if length < 126 {
			return false, 0, nil, protoErrorf("longitud no mínima en 16 bits")
		}
	case 127:
		var ext [8]byte
		if _, err = io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		if ext[0]&0x80 != 0 {
			return false, 0, nil, protoErrorf("longitud de 64 bits con bit más significativo activo")
		}
		length = binary.BigEndian.Uint64(ext[:])
		if length <= 0xffff {
			return false, 0, nil, protoErrorf("longitud no mínima en 64 bits")
		}
	}
	switch opcode {
	case 0x0, 0x1, 0x2:
	case 0x8, 0x9, 0xa:
		if !fin {
			return false, 0, nil, protoErrorf("trama de control fragmentada")
		}
		if lenCode > 125 || length > 125 {
			return false, 0, nil, protoErrorf("trama de control demasiado grande")
		}
	default:
		return false, 0, nil, protoErrorf("opcode no soportado 0x%x", opcode)
	}
	if opcode >= 0x8 && lenCode > 125 {
		return false, 0, nil, protoErrorf("trama de control demasiado grande")
	}
	if length > maxFrame {
		return false, 0, nil, errFrameTooBig
	}
	payload = make([]byte, int(length))
	if length > 0 {
		if _, err = io.ReadFull(c.br, payload); err != nil {
			return false, 0, nil, err
		}
	}
	return fin, opcode, payload, nil
}

// Close closes the underlying connection once. It is safe to call
// concurrently with blocked reads/writes (the close unblocks them).
func (c *Conn) Close() error {
	return c.closeConn()
}
