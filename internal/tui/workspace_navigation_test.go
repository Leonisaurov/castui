package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/queue"
)

func TestWorkspacePrimaryModesRenderAndPreservePlayback(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING", Position: 20}
	tb.mediaTitle = "current-item.mp4"
	tb.mediaURL = "http://127.0.0.1/current-item.mp4"

	view := renderString(m)
	for _, want := range []string{"Cast", "Remote Control", "Settings", "Files", "Library"} {
		if !strings.Contains(view, want) {
			t.Errorf("Cast workspace missing navigation label %q:\n%s", want, view)
		}
	}

	for _, tc := range []struct {
		key  string
		mode workspaceMode
	}{
		{key: "f2", mode: workspaceRemote},
		{key: "f3", mode: workspaceSettings},
		{key: "f1", mode: workspaceCast},
	} {
		update(t, m, key(tc.key))
		if got := tb.workspace.mode; got != tc.mode {
			t.Fatalf("mode after %s = %v, want %v", tc.key, got, tc.mode)
		}
		if tb.state.PlayerState != "PLAYING" || tb.mediaTitle != "current-item.mp4" {
			t.Fatalf("navigation changed playback state: state=%+v title=%q", tb.state, tb.mediaTitle)
		}
	}
	if len(sess.calls) != 0 {
		t.Fatalf("navigation issued playback commands: %v", sess.calls)
	}
}

func TestWorkspaceModesRestoreIndependentlyPerDevice(t *testing.T) {
	m, _ := newTestModel(t)
	first := m.tab()
	first.workspace.initialized = true
	first.workspace.mode = workspaceSettings
	first.workspace.settingsTab = fullTabKeybindings
	first.workspace.settingsIdx = 4
	first.workspace.browseMode = browseLibrary
	first.workspace.browserOpen = true
	first.workspace.library = browserState{initialized: true, dir: "/library/first", index: 2, offset: 1}

	second := addTab(t, m,
		device.Device{Kind: device.KindRoku, Name: "RokuWorkspace", Host: "192.0.2.41", Port: 8060},
		newFakeRoku())
	second.workspace.initialized = true
	second.workspace.mode = workspaceRemote
	second.workspace.browseMode = browseFiles
	second.workspace.files = browserState{initialized: true, dir: "/files/second", index: 3, offset: 2}
	m.active = 0
	m.restoreWorkspace(first)
	if m.fullSettingsTab != fullTabKeybindings || m.fullSettingsIdx != 4 {
		t.Fatalf("first workspace settings state = %d/%d, want %d/4", m.fullSettingsTab, m.fullSettingsIdx, fullTabKeybindings)
	}

	update(t, m, key("alt+right"))
	if m.browserDir != "/files/second" || m.browserIdx != 3 || m.browserOffset != 2 {
		t.Fatalf("second workspace Files state = %q/%d/%d", m.browserDir, m.browserIdx, m.browserOffset)
	}
	if m.browserMode != browseFiles || second.workspace.mode != workspaceRemote {
		t.Fatalf("second workspace mode state = primary %v, browser %v", second.workspace.mode, m.browserMode)
	}

	update(t, m, key("alt+left"))
	if m.browserDir != "/library/first" || m.browserMode != browseLibrary {
		t.Fatalf("first workspace Library state = %q/%v", m.browserDir, m.browserMode)
	}
	if m.fullSettingsTab != fullTabKeybindings || m.fullSettingsIdx != 4 {
		t.Fatalf("restored first settings state = %d/%d", m.fullSettingsTab, m.fullSettingsIdx)
	}
}

