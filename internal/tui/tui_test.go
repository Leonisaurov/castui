package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
	"github.com/leonisauro/castui/internal/media"
	"github.com/leonisauro/castui/internal/probe"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/streaming"
)

// fakeRemoteSession is an in-memory remote.Session double for tests of the
// autonomous remote path (devicesvc -> SendRemote). It records universal
// commands and advertises Roku-like caps.
type fakeRemoteSession struct {
	id         string
	calls      []string
	args       []string
	err        error
	closed     bool
	omitReplay bool
	extra      []remote.Command // additional advertised commands (text/digit/apps tests)
	apps       []remote.App
	iconCalls  []string
	iconErrID  string
}

func (f *fakeRemoteSession) Apps(_ context.Context) ([]remote.App, error) {
	if len(f.apps) == 0 {
		return []remote.App{{ID: "12", Name: "Netflix"}, {ID: "782875", Name: "Media Assistant"}}, nil
	}
	return f.apps, nil
}

func (f *fakeRemoteSession) AppIcon(_ context.Context, appID string) ([]byte, error) {
	f.iconCalls = append(f.iconCalls, appID)
	if appID == f.iconErrID {
		return nil, errors.New("synthetic HTTP 404: app icon missing")
	}
	img := image.NewRGBA(image.Rect(0, 0, 24, 24))
	colors := []color.RGBA{{R: 228, G: 72, B: 84, A: 255}, {R: 50, G: 150, B: 220, A: 255}, {R: 60, G: 190, B: 130, A: 255}}
	c := colors[0]
	if len(appID) > 0 {
		c = colors[int(appID[len(appID)-1]-'0')%len(colors)]
	}
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			img.Set(x, y, c)
		}
	}
	// Distinct original category pictograms make PTY/gallery fixtures readable
	// without copying a streaming brand's logo or depending on real app assets.
	ink := color.RGBA{R: 248, G: 245, B: 226, A: 255}
	shade := color.RGBA{R: 18, G: 28, B: 44, A: 255}
	switch appID {
	case "12", "13", "14": // generic newspaper
		for y := 4; y < 21; y++ {
			for x := 5; x < 19; x++ {
				img.Set(x, y, ink)
			}
		}
		for y := 6; y < 12; y++ {
			for x := 7; x < 11; x++ {
				img.Set(x, y, c)
			}
		}
		for _, y := range []int{6, 9, 12, 15, 18} {
			for x := 12; x < 17; x++ {
				img.Set(x, y, shade)
			}
		}
	case "15": // ball with three simple seams
		for y := 4; y < 20; y++ {
			for x := 4; x < 20; x++ {
				dx, dy := x-12, y-12
				if dx*dx+dy*dy <= 56 {
					img.Set(x, y, ink)
					if dx*dx+dy*dy >= 44 || dx == 0 || dy == 0 || dx == dy || dx == -dy {
						img.Set(x, y, shade)
					}
				}
			}
		}
	case "16": // film frame
		for y := 5; y < 19; y++ {
			for x := 4; x < 20; x++ {
				if y < 8 || y > 16 || x < 7 || x > 16 {
					img.Set(x, y, ink)
				} else {
					img.Set(x, y, shade)
				}
			}
		}
		for y := 7; y < 17; y += 4 {
			for x := 5; x < 7; x++ {
				img.Set(x, y, shade)
				img.Set(17+x-5, y, shade)
			}
		}
	case "17": // music note
		for y := 5; y < 19; y++ {
			img.Set(15, y, ink)
			if y < 8 {
				img.Set(14, y, ink)
				img.Set(16, y, ink)
			}
		}
		for y := 16; y < 20; y++ {
			for x := 7; x < 12; x++ {
				if (x-9)*(x-9)+(y-18)*(y-18) <= 7 {
					img.Set(x, y, ink)
				}
			}
		}
	default: // four-petal generic discovery tile
		for _, center := range [][2]int{{8, 8}, {16, 8}, {8, 16}, {16, 16}} {
			for y := center[1] - 2; y <= center[1]+2; y++ {
				for x := center[0] - 2; x <= center[0]+2; x++ {
					if (x-center[0])*(x-center[0])+(y-center[1])*(y-center[1]) <= 4 {
						img.Set(x, y, ink)
					}
				}
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (f *fakeRemoteSession) DeviceID() string { return f.id }
func (f *fakeRemoteSession) Protocol() string { return "roku-ecp" }
func (f *fakeRemoteSession) State() remote.SessionState {
	if f.closed {
		return remote.StateDisconnected
	}
	return remote.StateConnected
}
func (f *fakeRemoteSession) Caps() remote.Caps {
	cmds := []remote.Command{
		remote.CmdUp, remote.CmdDown, remote.CmdLeft, remote.CmdRight, remote.CmdOK,
		remote.CmdHome, remote.CmdBack, remote.CmdInfo, remote.CmdReplay,
		remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute,
		remote.CmdPlay, remote.CmdPause, remote.CmdRewind, remote.CmdFastForward,
	}
	if f.omitReplay {
		for i, cmd := range cmds {
			if cmd == remote.CmdReplay {
				cmds = append(cmds[:i], cmds[i+1:]...)
				break
			}
		}
	}
	all := append(cmds, f.extra...)
	caps := remote.Caps{Commands: all}
	for _, cmd := range all {
		switch cmd {
		case remote.CmdUp, remote.CmdDown, remote.CmdLeft, remote.CmdRight, remote.CmdOK:
			caps.Navigation = true
		case remote.CmdHome, remote.CmdBack, remote.CmdMenu, remote.CmdInfo:
			caps.HomeBackInfo = true
		case remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute:
			caps.Volume = true
		case remote.CmdPlay, remote.CmdPause, remote.CmdPlayPause, remote.CmdStop,
			remote.CmdRewind, remote.CmdFastForward, remote.CmdPrev, remote.CmdNext, remote.CmdReplay:
			caps.Transport = true
		case remote.CmdChannelUp, remote.CmdChannelDown, remote.CmdDigit:
			caps.Channel = true
		case remote.CmdPower, remote.CmdPowerOn, remote.CmdPowerOff:
			caps.Power = true
		case remote.CmdText:
			caps.TextInput = true
		case remote.CmdLaunchApp:
			caps.AppLaunch = true
		case remote.CmdInput:
			caps.Input = true
		}
	}
	return caps
}
func (f *fakeRemoteSession) Send(_ context.Context, cmd remote.Command, arg string) error {
	f.calls = append(f.calls, string(cmd))
	f.args = append(f.args, arg)
	return f.err
}
func (f *fakeRemoteSession) Close() error { f.closed = true; return nil }
func (f *fakeRemoteSession) has(cmd string) bool {
	for _, c := range f.calls {
		if c == cmd {
			return true
		}
	}
	return false
}

// newRemoteTestService builds a devicesvc.Service with one Roku-like
// remote device registered and a connector returning sess, and attaches
// it to m. The streaming tab device (see newTestModel) is registered as
// the physical device the overlay targets.
func attachRemoteSvc(t *testing.T, m *Model, sess *fakeRemoteSession, serial string) string {
	t.Helper()
	svc := devicesvc.New(map[string]devicesvc.RemoteConnector{
		"roku-ecp": func(_ context.Context, deviceID string, _ device.Endpoint) (remote.Session, error) {
			sess.id = deviceID
			return sess, nil
		},
	})
	tb := m.tab()
	// The tab under test is the Roku endpoint controlled by the fake
	// autonomous session: align its legacy identity with the registered
	// Roku physical device so routing resolves to that same ID.
	tb.dev.Kind = device.KindRoku
	tb.dev.ID = serial
	svc.Register(device.FromRokuDevice(tb.dev.Name, tb.dev.Host, tb.dev.Model, serial, tb.dev.Port))
	m.devicesSvc = svc
	phys, _ := svc.Register(tb.dev.Physical()) // ensure routing ID known
	id := ""
	if phys != nil {
		id = phys.ID
	}
	m.remoteDeviceID = id
	if s, ok := svc.RemoteSession(id); ok && s != nil {
		caps := s.Caps()
		m.remoteCaps = &caps
	}
	// Open eagerly so buttonEnabled works without driving the async open.
	if id != "" {
		if _, err := svc.OpenRemote(context.Background(), id); err == nil {
			if s, ok := svc.RemoteSession(id); ok && s != nil {
				caps := s.Caps()
				m.remoteCaps = &caps
			}
		}
	}
	t.Cleanup(func() { _ = svc.CloseAll() })
	return id
}

// fakeSession records every command the TUI sends.
type fakeSession struct {
	mu        sync.Mutex
	calls     []string
	events    chan cast.Event
	state     cast.State
	cmdErr    error
	statusErr error
	closed    bool
}

type ownershipTestSession struct {
	*fakeSession
	owned bool
}

func (s *ownershipTestSession) OwnsPlayback() bool { return s.owned }

func newFakeSession() *fakeSession {
	return &fakeSession{events: make(chan cast.Event, 8)}
}

func (f *fakeSession) record(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeSession) has(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == prefix || strings.HasPrefix(c, prefix+":") {
			return true
		}
	}
	return false
}

func (f *fakeSession) Load(_ context.Context, m cast.Media) error {
	f.record("Load:" + m.Title)
	return f.cmdErr
}
func (f *fakeSession) Play(context.Context) error  { f.record("Play"); return f.cmdErr }
func (f *fakeSession) Pause(context.Context) error { f.record("Pause"); return f.cmdErr }
func (f *fakeSession) Stop(context.Context) error  { f.record("Stop"); return f.cmdErr }
func (f *fakeSession) Seek(_ context.Context, pos time.Duration) error {
	f.record("Seek:" + pos.String())
	return f.cmdErr
}
func (f *fakeSession) SetVolume(_ context.Context, percent int) error {
	f.record(fmt.Sprintf("SetVolume:%d", percent))
	return f.cmdErr
}
func (f *fakeSession) SetMuted(_ context.Context, muted bool) error {
	f.record(fmt.Sprintf("SetMuted:%t", muted))
	return f.cmdErr
}
func (f *fakeSession) Status(context.Context) (cast.State, error) {
	f.record("Status")
	return f.state, f.statusErr
}
func (f *fakeSession) Snapshot(time.Time) cast.State { return f.state }
func (f *fakeSession) ReceiverVolume(context.Context) (int, bool, error) {
	f.record("ReceiverVolume")
	return 50, false, f.cmdErr
}
func (f *fakeSession) Events() <-chan cast.Event { return f.events }
func (f *fakeSession) Close() error {
	f.record("Close")
	f.closed = true
	return nil
}

type limitedPlaybackSession struct {
	*fakeSession
	caps streaming.Capabilities
}

func (s *limitedPlaybackSession) Capabilities() streaming.Capabilities { return s.caps }

type fakeMedia struct {
	mu       sync.Mutex
	setFiles []string
	url      string
	mime     string
	err      error
	stats    media.Stats
	closed   bool
}

func (f *fakeMedia) SetFile(path string) (string, string, error) {
	f.mu.Lock()
	f.setFiles = append(f.setFiles, path)
	n := len(f.setFiles)
	f.mu.Unlock()
	if f.err != nil {
		return "", "", f.err
	}
	return fmt.Sprintf("http://192.0.2.5:4000/media.mp4?t=%d", n), "video/mp4", nil
}
func (f *fakeMedia) URL() string        { return "http://192.0.2.5:4000" }
func (f *fakeMedia) Stats() media.Stats { return f.stats }
func (f *fakeMedia) Close() error       { f.closed = true; return nil }

func (f *fakeMedia) files() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.setFiles...)
}

