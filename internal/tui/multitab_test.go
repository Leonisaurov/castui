package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

// addTab appends a connected fake tab (Roku by default) and returns it.
func addTab(t *testing.T, m *Model, dev device.Device, sess Session) *tab {
	t.Helper()
	tb := m.newTab(dev)
	tb.session = sess
	tb.media = &fakeMedia{}
	tb.events = sess.Events()
	tb.connected = true
	tb.connecting = false
	m.bindSessionCapabilities(tb)
	return tb
}

func tabIndex(m *Model, tb *tab) int {
	for i, x := range m.tabs {
		if x == tb {
			return i
		}
	}
	return -1
}

func TestTabNavigationAndQueueKey(t *testing.T) {
	m, _ := newTestModel(t)
	addTab(t, m, device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060}, newFakeRoku())
	addTab(t, m, device.Device{Kind: device.KindCast, Name: "OtroCast", Host: "192.0.2.77", Port: 8009}, newFakeSession())

	if len(m.tabs) != 3 || m.active != 0 {
		t.Fatalf("tabs=%d active=%d", len(m.tabs), m.active)
	}
	update(t, m, key("tab"))
	if m.active != 1 {
		t.Fatalf("tab: active=%d", m.active)
	}
	update(t, m, key("tab"))
	update(t, m, key("tab")) // wraps
	if m.active != 0 {
		t.Fatalf("tab wrap: active=%d", m.active)
	}
	update(t, m, key("shift+tab"))
	if m.active != 2 {
		t.Fatalf("shift+tab: active=%d", m.active)
	}
	update(t, m, key("2"))
	if m.active != 1 {
		t.Fatalf("2: active=%d", m.active)
	}
	update(t, m, key("9")) // out of range: no-op
	if m.active != 1 {
		t.Fatalf("9: active=%d", m.active)
	}
	if m.queueOpen {
		t.Fatal("Tab opened the queue")
	}

	// The queue opens only with c, and Tab does not close it.
	update(t, m, key("c"))
	if !m.queueOpen {
		t.Fatal("c did not open the queue")
	}
	update(t, m, key("tab"))
	if !m.queueOpen {
		t.Fatal("Tab closed the queue")
	}
	update(t, m, key("c"))
	if m.queueOpen {
		t.Fatal("c did not close the queue")
	}

	// t, + and d all open the device selector.
	for _, k := range []string{"t", "+", "d"} {
		update(t, m, key(k))
		if !m.deviceOpen {
			t.Errorf("%q did not open the device selector", k)
			continue
		}
		update(t, m, key("esc"))
	}
}

func TestEventsRouteByTabID(t *testing.T) {
	m, _ := newTestModel(t)
	tb1 := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060}, newFakeRoku())
	m.tab().state = cast.State{PlayerState: "PLAYING"}

	update(t, m, castEventMsg{tabID: tb1.id, ev: cast.Event{
		Type: cast.EventStatus, State: cast.State{PlayerState: "PAUSED"},
	}})
	if tb1.state.PlayerState != "PAUSED" {
		t.Fatalf("target tab state = %q", tb1.state.PlayerState)
	}
	if m.tab().state.PlayerState != "PLAYING" {
		t.Fatalf("active tab state changed: %q", m.tab().state.PlayerState)
	}
	if m.tab().waiting {
		t.Fatal("event for another tab re-armed the active one")
	}

	// Unknown tab id: discarded, nothing re-armed.
	m.tab().waiting = false
	update(t, m, castEventMsg{tabID: 9999, ev: cast.Event{Type: cast.EventStatus}})
	if m.tab().waiting {
		t.Fatal("event for an unknown tab re-armed the active one")
	}
}

func TestBackgroundTabAutoAdvance(t *testing.T) {
	m, sess0 := newTestModel(t)
	sess1 := newFakeSession()
	tb1 := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060}, sess1)
	startOwnedLoad(tb1)
	tb1.q.Replace(qitem("a", "A"), qitem("b", "B"))
	tb1.state = cast.State{PlayerState: "PLAYING", MediaSessionID: 7}
	tb1.mediaURL = "http://x/media.mp4?t=1"

	if m.tab().id == tb1.id {
		t.Fatal("the background tab is active")
	}
	cmd := m.handleCastEvent(tb1, finishedEvent(7))
	if cmd == nil {
		t.Fatal("no auto-advance for the background tab")
	}
	runCmd(t, cmd)
	if !sess1.has("Load:B") {
		t.Fatalf("background tab did not load next: %v", sess1.calls)
	}
	if sess0.has("Load") {
		t.Fatalf("active tab was touched: %v", sess0.calls)
	}
	if tb1.q.Index() != 1 {
		t.Fatalf("background queue index = %d", tb1.q.Index())
	}
}

