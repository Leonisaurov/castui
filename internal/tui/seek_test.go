package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/streaming"
)

const (
	teaMousePress   = tuiMousePress
	teaMouseMotion  = tuiMouseMotion
	teaMouseRelease = tuiMouseRelease
)

func mouseAt(x, y int, action tuiMouseAction) tuiMouseMsg {
	return tuiMouseMsg{X: x, Y: y, Action: action, Button: tuiMouseLeft}
}

func TestSeekCoalescesToLastIntentAndConfirmsReceiverPosition(t *testing.T) {
	m, sess := newTestModel(t)
	now := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	m.now = func() time.Time { return now }
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 120 * time.Second, UpdatedAt: now}
	tb.mediaURL = "http://127.0.0.1:9000/owned.mp4"
	tb.session = &ownershipTestSession{fakeSession: sess, owned: true}
	m.requestSeek(tb, 30*time.Second)
	m.requestSeek(tb, 40*time.Second)
	m.requestSeek(tb, 60*time.Second)
	if tb.state.Position != 10*time.Second {
		t.Fatalf("seek intent overwrote confirmed state: %s", tb.state.Position)
	}
	if tb.seek == nil || tb.seek.target != 60*time.Second {
		t.Fatalf("last intent = %#v, want 60s", tb.seek)
	}
	now = now.Add(250 * time.Millisecond)
	sess.state = cast.State{PlayerState: "PLAYING", Position: 60 * time.Second, Duration: 120 * time.Second, UpdatedAt: now.Add(time.Second)}
	runCmdUpdate(t, m, m.advanceSeek(tb, now))
	if !sess.has("Seek:1m0s") {
		t.Fatalf("last intent wasn't sent once: %v", sess.calls)
	}
	if tb.state.Position != 60*time.Second {
		t.Fatalf("confirmed receiver state = %s, want 60s", tb.state.Position)
	}
}

func TestSeekBackendFailureClearsPendingIntent(t *testing.T) {
	m, sess := newTestModel(t)
	now := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	m.now = func() time.Time { return now }
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING", Duration: time.Minute, UpdatedAt: now}
	sess.cmdErr = errors.New("fixture seek rejected")
	m.requestSeek(tb, 20*time.Second)
	now = now.Add(time.Second)
	runCmdUpdate(t, m, m.advanceSeek(tb, now))
	if tb.seek != nil || tb.seekFlight != nil || !strings.Contains(m.notice, "fixture seek rejected") {
		t.Fatalf("seek failure state plan=%#v flight=%#v notice=%q", tb.seek, tb.seekFlight, m.notice)
	}
}

func TestRokuSeekFailureOffersStatusRefreshWithoutPlaybackCommand(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.dev.Kind = device.KindRoku
	tb.connected = true
	tb.session = sess
	plan := &seekPlan{target: 40 * time.Second, sent: time.Now(), url: "http://fixture.invalid/owned.mp4"}
	tb.seek, tb.seekFlight = plan, plan
	m.seekResult(seekReply{id: tb.id, plan: plan, err: errors.New("Roku: no se confirmó progreso")})
	if !strings.Contains(m.notice, "Roku: búsqueda incierta; pulsa r") {
		t.Fatalf("seek failure lacked a non-destructive recovery action: %q", m.notice)
	}
	_, cmd := m.globalKey(tb, "r")
	if cmd == nil {
		t.Fatal("r did not schedule an explicit status refresh")
	}
	runCmdUpdate(t, m, cmd)
	if !sess.has("Status") || sess.has("Play") || sess.has("Pause") || sess.has("Stop") {
		t.Fatalf("status refresh sent a playback command: %v", sess.calls)
	}
}

