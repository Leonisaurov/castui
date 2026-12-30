package devicesvc

import (
	"context"
	"errors"
	"testing"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

type fakeAppSession struct {
	id     string
	apps   []remote.App
	err    error
	closed bool
	caps   remote.Caps
}

func (f *fakeAppSession) DeviceID() string { return f.id }
func (f *fakeAppSession) Protocol() string { return "roku-ecp" }
func (f *fakeAppSession) State() remote.SessionState {
	if f.closed {
		return remote.StateDisconnected
	}
	return remote.StateConnected
}
func (f *fakeAppSession) Caps() remote.Caps {
	if len(f.caps.Commands) > 0 {
		return f.caps
	}
	return remote.Caps{Commands: []remote.Command{remote.CmdLaunchApp}}
}
func (f *fakeAppSession) Send(_ context.Context, _ remote.Command, _ string) error { return f.err }
func (f *fakeAppSession) Close() error                                             { f.closed = true; return nil }
func (f *fakeAppSession) Apps(_ context.Context) ([]remote.App, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.apps, nil
}

func svcWithSession(sess remote.Session) *Service {
	svc := New(map[string]RemoteConnector{
		"roku-ecp": func(_ context.Context, deviceID string, _ device.Endpoint) (remote.Session, error) {
			return sess, nil
		},
	})
	obs := device.FromRokuDevice("Tv", "192.0.2.1", "Model", "SERIAL1", 8060)
	obs.Capabilities[0].Verified = true
	if _, err := svc.Register(obs); err != nil {
		panic(err)
	}
	return svc
}

func TestRemoteAppsGating(t *testing.T) {
	ctx := context.Background()
	// Happy path: live session advertising launch_app.
	sess := &fakeAppSession{id: "", apps: []remote.App{{ID: "12", Name: "Netflix"}}}
	svc := svcWithSession(sess)
	var id string
	for k := range svc.devices {
		id = k
	}
	sess.id = id
	if _, err := svc.OpenRemote(ctx, id); err != nil {
		t.Fatalf("OpenRemote: %v", err)
	}
	apps, err := svc.RemoteApps(ctx, id)
	if err != nil || len(apps) != 1 || apps[0].ID != "12" {
		t.Fatalf("RemoteApps = %+v err=%v", apps, err)
	}
	// Defensive copy: mutating the result must not mutate the session slice on next call.
	apps[0].ID = "evil"
	again, _ := svc.RemoteApps(ctx, id)
	if again[0].ID != "12" {
		t.Fatalf("RemoteApps leaked internal slice: %+v", again)
	}

	// Unknown device: not connected.
	if _, err := svc.RemoteApps(ctx, "roku-ecp:nope"); !errors.Is(err, remote.ErrNotConnected) {
		t.Errorf("unknown device err = %v", err)
	}

	// Caps without launch_app: unsupported, session untouched.
	noLaunch := &fakeAppSession{id: id, caps: remote.Caps{Commands: []remote.Command{remote.CmdHome}}}
	svc2 := svcWithSession(noLaunch)
	noLaunch.id = id
	if _, err := svc2.OpenRemote(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.RemoteApps(ctx, id); !errors.Is(err, remote.ErrUnsupported) {
		t.Errorf("no-launch caps err = %v", err)
	}

	// Closed session: not connected.
	sess.closed = true
	if _, err := svc.RemoteApps(ctx, id); !errors.Is(err, remote.ErrNotConnected) {
		t.Errorf("closed session err = %v", err)
	}
}
