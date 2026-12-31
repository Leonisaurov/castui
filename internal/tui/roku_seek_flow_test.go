package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/roku"
)

// seekECPFixture is an isolated Media Assistant contract fixture. Fwd/Rev are
// finite ECP keypress requests, and each one changes the receiver position by
// the app's documented approximate ten-second step.
type seekECPFixture struct {
	mu                sync.Mutex
	state             string
	position          time.Duration
	duration          time.Duration
	posts             []string
	delayFwd          time.Duration
	delayFwdLeft      int
	noProgressFwd     bool
	failFwdLeft       int
	failSeekKey       string
	failSeekStatus    int
	seekStep          time.Duration
	postOverrideKey   string
	postOverrideAt    int
	postOverridePos   time.Duration
	postOverrideState string
	statusQueries     int
}

func (f *seekECPFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/query/device-info":
		_, _ = w.Write([]byte(`<device-info><friendly-device-name>Fixture Roku</friendly-device-name><model-name>Fixture</model-name><model-number>TEST</model-number><serial-number>FIXTURE-1</serial-number><has-play-on-roku>false</has-play-on-roku></device-info>`))
	case r.Method == http.MethodGet && r.URL.Path == "/query/apps":
		_, _ = w.Write([]byte(`<apps><app id="782875">Media Assistant</app></apps>`))
	case r.Method == http.MethodGet && r.URL.Path == "/query/active-app":
		_, _ = w.Write([]byte(`<active-app><app id="782875" type="appl">Media Assistant</app></active-app>`))
	case r.Method == http.MethodGet && r.URL.Path == "/query/media-player":
		f.mu.Lock()
		f.statusQueries++
		body := fmt.Sprintf(`<player state=%q error="false"><plugin id="782875" name="Media Assistant"/><position>%d ms</position><duration>%d ms</duration></player>`, f.state, f.position.Milliseconds(), f.duration.Milliseconds())
		f.mu.Unlock()
		_, _ = w.Write([]byte(body))
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/keypress/"):
		key := strings.TrimPrefix(r.URL.Path, "/keypress/")
		f.mu.Lock()
		f.posts = append(f.posts, key)
		if f.failSeekKey != "" && strings.EqualFold(key, f.failSeekKey) && f.failSeekStatus >= 400 && f.failSeekStatus < 500 {
			status := f.failSeekStatus
			f.mu.Unlock()
			w.WriteHeader(status)
			return
		}
		fail := false
		delay := time.Duration(0)
		step := f.seekStep
		if step <= 0 {
			step = 10 * time.Second
		}
		if strings.EqualFold(key, "Fwd") {
			if !f.noProgressFwd {
				f.position = min(f.duration, f.position+step)
			}
			f.state = "pause" // Media Assistant pauses during its trickplay step.
			if f.delayFwdLeft > 0 {
				delay = f.delayFwd
				f.delayFwdLeft--
			}
			if f.failFwdLeft > 0 {
				f.failFwdLeft--
				fail = true
			}
		}
		if strings.EqualFold(key, "Rev") {
			f.position -= step
			if f.position < 0 {
				f.position = 0
			}
			f.state = "pause"
			if f.delayFwdLeft > 0 {
				delay = f.delayFwd
				f.delayFwdLeft--
			}
		}
		if strings.EqualFold(key, f.failSeekKey) && f.failSeekKey != "" {
			fail = true
		}
		if strings.EqualFold(key, f.postOverrideKey) && f.postOverrideAt > 0 && len(f.posts) == f.postOverrideAt {
			f.position = f.postOverridePos
			if f.postOverrideState != "" {
				f.state = f.postOverrideState
			}
		}
		if strings.EqualFold(key, "Play") {
			f.state = "play" // explicit Play exits fast-forward/reverse mode.
		}
		f.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		if fail {
			status := f.failSeekStatus
			if status < 500 || status > 599 {
				status = http.StatusBadGateway
			}
			w.WriteHeader(status)
		} else {
			w.WriteHeader(http.StatusOK)
		}
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/input/"):
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

func (f *seekECPFixture) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.posts...)
}

func (f *seekECPFixture) queryCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusQueries
}

