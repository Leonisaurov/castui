package androidtvadapter

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/adb"
	"github.com/leonisauro/castui/internal/remote"
)

type fakeADB struct {
	calls   []string
	fail    error
	out     adb.Result
	authOut bool
}

func (f *fakeADB) Run(_ context.Context, name string, args ...string) (adb.Result, error) {
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	if f.authOut {
		return adb.Result{Stderr: "error: device unauthorized.\n"}, errors.New("exit status 1")
	}
	if f.fail != nil {
		return adb.Result{}, f.fail
	}
	switch {
	case strings.HasPrefix(line, "adb connect "):
		return adb.Result{Stdout: "connected to " + args[1] + "\n"}, nil
	case strings.Contains(line, "getprop"):
		return adb.Result{Stdout: "SERIAL123\n"}, nil
	case strings.HasPrefix(line, "adb disconnect "):
		return adb.Result{Stdout: "disconnected " + args[1] + "\n"}, nil
	default:
		return f.out, nil
	}
}

func connectFake(t *testing.T, f *fakeADB) remote.Session {
	t.Helper()
	c := NewConnector(Options{Runner: f})
	sess, err := c.Connect(context.Background(), "androidtv-adb:ep:test", "192.0.2.50", 0)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	return sess
}

func TestCapsAndDispatch(t *testing.T) {
	f := &fakeADB{}
	sess := connectFake(t, f)
	caps := sess.Caps()
	for _, cmd := range []remote.Command{remote.CmdUp, remote.CmdOK, remote.CmdHome,
		remote.CmdVolUp, remote.CmdChannelDown, remote.CmdPlayPause,
		remote.CmdPower, remote.CmdPowerOff, remote.CmdDigit, remote.CmdText} {
		if !caps.Supported(cmd) {
			t.Errorf("caps missing %s", cmd)
		}
	}
	for _, cmd := range []remote.Command{remote.CmdLaunchApp, remote.CmdPowerOn, remote.CmdInput} {
		if caps.Supported(cmd) {
			t.Errorf("caps over-claim %s", cmd)
		}
	}
	if err := sess.Send(context.Background(), remote.CmdOK, ""); err != nil {
		t.Fatal(err)
	}
	if err := sess.Send(context.Background(), remote.CmdDigit, "7"); err != nil {
		t.Fatal(err)
	}
	if err := sess.Send(context.Background(), remote.CmdText, "hi there"); err != nil {
		t.Fatal(err)
	}
	foundOK, foundDigit, foundText := false, false, false
	for _, c := range f.calls {
		if strings.HasSuffix(c, "shell input keyevent 23") {
			foundOK = true
		}
		if strings.HasSuffix(c, "shell input keyevent 14") {
			foundDigit = true
		}
		if strings.Contains(c, "shell input text 'hi%sthere'") {
			foundText = true
		}
	}
	if !foundOK || !foundDigit || !foundText {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestUnsupportedAndInvalidBeforeDispatch(t *testing.T) {
	f := &fakeADB{}
	sess := connectFake(t, f)
	before := len(f.calls)
	if err := sess.Send(context.Background(), remote.CmdLaunchApp, "x"); !errors.Is(err, remote.ErrUnsupported) {
		t.Fatalf("unsupported err = %v", err)
	}
	for _, tc := range []struct {
		cmd remote.Command
		arg string
	}{
		{remote.CmdDigit, ""}, {remote.CmdDigit, "12"}, {remote.CmdText, ""},
		{remote.CmdText, "a\tb"},
	} {
		if err := sess.Send(context.Background(), tc.cmd, tc.arg); !errors.Is(err, remote.ErrInvalid) {
			t.Errorf("%s %q err = %v, want ErrInvalid", tc.cmd, tc.arg, err)
		}
	}
	if len(f.calls) != before {
		t.Fatalf("invalid commands reached adb: %v", f.calls[before:])
	}
}

func TestConnectUnauthorized(t *testing.T) {
	f := &fakeADB{authOut: true}
	c := NewConnector(Options{Runner: f})
	_, err := c.Connect(context.Background(), "androidtv-adb:ep:test", "192.0.2.50", 5555)
	if !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("err = %v, want ErrAuthRequired", err)
	}
}

func TestVerifyEndpointReleasesTemporaryConnection(t *testing.T) {
	f := &fakeADB{}
	c := NewConnector(Options{Runner: f})
	serial, err := c.VerifyEndpoint(context.Background(), "192.0.2.50", 0)
	if err != nil {
		t.Fatal(err)
	}
	if serial != "SERIAL123" {
		t.Fatalf("serial = %q", serial)
	}
	var connected, probed, disconnected bool
	for _, call := range f.calls {
		if strings.HasPrefix(call, "adb connect 192.0.2.50:5555") {
			connected = true
		}
		if strings.Contains(call, "getprop") && strings.Contains(call, "ro.serialno") {
			probed = true
		}
		if strings.HasPrefix(call, "adb disconnect 192.0.2.50:5555") {
			disconnected = true
		}
	}
	if !connected || !probed || !disconnected {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestVerifyEndpointKeepsActiveSessionConnection(t *testing.T) {
	f := &fakeADB{}
	c := NewConnector(Options{Runner: f})
	sess, err := c.Connect(context.Background(), "androidtv-adb:ep:test", "192.0.2.50", 5555)
	if err != nil {
		t.Fatal(err)
	}
	before := len(f.calls)
	if _, err := c.VerifyEndpoint(context.Background(), "192.0.2.50", 5555); err != nil {
		t.Fatal(err)
	}
	for _, call := range f.calls[before:] {
		if strings.HasPrefix(call, "adb disconnect ") {
			t.Fatalf("verification disconnected active session: %v", f.calls[before:])
		}
	}
	if err := sess.Send(context.Background(), remote.CmdHome, ""); err != nil {
		t.Fatal(err)
	}
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	disconnects := 0
	for _, call := range f.calls {
		if strings.HasPrefix(call, "adb disconnect 192.0.2.50:5555") {
			disconnects++
		}
	}
	if disconnects != 1 {
		t.Fatalf("disconnect calls = %d, want 1: %v", disconnects, f.calls)
	}
}

func TestSendAfterCloseRefuses(t *testing.T) {
	f := &fakeADB{}
	sess := connectFake(t, f)
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	before := len(f.calls)
	if err := sess.Send(context.Background(), remote.CmdHome, ""); !errors.Is(err, remote.ErrNotConnected) {
		t.Fatalf("err = %v, want ErrNotConnected", err)
	}
	if len(f.calls) != before {
		t.Fatal("closed session dispatched")
	}
	if sess.State().Usable() {
		t.Fatal("closed session must not be usable")
	}
}

func TestPairWithCodeSeparate(t *testing.T) {
	f := &fakeADB{}
	c := NewConnector(Options{Runner: f})
	if err := c.PairWithCode(context.Background(), "192.0.2.50", 37000, "123456"); err == nil {
		t.Fatal("unexpected fake pair success")
	}
	found := false
	for _, call := range f.calls {
		if strings.HasPrefix(call, "adb pair 192.0.2.50:37000 ") {
			found = true
		}
	}
	if !found {
		t.Fatalf("pair not invoked through boundary: %v", f.calls)
	}
}

func TestPairFieldsAndInputValidation(t *testing.T) {
	f := &fakeADB{}
	c := NewConnector(Options{Runner: f})
	fields := c.PairFields()
	if len(fields) != 2 {
		t.Fatalf("PairFields = %+v", fields)
	}
	var codeField remote.PairField
	for _, fld := range fields {
		if fld.ID == PairFieldCode {
			codeField = fld
		}
	}
	if codeField.ID == "" || !codeField.Secret || !codeField.Required {
		t.Fatalf("code field must be secret+required: %+v", codeField)
	}
	before := len(f.calls)
	bad := []remote.PairRequest{
		{Host: "192.0.2.50", Input: nil},
		{Host: "", Input: map[string]string{PairFieldCode: "123456"}},
		{Host: "192.0.2.50", Input: map[string]string{PairFieldCode: "12ab56"}},
		{Host: "192.0.2.50", Input: map[string]string{PairFieldCode: "123456", PairFieldPairingPort: "abc"}},
		{Host: "192.0.2.50", Input: map[string]string{PairFieldCode: "123456", "unknown": "x"}},
	}
	for _, req := range bad {
		err := c.PairWithInput(context.Background(), req)
		if !errors.Is(err, remote.ErrInvalid) {
			t.Errorf("req %+v err = %v, want ErrInvalid", req, err)
		}
		if err != nil && strings.Contains(err.Error(), "123456") {
			t.Errorf("error leaked pairing code: %v", err)
		}
	}
	if len(f.calls) != before {
		t.Fatalf("invalid pairing reached adb: %v", f.calls[before:])
	}
	f.out = adb.Result{Stdout: "Successfully paired to 192.0.2.50:37000\n"}
	err := c.PairWithInput(context.Background(), remote.PairRequest{
		Host:  "192.0.2.50",
		Port:  5555,
		Input: map[string]string{PairFieldCode: "123456", PairFieldPairingPort: "37000"},
	})
	if err != nil {
		t.Fatalf("PairWithInput: %v", err)
	}
	found := false
	for _, call := range f.calls[before:] {
		if strings.HasPrefix(call, "adb pair 192.0.2.50:37000 ") {
			found = true
		}
	}
	if !found {
		t.Fatalf("pair not invoked with pairing port: %v", f.calls[before:])
	}
	var _ remote.InputPairer = c
}