func TestEscapeCancelsInFlightSeekWithoutAcceptingLatePosition(t *testing.T) {
	m, sess := newTestModel(t)
	now := time.Now()
	m.now = func() time.Time { return now }
	tb := m.tab()
	blocking := &auditBlockingSeekSession{fakeSession: sess, started: make(chan struct{}), release: make(chan struct{})}
	tb.session = blocking
	tb.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: time.Minute, UpdatedAt: now}
	tb.observed = tb.state
	m.requestSeek(tb, 30*time.Second)
	now = now.Add(time.Second)
	cmd := m.advanceSeek(tb, now)
	if cmd == nil {
		t.Fatal("pending seek did not start")
	}
	reply := make(chan tea.Msg, 1)
	go func() { reply <- cmd() }()
	<-blocking.started

	m.handleKey(key("esc"))
	if tb.seek != nil || tb.seekFlight == nil || !blocking.has("Seek:30s") {
		t.Fatalf("Escape did not cancel the pending intent while retaining its flight token: seek=%#v flight=%#v", tb.seek, tb.seekFlight)
	}
	select {
	case msg := <-reply:
		if r, ok := msg.(seekReply); !ok || r.err == nil {
			t.Fatalf("canceled seek reply = %#v, want cancellation", msg)
		}
		m.Update(msg)
	case <-time.After(time.Second):
		t.Fatal("Escape did not cancel the in-flight transport context")
	}
	if tb.seek != nil || tb.seekFlight != nil || tb.state.Position != 10*time.Second {
		t.Fatalf("late seek reply altered state after Escape: seek=%#v flight=%#v state=%+v", tb.seek, tb.seekFlight, tb.state)
	}
}

func TestSwitchingDeviceCancelsInFlightSeek(t *testing.T) {
	m, sess := newTestModel(t)
	now := time.Now()
	m.now = func() time.Time { return now }
	tb := m.tab()
	blocking := &auditBlockingSeekSession{fakeSession: sess, started: make(chan struct{}), release: make(chan struct{})}
	tb.session = blocking
	tb.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: time.Minute, UpdatedAt: now}
	tb.observed = tb.state
	m.requestSeek(tb, 30*time.Second)
	now = now.Add(time.Second)
	cmd := m.advanceSeek(tb, now)
	reply := make(chan tea.Msg, 1)
	go func() { reply <- cmd() }()
	<-blocking.started

	m.newTab(device.Device{Kind: device.KindRoku, Name: "Fixture Roku B", Host: "192.0.2.42", Port: 8060, ID: "FIXTURE-DEVICE-B"})
	m.activateTab(1)
	select {
	case msg := <-reply:
		if r, ok := msg.(seekReply); !ok || r.err == nil {
			t.Fatalf("seek reply after device switch = %#v, want canceled", msg)
		}
		m.Update(msg)
	case <-time.After(time.Second):
		t.Fatal("device switch did not cancel active seek context")
	}
	if tb.seek != nil || tb.seekFlight != nil || tb.state.Position != 10*time.Second {
		t.Fatalf("device switch accepted late seek result: seek=%#v flight=%#v state=%+v", tb.seek, tb.seekFlight, tb.state)
	}
}