func TestRokuRepeatedTUISeekPressesReleaseToOneFiniteECPGesture(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second, delayFwd: 1200 * time.Millisecond, delayFwdLeft: 1}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client := roku.NewClient("127.0.0.1", roku.ECPPort)
	client.BaseURL = server.URL
	session, err := roku.NewSessionClient(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 55}); err != nil {
		t.Fatal(err)
	}
	session.SetDuration(100 * time.Second)

	// Wait for the session's own ECP poller to observe the accepted Load as
	// PLAYING. No receiver, LAN device or AVD participates in this fixture.
	var observed cast.State
	deadline := time.After(1800 * time.Millisecond)
	for observed.PlayerState != "PLAYING" || observed.LoadGeneration != 55 {
		select {
		case ev := <-session.Events():
			if ev.Type == cast.EventStatus && ev.State.PlayerState == "PLAYING" && ev.State.LoadGeneration == 55 {
				observed = ev.State
			}
		case <-deadline:
			t.Fatalf("Roku session did not publish owned playing state: %+v", observed)
		}
	}

	m, _ := newTestModel(t)
	tb := m.tab()
	tb.dev.Kind = device.KindRoku
	tb.session = session
	tb.events = session.Events()
	tb.mediaURL = "http://fixture.invalid/owned.mp4"
	tb.loadGeneration = 55
	tb.connected = true
	tb.acceptSample(observed)
	m.bindSessionCapabilities(tb)
	now := time.Now().Add(-time.Second)
	m.now = func() time.Time { return now }

	press := func() {
		t.Helper()
		_, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	}
	press()
	press() // terminal key-repeat while the user holds Right
	press()
	_, _ = m.Update(tea.KeyReleaseMsg(tea.Key{Code: tea.KeyRight}))
	for _, key := range f.keys() {
		if strings.EqualFold(key, "Fwd") {
			t.Fatal("TUI sent Fwd before the coalesced gesture deadline")
		}
	}
	if tb.seek == nil || tb.seek.target != observed.Position+30*time.Second {
		t.Fatalf("repeated-key target = %#v, base observation=%s", tb.seek, observed.Position)
	}

	// Once the key is released and the debounce expires, one seek command
	// translates the coalesced target into a bounded ECP batch, then one Play.
	now = time.Now()
	cmd := m.advanceSeek(tb, now)
	if cmd == nil {
		t.Fatal("debounced seek did not create a backend command")
	}
	replyCh := make(chan tea.Msg, 1)
	go func() { replyCh <- cmd() }()
	seenFreshDuringSeek := false
	deadlineDuringSeek := time.After(2200 * time.Millisecond)
	for !seenFreshDuringSeek {
		select {
		case ev := <-session.Events():
			if ev.Type == cast.EventStatus && ev.State.LoadGeneration == 55 && ev.State.Position > observed.Position {
				m.Update(castEventMsg{tabID: tb.id, ev: ev})
				seenFreshDuringSeek = true
			}
		case <-deadlineDuringSeek:
			t.Fatal("TUI did not receive a fresh receiver position while ECP Fwd was delayed")
		case <-replyCh:
			t.Fatal("seek completed before delayed poll could be observed")
		}
	}
	if tb.seek == nil || tb.observed.Position != observed.Position+10*time.Second || tb.state.PlayerState != "PAUSED" {
		t.Fatalf("delayed receiver observation was hidden/stale during seek: pending=%#v observed=%s state=%s", tb.seek, tb.observed.Position, tb.state.PlayerState)
	}
	select {
	case msg := <-replyCh:
		runCmdUpdate(t, m, func() tea.Msg { return msg })
	case <-time.After(2 * time.Second):
		t.Fatal("bounded seek did not finish after receiver response")
	}
	keys := f.keys()
	fwd, play := 0, 0
	for _, key := range keys {
		switch strings.ToLower(key) {
		case "fwd":
			fwd++
		case "play":
			play++
		}
	}
	if fwd != 3 || play != 1 {
		t.Fatalf("ECP commands after key release = Fwd:%d Play:%d, want 3/1; all=%v", fwd, play, keys)
	}
	if tb.seek != nil || tb.observed.Position != observed.Position+30*time.Second || tb.state.PlayerState != "PLAYING" {
		t.Fatalf("TUI did not reconcile returned receiver state: pending=%#v observed=%s state=%s", tb.seek, tb.observed.Position, tb.state.PlayerState)
	}
	if got := len(f.keys()); got != len(keys) {
		t.Fatalf("receiver continued advancing after release: commands before=%v after=%v", keys, f.keys())
	}
}

