package adb

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeRunner struct {
	calls []string
	res   Result
	err   error
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (Result, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return f.res, f.err
}

func TestConnectAndShell(t *testing.T) {
	f := &fakeRunner{res: Result{Stdout: "connected to 192.0.2.50:5555\n"}}
	c := NewClient("adb", f)
	if err := c.Connect(context.Background(), "192.0.2.50:5555"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0] != "adb connect 192.0.2.50:5555" {
		t.Fatalf("calls = %v", f.calls)
	}
	f.res = Result{Stdout: "19\n"}
	if err := c.Keyevent(context.Background(), "192.0.2.50:5555", 19); err != nil {
		t.Fatal(err)
	}
	if f.calls[1] != "adb -s 192.0.2.50:5555 shell input keyevent 19" {
		t.Fatalf("keyevent call = %q", f.calls[1])
	}
	f.res = Result{Stdout: "ok\n"}
	if err := c.Text(context.Background(), "192.0.2.50:5555", "hi there"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.calls[2], "input text 'hi%sthere'") {
		t.Fatalf("text call = %q", f.calls[2])
	}
}

func TestClassifyUnauthorized(t *testing.T) {
	f := &fakeRunner{res: Result{Stderr: "error: device unauthorized.\n"}}
	c := NewClient("adb", f)
	err := c.Keyevent(context.Background(), "h:5555", 3)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestConnectIncompleteIsFailure(t *testing.T) {
	f := &fakeRunner{res: Result{Stdout: "failed to connect to 'h:5555': Connection refused\n"}}
	c := NewClient("adb", f)
	if err := c.Connect(context.Background(), "h:5555"); !errors.Is(err, ErrConnect) {
		t.Fatalf("err = %v, want ErrConnect", err)
	}
}

func TestTextRejectsControl(t *testing.T) {
	c := NewClient("adb", &fakeRunner{})
	if err := c.Text(context.Background(), "h:5555", "a\nb"); err == nil {
		t.Fatal("control characters must fail")
	}
}

func TestQuote(t *testing.T) {
	if got := Quote("a'b c"); got != `'a'\''b c'` {
		t.Fatalf("Quote = %q", got)
	}
}