// keyMsgCtrlX builds the KeyCtrlX message for letter x (ctrl+o etc.).
// The generic key() helper only covers down/up runes and named keys, so
// these avoid relying on runes ("o") which the browser now types into
// the search instead of treating as a command.
func keyMsgCtrl(x rune) tuiKeyMsg {
	var kt rune
	switch x {
	case 's':
		kt = tuiKeyCtrlS
	case 'o':
		kt = tuiKeyCtrlO
	case 'r':
		kt = tuiKeyCtrlR
	case 't':
		kt = tuiKeyCtrlT
	case 'u':
		kt = tuiKeyCtrlU
	case 'l':
		kt = tuiKeyCtrlL
	case 'a':
		kt = tuiKeyCtrlA
	case 'b':
		kt = tuiKeyCtrlB
	case 'e':
		kt = tuiKeyCtrlE
	case 'x':
		kt = tuiKeyCtrlX
	default:
		panic("keyMsgCtrl: unsupported letter")
	}
	return tuiKeyMsg{Type: kt}
}

func keyMsgCtrlS() tuiKeyMsg { return keyMsgCtrl('s') }
func keyMsgCtrlO() tuiKeyMsg { return keyMsgCtrl('o') }
func keyMsgCtrlR() tuiKeyMsg { return keyMsgCtrl('r') }
func keyMsgCtrlT() tuiKeyMsg { return keyMsgCtrl('t') }
func keyMsgCtrlU() tuiKeyMsg { return keyMsgCtrl('u') }
func keyMsgCtrlL() tuiKeyMsg { return keyMsgCtrl('l') }