func TestClosingTabCancelsInFlightSeek(t *testing.T) {
	m, sess := newTestModel(t)
	now := time.Now()
	m.now = func() time.Time { return now }
	tb := m.tab()
	blocking := &auditBlockingSeekSession{fakeSession: sess, started: make(chan struct{}), release: make(chan struct{})}
	tb.session = blocking
	tb.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: time.Minute, UpdatedAt: now}
	tb.observed = tb.state
	m.requestSeek(tb, 30*time.Second)
	now = now.Add(time.Second)
	cmd := m.advanceSeek(tb, now)
	reply := make(chan tea.Msg, 1)
	go func() { reply <- cmd() }()
	<-blocking.started

	m.closeTab(0)
	select {
	case msg := <-reply:
		if r, ok := msg.(seekReply); !ok || r.err == nil {
			t.Fatalf("seek reply after tab close = %#v, want canceled", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("closing tab did not cancel active seek context")
	}
	if len(m.tabs) != 0 || tb.seek != nil {
		t.Fatalf("close left a tab or seek plan: tabs=%d seek=%#v", len(m.tabs), tb.seek)
	}
}

func TestSeekLateReplyFromAnotherMediaSessionIsDiscarded(t *testing.T) {
	m, sess := newTestModel(t)
	now := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	m.now = func() time.Time { return now }
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING", Position: 3 * time.Second, Duration: time.Minute, MediaSessionID: 7, UpdatedAt: now}
	tb.mediaURL = "http://127.0.0.1:9000/owned.mp4"
	tb.session = &ownershipTestSession{fakeSession: sess, owned: true}
	sess.state = cast.State{PlayerState: "PLAYING", Position: 50 * time.Second, Duration: time.Minute, MediaSessionID: 8, UpdatedAt: now.Add(2 * time.Second)}
	m.requestSeek(tb, 20*time.Second)
	now = now.Add(time.Second)
	runCmdUpdate(t, m, m.advanceSeek(tb, now))
	if tb.state.MediaSessionID != 7 || tb.state.Position != 3*time.Second || tb.seek != nil {
		t.Fatalf("late result changed the active media state: state=%+v pending=%#v", tb.state, tb.seek)
	}
	if m.notice == "" {
		t.Fatal("late result did not explain the media-session change")
	}
}

func TestRokuSeekUsesTenSecondStepsAndRequiresOwnSession(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.dev.Kind = device.KindRoku
	tb.state = cast.State{PlayerState: "PLAYING", Position: 11 * time.Second, Duration: 120 * time.Second, UpdatedAt: time.Now()}
	tb.mediaURL = "http://127.0.0.1:9000/owned.mp4"
	foreign := &ownershipTestSession{fakeSession: newFakeSession(), owned: false}
	tb.session = foreign
	m.requestSeek(tb, 27*time.Second)
	if tb.seek != nil || foreign.has("Seek") {
		t.Fatal("Roku accepted a seek without confirmed ownership")
	}
	if m.notice == "" {
		t.Fatal("Roku ownership refusal was not explained")
	}
}

func TestRokuFineSeekDoesNotClaimUnsupportedPrecision(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.dev.Kind = device.KindRoku
	tb.session = &ownershipTestSession{fakeSession: sess, owned: true}
	tb.state = cast.State{PlayerState: "PLAYING", Position: 11 * time.Second, Duration: time.Minute, UpdatedAt: time.Now()}
	m.seekCmd(tb, time.Second)
	if tb.seek != nil || sess.has("Seek") || !strings.Contains(m.notice, "10 s") {
		t.Fatalf("Roku fine seek precision claim: plan=%#v calls=%v notice=%q", tb.seek, sess.calls, m.notice)
	}
}

func TestSeekTimestampParsingRejectsInvalidAndOverflow(t *testing.T) {
	for _, input := range []string{"", "1:60", "1:2:60", "1:2:3:4", "999999:0:0", "-1:20", "101%"} {
		if _, ok := parseSeekTime(input, time.Minute); ok {
			t.Errorf("parseSeekTime(%q) accepted invalid/out-of-range input", input)
		}
	}
	if got, ok := parseSeekTime("50%", 2*time.Minute); !ok || got != time.Minute {
		t.Fatalf("50%% parse = %s, %v", got, ok)
	}
	if got, ok := parseSeekTime("1:05", 2*time.Minute); !ok || got != 65*time.Second {
		t.Fatalf("1:05 parse = %s, %v", got, ok)
	}
}

func TestDirectSeekPercentQueuesConfirmedTarget(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	now := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	m.now = func() time.Time { return now }
	tb.state = cast.State{PlayerState: "PLAYING", Duration: 80 * time.Second, UpdatedAt: now}
	m.globalKey(tb, "ctrl+g")
	for _, r := range "50%" {
		m.seekInput(tb, string(r))
	}
	m.seekInput(tb, "enter")
	if tb.seek == nil || tb.seek.target != 40*time.Second || tb.state.Position != 0 {
		t.Fatalf("direct seek target/state = %#v / %s", tb.seek, tb.state.Position)
	}
	now = now.Add(time.Second)
	runCmdUpdate(t, m, m.advanceSeek(tb, now))
	if !sess.has("Seek:40s") {
		t.Fatalf("direct percent seek was not sent: %v", sess.calls)
	}
}

func TestFineSeekShortcutUsesSavedKeybinding(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: time.Minute}
	m.cfgKeybindings = map[string]string{}
	m.cfgKeybindings[config.KeySeekFineAhead] = "z"
	m.globalKey(tb, "z")
	if tb.seek == nil || tb.seek.target != 11*time.Second {
		t.Fatalf("saved fine seek key target = %#v", tb.seek)
	}
}

