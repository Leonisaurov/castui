package devicesvc

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

type fakeVerifierConnector struct {
	serial string
	verr   error
	calls  int
}

func (f *fakeVerifierConnector) Connect(context.Context, string, string, int) (remote.Session, error) {
	return nil, remote.Unsupported("test", remote.CmdUp)
}

func (f *fakeVerifierConnector) VerifyEndpoint(_ context.Context, host string, port int) (string, error) {
	f.calls++
	if f.verr != nil {
		return "", f.verr
	}
	return f.serial, nil
}

func androidTVProvisionalDevice() device.PhysicalDevice {
	return device.FromAndroidTVDevice("TV", "192.0.2.10", "", "", 5555)
}

func TestVerifyRemoteMarksEndpointVerifiedAndStoresSerial(t *testing.T) {
	dev := androidTVProvisionalDevice()
	fc := &fakeVerifierConnector{serial: "SERIAL123"}
	svc := New(nil)
	if err := svc.RegisterConnector("androidtv-adb", fc); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	got, err := svc.VerifyRemote(context.Background(), dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := got.RemoteEndpoint()
	if !ok || !c.Verified {
		t.Fatalf("capability not verified: %+v ok=%v", c, ok)
	}
	if c.Metadata[device.SerialMetadataKey] != "SERIAL123" {
		t.Fatalf("serial metadata = %+v", c.Metadata)
	}
	if fc.calls != 1 {
		t.Fatalf("verifier calls = %d", fc.calls)
	}
}

func TestVerifyRemoteAuthRequiredStillVerifiesForPairing(t *testing.T) {
	dev := androidTVProvisionalDevice()
	fc := &fakeVerifierConnector{verr: fmt.Errorf("%w: unauthorized", remote.ErrAuthRequired)}
	svc := New(nil)
	if err := svc.RegisterConnector("androidtv-adb", fc); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	_, err := svc.VerifyRemote(context.Background(), dev.ID)
	if !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("err = %v, want ErrAuthRequired", err)
	}
	stored, ok := svc.Device(dev.ID)
	if !ok {
		t.Fatal("device missing")
	}
	c, ok := stored.RemoteEndpoint()
	if !ok || !c.Verified {
		t.Fatalf("auth-required endpoint not identified as verified: %+v ok=%v", c, ok)
	}
}

func TestVerifyRemoteUnsupportedStaysFailClosed(t *testing.T) {
	dev := androidTVProvisionalDevice()
	svc := New(nil)
	if err := svc.RegisterConnector("androidtv-adb", fakePairer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyRemote(context.Background(), dev.ID); !errors.Is(err, remote.ErrUnverified) {
		t.Fatalf("err = %v, want ErrUnverified", err)
	}
	if _, err := svc.OpenRemote(context.Background(), dev.ID); !errors.Is(err, remote.ErrUnverified) {
		t.Fatalf("OpenRemote err = %v, want ErrUnverified", err)
	}
}
