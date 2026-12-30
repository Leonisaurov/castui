package tui

import (
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/device"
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
			dev:        device.Device{Kind: device.KindCast, Name: "TV", Host: "192.0.2.10", ID: "castabc"},
			wantRemote: false,
			wantStream: true,
		},
		{
			name:       "roku (remote + playback)",
			dev:        device.Device{Kind: device.KindRoku, Name: "Roku", Host: "192.0.2.11", ID: "serial-1"},
			wantRemote: true,
			wantStream: true,
		},
		{
			name:       "android tv remote only",
			dev:        device.Device{Kind: device.KindAndroidTV, Name: "Android", Host: "192.0.2.12"},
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
	roku := device.Device{Kind: device.KindRoku, Name: "Roku", Host: "192.0.2.11", ID: "serial-1"}
	actions := deviceActionsFor(roku)
	idx := deviceActionDefaultIndex(actions)
	if actions[idx].Kind == DeviceActionStream {
		t.Fatal("default action must not be streaming")
	}
	if actions[idx].Kind != DeviceActionRemote {
		t.Fatalf("default = %v, want remote for a remote-capable device", actions[idx].Kind)
	}
	// Remote-only device: default is still remote, never stream.
	atv := device.Device{Kind: device.KindAndroidTV, Name: "Android", Host: "192.0.2.12"}
	actions = deviceActionsFor(atv)
	idx = deviceActionDefaultIndex(actions)
	if actions[idx].Kind != DeviceActionRemote {
		t.Fatalf("default for remote-only = %v, want remote", actions[idx].Kind)
	}
}

func TestDeviceActionMoveSkipsDisabled(t *testing.T) {
	cast := device.Device{Kind: device.KindCast, Name: "TV", Host: "192.0.2.10", ID: "castabc"}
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

func TestRenderDeviceActionsShowsReason(t *testing.T) {
	cast := device.Device{Kind: device.KindCast, Name: "TV", Host: "192.0.2.10", ID: "castabc"}
	actions := deviceActionsFor(cast)
	out := renderDeviceActions("TV", actions, 0, 80, true)
	if !strings.Contains(out, "Abrir mando") {
		t.Error("expected remote action row")
	}
	if !strings.Contains(out, "no anuncia control remoto") {
		t.Error("expected disabled reason for unsupported remote")
	}
}