func TestObsoleteMessagesAfterTabClose(t *testing.T) {
	m, _ := newTestModel(t)
	sess1 := newFakeSession()
	tb1 := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060}, sess1)
	id := tb1.id
	m.tab().state = cast.State{PlayerState: "PAUSED"}
	m.closeTab(tabIndex(m, tb1))
	if len(m.tabs) != 1 {
		t.Fatalf("tabs = %d", len(m.tabs))
	}

	// Late messages for the closed tab must be dropped without touching the
	// active tab or re-arming anything.
	update(t, m, playResultMsg{tabID: id, item: qitem("x", "X"), url: "http://x/m.mp4", err: nil})
	update(t, m, statusMsg{tabID: id, state: cast.State{PlayerState: "PLAYING"}})
	update(t, m, castEventMsg{tabID: id, ev: cast.Event{Type: cast.EventFinished,
		State: cast.State{PlayerState: "IDLE", IdleReason: "FINISHED"}}})

	if m.tab().state.PlayerState != "PAUSED" {
		t.Fatalf("active tab state changed: %q", m.tab().state.PlayerState)
	}
	if m.tab().waiting {
		t.Fatal("obsolete event re-armed the active tab")
	}

	// A late connectedMsg must release the resources it produced.
	lateSess := newFakeSession()
	lateMedia := &fakeMedia{}
	update(t, m, connectedMsg{tabID: id, target: Target{Session: lateSess, Media: lateMedia, ServerURL: "http://x"}})
	if !lateSess.closed || !lateMedia.closed {
		t.Fatalf("late target leaked: session=%v media=%v", lateSess.closed, lateMedia.closed)
	}
}

func TestCloseTabKeepsOthersAndLastReturnsToPicker(t *testing.T) {
	m, _ := newTestModel(t)
	tb1 := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060}, newFakeRoku())
	tb2 := addTab(t, m, device.Device{Kind: device.KindCast, Name: "OtroCast", Host: "192.0.2.77", Port: 8009}, newFakeSession())
	m.active = 1 // tb1
	update(t, m, key("ctrl+w"))
	if len(m.tabs) != 2 || m.active != 1 {
		t.Fatalf("after close: tabs=%d active=%d", len(m.tabs), m.active)
	}
	if m.tab() != tb2 {
		t.Fatal("the neighbour did not become active")
	}
	if m.tabByID(tb1.id) != nil {
		t.Fatal("closed the wrong tab")
	}

	update(t, m, key("ctrl+w")) // tb2
	update(t, m, key("ctrl+w")) // tb0, last
	if len(m.tabs) != 0 {
		t.Fatalf("tabs = %d", len(m.tabs))
	}
	if !m.picker {
		t.Fatal("closing the last tab must return to the picker")
	}
}

func TestQuitShutsDownEveryTab(t *testing.T) {
	m, _ := newTestModel(t)
	sess1 := newFakeSession()
	tb1 := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060}, sess1)
	med0 := m.tabs[0].media.(*fakeMedia)
	med1 := tb1.media.(*fakeMedia)

	cmd := update(t, m, key("q"))
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q did not quit")
	}
	if !sess1.closed || !med1.closed {
		t.Fatal("second tab was not closed")
	}
	if !m.tabs[0].session.(*fakeSession).closed || !med0.closed {
		t.Fatal("first tab was not closed")
	}
}

func TestPickerInitialTabWithFileAutoplays(t *testing.T) {
	m := New(context.Background(), Options{
		Devices:  []device.Device{{Kind: device.KindCast, Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009}},
		FilePath: "/videos/clip.mp4",
		State:    &config.State{},
		Connect: func(context.Context, device.Device) (Target, error) {
			return Target{}, nil
		},
		Debugf: func(string, ...any) {},
	})
	defer m.Shutdown()
	if !m.picker || m.tab() != nil {
		t.Fatalf("picker=%v tab=%v", m.picker, m.tab())
	}

	if cmd := update(t, m, key("enter")); cmd != nil {
		t.Fatal("selecting a device must open the action step first")
	}
	if !m.deviceActionOpen || m.tab() != nil {
		t.Fatalf("selection must not stream: open=%v tab=%v", m.deviceActionOpen, m.tab())
	}
	cmd := update(t, m, key("enter")) // Reproducir (Cast default)
	if cmd == nil {
		t.Fatal("Reproducir did not start connecting")
	}
	tb := m.tab()
	if tb == nil || !tb.autoplay || tb.q.Len() != 1 {
		t.Fatalf("tab = %+v", tb)
	}
	if tb.q.Index() != 0 {
		t.Fatalf("queue index = %d", tb.q.Index())
	}
}

