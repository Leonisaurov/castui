package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/queue"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIndependentLoadLatestIntentWins(t *testing.T) {
	m, s := newTestModel(t)
	tb := m.tab()
	a := queue.Item{ID: "a", Title: "Older", Source: queue.Source{URL: "http://synthetic.invalid/old.mp4", MIME: "video/mp4"}}
	b := queue.Item{ID: "b", Title: "Newer", Source: queue.Source{URL: "http://synthetic.invalid/new.mp4", MIME: "video/mp4"}}
	first := m.playItemCmd(tb, a)
	second := m.playItemCmd(tb, b)
	update(t, m, second())
	update(t, m, first())
	t.Logf("receiver calls=%v screen title=%q", s.calls, tb.mediaTitle)
	if s.has("Load:Older") || !s.has("Load:Newer") || tb.mediaTitle != "Newer" {
		t.Fatal("superseded older load reached receiver")
	}
}
func TestIndependentLoadResultSurvivesUnrelatedStatus(t *testing.T) {
	m, s := newTestModel(t)
	tb := m.tab()
	a := queue.Item{ID: "a", Title: "Chosen", Source: queue.Source{URL: "http://synthetic.invalid/chosen.mp4", MIME: "video/mp4"}}
	cmd := m.playItemCmd(tb, a)
	_ = m.statusCmd(tb) // unrelated status issued before load completion
	update(t, m, cmd())
	t.Logf("receiver calls=%v screen title=%q generation=%d", s.calls, tb.mediaTitle, tb.loadGeneration)
	if !s.has("Load:Chosen") || !strings.EqualFold(tb.mediaTitle, "Chosen") || tb.loadGeneration == 0 {
		t.Fatal("unrelated status discarded accepted media ownership")
	}
}
func TestIndependentStopBeforeScheduledLoad(t *testing.T) {
	m, s := newTestModel(t)
	tb := m.tab()
	a := queue.Item{ID: "a", Title: "Cancelled", Source: queue.Source{URL: "http://synthetic.invalid/cancelled.mp4", MIME: "video/mp4"}}
	cmd := m.playItemCmd(tb, a)
	update(t, m, key("s"))
	update(t, m, cmd())
	t.Logf("receiver calls=%v screen title=%q generation=%d", s.calls, tb.mediaTitle, tb.loadGeneration)
	if s.has("Load:Cancelled") {
		t.Fatal("pending load reached receiver after stop")
	}
}

type auditDelayedLoad struct {
	*fakeSession
	entered chan context.Context
	release chan struct{}
	newer   chan struct{}
	owned   atomic.Bool
}

func (s *auditDelayedLoad) Load(ctx context.Context, m cast.Media) error {
	s.record("Load:" + m.Title)
	if m.Title == "Older" {
		s.entered <- ctx
		<-s.release
	} else {
		close(s.newer)
	}
	s.owned.Store(true)
	return nil // simulate receiver accepted even though client cancelled
}
func (s *auditDelayedLoad) OwnsPlayback() bool { return s.owned.Load() }
func (s *auditDelayedLoad) Stop(ctx context.Context) error {
	s.owned.Store(false)
	return s.fakeSession.Stop(ctx)
}
func auditItem(id, title string) queue.Item {
	return queue.Item{ID: id, Title: title, Source: queue.Source{URL: "http://synthetic.invalid/" + id + ".mp4", MIME: "video/mp4"}}
}
func auditAwait(t *testing.T, ch <-chan tea.Msg) tea.Msg {
	t.Helper()
	select {
	case result := <-ch:
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("playback gate timed out")
		return nil
	}
}
func TestIndependentInFlightLoadSerializesLatest(t *testing.T) {
	m, f := newTestModel(t)
	tb := m.tab()
	s := &auditDelayedLoad{fakeSession: f, entered: make(chan context.Context, 1), release: make(chan struct{}), newer: make(chan struct{})}
	tb.session = s
	older := m.playItemCmd(tb, auditItem("old", "Older"))
	oldDone := make(chan tea.Msg, 1)
	go func() { oldDone <- older() }()
	var oldCtx context.Context
	select {
	case oldCtx = <-s.entered:
	case <-time.After(time.Second):
		t.Fatal("older load did not start")
	}
	newer := m.playItemCmd(tb, auditItem("new", "Newer"))
	newDone := make(chan tea.Msg, 1)
	go func() { newDone <- newer() }()
	if oldCtx.Err() == nil {
		close(s.release)
		t.Fatal("older context not cancelled")
	}
	select {
	case <-s.newer:
		close(s.release)
		t.Fatal("new load overlapped old")
	case <-time.After(40 * time.Millisecond):
	}
	close(s.release)
	update(t, m, auditAwait(t, oldDone))
	update(t, m, auditAwait(t, newDone))
	t.Logf("receiver calls=%v screen=%q", f.calls, tb.mediaTitle)
	if strings.Join(f.calls, ",") != "Load:Older,Load:Newer" || tb.mediaTitle != "Newer" {
		t.Fatal("latest receiver intent mismatch")
	}
}
func TestIndependentDelayedStopCannotStopNewLoad(t *testing.T) {
	m, f := newTestModel(t)
	tb := m.tab()
	tb.mediaURL = "http://synthetic.invalid/previous.mp4"
	tb.state = cast.State{PlayerState: "PLAYING"}
	stop := update(t, m, key("s"))
	if stop == nil {
		t.Fatal("owned stop was not scheduled")
	}
	load := m.playItemCmd(tb, auditItem("new", "Newer"))
	update(t, m, load())
	update(t, m, stop())
	t.Logf("receiver calls=%v screen=%q", f.calls, tb.mediaTitle)
	if f.has("Stop") || tb.mediaTitle != "Newer" {
		t.Fatal("late stop affected newer intent")
	}
}

