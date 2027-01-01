package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/device"
)

func TestIndependentRokuRConsultsReceiverNotCachedStatus(t *testing.T) {
	for _, size := range []struct{ w, h int }{{40, 18}, {100, 40}} {
		f := &seekECPFixture{
			state: "play", position: 10 * time.Second, duration: 100 * time.Second,
			failSeekKey: "Fwd", failSeekStatus: 502, postOverrideKey: "Fwd",
			postOverrideAt: 1, postOverridePos: 90 * time.Second, postOverrideState: "pause",
		}
		session := newOwnedSeekFixtureSession(t, f, 95, 10*time.Second, 100*time.Second)
		if err := session.Seek(t.Context(), 40*time.Second); err == nil {
			t.Fatal("fixture must leave recovery uncertain")
		}
		m, _ := newTestModel(t)
		tb := m.tab()
		m.width, m.height = size.w, size.h
		tb.dev.Kind = device.KindRoku
		tb.session = session
		tb.events = session.Events()
		tb.mediaURL = "http://fixture.invalid/seek.mp4"
		tb.loadGeneration = 95
		tb.nextLoadGeneration = 95
		tb.connected = true
		tb.acceptSample(session.Snapshot(time.Now()))
		m.bindSessionCapabilities(tb)
		if !tb.state.SeekRecoveryUncertain || tb.state.Position != 90*time.Second {
			t.Fatalf("unexpected initial state %+v", tb.state)
		}

		f.mu.Lock()
		f.position = 92 * time.Second
		before := f.statusQueries
		f.mu.Unlock()
		keysBefore := len(f.keys())
		start := time.Now()
		_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'r', Text: "r"}))
		if cmd == nil {
			t.Fatal("r did not dispatch status command")
		}
		msg := cmd()
		m.Update(msg)
		after := f.queryCount()
		elapsed := time.Since(start)
		label := m.progressLabel(tb)
		t.Logf("size=%dx%d receiver=92s status_queries_before=%d after=%d displayed=%s uncertain=%t playback_commands=%d elapsed=%s",
			size.w, size.h, before, after, tb.observedState().Position, tb.state.SeekRecoveryUncertain, len(f.keys())-keysBefore, elapsed)
		if after <= before || tb.observedState().Position != 92*time.Second || tb.state.SeekRecoveryUncertain || len(f.keys()) != keysBefore {
			t.Errorf("r did not refresh the owned receiver state safely: label=%q state=%+v", label, tb.state)
		}
	}
}

func TestExplicitRokuStatusRefreshCoalescesDuplicateRequests(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second}
	session := newOwnedSeekFixtureSession(t, f, 96, 10*time.Second, 100*time.Second)
	f.mu.Lock()
	f.position = 12 * time.Second
	f.mu.Unlock()
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.dev.Kind = device.KindRoku
	tb.session = session
	tb.loadGeneration = 96
	tb.nextLoadGeneration = 96
	m.bindSessionCapabilities(tb)
	before := f.queryCount()
	_, first := m.Update(tea.KeyPressMsg(tea.Key{Code: 'r', Text: "r"}))
	_, duplicate := m.Update(tea.KeyPressMsg(tea.Key{Code: 'r', Text: "r"}))
	if first == nil || duplicate != nil {
		t.Fatalf("explicit refresh was not coalesced: first=%v duplicate=%v", first != nil, duplicate != nil)
	}
	msg := first()
	m.Update(msg)
	if got := f.queryCount() - before; got < 1 {
		t.Fatalf("coalesced r request did not issue an ECP read: delta=%d", got)
	}
	if got := tb.observedState().Position; got != 12*time.Second {
		t.Fatalf("explicit status refresh did not apply receiver position: got=%s", got)
	}
}

func TestSeekRecoveryActionHintFitsCompactAndWideLayouts(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PAUSED", Position: 90 * time.Second, Duration: 100 * time.Second, SeekRecoveryUncertain: true}
	tb.observed = tb.state
	m.width = 40
	compact := m.progressLabel(tb)
	if compact != "TV 01:30 · incierto · r estado" {
		t.Fatalf("compact uncertainty action is not concise and visible: %q", compact)
	}
	m.width = 100
	wide := m.progressLabel(tb)
	if !strings.Contains(wide, "recuperación incierta") || !strings.Contains(wide, "r consultar TV") {
		t.Fatalf("wide uncertainty action lacks full explanation: %q", wide)
	}
}