func key(k string) tuiKeyMsg {
	switch k {
	case "up":
		return tuiKeyMsg{Type: tea.KeyUp}
	case "down":
		return tuiKeyMsg{Type: tea.KeyDown}
	case "left":
		return tuiKeyMsg{Type: tea.KeyLeft}
	case "right":
		return tuiKeyMsg{Type: tea.KeyRight}
	case "alt+left":
		return tuiKeyMsg{Type: tea.KeyLeft, Alt: true}
	case "alt+right":
		return tuiKeyMsg{Type: tea.KeyRight, Alt: true}
	case "enter":
		return tuiKeyMsg{Type: tea.KeyEnter}
	case "f1":
		return tuiKeyMsg{Type: tea.KeyF1}
	case "f2":
		return tuiKeyMsg{Type: tea.KeyF2}
	case "f3":
		return tuiKeyMsg{Type: tea.KeyF3}
	case "esc":
		return tuiKeyMsg{Type: tea.KeyEsc}
	case "ctrl+c":
		return tuiKeyMsg{Type: tuiKeyCtrlC}
	default:
		return tuiKeyMsg{Type: tuiKeyRunes, Runes: []rune(k)}
	}
}

func update(t *testing.T, m *Model, msg tea.Msg) tea.Cmd {
	t.Helper()
	switch input := msg.(type) {
	case tuiKeyMsg:
		msg = keyToTea(input)
	case tuiMouseMsg:
		msg = mouseToTea(input)
	}
	_, cmd := m.Update(msg)
	return cmd
}

