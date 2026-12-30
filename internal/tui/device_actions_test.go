package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
)

func actionByKind(t *testing.T, actions []deviceAction, kind deviceActionKind) deviceAction {
	t.Helper()
	for _, a := range actions {
		if a.Kind == kind {
			return a
		}
	}
	t.Fatalf("action kind %d not present", kind)
	return deviceAction{}
}

func TestDeviceActionsDeriveFromCapabilities(t *testing.T) {
	cases := []struct {
		name       string
		dev        device.Device
		wantRemote bool
		wantStream bool
	}{
		{
			name:       "cast (streaming only)",
			dev:        device.Device{Kind: device.KindCast, Name: "CastTestReceiver", Host: "192.0.2.10", ID: "CAST-TEST-1"},
			wantRemote: false,
			wantStream: true,
		},
		{
			name:       "roku (remote + playback)",
			dev:        device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.11", ID: "SERIAL-TEST-1"},
			wantRemote: true,
			wantStream: true,
		},
		{
			name:       "android tv remote only",
			dev:        device.Device{Kind: device.KindAndroidTV, Name: "AndroidTestReceiver", Host: "192.0.2.12"},
			wantRemote: true,
			wantStream: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actions := deviceActionsFor(tc.dev)
			if len(actions) != len(deviceActionKinds()) {
				t.Fatalf("got %d actions, want %d", len(actions), len(deviceActionKinds()))
			}
			if got := actionByKind(t, actions, DeviceActionRemote).Enabled; got != tc.wantRemote {
				t.Errorf("remote enabled = %v, want %v", got, tc.wantRemote)
			}
			if got := actionByKind(t, actions, DeviceActionStream).Enabled; got != tc.wantStream {
				t.Errorf("stream enabled = %v, want %v", got, tc.wantStream)
			}
			if !actionByKind(t, actions, DeviceActionInfo).Enabled {
				t.Error("info must always be enabled")
			}
			if !actionByKind(t, actions, DeviceActionCapabilities).Enabled {
				t.Error("capabilities must always be enabled")
			}
			// Disabled actions must explain themselves, never be blank.
			for _, a := range actions {
				if !a.Enabled && a.Reason == "" {
					t.Errorf("disabled action %q has no reason", a.Label)
				}
			}
		})
	}
}

func TestDeviceActionDefaultNeverImpliesStreaming(t *testing.T) {
	roku := device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.11", ID: "SERIAL-TEST-1"}
	actions := deviceActionsFor(roku)
	idx := deviceActionDefaultIndex(actions)
	if actions[idx].Kind == DeviceActionStream {
		t.Fatal("default action must not be streaming")
	}
	if actions[idx].Kind != DeviceActionRemote {
		t.Fatalf("default = %v, want remote for a remote-capable device", actions[idx].Kind)
	}
	// Remote-only device: default is still remote, never stream.
	atv := device.Device{Kind: device.KindAndroidTV, Name: "AndroidTestReceiver", Host: "192.0.2.12"}
	actions = deviceActionsFor(atv)
	idx = deviceActionDefaultIndex(actions)
	if actions[idx].Kind != DeviceActionRemote {
		t.Fatalf("default for remote-only = %v, want remote", actions[idx].Kind)
	}
}

func TestDeviceActionMoveSkipsDisabled(t *testing.T) {
	cast := device.Device{Kind: device.KindCast, Name: "CastTestReceiver", Host: "192.0.2.10", ID: "CAST-TEST-1"}
	actions := deviceActionsFor(cast)
	// Remote (index 0) is disabled for Cast; moving down from the default
	// must land on the next enabled action, not on a disabled one.
	start := deviceActionDefaultIndex(actions)
	if actions[start].Enabled != true {
		t.Fatalf("default index %d is disabled", start)
	}
	next := deviceActionMove(actions, start, 1)
	if !actions[next].Enabled {
		t.Fatalf("move landed on disabled action %d", next)
	}
	prev := deviceActionMove(actions, start, -1)
	if !actions[prev].Enabled {
		t.Fatalf("move back landed on disabled action %d", prev)
	}
}

// TestPickerSelectionDoesNotStreamOrOpenRemote pins the integrated flow:
// highlighting+selecting a device only opens the action step — no
// streaming tab, no remote session. Choosing Info stays read-only;
// choosing Remote opens the autonomous session without a streaming tab.
func TestPickerSelectionDoesNotStreamOrOpenRemote(t *testing.T) {
	svc := devicesvc.New(nil)
	roku := device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.11", ID: "SERIAL-TEST-1"}
	m := New(context.Background(), Options{
		Devices:    []device.Device{roku},
		State:      nil,
		DevicesSvc: svc,
		Connect: func(context.Context, device.Device) (Target, error) {
			t.Fatal("selection must not connect streaming")
			return Target{}, nil
		},
		Debugf: func(string, ...any) {},
	})
	defer m.Shutdown()
	if !m.picker {
		t.Fatal("model must start on the picker")
	}
	physID := roku.Physical().ID
	if _, err := svc.Register(roku.Physical()); err != nil {
		t.Fatal(err)
	}

	// Select: action step opens, nothing streams, no remote session.
	if cmd := update(t, m, key("enter")); cmd != nil {
		t.Fatal("selection returned a command (connect/open)")
	}
	if !m.deviceActionOpen {
		t.Fatal("action step did not open")
	}
	if len(m.tabs) != 0 {
		t.Fatalf("selection created %d streaming tabs", len(m.tabs))
	}
	if _, ok := svc.RemoteSession(physID); ok {
		t.Fatal("selection opened a remote session")
	}

	// Info page is read-only: no session, no tab.
	for i, a := range m.deviceActionList {
		if a.Kind == DeviceActionInfo {
			m.deviceActionIdx = i
		}
	}
	_ = update(t, m, key("enter"))
	if m.deviceActionView != 1 {
		t.Fatalf("info view = %d, want 1", m.deviceActionView)
	}
	if len(m.tabs) != 0 {
		t.Fatal("info opened a streaming tab")
	}
	if _, ok := svc.RemoteSession(physID); ok {
		t.Fatal("info opened a remote session")
	}
	_ = update(t, m, key("esc")) // back to choose list

	// Remote: opens a dormant remote workspace without starting streaming.
	for i, a := range m.deviceActionList {
		if a.Kind == DeviceActionRemote {
			m.deviceActionIdx = i
		}
	}
	_ = update(t, m, key("enter"))
	if m.deviceActionOpen {
		t.Fatal("action step stayed open after choosing remote")
	}
	if len(m.tabs) != 1 || m.tab().session != nil || m.tab().workspace.mode != workspaceRemote {
		t.Fatalf("remote choice workspace = tabs:%d session:%v mode:%v, want one dormant remote workspace", len(m.tabs), m.tab().session, m.tab().workspace.mode)
	}
	if m.remoteDeviceID != physID {
		t.Fatalf("remote target = %q, want %q", m.remoteDeviceID, physID)
	}
}

func TestRenderDeviceActionsShowsReason(t *testing.T) {
	cast := device.Device{Kind: device.KindCast, Name: "CastTestReceiver", Host: "192.0.2.10", ID: "CAST-TEST-1"}
	actions := deviceActionsFor(cast)
	out := renderDeviceActions("CastTestReceiver", actions, 0, 80, true)
	if !strings.Contains(out, "Abrir mando") {
		t.Error("expected remote action row")
	}
	if !strings.Contains(out, "no anuncia control remoto") {
		t.Error("expected disabled reason for unsupported remote")
	}
}
