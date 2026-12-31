package tui

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/probe"
)

type revalidatingStopSession struct {
	*fakeSession
	checks  int
	stopped bool
}

func (s *revalidatingStopSession) StopIfOwned(context.Context) (bool, error) {
	s.checks++
	return s.stopped, nil
}

func TestStopOwnedUsesBackendOwnershipRevalidation(t *testing.T) {
	session := &revalidatingStopSession{fakeSession: newFakeSession(), stopped: false}
	if err := stopOwned(session, true, context.Background()); err != nil {
		t.Fatal(err)
	}
	if session.checks != 1 {
		t.Fatalf("ownership checks = %d, want one", session.checks)
	}
	if session.has("Stop") {
		t.Fatalf("generic Stop was sent despite backend ownership rejection: %v", session.calls)
	}
}

// ownershipActions are the four paths that must consult ownsActiveMedia.
var ownershipActions = []struct {
	name string
	run  func(t *testing.T, m *Model)
}{
	{"s", func(t *testing.T, m *Model) { runCmd(t, update(t, m, key("s"))) }},
	{"queue-x", func(t *testing.T, m *Model) {
		update(t, m, key("c"))
		runCmd(t, update(t, m, key("x")))
	}},
	{"ctrl+w", func(t *testing.T, m *Model) { update(t, m, key("ctrl+w")) }},
	{"q", func(t *testing.T, m *Model) { update(t, m, key("q")) }},
}

func TestOwnershipLossPreventsStop(t *testing.T) {
	for _, action := range ownershipActions {
		t.Run(action.name+"/lost", func(t *testing.T) {
			m, _ := newTestModel(t)
			r := newFakeRoku()
			r.owns = false
			tb := m.tab()
			tb.session = r
			tb.events = r.events
			m.bindSessionCapabilities(tb)
			tb.mediaURL = "http://x/m.mp4?t=1"
			tb.mediaTitle = "A"
			tb.state = cast.State{PlayerState: "PLAYING"}

			m.syncOwnership(tb)
			if tb.mediaURL != "" {
				t.Fatalf("mediaURL not cleared: %q", tb.mediaURL)
			}
			if tb.mediaTitle != "reproducción externa" {
				t.Fatalf("title = %q", tb.mediaTitle)
			}
			if tb.ownsActiveMedia() {
				t.Fatal("still claims ownership")
			}

			action.run(t, m)
			if r.has("Stop") {
				t.Fatalf("Stop/Home sent after ownership loss: %v", r.calls)
			}
		})

		t.Run(action.name+"/own", func(t *testing.T) {
			m, _ := newTestModel(t)
			r := newFakeRoku()
			r.owns = true
			tb := m.tab()
			tb.session = r
			tb.events = r.events
			m.bindSessionCapabilities(tb)
			tb.mediaURL = "http://x/m.mp4?t=1"
			tb.state = cast.State{PlayerState: "PLAYING"}
			tb.q.Replace(qitem("a", "A"))

			action.run(t, m)
			if !r.has("Stop") {
				t.Fatalf("no Stop for own media: %v", r.calls)
			}
		})
	}
}

func TestOwnershipLossBlocksAutoAdvance(t *testing.T) {
	m, _ := newTestModel(t)
	r := newFakeRoku()
	r.owns = false
	tb := m.tab()
	startOwnedLoad(tb)
	tb.session = r
	tb.events = r.events
	m.bindSessionCapabilities(tb)
	tb.mediaURL = "http://x/m.mp4?t=1"
	tb.state = cast.State{PlayerState: "PLAYING"}
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"))

	m.syncOwnership(tb)
	cmd := m.handleCastEvent(tb, finishedEvent(1))
	if cmd != nil {
		t.Fatal("auto-advanced after ownership loss")
	}
	if tb.q.Index() != 0 {
		t.Fatalf("queue index = %d, want 0", tb.q.Index())
	}
}

func TestBackendIDLEClearsMediaOwnership(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.mediaURL = "http://x/m.mp4?t=1"
	tb.state = cast.State{PlayerState: "PLAYING"}

	update(t, m, castEventMsg{tabID: tb.id, ev: cast.Event{
		Type:  cast.EventStatus,
		State: cast.State{PlayerState: "IDLE", IdleReason: "CANCELLED"},
	}})
	if tb.mediaURL != "" {
		t.Fatalf("mediaURL = %q after backend IDLE", tb.mediaURL)
	}
}

func TestFinishedClearsOwnershipOnlyWhenNotAdvancing(t *testing.T) { // No next item: ownership is dropped.
	m, _ := newTestModel(t)
	tb := m.tab()
	startOwnedLoad(tb)
	tb.mediaURL = "http://x/m.mp4?t=1"
	tb.q.Replace(qitem("a", "A"))
	tb.state = cast.State{PlayerState: "PLAYING"}
	if cmd := m.handleCastEvent(tb, finishedEvent(1)); cmd != nil {
		t.Fatal("unexpected advance at the end of the queue")
	}
	if tb.mediaURL != "" {
		t.Fatalf("mediaURL = %q, want cleared", tb.mediaURL)
	}

	// Next item: the ownership stays until the new load lands.
	m2, _ := newTestModel(t)
	tb2 := m2.tab()
	startOwnedLoad(tb2)
	tb2.mediaURL = "http://x/m.mp4?t=1"
	tb2.q.Replace(qitem("a", "A"), qitem("b", "B"))
	tb2.state = cast.State{PlayerState: "PLAYING"}
	if cmd := m2.handleCastEvent(tb2, finishedEvent(1)); cmd == nil {
		t.Fatal("expected an auto-advance")
	}
	if tb2.mediaURL == "" {
		t.Fatal("ownership cleared while the next load is in flight")
	}
}

// fakeDurationSession records SetDuration calls (Session + DurationSetter).
type fakeDurationSession struct {
	*fakeSession
	mu        sync.Mutex
	durations []time.Duration
}

func (f *fakeDurationSession) SetDuration(d time.Duration) {
	f.mu.Lock()
	f.durations = append(f.durations, d)
	f.mu.Unlock()
}

func (f *fakeDurationSession) durationCalls() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.durations...)
}

func TestOnlyProbeFeedsSetDuration(t *testing.T) {
	m, _ := newTestModel(t)
	fd := &fakeDurationSession{fakeSession: newFakeSession()}
	tb := m.tab()
	tb.session = fd
	tb.events = fd.events
	tb.probePath = "/videos/a.mp4"
	m.bindSessionCapabilities(tb)

	// The ECP/Cast status duration is NOT the probe duration: it must not be
	// injected into the backend.
	update(t, m, statusMsg{tabID: tb.id, state: cast.State{PlayerState: "PLAYING", Duration: 5263 * time.Second}})
	if calls := fd.durationCalls(); len(calls) != 0 {
		t.Fatalf("statusMsg called SetDuration: %v", calls)
	}

	update(t, m, probeResultMsg{tabID: tb.id, path: "/videos/a.mp4", info: probe.Info{Duration: 66 * time.Second}})
	calls := fd.durationCalls()
	if len(calls) != 1 || calls[0] != 66*time.Second {
		t.Fatalf("probeResultMsg SetDuration calls = %v, want [66s]", calls)
	}
}