func TestRemoteWorkspaceConnectsCastOnlyForExplicitPlayback(t *testing.T) {
	m, _ := newTestModel(t)
	connects := 0
	m.opts.Connect = func(_ context.Context, _ device.Device) (Target, error) {
		connects++
		return Target{Session: newFakeSession(), Media: &fakeMedia{}}, nil
	}
	tb := m.newTab(device.Device{Kind: device.KindRoku, Name: "DormantRoku", Host: "192.0.2.42", Port: 8060})
	tb.connecting = false
	m.activateTab(len(m.tabs) - 1)
	if connects != 0 {
		t.Fatalf("selecting a device workspace connected Cast %d times", connects)
	}
	if cmd := m.switchWorkspaceMode(workspaceRemote); cmd != nil {
		t.Fatal("entering Remote Control unexpectedly connected Cast")
	}
	if cmd := m.switchWorkspaceMode(workspaceCast); cmd != nil {
		t.Fatal("returning to Cast unexpectedly connected before playback")
	}
	if connects != 0 || tb.session != nil {
		t.Fatalf("mode navigation connected a dormant Cast session: connects=%d session=%v", connects, tb.session)
	}

	item := queue.Item{ID: "explicit", Title: "explicit.mp4", Source: queue.Source{Path: "/videos/explicit.mp4", MIME: "video/mp4"}}
	tb.q.Replace(item)
	cmd := m.playItemCmd(tb, item)
	if cmd == nil || !tb.connecting || !tb.autoplay {
		t.Fatalf("explicit Play Now did not begin lazy connection: cmd=%v connecting=%v autoplay=%v", cmd != nil, tb.connecting, tb.autoplay)
	}
	if connects != 0 {
		t.Fatalf("Connect ran before the returned playback command: %d calls", connects)
	}
}

func TestInitialRemoteWorkspaceDoesNotConnectCast(t *testing.T) {
	physical := device.FromLGSSAPDevice("192.0.2.43", "uuid:lg-remote", device.LGSSAPSecurePort)
	endpoint, _ := physical.RemoteEndpointFor(device.LGSSAPProtocol)
	dev := device.Device{
		Kind:           device.Kind(device.LGSSAPProtocol),
		Name:           physical.DisplayName,
		Host:           endpoint.Endpoint.Host,
		Port:           endpoint.Endpoint.Port,
		ID:             physical.ID,
		PhysicalDevice: &physical,
	}
	connects := 0
	m := New(context.Background(), Options{
		Device:      &dev,
		StartRemote: true,
		State:       &config.State{},
		Connect: func(context.Context, device.Device) (Target, error) {
			connects++
			return Target{}, nil
		},
	})
	t.Cleanup(m.Shutdown)
	_ = m.Init()
	if tb := m.tab(); tb == nil || tb.connecting || tb.session != nil || tb.workspace.mode != workspaceRemote {
		t.Fatalf("initial LG workspace started Cast or missed Remote Control mode: tab=%+v", tb)
	}
	if connects != 0 {
		t.Fatalf("initial remote-only workspace called the Cast connector %d times", connects)
	}
	if !m.remoteOpen {
		t.Fatal("initial Remote Control workspace did not open its remote session path")
	}
}

func TestInitialCastWorkspaceCanDeferConnectionUntilPlayNow(t *testing.T) {
	physical := device.FromDLNADevice("LG Renderer", "LG Electronics", "OLED55-Test", "uuid:lg-stream",
		"192.0.2.44", 1400, "http://192.0.2.44:1400/desc.xml", "avtransport", "/control",
		"connection-manager", "/connection")
	endpoint, _ := physical.StreamingEndpoint()
	dev := device.Device{
		Kind:           device.KindDLNA,
		Name:           physical.DisplayName,
		Host:           endpoint.Endpoint.Host,
		Port:           endpoint.Endpoint.Port,
		ID:             physical.ID,
		PhysicalDevice: &physical,
	}
	connects := 0
	m := New(context.Background(), Options{
		Device:       &dev,
		DeferConnect: true,
		State:        &config.State{},
		Connect: func(context.Context, device.Device) (Target, error) {
			connects++
			return Target{}, nil
		},
	})
	t.Cleanup(m.Shutdown)
	_ = m.Init()
	tb := m.tab()
	if tb == nil || !m.browserOpen || tb.connecting || tb.session != nil {
		t.Fatalf("initial Cast workspace did not remain browse-only: tab=%+v browser=%v", tb, m.browserOpen)
	}
	item := queue.Item{ID: "approved", Title: "movie.mp4", Source: queue.Source{Path: "/videos/movie.mp4", MIME: "video/mp4"}}
	cmd := m.playItemCmd(tb, item)
	if cmd == nil || !tb.connecting || !tb.autoplay || connects != 0 {
		t.Fatalf("explicit Play Now did not defer connection to its command: cmd=%v connecting=%v autoplay=%v connects=%d",
			cmd != nil, tb.connecting, tb.autoplay, connects)
	}
}
