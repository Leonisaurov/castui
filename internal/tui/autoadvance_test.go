package tui

import (
	"errors"
	"testing"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/queue"
)

func qitem(id, title string) queue.Item {
	return queue.Item{
		ID:     id,
		Title:  title,
		Source: queue.Source{Path: "/videos/" + id + ".mp4", MIME: "video/mp4"},
	}
}

func finishedEvent(mediaSessionID int) cast.Event {
	return cast.Event{
		Type:  cast.EventFinished,
		State: cast.State{PlayerState: "IDLE", IdleReason: "FINISHED", MediaSessionID: mediaSessionID},
	}
}

func TestAutoAdvanceOnCleanFinish(t *testing.T) {
	m, sess := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"))
	m.tab().state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	m.tab().mediaURL = "http://x/media.mp4?t=1"

	cmd := m.handleCastEvent(m.tab(), finishedEvent(1))
	if cmd == nil {
		t.Fatal("FINISHED did not trigger an advance")
	}
	runCmd(t, cmd)
	if !sess.has("Load:B") {
		t.Fatalf("next item was not loaded: %v", sess.calls)
	}
	if m.tab().q.Index() != 1 {
		t.Fatalf("queue index = %d, want 1", m.tab().q.Index())
	}
	if files := m.tab().media.(*fakeMedia).files(); len(files) != 1 || files[0] != "/videos/b.mp4" {
		t.Fatalf("media server did not get the new file: %v", files)
	}
}

func TestNoAutoAdvanceForExternalMedia(t *testing.T) {
	m, sess := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"))
	m.tab().state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	m.tab().mediaURL = "" // external playback, not loaded by castui

	cmd := m.handleCastEvent(m.tab(), finishedEvent(1))
	if cmd != nil {
		t.Fatal("auto-advanced external playback")
	}
	if m.tab().q.Index() != 0 {
		t.Fatalf("queue index = %d, want 0", m.tab().q.Index())
	}
	if sess.has("Load") {
		t.Fatalf("loaded something: %v", sess.calls)
	}
	if m.notice != "fin de reproducción externa" {
		t.Fatalf("notice = %q", m.notice)
	}
}

func TestAutoAdvanceIgnoresDuplicateFinished(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"))
	m.tab().state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	m.tab().mediaURL = "http://x/media.mp4?t=1"

	cmd := m.handleCastEvent(m.tab(), finishedEvent(1))
	if cmd == nil {
		t.Fatal("first FINISHED did not advance")
	}
	// Deliver the load result so advancing is no longer the guard.
	update(t, m, cmd())

	// Same media session pushed again (duplicate MEDIA_STATUS or GET_STATUS
	// echo): must not advance a second time.
	if cmd := m.handleCastEvent(m.tab(), finishedEvent(1)); cmd != nil {
		t.Fatal("duplicate FINISHED advanced again")
	}
	if m.tab().q.Index() != 1 {
		t.Fatalf("queue index = %d, want 1", m.tab().q.Index())
	}
}

func TestManualStopNeverAutoAdvances(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"))
	m.tab().state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}

	update(t, m, key("s")) // manual stop
	if cmd := m.handleCastEvent(m.tab(), finishedEvent(1)); cmd != nil {
		t.Fatal("auto-advanced after a manual stop")
	}
	if m.tab().q.Index() != 0 {
		t.Fatalf("queue index = %d, want 0", m.tab().q.Index())
	}
}

func TestNoAutoAdvanceOnErrorOrCancel(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"))
	for _, reason := range []string{"ERROR", "CANCELLED", "INTERRUPTED"} {
		m.tab().advanceBlocked = false
		m.tab().lastFinishedMedia = 0
		ev := finishedEvent(7)
		ev.State.IdleReason = reason
		if cmd := m.handleCastEvent(m.tab(), ev); cmd != nil {
			t.Fatalf("%s triggered an advance", reason)
		}
	}
}

func TestFailedNextLoadDoesNotLoop(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"))
	m.tab().media = &fakeMedia{err: errors.New("boom")}
	m.tab().state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	m.tab().mediaURL = "http://x/media.mp4?t=1"

	cmd := m.handleCastEvent(m.tab(), finishedEvent(1))
	if cmd == nil {
		t.Fatal("FINISHED did not try the next item")
	}
	update(t, m, cmd()) // playResultMsg with the error
	if !m.tab().advanceBlocked {
		t.Fatal("a failed load must block further auto-advances")
	}
	if cmd := m.handleCastEvent(m.tab(), finishedEvent(2)); cmd != nil {
		t.Fatal("advanced again after a failed load")
	}
	if m.tab().q.Index() != 1 {
		t.Fatalf("queue index = %d, want 1 (no further advance)", m.tab().q.Index())
	}
}

func TestEndOfQueueStaysFinished(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"))
	m.tab().state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	m.tab().mediaURL = "http://x/media.mp4?t=1"

	if cmd := m.handleCastEvent(m.tab(), finishedEvent(1)); cmd != nil {
		t.Fatal("advanced past the last item")
	}
	if m.notice != "fin de la cola" {
		t.Fatalf("notice = %q", m.notice)
	}
	if m.tab().state.PlayerState != "IDLE" || m.tab().state.IdleReason != "FINISHED" {
		t.Fatalf("state = %+v", m.tab().state)
	}
}

func TestManualNextPrevKeys(t *testing.T) {
	m, sess := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"))

	runCmd(t, update(t, m, key("n")))
	if !sess.has("Load:B") || m.tab().q.Index() != 1 {
		t.Fatalf("n: calls=%v index=%d", sess.calls, m.tab().q.Index())
	}
	runCmd(t, update(t, m, key("p")))
	if !sess.has("Load:A") || m.tab().q.Index() != 0 {
		t.Fatalf("p: calls=%v index=%d", sess.calls, m.tab().q.Index())
	}
	// At the first item p does nothing; at the last n does nothing.
	runCmd(t, update(t, m, key("p")))
	if m.tab().q.Index() != 0 || m.notice != "no hay anterior" {
		t.Fatalf("index=%d notice=%q", m.tab().q.Index(), m.notice)
	}
}

func TestQueuePanelPlayAndRemove(t *testing.T) {
	m, sess := newTestModel(t)
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"), qitem("c", "C"))

	update(t, m, key("c"))
	if !m.queueOpen {
		t.Fatal("c did not open the queue")
	}
	update(t, m, key("down"))
	runCmd(t, update(t, m, key("enter")))
	if !sess.has("Load:B") || m.tab().q.Index() != 1 || m.queueOpen {
		t.Fatalf("enter on queue item: calls=%v index=%d open=%v", sess.calls, m.tab().q.Index(), m.queueOpen)
	}

	// Remove the current item: playback stops and the item disappears.
	m.tab().mediaTitle, m.tab().mediaURL = "B", "http://x/media.mp4?t=1"
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	update(t, m, key("c"))
	runCmd(t, update(t, m, key("x")))
	if !sess.has("Stop") {
		t.Fatalf("removing the current item did not stop: %v", sess.calls)
	}
	if m.tab().q.Len() != 2 || m.tab().mediaURL != "" || m.tab().mediaTitle != "" {
		t.Fatalf("len=%d title=%q url=%q", m.tab().q.Len(), m.tab().mediaTitle, m.tab().mediaURL)
	}
}
