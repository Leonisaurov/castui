package lgadapter

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/remote/credential"
)

type fakeTransport struct {
	mu      sync.Mutex
	reads   chan []byte
	writes  []map[string]any
	closed  chan struct{}
	once    sync.Once
	onWrite func(*fakeTransport, map[string]any)
}

func newFakeTransport() *fakeTransport {
	return &fakeTransport{reads: make(chan []byte, 16), closed: make(chan struct{})}
}

func (f *fakeTransport) push(msg map[string]any) {
	b, _ := json.Marshal(msg)
	select {
	case f.reads <- b:
	case <-f.closed:
	}
}

func (f *fakeTransport) ReadMessage(ctx context.Context) ([]byte, error) {
	select {
	case <-f.closed:
		return nil, context.Canceled
	case b := <-f.reads:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *fakeTransport) WriteMessage(_ context.Context, data []byte) error {
	var msg map[string]any
	if err := json.Unmarshal(data, &msg); err != nil {
		return err
	}
	f.mu.Lock()
	f.writes = append(f.writes, msg)
	cb := f.onWrite
	f.mu.Unlock()
	if cb != nil {
		cb(f, msg)
	}
	return nil
}

func (f *fakeTransport) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

func (f *fakeTransport) lastWrite() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.writes) == 0 {
		return nil
	}
	return f.writes[len(f.writes)-1]
}

type fakeDialer struct {
	mu     sync.Mutex
	tr     *fakeTransport
	target Target
}

func (d *fakeDialer) Dial(_ context.Context, target Target) (Transport, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.target = target
	d.tr = newFakeTransport()
	return d.tr, nil
}

func (d *fakeDialer) transport() *fakeTransport {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.tr
}

func connectFixture(t *testing.T, creds *credential.Memory, handler EventHandler) (*Connector, *fakeDialer, remote.Session) {
	t.Helper()
	d := &fakeDialer{}
	dialer := &dialerFunc{fn: func(target Target) (Transport, error) {
		d.mu.Lock()
		d.target = target
		t := newFakeTransport()
		t.onWrite = func(f *fakeTransport, msg map[string]any) {
			typ, _ := msg["type"].(string)
			id, _ := msg["id"].(string)
			switch typ {
			case "register":
				f.push(map[string]any{"type": "registered", "id": id, "payload": map[string]any{"client-key": "K1"}})
			case "request":
				uri, _ := msg["uri"].(string)
				switch uri {
				case "ssap://com.webos.applicationManager/listApps":
					f.push(map[string]any{"type": "response", "id": id,
						"payload": map[string]any{"apps": []map[string]any{{"id": "netflix", "title": "Netflix"}}}})
				default:
					f.push(map[string]any{"type": "response", "id": id, "payload": map[string]any{"returnValue": true}})
				}
			}
		}
		d.tr = t
		d.mu.Unlock()
		return t, nil
	}}
	c := NewConnector(Options{Credentials: creds, Dialer: dialer, EventHandler: handler, RequestTimeout: 200 * time.Millisecond})
	sess, err := c.Connect(context.Background(), "lg-ssap:test", "192.0.2.60", 0)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	return c, d, sess
}

type dialerFunc struct {
	fn func(target Target) (Transport, error)
}

func (d *dialerFunc) Dial(ctx context.Context, target Target) (Transport, error) {
	return d.fn(target)
}

func TestPairAndConnectSeparate(t *testing.T) {
	creds := credential.NewMemory()
	d := &dialerFunc{fn: func(target Target) (Transport, error) {
		tr := newFakeTransport()
		tr.onWrite = func(f *fakeTransport, msg map[string]any) {
			if msg["type"] == "register" {
				f.push(map[string]any{"type": "registered", "id": msg["id"],
					"payload": map[string]any{"client-key": "K1"}})
			}
		}
		return tr, nil
	}}
	c := NewConnector(Options{Credentials: creds, Dialer: d})
	if _, err := c.Connect(context.Background(), "lg-ssap:test", "192.0.2.60", 0); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("Connect without key err = %v, want ErrAuthRequired", err)
	}
	if err := c.Pair(context.Background(), "lg-ssap:test", "192.0.2.60", 0); err != nil {
		t.Fatalf("Pair: %v", err)
	}
	key, ok, err := creds.Get("lg-ssap:test", protocol)
	if err != nil || !ok || key != "K1" {
		t.Fatalf("stored key = %q, %v, %v", key, ok, err)
	}
	if err := c.Pair(context.Background(), "lg-ssap:test", "192.0.2.60", 0); err != nil {
		t.Fatal(err)
	}
}