// runCmd executes a command (and batches of commands) synchronously. Never
// call it on tick or event-wait commands: those block by design.
func runCmd(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			runCmd(t, c)
		}
	}
}

func runCmdUpdate(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, child := range batch {
			runCmdUpdate(t, m, child)
		}
		return
	}
	if msg != nil {
		runCmdUpdate(t, m, update(t, m, msg))
	}
}

func flushPendingSeek(t *testing.T, m *Model) {
	t.Helper()
	now := m.clockNow().Add(time.Second)
	runCmdUpdate(t, m, m.advanceSeek(m.tab(), now))
}

func newTestModel(t *testing.T) (*Model, *fakeSession) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	sess := newFakeSession()
	m := New(context.Background(), Options{
		State:  &config.State{},
		Debugf: func(string, ...any) {},
		Probe: func(context.Context, string) (probe.Info, error) {
			return probe.Info{}, errors.New("no probe in tests")
		},
	})
	tb := m.newTab(device.Device{
		Kind: device.KindCast, Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009, Model: "Test Cast Model",
	})
	tb.session = sess
	tb.media = &fakeMedia{}
	tb.events = sess.events
	tb.connected = true
	tb.connecting = false
	m.bindSessionCapabilities(tb)
	m.active = len(m.tabs) - 1
	m.picker = false
	m.width = 100
	t.Cleanup(func() { m.Shutdown() })
	return m, sess
}

