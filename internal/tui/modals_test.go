package tui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/probe"
	"github.com/leonisauro/castui/internal/resolve"
)

func typeText(t *testing.T, m *Model, text string) {
	t.Helper()
	for _, r := range text {
		update(t, m, key(string(r)))
	}
}

func TestURLInputDirect(t *testing.T) {
	m, sess := newTestModel(t)
	var gotRaw string
	m.opts.Resolve = func(_ context.Context, raw string) (resolve.Item, error) {
		gotRaw = raw
		return resolve.Item{Title: "clip", URL: "http://cdn/clip.mp4", MIME: "video/mp4"}, nil
	}

	update(t, m, key("u"))
	if !m.urlOpen {
		t.Fatal("u did not open the URL input")
	}
	typeText(t, m, "http://cdn/clip.mp4")
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("enter did not start resolution")
	}
	cmd = update(t, m, cmd())
	if gotRaw != "http://cdn/clip.mp4" {
		t.Fatalf("resolved %q", gotRaw)
	}
	if m.urlOpen {
		t.Fatal("URL modal stayed open after success")
	}
	if m.tab().q.Len() != 1 {
		t.Fatalf("queue len = %d", m.tab().q.Len())
	}
	runCmd(t, cmd)
	if !sess.has("Load:clip") {
		t.Fatalf("calls = %v", sess.calls)
	}
}

func TestURLInputErrorKeepsAppOpen(t *testing.T) {
	m, _ := newTestModel(t)
	m.opts.Resolve = func(context.Context, string) (resolve.Item, error) {
		return resolve.Item{}, errors.New("URL no soportada / yt-dlp no disponible")
	}
	update(t, m, key("u"))
	typeText(t, m, "https://example.com/page")
	cmd := update(t, m, key("enter"))
	update(t, m, cmd())

	if !m.urlOpen {
		t.Fatal("the URL modal closed on error")
	}
	if !strings.Contains(m.urlErr, "yt-dlp no disponible") {
		t.Fatalf("urlErr = %q", m.urlErr)
	}
	if m.quitting {
		t.Fatal("an error must not quit")
	}
	if cmd := update(t, m, key("esc")); cmd != nil {
		t.Fatal("esc did not just close the modal")
	}
	if m.urlOpen {
		t.Fatal("esc did not close the URL modal")
	}
}

func TestDeviceSelectorOpensAndFocusesTabs(t *testing.T) {
	m, oldSess := newTestModel(t)
	oldMedia := m.tab().media.(*fakeMedia)
	m.tab().state = cast.State{PlayerState: "IDLE"}
	m.devices = []device.Device{{Kind: device.KindCast, Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009}}
	newSess := newFakeSession()
	newMedia := &fakeMedia{}
	var connectedTo device.Device
	m.opts.Scan = func(context.Context) ([]device.Device, error) {
		return []device.Device{
			{Kind: device.KindCast, Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009},
			{Kind: device.KindCast, Name: "OtroCast", Host: "192.0.2.77", Port: 8009},
		}, nil
	}
	m.opts.Connect = func(_ context.Context, dev device.Device) (Target, error) {
		connectedTo = dev
		return Target{Session: newSess, Media: newMedia, ServerURL: "http://192.0.2.77:5000"}, nil
	}

	cmd := update(t, m, key("d"))
	if !m.deviceOpen {
		t.Fatal("d did not open the device selector")
	}
	cmd = update(t, m, cmd()) // scan result
	if len(m.deviceList) != 2 || m.deviceIdx != 0 {
		t.Fatalf("devices=%v idx=%d", m.deviceList, m.deviceIdx)
	}
	update(t, m, key("down"))
	cmd = update(t, m, key("enter"))
	if !m.deviceActionOpen {
		t.Fatal("enter on a device must open the explicit action step")
	}
	if len(m.tabs) != 1 || cmd != nil {
		t.Fatalf("selecting a device must not stream yet: tabs=%d cmd=%v", len(m.tabs), cmd)
	}
	// Cast: default action is Reproducir; choose it explicitly.
	cmd = update(t, m, key("enter"))
	if oldSess.closed {
		t.Fatal("opening a new tab must not close the existing session")
	}
	if oldMedia.closed {
		t.Fatal("opening a new tab must not close the existing media server")
	}
	if cmd == nil {
		t.Fatal("no connect command")
	}
	if len(m.tabs) != 2 || m.active != 1 {
		t.Fatalf("tabs=%d active=%d, want a new active tab", len(m.tabs), m.active)
	}
	update(t, m, cmd())
	if connectedTo.Host != "192.0.2.77" {
		t.Fatalf("connected to %s", connectedTo.String())
	}
	tb := m.tab()
	if tb.session != newSess || tb.media != newMedia || tb.serverURL != "http://192.0.2.77:5000" {
		t.Fatalf("new tab not bound: session=%v server=%q", tb.session, tb.serverURL)
	}
	if tb.q.Len() != 0 || tb.autoplay {
		t.Fatalf("a new tab must not inherit autoplay: q=%d autoplay=%v", tb.q.Len(), tb.autoplay)
	}

	// Re-opening the selector and choosing an already open device focuses it
	// instead of duplicating it.
	// A newly opened Cast workspace owns its empty browser modal. Close that
	// modal before using the device-picker shortcut, as a user must do too.
	if !m.browserOpen {
		t.Fatal("new Cast workspace should open its browser")
	}
	update(t, m, key("esc"))
	cmd = update(t, m, key("t"))
	if cmd == nil || !m.deviceOpen {
		t.Fatalf("reopening device selector did not start its scan: cmd=%v open=%v browser=%v", cmd != nil, m.deviceOpen, m.browserOpen)
	}
	cmd = update(t, m, cmd())
	update(t, m, key("up"))                            // back to CastTestReceiverA (index 0)
	update(t, m, key("enter"))                         // open the action step
	if cmd := update(t, m, key("enter")); cmd != nil { // Reproducir
		t.Fatal("focusing an open tab must not reconnect")
	}
	if m.active != 0 || len(m.tabs) != 2 {
		t.Fatalf("focus failed: active=%d tabs=%d", m.active, len(m.tabs))
	}
}