func TestPairWithoutCredentialStore(t *testing.T) {
	c := NewConnector(Options{Dialer: &dialerFunc{fn: func(Target) (Transport, error) {
		t.Fatal("must not dial without credential store")
		return nil, nil
	}}})
	if err := c.Pair(context.Background(), "lg-ssap:test", "h", 3000); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("Pair err = %v, want ErrAuthRequired", err)
	}
	if _, err := c.Connect(context.Background(), "lg-ssap:test", "h", 3000); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("Connect err = %v, want ErrAuthRequired", err)
	}
}

func TestSendMappingAndUnsupported(t *testing.T) {
	creds := credential.NewMemory()
	_ = creds.Put("lg-ssap:test", protocol, "K1")
	_, d, sess := connectFixture(t, creds, nil)
	caps := sess.Caps()
	for _, cmd := range []remote.Command{remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute, remote.CmdUnmute, remote.CmdPowerOff, remote.CmdLaunchApp} {
		if !caps.Supported(cmd) {
			t.Errorf("caps missing %s", cmd)
		}
	}
	for _, cmd := range []remote.Command{remote.CmdUp, remote.CmdOK, remote.CmdText, remote.CmdPowerOn} {
		if caps.Supported(cmd) {
			t.Errorf("caps over-claim %s", cmd)
		}
	}
	if err := sess.Send(context.Background(), remote.CmdVolUp, ""); err != nil {
		t.Fatal(err)
	}
	w := d.transport().lastWrite()
	if w["uri"] != "ssap://audio/volumeUp" || w["type"] != "request" {
		t.Fatalf("write = %v", w)
	}
	if err := sess.Send(context.Background(), remote.CmdLaunchApp, "netflix"); err != nil {
		t.Fatal(err)
	}
	w = d.transport().lastWrite()
	if w["uri"] != "ssap://system/launcher/launch" {
		t.Fatalf("launch write = %v", w)
	}
	if err := sess.Send(context.Background(), remote.CmdUnmute, ""); err != nil {
		t.Fatal(err)
	}
	w = d.transport().lastWrite()
	payload, ok := w["payload"].(map[string]any)
	if w["uri"] != "ssap://audio/setMute" || !ok || payload["mute"] != false {
		t.Fatalf("unmute write = %v", w)
	}
	if err := sess.Send(context.Background(), remote.CmdUp, ""); !errors.Is(err, remote.ErrUnsupported) {
		t.Fatalf("up err = %v", err)
	}
	if err := sess.Send(context.Background(), remote.CmdLaunchApp, " "); !errors.Is(err, remote.ErrInvalid) {
		t.Fatalf("bad app err = %v", err)
	}
	apps, err := sess.(remote.AppLister).Apps(context.Background())
	if err != nil || len(apps) != 1 || apps[0].ID != "netflix" || apps[0].Name != "Netflix" {
		t.Fatalf("Apps = %+v, %v", apps, err)
	}
}

func TestEventDelivery(t *testing.T) {
	var mu sync.Mutex
	var got []Event
	creds := credential.NewMemory()
	_ = creds.Put("lg-ssap:test", protocol, "K1")
	_, d, _ := connectFixture(t, creds, func(e Event) {
		mu.Lock()
		got = append(got, e)
		mu.Unlock()
	})
	d.transport().push(map[string]any{"type": "request", "id": "evt_1", "uri": "ssap://audio/getVolume"})
	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].URI != "ssap://audio/getVolume" {
		t.Fatalf("events = %+v", got)
	}
}