func TestRokuF1LongDragUsesReobservedFiniteBatches(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 1000 * time.Second}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client := roku.NewClient("127.0.0.1", roku.ECPPort)
	client.BaseURL = server.URL
	session, err := roku.NewSessionClient(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/long-owned.mp4", MIME: "video/mp4", Title: "long owned", LoadGeneration: 76}); err != nil {
		t.Fatal(err)
	}
	session.SetDuration(1000 * time.Second)
	var observed cast.State
	deadline := time.After(2 * time.Second)
	for observed.PlayerState != "PLAYING" || observed.LoadGeneration != 76 {
		select {
		case ev := <-session.Events():
			if ev.Type == cast.EventStatus && ev.State.PlayerState == "PLAYING" && ev.State.LoadGeneration == 76 {
				observed = ev.State
			}
		case <-deadline:
			t.Fatalf("loopback ECP did not confirm long F1 fixture: %+v", observed)
		}
	}

	m, _ := newTestModel(t)
	tb := m.tab()
	tb.dev.Kind = device.KindRoku
	tb.session = session
	tb.events = session.Events()
	tb.mediaURL = "http://fixture.invalid/long-owned.mp4"
	tb.loadGeneration = 76
	tb.connected = true
	tb.acceptSample(observed)
	m.bindSessionCapabilities(tb)
	queriesBefore := f.queryCount()
	m.mainSeek = &mainSeekGeom{lineY: 4, barX0: 0, barX1: 100}
	_, _ = m.handleMainSeekMouse(mouseAt(40, 4, teaMousePress))
	if tb.seek == nil || tb.seek.drag == nil || tb.seek.target != 400*time.Second {
		t.Fatalf("F1 drag preview = %#v, want 400s", tb.seek)
	}
	if got := countSeekKey(f.keys(), "Fwd"); got != 0 {
		t.Fatalf("drag preview sent ECP before release: %v", f.keys())
	}
	now := time.Now()
	m.now = func() time.Time { return now }
	_, _ = m.handleMainSeekMouse(mouseAt(40, 4, teaMouseRelease))
	cmd := m.advanceSeek(tb, now)
	if cmd == nil {
		t.Fatal("released long drag did not create one F1 seek command")
	}
	reply := make(chan tea.Msg, 1)
	go func() { reply <- cmd() }()
	select {
	case msg := <-reply:
		runCmdUpdate(t, m, func() tea.Msg { return msg })
	case <-time.After(8 * time.Second):
		t.Fatal("bounded long F1 drag did not finish")
	}
	keys := f.keys()
	fwd, play := countSeekKey(keys, "Fwd"), countSeekKey(keys, "Play")
	queriesAfter := f.queryCount()
	t.Logf("F1 drag target=400s confirmed=%s Fwd=%d Play=%d statusQueries=%d", tb.observed.Position, fwd, play, queriesAfter-queriesBefore)
	if fwd != 39 || play != 1 || tb.observed.Position != 400*time.Second || tb.seek != nil {
		t.Fatalf("long F1 drag result: target=%s observed=%s Fwd=%d Play=%d plan=%#v posts=%v", formatDuration(400*time.Second), tb.observed.Position, fwd, play, tb.seek, keys)
	}
	if queriesAfter-queriesBefore < 15 {
		t.Fatalf("long drag did not reobserve between finite batches: media-player queries=%d", queriesAfter-queriesBefore)
	}
}