func TestDeviceSelectorDoesNotHotSwitch(t *testing.T) {
	m, oldSess := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	m.devices = []device.Device{
		{Kind: device.KindCast, Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009},
		{Kind: device.KindCast, Name: "OtroCast", Host: "192.0.2.77", Port: 8009},
	}
	m.opts.Scan = func(context.Context) ([]device.Device, error) { return m.devices, nil }
	m.opts.Connect = func(context.Context, device.Device) (Target, error) {
		return Target{Session: newFakeSession(), Media: &fakeMedia{}, ServerURL: "http://x"}, nil
	}

	cmd := update(t, m, key("d"))
	cmd = update(t, m, cmd())
	update(t, m, key("down"))
	if cmd := update(t, m, key("enter")); cmd != nil || !m.deviceActionOpen || len(m.tabs) != 1 {
		t.Fatalf("selecting must open the action step without streaming: cmd=%v open=%v tabs=%d", cmd, m.deviceActionOpen, len(m.tabs))
	}
	cmd = update(t, m, key("enter")) // Reproducir (Cast default)
	if cmd == nil {
		t.Fatal("no new tab while playing")
	}
	if oldSess.closed {
		t.Fatal("the playing tab's session was closed")
	}
	if len(m.tabs) != 2 || m.active != 1 {
		t.Fatalf("tabs=%d active=%d", len(m.tabs), m.active)
	}
}

func TestModalCapturesGlobalKeys(t *testing.T) {
	m, sess := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	m.openBrowser(m.tab())

	update(t, m, key(" "))
	if sess.has("Pause") || sess.has("Play") {
		t.Fatalf("space leaked through the modal: %v", sess.calls)
	}
	update(t, m, key("esc"))
	if m.browserOpen {
		t.Fatal("esc did not close the browser")
	}
}

func TestHelpOverlaySections(t *testing.T) {
	m, _ := newTestModel(t)
	update(t, m, key("?"))
	if !m.showHelp {
		t.Fatal("? did not open help")
	}
	view := renderString(m)
	for _, want := range []string{"Reproducción", "Cola", "Archivos", "URL", "Dispositivo", "Salir", "idleReason", "seek", "mute", "espacio"} {
		if !strings.Contains(view, want) {
			t.Errorf("help missing %q", want)
		}
	}
	update(t, m, key("esc"))
	if m.showHelp {
		t.Fatal("esc did not close help")
	}
}