func TestSpaceTogglesPlayPause(t *testing.T) {
	m, sess := newTestModel(t)

	m.tab().state = cast.State{PlayerState: "PLAYING"}
	runCmd(t, update(t, m, key(" ")))
	if !sess.has("Pause") {
		t.Fatal("space while PLAYING did not send Pause")
	}

	m.tab().state = cast.State{PlayerState: "PAUSED"}
	runCmd(t, update(t, m, key(" ")))
	if !sess.has("Play") {
		t.Fatal("space while PAUSED did not send Play")
	}

	m.tab().state = cast.State{PlayerState: "BUFFERING"}
	runCmd(t, update(t, m, key(" ")))
	if !sess.has("Pause") {
		t.Fatal("space while BUFFERING did not send Pause")
	}
}

func TestSeekKeysClamp(t *testing.T) {
	m, sess := newTestModel(t)
	now := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 5 * time.Second, Duration: 30 * time.Second}
	flush := func() {
		now = now.Add(250 * time.Millisecond)
		if m.tab().seek != nil {
			sess.state = cast.State{PlayerState: "PLAYING", Position: m.tab().seek.target, Duration: 30 * time.Second, UpdatedAt: now.Add(time.Second)}
		}
		runCmdUpdate(t, m, m.advanceSeek(m.tab(), now))
	}

	runCmd(t, update(t, m, key("right")))
	flush()
	if !sess.has("Seek:15s") {
		t.Fatalf("right did not seek to 15s: %v", sess.calls)
	}

	state := m.tab().state
	state.Position = 15 * time.Second
	m.tab().acceptSample(state)
	runCmd(t, update(t, m, key("right"))) // 25s
	flush()
	state = m.tab().state
	state.Position = 25 * time.Second
	m.tab().acceptSample(state)
	runCmd(t, update(t, m, key("right"))) // clamps to 30s
	flush()
	if !sess.has("Seek:30s") {
		t.Fatalf("right did not clamp to duration: %v", sess.calls)
	}

	state = m.tab().state
	state.Position = 5 * time.Second
	m.tab().acceptSample(state)
	runCmd(t, update(t, m, key("left")))
	flush()
	if !sess.has("Seek:0s") {
		t.Fatalf("left did not clamp at 0: %v", sess.calls)
	}

	state = m.tab().state
	state.Position = 10 * time.Second
	m.tab().acceptSample(state)
	runCmd(t, update(t, m, key("]")))
	flush()
	if !sess.has("Seek:30s") {
		t.Fatalf("] did not clamp to duration: %v", sess.calls)
	}
}

func TestVolumeAndMuteKeys(t *testing.T) {
	m, sess := newTestModel(t)

	m.tab().volume = 98
	runCmd(t, update(t, m, key("up")))
	if m.tab().volume != 100 || !sess.has("SetVolume:100") {
		t.Fatalf("up from 98: volume=%d calls=%v", m.tab().volume, sess.calls)
	}

	m.tab().volume = 2
	runCmd(t, update(t, m, key("down")))
	if m.tab().volume != 0 || !sess.has("SetVolume:0") {
		t.Fatalf("down from 2: volume=%d calls=%v", m.tab().volume, sess.calls)
	}

	if m.tab().muted {
		t.Fatal("unexpected initial mute")
	}
	runCmd(t, update(t, m, key("m")))
	if !m.tab().muted || !sess.has("SetMuted:true") {
		t.Fatalf("m did not mute: muted=%v calls=%v", m.tab().muted, sess.calls)
	}
}

