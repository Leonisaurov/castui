package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

// newRokuModel makes the active tab a Roku-like streaming session AND
// attaches an autonomous remote session through devicesvc (the production
// remote path). The returned fakeRemoteSession records universal commands.
func newRokuModel(t *testing.T) (*Model, *fakeRemoteSession) {
	t.Helper()
	m, _ := newTestModel(t)
	r := newFakeRoku()
	tb := m.tab()
	tb.session = r
	tb.events = r.events
	// The streaming tab is a Roku endpoint: its physical identity must be
	// the Roku identity (serial-derived), matching attachRemoteSvc.
	tb.dev.Kind = device.KindRoku
	tb.dev.ID = "TESTSERIAL0001"
	m.bindSessionCapabilities(tb)
	rs := &fakeRemoteSession{}
	attachRemoteSvc(t, m, rs, "TESTSERIAL0001")
	return m, rs
}

func TestRemoteOpensAndMapsKeys(t *testing.T) {
	m, r := newRokuModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	update(t, m, key("k"))
	if !m.remoteOpen {
		t.Fatal("k did not open the remote")
	}
	table := []struct{ key, want string }{
		{"up", "up"}, {"down", "down"}, {"left", "left"}, {"right", "right"},
		{"enter", "ok"}, {"backspace", "back"}, {"h", "home"},
		{"p", "pause"}, {"f", "fast_forward"}, {"r", "rewind"},
		{"+", "vol_up"}, {"-", "vol_down"}, {"m", "mute"}, {"i", "info"},
	}
	for _, tc := range table {
		cmd := update(t, m, key(tc.key))
		if cmd == nil {
			t.Fatalf("%q produced no command", tc.key)
		}
		msg := cmd()
		update(t, m, msg)
		if !r.has(tc.want) {
			t.Fatalf("%q did not send %s: %v", tc.key, tc.want, r.calls)
		}
		if _, ok := msg.(remoteMsg); !ok {
			t.Fatalf("%q returned %T", tc.key, msg)
		}
	}
}

func TestRemoteButtonLabelsUseDeviceAndProtocolOverrides(t *testing.T) {
	m, _ := newRokuModel(t)
	b, ok := buttonByID("up")
	if !ok {
		t.Fatal("up button missing")
	}
	protocol := m.remoteProvider()
	if protocol == "" {
		t.Fatal("remote protocol unavailable")
	}
	deviceID := m.remoteDeviceID
	if deviceID == "" {
		t.Fatal("remote physical device ID unavailable")
	}
	m.cfgRemoteLayouts = map[string]map[string]string{
		protocol: {"up": "Protocol Up"},
		deviceID: {"up": "North"},
	}
	if got := m.buttonLabel(b); got != "North" {
		t.Fatalf("device-specific button label = %q, want North", got)
	}
	delete(m.cfgRemoteLayouts[deviceID], "up")
	if got := m.buttonLabel(b); got != "Protocol Up" {
		t.Fatalf("protocol button label = %q, want Protocol Up", got)
	}
	if b.cmd != "up" {
		t.Fatalf("label override changed button command to %q", b.cmd)
	}
}

func TestRemoteActionShortcutUsesConfiguredBinding(t *testing.T) {
	m, r := newRokuModel(t)
	m.cfgKeybindings = map[string]string{config.KeyRemoteHome: "H"}
	update(t, m, key("k"))
	before := len(r.calls)
	cmd := update(t, m, key("H"))
	if cmd == nil {
		t.Fatal("configured home shortcut produced no command")
	}
	update(t, m, cmd())
	if !r.has("home") {
		t.Fatalf("configured home shortcut did not dispatch home: %v", r.calls[before:])
	}
	before = len(r.calls)
	update(t, m, key("h"))
	if len(r.calls) != before {
		t.Fatalf("old home shortcut remained active after rebind: %v", r.calls[before:])
	}
}

func TestRemoteHintsOnlyAdvertiseSupportedCommands(t *testing.T) {
	m, _ := newRokuModel(t)
	shortcuts := m.remoteActionShortcutsHint()
	actions := strings.Join(shortcuts[:], " ")
	for _, unsupported := range []string{"n siguiente", "s stop"} {
		if strings.Contains(actions, unsupported) {
			t.Fatalf("unsupported command was advertised: %q in %q", unsupported, actions)
		}
	}
	if !strings.Contains(actions, "i info") {
		t.Fatalf("supported info command missing from shortcut hint: %q", actions)
	}
	modes := m.remoteModeShortcutsHint()
	for _, unsupported := range []string{"t texto", "l apps", "0-9"} {
		if strings.Contains(modes, unsupported) {
			t.Fatalf("unsupported mode was advertised: %q in %q", unsupported, modes)
		}
	}
	if !strings.Contains(modes, "v transportes") || !strings.Contains(modes, "d destinos") {
		t.Fatalf("available device-service modes missing: %q", modes)
	}
}

func TestRemoteCapturesKeys(t *testing.T) {
	m, r := newRokuModel(t)
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING"}
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"))
	update(t, m, key("k"))

	before := len(r.calls)
	update(t, m, key(" ")) // would be play/pause outside
	update(t, m, key("n")) // would be next outside
	update(t, m, key("p")) // maps to Play inside (allowed), tested separately
	for _, c := range r.calls[before:] {
		if strings.HasPrefix(c, "Pause") || strings.HasPrefix(c, "Load") {
			t.Fatalf("modal leaked a global action: %v", r.calls[before:])
		}
	}

	// r inside the modal is Rewind (universal command), not refresh.
	before = len(r.calls)
	cmd := update(t, m, key("r"))
	if cmd == nil {
		t.Fatal("r produced no command")
	}
	update(t, m, cmd())
	last := r.calls[len(r.calls)-1]
	if last != "rewind" {
		t.Fatalf("r inside modal = %q, want rewind", last)
	}
	if r.has("Status") {
		t.Fatalf("r refreshed status inside the modal: %v", r.calls)
	}
}