func TestProbeInfoDrivesCardAndDurationFallback(t *testing.T) {
	m, sess := newTestModel(t)
	m.opts.Probe = func(context.Context, string) (probe.Info, error) {
		return probe.Info{VideoCodec: "h264", AudioCodec: "aac", Width: 1920, Height: 1036, Duration: 66 * time.Second}, nil
	}
	m.tab().q.Replace(qitem("a", "A"))
	cmd := update(t, m, m.playCurrentCmd(m.tab())())
	if cmd == nil {
		t.Fatal("no probe command after play")
	}
	runCmdUpdate(t, m, cmd)

	if m.tab().probeInfo.VideoCodec != "h264" {
		t.Fatalf("probeInfo = %+v", m.tab().probeInfo)
	}
	view := renderString(m)
	if !strings.Contains(view, "H.264 · AAC · 1920×1036 · 01:06") {
		t.Fatalf("card missing probe summary:\n%s", view)
	}
	if m.duration(m.tab()) != 66*time.Second {
		t.Fatalf("duration fallback = %v", m.duration(m.tab()))
	}
	m.tab().session = &ownershipTestSession{fakeSession: sess, owned: true}

	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 60 * time.Second}
	runCmd(t, update(t, m, key("right")))
	flushPendingSeek(t, m)
	if !sess.has("Seek:1m6s") {
		t.Fatalf("seek did not clamp to the probe duration: %v", sess.calls)
	}
}

func TestProbeWarningBanner(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().probeInfo = probe.Info{VideoCodec: "h264", AudioCodec: "ac3"}
	if !strings.Contains(renderString(m), "audio ac3") {
		t.Fatalf("warning not shown:\n%s", renderString(m))
	}
}

func TestPickerPreselectsPersistedDeviceWithoutConnecting(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	connects := 0
	m := New(context.Background(), Options{
		Devices: []device.Device{
			{Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009},
			{Name: "CastTestReceiverB", Host: "192.0.2.9", Port: 8009},
		},
		State: &config.State{LastDevice: "CastTestReceiverB"},
		Connect: func(context.Context, device.Device) (Target, error) {
			connects++
			return Target{}, errors.New("must not connect")
		},
		Debugf: func(string, ...any) {},
	})
	defer m.Shutdown()

	if !m.picker {
		t.Fatal("without -d the model must start on the picker")
	}
	if m.pickerIdx != 1 {
		t.Fatalf("pickerIdx = %d, want the persisted CastTestReceiverB at 1", m.pickerIdx)
	}
	_ = m.Init() // only arms the tick; must not start a connection
	if connects != 0 || len(m.tabs) != 0 {
		t.Fatalf("connected before Enter: connects=%d tabs=%d", connects, len(m.tabs))
	}

	// Enter selects the device and opens the explicit action step; it must
	// not start a connection by itself.
	if cmd := update(t, m, key("enter")); cmd != nil {
		t.Fatalf("Enter must open the action step, not connect: cmd=%v", cmd)
	}
	if !m.deviceActionOpen || len(m.tabs) != 0 || connects != 0 {
		t.Fatalf("selection must not connect: open=%v tabs=%d connects=%d", m.deviceActionOpen, len(m.tabs), connects)
	}
	// Choosing Reproducir is the explicit streaming action.
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("Reproducir did not start a connection")
	}
	runCmd(t, cmd)
	if connects != 1 {
		t.Fatalf("connects = %d, want 1 after choosing Reproducir", connects)
	}
}

func TestConnectPersistsDevice(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dev := device.Device{Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009}
	m := New(context.Background(), Options{
		Device: &dev,
		State:  &config.State{LastDir: "/videos"},
		Debugf: func(string, ...any) {},
	})
	m.Update(connectedMsg{
		tabID: m.tab().id,
		dev:   dev,
		target: Target{
			Session:   newFakeSession(),
			Media:     &fakeMedia{},
			ServerURL: "http://192.0.2.24:4000",
		},
	})
	st, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cwd, cwdErr := os.Getwd()
	if cwdErr != nil {
		t.Fatal(cwdErr)
	}
	if st.LastDevice != "CastTestReceiverA" || st.LastHost != "192.0.2.24" || st.LastDir != cwd {
		t.Fatalf("persisted state = %+v", st)
	}
	m.Shutdown()
}