func TestProgressLabelSeparatesSeekTargetEstimateAndSampleAge(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	now := time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	tb.dev.Kind = device.KindRoku
	tb.observed = streaming.State{PlayerState: "PLAYING", Position: 24 * time.Second, Duration: time.Minute, UpdatedAt: now.Add(-2 * time.Second)}
	tb.state = tb.observed.ProgressAt(now)
	tb.seek = &seekPlan{target: 30 * time.Second, sent: now, url: "http://fixture.invalid/owned.mp4"}
	got := m.progressLabel(tb)
	for _, want := range []string{"Pendiente ~10s 00:30", "TV 00:24", "2s"} {
		if !strings.Contains(got, want) {
			t.Errorf("pending progress label %q missing %q", got, want)
		}
	}
	tb.seek = nil
	got = m.progressLabel(tb)
	for _, want := range []string{"Estimado 00:26", "TV 00:24", "2s"} {
		if !strings.Contains(got, want) {
			t.Errorf("projected progress label %q missing %q", got, want)
		}
	}
	tb.observed.PositionUnknown = true
	tb.state = tb.observed
	got = m.progressLabel(tb)
	if !strings.Contains(got, "Posición desconocida") {
		t.Fatalf("unknown receiver position was hidden: %q", got)
	}
	tb.observed.PositionUnknown = false
	tb.observed.UpdatedAt = now.Add(-9 * time.Second)
	tb.state = tb.observed.ProgressAt(now)
	got = m.progressLabel(tb)
	for _, want := range []string{"Sin señal", "TV 00:24", "9s"} {
		if !strings.Contains(got, want) {
			t.Errorf("stale progress label %q missing %q", got, want)
		}
	}
}

func TestMainSeekMousePreviewsAndSendsOnlyOnRelease(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING", Position: 0, Duration: 100 * time.Second, UpdatedAt: time.Now()}
	m.mainSeek = &mainSeekGeom{lineY: 4, barX0: 10, barX1: 30}
	_, _ = m.handleMainSeekMouse(mouseAt(20, 4, teaMousePress))
	if tb.seek == nil || tb.seek.drag == nil || sess.has("Seek") {
		t.Fatal("mouse press should preview without sending")
	}
	_, _ = m.handleMainSeekMouse(mouseAt(25, 4, teaMouseMotion))
	if tb.seek == nil || tb.seek.drag == nil || sess.has("Seek") {
		t.Fatal("drag motion should update preview without sending")
	}
	now := time.Now().Add(time.Second)
	m.now = func() time.Time { return now }
	_, _ = m.handleMainSeekMouse(mouseAt(25, 4, teaMouseRelease))
	if tb.seek == nil || tb.seek.drag != nil || sess.has("Seek") {
		t.Fatal("release should queue one debounced seek")
	}
	runCmdUpdate(t, m, m.advanceSeek(tb, now.Add(time.Second)))
	if !sess.has("Seek:1m15s") {
		t.Fatalf("release target was not sent: %v", sess.calls)
	}
}