func TestStopClearsMedia(t *testing.T) {
	m, sess := newTestModel(t)
	m.tab().mediaTitle = "zodiaco_short.mp4"
	m.tab().mediaURL = "http://x/media.mp4?t=1"
	m.tab().state = cast.State{PlayerState: "PLAYING"}

	runCmd(t, update(t, m, key("s")))
	if !sess.has("Stop") {
		t.Fatal("s did not send Stop")
	}
	if m.tab().mediaTitle != "" || m.tab().mediaURL != "" {
		t.Fatalf("media not cleared: title=%q url=%q", m.tab().mediaTitle, m.tab().mediaURL)
	}
	if m.tab().state.PlayerState != "IDLE" {
		t.Fatalf("state = %q, want IDLE", m.tab().state.PlayerState)
	}
}

func TestPlayerControlsRespectReportedCapabilities(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	limited := &limitedPlaybackSession{fakeSession: sess, caps: streaming.Capabilities{Play: true}}
	tb.session = limited
	tb.state = cast.State{PlayerState: "PLAYING"}
	tb.mediaURL = "http://127.0.0.1:9000/movie.mp4"
	tb.mediaTitle = "Movie"

	if got := capabilitiesFor(tb); got.Seek {
		t.Fatal("Seek was advertised even though the transport did not report it")
	}
	line := m.transportLine(tb, m.glyphs(), 100)
	line = stripANSI(line)
	if strings.Contains(line, "10") || strings.Contains(line, "s]") {
		t.Fatalf("unsupported seek/stop controls were rendered: %q", line)
	}
	hint := m.transportHint(tb)
	if strings.Contains(hint, "+10s") || strings.Contains(hint, "pausa:") || strings.Contains(hint, "stop:") {
		t.Fatalf("unsupported playback shortcuts were advertised: %q", hint)
	}
	m.mainSeek = &mainSeekGeom{lineY: 3, barX0: 0, barX1: 10}
	_, mouseCmd := m.handleMainSeekMouse(tuiMouseMsg{X: 5, Y: 3, Button: tuiMouseLeft, Action: tuiMousePress})
	if mouseCmd != nil {
		t.Fatal("mouse seek dispatched for a transport without seek support")
	}

	runCmd(t, update(t, m, key("left")))
	runCmd(t, update(t, m, key(" ")))
	runCmd(t, update(t, m, key("s")))
	if sess.has("Seek") || sess.has("Pause") || sess.has("Stop") {
		t.Fatalf("an unsupported playback operation was sent: %v", sess.calls)
	}
	if m.notice == "" {
		t.Fatal("unsupported playback shortcuts should explain why no operation was sent")
	}
}

func TestExternalPlaybackDisplaysReportedMediaTitle(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING", MediaTitle: "External Movie"}
	m.noteExternal(tb)
	if tb.mediaTitle != "External Movie" || tb.mediaURL != "" {
		t.Fatalf("external media presentation = title %q, URL %q", tb.mediaTitle, tb.mediaURL)
	}
	if got := m.playbackHeader(tb); got != "REPRODUCCIÓN EXTERNA" {
		t.Fatalf("external playback header = %q", got)
	}

	tb.state = cast.State{PlayerState: "IDLE"}
	m.noteExternal(tb)
	if tb.mediaTitle != "" {
		t.Fatalf("stale external title remained after playback ended: %q", tb.mediaTitle)
	}
	if got := m.playbackHeader(tb); got != "REPRODUCIENDO" {
		t.Fatalf("idle playback header = %q", got)
	}
}