func TestStopIfOwnMediaPaths(t *testing.T) {
	paths := []struct {
		name string
		run  func(t *testing.T, m *Model, sess *fakeSession)
	}{
		{"s", func(t *testing.T, m *Model, _ *fakeSession) {
			runCmd(t, update(t, m, key("s")))
		}},
		{"queue-remove", func(t *testing.T, m *Model, _ *fakeSession) {
			update(t, m, key("c"))
			runCmd(t, update(t, m, key("x")))
		}},
		{"ctrl+w", func(t *testing.T, m *Model, _ *fakeSession) {
			update(t, m, key("ctrl+w"))
		}},
		{"shutdown", func(t *testing.T, m *Model, _ *fakeSession) {
			m.Shutdown()
		}},
	}
	for _, p := range paths {
		t.Run(p.name+"/own-active", func(t *testing.T) {
			m, sess := newTestModel(t)
			m.tab().mediaURL = "http://x/media.mp4?t=1"
			m.tab().state = cast.State{PlayerState: "PLAYING"}
			m.tab().q.Replace(qitem("a", "A"))
			p.run(t, m, sess)
			if !sess.has("Stop") {
				t.Fatalf("no Stop: %v", sess.calls)
			}
		})
		t.Run(p.name+"/not-own", func(t *testing.T) {
			m, sess := newTestModel(t)
			m.tab().state = cast.State{PlayerState: "PLAYING"}
			m.tab().q.Replace(qitem("a", "A"))
			p.run(t, m, sess)
			if sess.has("Stop") {
				t.Fatalf("Stop sent for external media: %v", sess.calls)
			}
		})
	}
}

func TestTabBarRender(t *testing.T) {
	m, _ := newTestModel(t)
	m.width = 80
	tb1 := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060}, newFakeRoku())
	tb1.state = cast.State{PlayerState: "PLAYING"}
	tb2 := addTab(t, m, device.Device{Kind: device.KindCast, Name: "OtroCast", Host: "192.0.2.77", Port: 8009}, newFakeSession())
	tb2.state = cast.State{PlayerState: "PAUSED"}
	m.active = 1

	bar := m.tabBarView()
	for _, want := range []string{"1 CastTestReceiverA", "2 RokuTestReceiver", "▶", "⏸", "+"} {
		if !strings.Contains(bar, want) {
			t.Errorf("tab bar %q missing %q", bar, want)
		}
	}
	if !strings.Contains(bar, "●") {
		t.Errorf("tab bar %q missing idle indicator", bar)
	}

	// Truncation: a narrow terminal keeps the bar within the width.
	m.width = 30
	bar = m.tabBarView()
	if !strings.Contains(bar, "…") {
		t.Errorf("narrow tab bar not truncated: %q", bar)
	}
}

func TestTabBarWidthsAndActiveTab(t *testing.T) {
	m, _ := newTestModel(t)
	m.width = 80

	assertBar := func(t *testing.T, wantActive string) {
		t.Helper()
		bar := m.tabBarView()
		if w := lipgloss.Width(bar); w > m.width {
			t.Fatalf("bar width %d > %d: %q", w, m.width, bar)
		}
		if wantActive != "" && !strings.Contains(bar, wantActive) {
			t.Fatalf("active tab %q missing from %q", wantActive, bar)
		}
		view := renderString(m)
		if !strings.Contains(view, "Tab pestañas") || !strings.Contains(view, "ctrl+w") || !strings.Contains(view, "k mando") {
			t.Fatalf("footer incoherent:\n%s", view)
		}
	}

	// One tab.
	assertBar(t, "CastTestReceiverA")

	// Two tabs: Cast + a Roku reflecting external playback.
	r := newFakeRoku()
	r.state = cast.State{PlayerState: "PLAYING"}
	tbR := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060}, r)
	tbR.state = cast.State{PlayerState: "PLAYING"}
	tbR.mediaTitle = "reproducción externa"
	m.active = 1
	assertBar(t, "RokuTestReceiver")
	if view := renderString(m); !strings.Contains(view, "reproducción externa") || !strings.Contains(view, "PLAYING") {
		t.Fatalf("Roku external card missing:\n%s", view)
	}
	if bar := m.tabBarView(); !strings.Contains(bar, "▶") {
		t.Errorf("playing indicator missing: %q", bar)
	}

	// Ten tabs with long names.
	for i := 0; i < 8; i++ {
		addTab(t, m, device.Device{
			Kind: device.KindCast,
			Name: fmt.Sprintf("CastTestDevice-%d", i),
			Host: fmt.Sprintf("192.0.2.%d", 100+i),
			Port: 8009,
		}, newFakeSession())
	}
	if len(m.tabs) != 10 {
		t.Fatalf("tabs = %d", len(m.tabs))
	}
	m.active = 9
	assertBar(t, "CastTestDevice")
	if bar := m.tabBarView(); !strings.Contains(bar, "…") {
		t.Errorf("10 tabs at width 80 were not truncated: %q", bar)
	}

	// Help stays coherent with the tab keys.
	m.showHelp = true
	help := renderString(m)
	for _, want := range []string{"tab / shift+tab", "ctrl+w", "1..9", "control completo (sin remapeo de comandos)"} {
		if !strings.Contains(help, want) {
			t.Errorf("help missing %q", want)
		}
	}
}

