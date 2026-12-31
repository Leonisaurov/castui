package rokuadapter

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

// fakeECP is a minimal in-package ECP endpoint: the adapter builds its
// own client from host/port, so tests point it at httptest via the port.
type fakeECP struct {
	mu    sync.Mutex
	posts []string
}

func (f *fakeECP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		f.mu.Lock()
		// Wire-escaped path: encoding assertions (Lit_%20) must verify
		// what went on the wire, not the server-decoded URL.Path.
		f.posts = append(f.posts, r.URL.EscapedPath())
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		return
	}
	switch r.URL.Path {
	case "/query/device-info":
		io.WriteString(w, `<?xml version="1.0"?><device-info><friendly-device-name>Tv</friendly-device-name><serial-number>TESTSERIAL0001</serial-number></device-info>`)
	case "/query/apps":
		io.WriteString(w, `<?xml version="1.0"?><apps><app id="12" type="appl">Netflix</app><app id="782875" type="appl">Media Assistant</app></apps>`)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeECP) postList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.posts...)
}

func connectFake(t *testing.T) (remote.Session, *fakeECP) {
	t.Helper()
	f := &fakeECP{}
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	host, port := splitHostPort(t, ts.URL)
	// Persistent serial-derived ID for the fake's TESTSERIAL0001 serial: the
	// production wrong-device guard requires RokuSerialMatches, so the
	// fixture must present the ID that serial honestly derives to.
	sess, err := NewConnector().Connect(context.Background(), device.PersistentID("roku-ecp", "TESTSERIAL0001"), host, port)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	return sess, f
}

func splitHostPort(t *testing.T, raw string) (string, int) {
	t.Helper()
	// ts.URL is http://127.0.0.1:<port>
	i := strings.LastIndex(raw, ":")
	if i < 0 {
		t.Fatalf("bad url %q", raw)
	}
	p := 0
	for _, c := range raw[i+1:] {
		if c < '0' || c > '9' {
			t.Fatalf("bad port in %q", raw)
		}
		p = p*10 + int(c-'0')
	}
	return "127.0.0.1", p
}

func TestCapsAdvertiseTextDigitLaunch(t *testing.T) {
	sess, _ := connectFake(t)
	caps := sess.Caps()
	for _, cmd := range []remote.Command{remote.CmdText, remote.CmdDigit, remote.CmdLaunchApp, remote.CmdHome, remote.CmdReplay} {
		if !caps.Supported(cmd) {
			t.Errorf("caps do not support %s", cmd)
		}
	}
	// Still unsupported: honest negatives.
	if caps.Supported(remote.CmdStop) || caps.Supported(remote.CmdChannelUp) {
		t.Errorf("caps over-claim stop/channel: %+v", caps.Commands)
	}
	if _, ok := sess.(remote.AppLister); !ok {
		t.Fatal("session must implement remote.AppLister")
	}
}

func TestInstantReplayUsesOfficialECPKey(t *testing.T) {
	sess, f := connectFake(t)
	if err := sess.Send(context.Background(), remote.CmdReplay, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.postList(); len(got) != 1 || got[0] != "/keypress/InstantReplay" {
		t.Fatalf("instant replay ECP posts = %v", got)
	}
}

func TestSendTextTyping(t *testing.T) {
	sess, f := connectFake(t)
	if err := sess.Send(context.Background(), remote.CmdText, "hi 9"); err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	want := []string{"/keypress/Lit_h", "/keypress/Lit_i", "/keypress/Lit_%20", "/keypress/Lit_9"}
	if len(posts) != len(want) {
		t.Fatalf("posts = %v, want %v", posts, want)
	}
	for i := range want {
		if posts[i] != want[i] {
			t.Errorf("post[%d] = %q, want %q", i, posts[i], want[i])
		}
	}
}

func TestSendDigitAndLaunch(t *testing.T) {
	sess, f := connectFake(t)
	if err := sess.Send(context.Background(), remote.CmdDigit, "7"); err != nil {
		t.Fatal(err)
	}
	if err := sess.Send(context.Background(), remote.CmdLaunchApp, "12"); err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	if len(posts) != 2 || posts[0] != "/keypress/Lit_7" || posts[1] != "/launch/12" {
		t.Fatalf("posts = %v", posts)
	}
}

func TestSendInvalidArgsRejectedBeforeHTTP(t *testing.T) {
	sess, f := connectFake(t)
	cases := []struct {
		cmd remote.Command
		arg string
	}{
		{remote.CmdDigit, ""},
		{remote.CmdDigit, "12"},
		{remote.CmdDigit, "x"},
		{remote.CmdText, ""},
		{remote.CmdText, "a\tb"},
		{remote.CmdLaunchApp, ""},
		{remote.CmdLaunchApp, "../evil"},
		{remote.CmdLaunchApp, "12?x=1"},
	}
	for _, tc := range cases {
		err := sess.Send(context.Background(), tc.cmd, tc.arg)
		if err == nil {
			t.Errorf("%s %q: want error", tc.cmd, tc.arg)
			continue
		}
		if !errors.Is(err, remote.ErrInvalid) {
			t.Errorf("%s %q: err = %v, want ErrInvalid", tc.cmd, tc.arg, err)
		}
	}
	if posts := f.postList(); len(posts) != 0 {
		t.Fatalf("invalid args reached HTTP: %v", posts)
	}
}

func TestAppsEnumeration(t *testing.T) {
	sess, _ := connectFake(t)
	lister, ok := sess.(remote.AppLister)
	if !ok {
		t.Fatal("not an AppLister")
	}
	apps, err := lister.Apps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 2 || apps[0].ID != "12" || apps[0].Name != "Netflix" {
		t.Fatalf("apps = %+v", apps)
	}
}

func TestSendAfterCloseRefuses(t *testing.T) {
	sess, f := connectFake(t)
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if err := sess.Send(context.Background(), remote.CmdText, "x"); err == nil {
		t.Fatal("send after close must fail")
	}
	if _, err := sess.(remote.AppLister).Apps(context.Background()); err == nil {
		t.Fatal("apps after close must fail")
	}
	if posts := f.postList(); len(posts) != 0 {
		t.Fatalf("closed session posted: %v", posts)
	}
}