func TestInconclusiveDLNAStatusKeepsMediaAndShowsSessionError(t *testing.T) {
	m, session := newTestModel(t)
	tb := m.tab()
	owned := &ownershipTestSession{fakeSession: session, owned: true}
	tb.session = owned
	tb.mediaTitle = "Pending DLNA movie"
	tb.mediaURL = "http://127.0.0.1:9000/movie.mp4"
	tb.filePath = "/media/movie.mp4"
	errorMessage := "Inicio DLNA no confirmado tras 30 segundos"
	state := cast.State{PlayerState: "IDLE", IdleReason: "START_TIMEOUT", ErrorMessage: errorMessage}
	m.handleCastEvent(tb, cast.Event{Type: cast.EventStatus, State: state})
	if tb.mediaURL == "" || tb.filePath != "/media/movie.mp4" {
		t.Fatalf("inconclusive startup cleared owned media: URL=%q path=%q", tb.mediaURL, tb.filePath)
	}
	if view := renderString(m); !strings.Contains(view, errorMessage) {
		t.Fatalf("matching device player does not show DLNA startup error:\n%s", view)
	}
	owned.owned = false
	m.handleCastEvent(tb, cast.Event{Type: cast.EventStatus, State: cast.State{PlayerState: "IDLE", IdleReason: "CANCELLED"}})
	if tb.mediaURL != "" || tb.filePath != "" {
		t.Fatalf("lost session ownership retained media: URL=%q path=%q", tb.mediaURL, tb.filePath)
	}
}

func TestLoadErrorKeepsTUIOpen(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().media = &fakeMedia{err: errors.New("extensión no soportada")}
	m.tab().filePath = "clip.xyz"
	m.tab().q.Replace(queue.Item{ID: "x", Title: "clip.xyz", Source: queue.Source{Path: "clip.xyz"}})

	msg := m.playCurrentCmd(m.tab())()
	if _, ok := msg.(playResultMsg); !ok {
		t.Fatalf("playCurrentCmd returned %T", msg)
	}
	update(t, m, msg)
	if m.quitting {
		t.Fatal("a LOAD error must not quit the TUI")
	}
	if !strings.Contains(m.errLine, "carga") || !strings.Contains(m.errLine, "extensión no soportada") {
		t.Fatalf("errLine = %q", m.errLine)
	}
}

func TestQuitShutsDownSessionAndMedia(t *testing.T) {
	m, sess := newTestModel(t)
	m.tab().mediaURL = "http://x/media.mp4?t=1"
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	fm := m.tab().media.(*fakeMedia)

	cmd := update(t, m, key("q"))
	if !m.quitting {
		t.Fatal("q did not set quitting")
	}
	if cmd == nil {
		t.Fatal("q did not return tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q did not return tea.Quit")
	}
	if !sess.has("Stop") {
		t.Fatal("shutdown did not stop the connected media")
	}
	if !sess.has("Close") || !sess.closed {
		t.Fatal("shutdown did not close the session")
	}
	if !fm.closed {
		t.Fatal("shutdown did not close the media server")
	}
}

func TestHelpOverlay(t *testing.T) {
	m, _ := newTestModel(t)
	update(t, m, key("?"))
	if !m.showHelp {
		t.Fatal("? did not open help")
	}
	view := renderString(m)
	for _, want := range []string{"ayuda", "espacio", "seek", "mute", "idleReason"} {
		if !strings.Contains(view, want) {
			t.Errorf("help missing %q", want)
		}
	}
	update(t, m, key("?"))
	if m.showHelp {
		t.Fatal("? did not close help")
	}
}