func TestTabBarNeverOverflows(t *testing.T) {
	names := []string{
		"CastTestReceiverA", "RokuTestReceiver", "電視測試", "SalaTest", "CocinaTest",
		"HabitaciónTest", "RokuTest", "MonitorTest", "投影机", "CastTestReceiverLong",
	}
	widths := []int{1, 4, 10, 12, 20, 40, 80, 120}
	counts := []int{1, 2, 10}

	for _, n := range counts {
		for _, w := range widths {
			for _, active := range activeChoices(n) {
				m := New(context.Background(), Options{
					State:  &config.State{},
					Debugf: func(string, ...any) {},
				})
				m.width = w
				for i := 0; i < n; i++ {
					addTab(t, m, device.Device{
						Kind: device.KindCast,
						Name: names[i],
						Host: fmt.Sprintf("192.0.2.%d", 10+i),
						Port: 8009,
					}, newFakeSession())
				}
				m.active = active

				bar := m.tabBarView()
				if got := lipgloss.Width(bar); got > w {
					t.Errorf("n=%d active=%d width=%d: bar width %d overflows: %q", n, active, w, got, bar)
				}
				if !utf8.ValidString(bar) {
					t.Errorf("n=%d active=%d width=%d: invalid UTF-8: %q", n, active, w, bar)
				}
				if w >= 12 {
					if idx := fmt.Sprintf("%d ", active+1); !strings.Contains(bar, idx) {
						t.Errorf("n=%d active=%d width=%d: active tab %q missing: %q", n, active, w, idx, bar)
					}
				}
				if n >= 2 && w >= 40 && !strings.Contains(bar, "+") {
					t.Errorf("n=%d active=%d width=%d: + missing though it fits: %q", n, active, w, bar)
				}
				if n == 10 && w >= 20 && !strings.Contains(bar, "…") {
					t.Errorf("n=%d active=%d width=%d: no truncation marker: %q", n, active, w, bar)
				}
				m.Shutdown()
			}
		}
	}
}

// activeChoices covers the first, a middle and the last tab.
func activeChoices(n int) []int {
	if n <= 1 {
		return []int{0}
	}
	if n == 2 {
		return []int{0, 1}
	}
	return []int{0, n / 2, n - 1}
}

func TestExternalPlaybackLabel(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.mediaURL = "" // not loaded by castui
	update(t, m, statusMsg{tabID: tb.id, state: cast.State{PlayerState: "PLAYING", Position: 5 * time.Second, Duration: time.Minute}})
	if tb.mediaTitle != "reproducción externa" {
		t.Fatalf("title = %q", tb.mediaTitle)
	}
	if view := renderString(m); !strings.Contains(view, "PLAYING") {
		t.Fatalf("view does not show external state:\n%s", view)
	}
	update(t, m, statusMsg{tabID: tb.id, state: cast.State{PlayerState: "IDLE", IdleReason: "CANCELLED"}})
	if tb.mediaTitle != "" {
		t.Fatalf("stale external label: %q", tb.mediaTitle)
	}
}

func TestTabContextCancelsInflightOps(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	cmd := m.opCmd(tb, "slow", func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	update(t, m, key("ctrl+w"))
	select {
	case msg := <-done:
		cm, ok := msg.(commandMsg)
		if !ok || cm.err == nil {
			t.Fatalf("msg = %#v, want a canceled command error", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight command was not canceled by closing the tab")
	}
}