func TestIndependentStopWaitsForAlreadyAcceptedLoad(t *testing.T) {
	m, f := newTestModel(t)
	tb := m.tab()
	s := &auditDelayedLoad{fakeSession: f, entered: make(chan context.Context, 1), release: make(chan struct{}), newer: make(chan struct{})}
	tb.session = s
	load := m.playItemCmd(tb, auditItem("old", "Older"))
	done := make(chan tea.Msg, 1)
	go func() { done <- load() }()
	var oldCtx context.Context
	select {
	case oldCtx = <-s.entered:
	case <-time.After(time.Second):
		t.Fatal("load did not start")
	}
	stop := update(t, m, key("s"))
	if stop == nil || oldCtx.Err() == nil {
		close(s.release)
		t.Fatal("stop did not cancel pending load")
	}
	stopDone := make(chan tea.Msg, 1)
	go func() { stopDone <- stop() }()
	close(s.release)
	update(t, m, auditAwait(t, done))
	update(t, m, auditAwait(t, stopDone))
	t.Logf("receiver calls=%v screen=%q owned=%v", f.calls, tb.mediaTitle, s.owned.Load())
	if strings.Join(f.calls, ",") != "Load:Older,Stop" || s.owned.Load() || tb.mediaTitle != "" {
		t.Fatal("accepted pending load was not stopped")
	}
}

func TestIndependentEarlyFinishCancelledByStop(t *testing.T) {
	m, f := newTestModel(t)
	tb := m.tab()
	tb.q.Replace(auditItem("a", "A"), auditItem("b", "B"))
	result := m.playCurrentCmd(tb)().(playResultMsg)
	ev := finishedEvent(1)
	ev.State.LoadGeneration = result.loadGeneration
	if cmd := m.handleCastEvent(tb, ev); cmd != nil {
		t.Fatal("advanced before load acknowledgement")
	}
	if stop := update(t, m, key("s")); stop != nil {
		update(t, m, stop())
	}
	if cmd := update(t, m, result); cmd != nil || f.has("Load:B") || tb.pendingLoadEvent != nil {
		t.Fatal("stopped early finish replayed")
	}
}

func TestIndependentEarlyFinishSupersededByNewLoad(t *testing.T) {
	m, f := newTestModel(t)
	tb := m.tab()
	tb.q.Replace(auditItem("a", "A"), auditItem("b", "B"))
	result := m.playCurrentCmd(tb)().(playResultMsg)
	ev := finishedEvent(1)
	ev.State.LoadGeneration = result.loadGeneration
	m.handleCastEvent(tb, ev)
	update(t, m, m.playItemCmd(tb, auditItem("latest", "Latest"))())
	if cmd := update(t, m, result); cmd != nil || f.has("Load:B") || tb.mediaTitle != "Latest" || tb.pendingLoadEvent != nil {
		t.Fatal("superseded early finish replayed")
	}
}

func TestIndependentEarlyFinishLostOwnership(t *testing.T) {
	m, f := newTestModel(t)
	tb := m.tab()
	tb.session = &ownershipTestSession{fakeSession: f, owned: false}
	tb.q.Replace(auditItem("a", "A"), auditItem("b", "B"))
	result := m.playCurrentCmd(tb)().(playResultMsg)
	ev := finishedEvent(1)
	ev.State.LoadGeneration = result.loadGeneration
	ev.State.UpdatedAt = time.Now()
	m.handleCastEvent(tb, ev)
	m.handleCastEvent(tb, cast.Event{Type: cast.EventStatus, State: cast.State{PlayerState: "PLAYING", MediaTitle: "External fixture", UpdatedAt: ev.State.UpdatedAt.Add(time.Second)}})
	if cmd := update(t, m, result); cmd != nil || f.has("Load:B") || tb.mediaURL != "" {
		t.Fatal("external playback overwritten after early finish")
	}
}

func TestIndependentEarlyFinishWithAutoAdvanceOff(t *testing.T) {
	m, f := newTestModel(t)
	tb := m.tab()
	m.autoAdvance = false
	tb.q.Replace(auditItem("a", "A"), auditItem("b", "B"))
	result := m.playCurrentCmd(tb)().(playResultMsg)
	ev := finishedEvent(1)
	ev.State.LoadGeneration = result.loadGeneration
	m.handleCastEvent(tb, ev)
	if cmd := update(t, m, result); cmd != nil || f.has("Load:B") || tb.state.PlayerState != "IDLE" || tb.mediaURL != "" {
		t.Fatal("disabled auto-advance or terminal display ignored")
	}
}
