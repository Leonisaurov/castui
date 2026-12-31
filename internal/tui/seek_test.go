package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

const (
	teaMousePress   = tea.MouseActionPress
	teaMouseMotion  = tea.MouseActionMotion
	teaMouseRelease = tea.MouseActionRelease
)

func mouseAt(x, y int, action tea.MouseAction) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: action, Button: tea.MouseButtonLeft}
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