func TestRemoteEscClosesWithoutSending(t *testing.T) {
	m, r := newRokuModel(t)
	update(t, m, key("k"))
	before := len(r.calls)
	update(t, m, key("esc"))
	if len(r.calls) != before {
		t.Fatalf("esc sent something: %v", r.calls[before:])
	}
	if m.remoteOpen {
		t.Fatal("esc did not close the remote")
	}
	if m.remoteErr != "" || m.remoteLast != "" {
		t.Fatalf("modal state not cleared: err=%q last=%q", m.remoteErr, m.remoteLast)
	}
}

func TestRemoteOnCastIsInformational(t *testing.T) {
	m, sess := newTestModel(t) // fakeSession, no autonomous remote service
	update(t, m, key("k"))
	// Without a device service there is no autonomous remote session: the
	// overlay opens informationally with every button disabled, and the
	// streaming session receives nothing. Navigation is never silently
	// reinterpreted as seek/volume.
	if !m.remoteOpen {
		t.Fatal("remote did not open on Cast")
	}
	if b, _ := buttonByID("up"); m.buttonEnabled(m.tab(), b) {
		t.Fatal("D-pad Up must be disabled without an autonomous remote")
	}
	if b, _ := buttonByID("playpause"); m.buttonEnabled(m.tab(), b) {
		t.Fatal("play/pause must be disabled without an autonomous remote")
	}
	if len(sess.calls) != 0 {
		t.Fatalf("Cast session received calls on open: %v", sess.calls)
	}
	before := len(sess.calls)
	update(t, m, key("up"))
	runCmd(t, update(t, m, key("h")))
	if len(sess.calls) != before {
		t.Fatalf("remote keys leaked into the streaming session: %v", sess.calls)
	}
}

func TestRemoteErrorStaysVisible(t *testing.T) {
	m, r := newRokuModel(t)
	r.err = errors.New("remote: HTTP 500")
	update(t, m, key("k"))

	msg := update(t, m, key("up"))()
	update(t, m, msg)
	if !m.remoteOpen {
		t.Fatal("a remote error closed the modal")
	}
	if !strings.Contains(m.remoteErr, "HTTP 500") {
		t.Fatalf("remoteErr = %q", m.remoteErr)
	}
	if m.remoteLast != "" {
		t.Fatalf("remoteLast = %q after an error", m.remoteLast)
	}
}

func TestRemoteRealKeyMsgs(t *testing.T) {
	m, r := newRokuModel(t)
	update(t, m, key("k"))
	cases := []struct {
		name string
		msg  tea.KeyMsg
		want string
	}{
		{"+", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'+'}}, "vol_up"},
		{"-", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'-'}}, "vol_down"},
		{"enter", tea.KeyMsg{Type: tea.KeyEnter}, "ok"},
		{"backspace", tea.KeyMsg{Type: tea.KeyBackspace}, "back"},
		{"up", tea.KeyMsg{Type: tea.KeyUp}, "up"},
		{"down", tea.KeyMsg{Type: tea.KeyDown}, "down"},
		{"left", tea.KeyMsg{Type: tea.KeyLeft}, "left"},
		{"right", tea.KeyMsg{Type: tea.KeyRight}, "right"},
	}
	for _, tc := range cases {
		if got := tc.msg.String(); got != tc.name {
			t.Fatalf("KeyMsg.String() = %q, want %q", got, tc.name)
		}
		cmd := update(t, m, tc.msg)
		if cmd == nil {
			t.Fatalf("%q produced no command", tc.name)
		}
		runCmd(t, cmd)
		if !r.has(tc.want) {
			t.Fatalf("%q did not send %s: %v", tc.name, tc.want, r.calls)
		}
	}
}

func TestRemoteHelpMatchesMappings(t *testing.T) {
	m, _ := newRokuModel(t)
	update(t, m, key("k"))
	view := m.View()
	for _, id := range []string{"up", "down", "left", "right", "ok", "back", "home", "info"} {
		button, ok := buttonByID(id)
		if !ok || !m.buttonEnabled(m.tab(), button) {
			t.Fatalf("Roku fixture must support button %q", id)
		}
		if label := m.buttonLabel(button); !strings.Contains(view, label) {
			t.Errorf("remote view does not show supported %s button label %q", id, label)
		}
	}
	shortcuts := m.remoteActionShortcutsHint()
	for _, hint := range []string{"f avance", "r rebobinar", "m mute", "i info", "h inicio"} {
		if !strings.Contains(strings.Join(shortcuts[:], " "), hint) {
			t.Errorf("remote view does not show supported shortcut %q: %v", hint, shortcuts)
		}
	}
	for _, unsupported := range []string{"n siguiente", "s stop", "t texto", "l apps", "0-9"} {
		if strings.Contains(view, unsupported) {
			t.Errorf("remote view advertises unsupported command %q", unsupported)
		}
	}
}

func TestRemoteCtrlCQuits(t *testing.T) {
	m, _ := newRokuModel(t)
	update(t, m, key("k"))
	cmd := update(t, m, key("ctrl+c"))
	if !m.quitting {
		t.Fatal("ctrl+c did not quit")
	}
	if cmd == nil {
		t.Fatal("ctrl+c did not return tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ctrl+c did not return tea.Quit")
	}
}