func TestPickerDoesNotConnectUntilEnter(t *testing.T) {
	var mu sync.Mutex
	connected := 0
	m := New(context.Background(), Options{
		Devices: []device.Device{
			{Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009},
			{Name: "CastTestReceiverB", Host: "192.0.2.9", Port: 8009},
		},
		Connect: func(context.Context, device.Device) (Target, error) {
			mu.Lock()
			connected++
			mu.Unlock()
			return Target{Session: newFakeSession(), Media: &fakeMedia{}, ServerURL: "http://192.0.2.5:4000"}, nil
		},
	})
	m.width = 100
	if !m.picker {
		t.Fatal("without -d the model must start on the picker")
	}
	// Init only arms the tick (and would connect only with a preselected -d).
	_ = m.Init()
	mu.Lock()
	got := connected
	mu.Unlock()
	if got != 0 {
		t.Fatalf("connected %d devices before picking", got)
	}

	if cmd := update(t, m, key("enter")); cmd != nil {
		t.Fatalf("enter must open the action step, not connect: cmd=%v", cmd)
	}
	if !m.deviceActionOpen || len(m.tabs) != 0 {
		t.Fatalf("selection must not stream: open=%v tabs=%d", m.deviceActionOpen, len(m.tabs))
	}
	cmd := update(t, m, key("enter")) // Reproducir (Cast default)
	runCmd(t, cmd)
	mu.Lock()
	got = connected
	mu.Unlock()
	if got != 1 {
		t.Fatalf("Reproducir connected %d devices, want 1", got)
	}
}

func TestEventRearmsOnlyTheSingleSubscription(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().waiting = true

	// A tick must not touch the subscription.
	update(t, m, tickMsg(time.Now()))
	if !m.tab().waiting {
		t.Fatal("tick changed the subscription state")
	}

	// An event consumes the subscription and re-arms exactly one.
	cmd := update(t, m, castEventMsg{tabID: m.tab().id, ev: cast.Event{Type: cast.EventStatus}})
	if cmd == nil {
		t.Fatal("event did not re-arm the subscription")
	}
	if !m.tab().waiting {
		t.Fatal("event did not mark the subscription in flight")
	}
}

func TestWaitCastEventStopsOnCancel(t *testing.T) {
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := waitCastEvent(ctx, make(chan cast.Event, 1), 1)
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	cancel()
	select {
	case msg := <-done:
		if msg != nil {
			t.Fatalf("waitCastEvent = %v, want nil after cancel", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("waitCastEvent did not return after cancel")
	}

	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Fatalf("goroutines leaked: before=%d after=%d", before, after)
	}
}

func TestShutdownCancelsEventPump(t *testing.T) {
	m, sess := newTestModel(t)
	cmd := waitCastEvent(m.ctx, m.tab().events, 1)
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	m.Shutdown()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("event pump did not stop after Shutdown")
	}
	if !sess.closed {
		t.Fatal("Shutdown did not close the session")
	}
}

func TestViewPlayerCard(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().mediaTitle = "zodiaco_short.mp4"
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 12 * time.Second, Duration: 66 * time.Second}
	m.tab().volume, m.tab().volumeKnown = 93, true
	m.tab().serverURL = "http://192.0.2.5:4321"
	m.tab().stats = media.Stats{Requests: 3, BytesSent: 2 * 1024 * 1024}

	view := renderString(m)
	for _, want := range []string{
		"castui", "CastTestReceiverA", "192.0.2.24:8009",
		"zodiaco_short.mp4", "PLAYING", "00:12 / 01:06",
		"vol 93%", "http://192.0.2.5:4321", "GET 3", "2.0 MB",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
}

func TestViewPicker(t *testing.T) {
	m := New(context.Background(), Options{Devices: []device.Device{
		{Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009},
		{Name: "CastTestReceiverB", Host: "192.0.2.9", Port: 8009},
	}})
	m.width = 100
	view := renderString(m)
	if !strings.Contains(view, "> ▶? CastTestReceiverA") || !strings.Contains(view, "CastTestReceiverB") || !strings.Contains(view, "no visto; disponibilidad desconocida") {
		t.Fatalf("picker view:\n%s", view)
	}
	if strings.Contains(view, "PLAYING") {
		t.Fatal("picker must not show a player state")
	}
}