func TestCancellationAndClose(t *testing.T) {
	creds := credential.NewMemory()
	_ = creds.Put("lg-ssap:test", protocol, "K1")
	dialer := &dialerFunc{fn: func(Target) (Transport, error) {
		tr := newFakeTransport()
		tr.onWrite = func(f *fakeTransport, msg map[string]any) {
			if msg["type"] == "register" {
				f.push(map[string]any{"type": "registered", "id": msg["id"], "payload": map[string]any{"client-key": "K1"}})
			}
			// requests deliberately receive no response
		}
		return tr, nil
	}}
	c := NewConnector(Options{Credentials: creds, Dialer: dialer, RequestTimeout: 5 * time.Second})
	sess, err := c.Connect(context.Background(), "lg-ssap:test", "h", 3000)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := sess.Send(ctx, remote.CmdVolUp, ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancel err = %v, want DeadlineExceeded", err)
	}
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if sess.State().Usable() {
		t.Fatal("closed session usable")
	}
	if err := sess.Send(context.Background(), remote.CmdVolUp, ""); !errors.Is(err, remote.ErrNotConnected) {
		t.Fatalf("send after close err = %v", err)
	}
}

func TestPointerIsolated(t *testing.T) {
	p := UnimplementedPointer{}
	if !errors.Is(p.Connect(context.Background()), ErrPointerUnavailable) {
		t.Fatal("pointer should be unavailable")
	}
	_ = strings.TrimSpace("")
}

func TestRejectedStoredKeyInvalidated(t *testing.T) {
	creds := credential.NewMemory()
	_ = creds.Put("lg-ssap:test", protocol, "OLDKEY")
	d := &dialerFunc{fn: func(Target) (Transport, error) {
		tr := newFakeTransport()
		tr.onWrite = func(f *fakeTransport, msg map[string]any) {
			if msg["type"] == "register" {
				f.push(map[string]any{"type": "error", "id": msg["id"], "error": "rejected OLDKEY"})
			}
		}
		return tr, nil
	}}
	c := NewConnector(Options{Credentials: creds, Dialer: d})
	_, err := c.Connect(context.Background(), "lg-ssap:test", "192.0.2.60", 0)
	if !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("Connect err = %v, want ErrAuthRequired", err)
	}
	if err != nil && strings.Contains(err.Error(), "OLDKEY") {
		t.Fatalf("error leaked key material: %v", err)
	}
	if _, present, _ := creds.Get("lg-ssap:test", protocol); present {
		t.Fatal("rejected client-key was not invalidated")
	}
	// Next Connect must ask for re-pair without dialing.
	d2 := &dialerFunc{fn: func(Target) (Transport, error) {
		t.Fatal("must not dial without stored key after invalidation")
		return nil, nil
	}}
	c2 := NewConnector(Options{Credentials: creds, Dialer: d2})
	if _, err := c2.Connect(context.Background(), "lg-ssap:test", "192.0.2.60", 0); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("Connect after invalidation err = %v, want ErrAuthRequired", err)
	}
}

func TestMismatchedRegisteredKeyInvalidated(t *testing.T) {
	creds := credential.NewMemory()
	_ = creds.Put("lg-ssap:test", protocol, "OLDKEY")
	d := &dialerFunc{fn: func(Target) (Transport, error) {
		tr := newFakeTransport()
		tr.onWrite = func(f *fakeTransport, msg map[string]any) {
			if msg["type"] == "register" {
				f.push(map[string]any{"type": "registered", "id": msg["id"],
					"payload": map[string]any{"client-key": "NEWKEY"}})
			}
		}
		return tr, nil
	}}
	c := NewConnector(Options{Credentials: creds, Dialer: d})
	if _, err := c.Connect(context.Background(), "lg-ssap:test", "192.0.2.60", 0); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("Connect err = %v, want ErrAuthRequired", err)
	}
	if _, present, _ := creds.Get("lg-ssap:test", protocol); present {
		t.Fatal("mismatched client-key was not invalidated")
	}
}
