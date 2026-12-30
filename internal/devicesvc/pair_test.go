package devicesvc

import (
	"context"
	"errors"
	"testing"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

type fakeInputPairer struct {
	fields []remote.PairField
	req    *remote.PairRequest
	err    error
}

func (f *fakeInputPairer) Connect(context.Context, string, string, int) (remote.Session, error) {
	return nil, remote.Unsupported("test", remote.CmdUp)
}

func (f *fakeInputPairer) PairFields() []remote.PairField {
	return append([]remote.PairField(nil), f.fields...)
}

func (f *fakeInputPairer) PairWithInput(_ context.Context, req remote.PairRequest) error {
	cp := req
	cp.Input = map[string]string{}
	for k, v := range req.Input {
		cp.Input[k] = v
	}
	f.req = &cp
	return f.err
}

func pairTestDevice() device.PhysicalDevice {
	return device.PhysicalDevice{
		ID:          "androidtv-adb:TEST",
		DisplayName: "TV",
		Capabilities: []device.EndpointCapability{{
			Protocol: "androidtv-adb",
			Kind:     device.CapRemoteControl,
			Endpoint: device.Endpoint{Host: "192.0.2.10", Port: 5555},
			Verified: true,
		}},
	}
}

func TestPairFieldsAndInputRouting(t *testing.T) {
	fp := &fakeInputPairer{fields: []remote.PairField{
		{ID: "code", Label: "Código", Secret: true, Required: true},
	}}
	svc := New(nil)
	if err := svc.RegisterConnector("androidtv-adb", fp); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(pairTestDevice()); err != nil {
		t.Fatal(err)
	}
	fields, err := svc.PairFields("androidtv-adb:TEST")
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 1 || fields[0].ID != "code" || !fields[0].Secret || !fields[0].Required {
		t.Fatalf("fields = %+v", fields)
	}
	fields[0].ID = "mutated"
	fields2, _ := svc.PairFields("androidtv-adb:TEST")
	if fields2[0].ID != "code" {
		t.Fatal("PairFields returned adapter-owned slice")
	}
	input := map[string]string{"code": "123456"}
	if err := svc.PairRemoteWithInput(context.Background(), "androidtv-adb:TEST", input); err != nil {
		t.Fatal(err)
	}
	if fp.req == nil || fp.req.DeviceID != "androidtv-adb:TEST" ||
		fp.req.Host != "192.0.2.10" || fp.req.Port != 5555 ||
		fp.req.Input["code"] != "123456" {
		t.Fatalf("request = %+v", fp.req)
	}
	input["code"] = "changed"
	if fp.req.Input["code"] != "123456" {
		t.Fatal("service aliased caller input map")
	}
}

func TestPairRemoteRejectsInputForPlainPairer(t *testing.T) {
	svc := New(nil)
	if err := svc.RegisterConnector("androidtv-adb", fakePairer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(pairTestDevice()); err != nil {
		t.Fatal(err)
	}
	err := svc.PairRemoteWithInput(context.Background(), "androidtv-adb:TEST",
		map[string]string{"code": "123456"})
	if !errors.Is(err, remote.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if err := svc.PairRemote(context.Background(), "androidtv-adb:TEST"); err != nil {
		t.Fatal(err)
	}
}

type fakePairer struct{}

func (fakePairer) Connect(context.Context, string, string, int) (remote.Session, error) {
	return nil, remote.Unsupported("test", remote.CmdUp)
}
func (fakePairer) Pair(context.Context, string, string, int) error { return nil }