func TestRokuSeekDoesNotResumeAfterPauseWithoutConfirmedProgress(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second, noProgressFwd: true}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client := roku.NewClient("127.0.0.1", roku.ECPPort)
	client.BaseURL = server.URL
	session, err := roku.NewSessionClient(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/no-progress.mp4", MIME: "video/mp4", Title: "no progress", LoadGeneration: 88}); err != nil {
		t.Fatal(err)
	}
	session.SetDuration(100 * time.Second)
	deadline := time.After(2 * time.Second)
	for {
		state := session.Snapshot(time.Now())
		if state.PlayerState == "PLAYING" && state.LoadGeneration == 88 {
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatalf("fixture never confirmed owned PLAYING: %+v", state)
		}
	}

	err = session.Seek(context.Background(), 40*time.Second)
	keys := f.keys()
	plays := countSeekKey(keys, "Play")
	if err == nil || plays != 0 {
		t.Fatalf("no-progress seek result=%v keys=%v; want error and no Play recovery", err, keys)
	}
	state := session.Snapshot(time.Now())
	if state.PositionUnknown || state.Position != 10*time.Second || state.PlayerState != "PAUSED" || !state.SeekRecoveryUncertain {
		t.Fatalf("fresh no-progress receiver sample was not preserved as uncertain: %+v", state)
	}
}

func TestRokuDeliveredTimedOutFwdRecoversOnlyAfterFreshProgress(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second, delayFwd: 3500 * time.Millisecond, delayFwdLeft: 1}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client := roku.NewClient("127.0.0.1", roku.ECPPort)
	client.BaseURL = server.URL
	session, err := roku.NewSessionClient(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/timeout-delivered.mp4", MIME: "video/mp4", Title: "timeout delivered", LoadGeneration: 89}); err != nil {
		t.Fatal(err)
	}
	session.SetDuration(100 * time.Second)
	deadline := time.After(2 * time.Second)
	for {
		state := session.Snapshot(time.Now())
		if state.PlayerState == "PLAYING" && state.LoadGeneration == 89 {
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatalf("fixture never confirmed owned PLAYING: %+v", state)
		}
	}

	err = session.Seek(context.Background(), 40*time.Second)
	keys := f.keys()
	if err == nil || countSeekKey(keys, "Fwd") != 1 || countSeekKey(keys, "Play") != 1 {
		t.Fatalf("delivered Fwd timeout recovery err=%v keys=%v; want one Fwd, one safe Play", err, keys)
	}
	state := session.Snapshot(time.Now())
	if state.PositionUnknown || state.Position < 20*time.Second || state.Position > 27*time.Second || state.PlayerState != "PLAYING" || state.LoadGeneration != 89 {
		t.Fatalf("fresh partial progress/state was not preserved: %+v", state)
	}
	if got := f.keys(); countSeekKey(got, "Fwd") != 1 {
		t.Fatalf("receiver received more seek keys after timed out response: %v", got)
	}
}

func TestRokuPartialAckRecoveryUsesObservedPosition(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second, failFwdLeft: 1}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client := roku.NewClient("127.0.0.1", roku.ECPPort)
	client.BaseURL = server.URL
	session, err := roku.NewSessionClient(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/partial-ack.mp4", MIME: "video/mp4", Title: "partial ack", LoadGeneration: 90}); err != nil {
		t.Fatal(err)
	}
	session.SetDuration(100 * time.Second)
	deadline := time.After(2 * time.Second)
	for {
		state := session.Snapshot(time.Now())
		if state.PlayerState == "PLAYING" && state.LoadGeneration == 90 {
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatalf("fixture never confirmed owned PLAYING: %+v", state)
		}
	}

	err = session.Seek(context.Background(), 40*time.Second)
	keys := f.keys()
	if err == nil || countSeekKey(keys, "Fwd") != 1 || countSeekKey(keys, "Play") != 1 {
		t.Fatalf("partial acknowledgement recovery err=%v keys=%v; want one Fwd and one safe Play", err, keys)
	}
	state := session.Snapshot(time.Now())
	if state.PositionUnknown || state.Position < 20*time.Second || state.Position > 27*time.Second || state.PlayerState != "PLAYING" || state.LoadGeneration != 90 {
		t.Fatalf("partial receiver progress was not retained as observed: %+v", state)
	}
}

func countSeekKey(keys []string, target string) int {
	count := 0
	for _, key := range keys {
		if strings.EqualFold(key, target) {
			count++
		}
	}
	return count
}
