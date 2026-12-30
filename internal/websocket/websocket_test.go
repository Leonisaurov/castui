package websocket

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

type memAddr string

func (a memAddr) Network() string { return "mem" }
func (a memAddr) String() string  { return string(a) }

// memConn is a non-blocking in-memory net.Conn used only by read tests:
// incoming bytes are preloaded, outgoing frames are captured.
type memConn struct {
	mu     sync.Mutex
	r      bytes.Buffer
	w      bytes.Buffer
	closed bool
	dl     time.Time
}

func (c *memConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.r.Len() == 0 {
		if c.closed {
			return 0, io.EOF
		}
		return 0, io.EOF
	}
	return c.r.Read(p)
}

func (c *memConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, io.ErrClosedPipe
	}
	return c.w.Write(p)
}

func (c *memConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *memConn) LocalAddr() net.Addr           { return memAddr("local") }
func (c *memConn) RemoteAddr() net.Addr          { return memAddr("remote") }
func (c *memConn) SetDeadline(t time.Time) error { c.mu.Lock(); c.dl = t; c.mu.Unlock(); return nil }
func (c *memConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.dl = t
	c.mu.Unlock()
	return nil
}
func (c *memConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.dl = t
	c.mu.Unlock()
	return nil
}

func newMemConn(in []byte) (*Conn, *memConn) {
	mc := &memConn{}
	mc.r.Write(in)
	return &Conn{conn: mc, br: bufio.NewReader(mc), closed: make(chan struct{})}, mc
}

func readCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), time.Second)
}

func TestReadUnmaskedTextMessage(t *testing.T) {
	c, _ := newMemConn([]byte{0x81, 0x02, 'o', 'k'})
	ctx, cancel := readCtx()
	defer cancel()
	msg, err := c.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if string(msg) != "ok" {
		t.Fatalf("msg = %q", msg)
	}
}

func TestRejectsMaskedServerFrame(t *testing.T) {
	// FIN+text, MASK+len2, mask 00 00 00 00, 'o','k'
	c, mc := newMemConn([]byte{0x81, 0x82, 0, 0, 0, 0, 'o', 'k'})
	ctx, cancel := readCtx()
	defer cancel()
	_, err := c.ReadMessage(ctx)
	if err == nil || errors.Is(err, ErrClosed) {
		t.Fatalf("masked server frame err = %v, want protocol error", err)
	}
	mc.mu.Lock()
	out := append([]byte(nil), mc.w.Bytes()...)
	mc.mu.Unlock()
	if len(out) < 2 || out[0] != 0x88 {
		t.Fatalf("expected close frame written, got %x", out)
	}
}

func TestRejectsInvalidUTF8Text(t *testing.T) {
	c, _ := newMemConn([]byte{0x81, 0x02, 0xff, 0xfe})
	ctx, cancel := readCtx()
	defer cancel()
	if _, err := c.ReadMessage(ctx); err == nil {
		t.Fatal("invalid UTF-8 text was accepted")
	}
}

func TestPingThenText(t *testing.T) {
	c, mc := newMemConn([]byte{0x89, 0x01, 'x', 0x81, 0x02, 'o', 'k'})
	ctx, cancel := readCtx()
	defer cancel()
	msg, err := c.ReadMessage(ctx)
	if err != nil || string(msg) != "ok" {
		t.Fatalf("ReadMessage = %q, %v", msg, err)
	}
	mc.mu.Lock()
	out := append([]byte(nil), mc.w.Bytes()...)
	mc.mu.Unlock()
	if len(out) == 0 || out[0] != 0x8a {
		t.Fatalf("expected pong frame, got %x", out)
	}
}

func TestPeerCloseEmptyEchoed(t *testing.T) {
	c, mc := newMemConn([]byte{0x88, 0x00})
	ctx, cancel := readCtx()
	defer cancel()
	if _, err := c.ReadMessage(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("close err = %v, want ErrClosed", err)
	}
	mc.mu.Lock()
	out := append([]byte(nil), mc.w.Bytes()...)
	mc.mu.Unlock()
	if len(out) < 2 || out[0] != 0x88 {
		t.Fatalf("expected echoed close frame, got %x", out)
	}
}

func TestFragmentedTextAndControlRules(t *testing.T) {
	c, _ := newMemConn([]byte{0x01, 0x02, 'o', 'k', 0x80, 0x01, '!'})
	ctx, cancel := readCtx()
	defer cancel()
	msg, err := c.ReadMessage(ctx)
	if err != nil || string(msg) != "ok!" {
		t.Fatalf("fragmented msg = %q, %v", msg, err)
	}
	// Fragmented control frame (ping FIN=0) is a protocol error.
	c2, _ := newMemConn([]byte{0x09, 0x00})
	ctx2, cancel2 := readCtx()
	defer cancel2()
	if _, err := c2.ReadMessage(ctx2); err == nil {
		t.Fatal("fragmented control frame accepted")
	}
}

func TestClosePayloadValidation(t *testing.T) {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], closeNormal)
	if !validCloseCode(binary.BigEndian.Uint16(b[:])) || validCloseCode(1005) || validCloseCode(1006) {
		t.Fatal("close code validation wrong")
	}
	if !headerHasToken("keep-alive, Upgrade", "upgrade") {
		t.Fatal("header token matching wrong")
	}
}
