package tui

import (
	"errors"
	"fmt"
	"strings"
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
		State: cast.State{PlayerState: "IDLE", IdleReason: "FINISHED", MediaSessionID: mediaSessionID, LoadGeneration: 1},
	}
}

func startOwnedLoad(tb *tab) {
	tb.loadGeneration = 1
	tb.nextLoadGeneration = 1
}

func TestAutoAdvanceOnCleanFinish(t *testing.T) {
	m, sess := newTestModel(t)
	startOwnedLoad(m.tab())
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
	startOwnedLoad(m.tab())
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

func TestNoAutoAdvanceAfterOwnedCastMediaIsReplacedExternally(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	startOwnedLoad(tb)
	tb.session = &ownershipTestSession{fakeSession: sess, owned: false}
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"))
	tb.state = cast.State{PlayerState: "PLAYING", MediaSessionID: 2, MediaTitle: "External replacement"}
	tb.mediaURL = "http://x/media.mp4?t=1"
	tb.mediaTitle = "CastUI item"

	ev := finishedEvent(2)
	ev.State.LoadGeneration = 0 // Cast external takeover no longer belongs to our Load.
	if cmd := m.handleCastEvent(tb, ev); cmd != nil {
		t.Fatal("externally replaced playback triggered queue advancement")
	}
	if tb.q.Index() != 0 || sess.has("Load") {
		t.Fatalf("external finish changed the queue or loaded media: index=%d calls=%v", tb.q.Index(), sess.calls)
	}
	if tb.mediaURL != "" || tb.mediaTitle == "CastUI item" {
		t.Fatalf("stale CastUI ownership/title survived external finish: URL=%q title=%q", tb.mediaURL, tb.mediaTitle)
	}
}

func TestAutoAdvanceIgnoresDuplicateFinished(t *testing.T) {
	m, _ := newTestModel(t)
	startOwnedLoad(m.tab())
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
	startOwnedLoad(m.tab())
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
	startOwnedLoad(m.tab())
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
	startOwnedLoad(m.tab())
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
	startOwnedLoad(m.tab())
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

func TestRepeatOneReplaysCurrentAfterCleanFinish(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	startOwnedLoad(tb)
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"))
	tb.q.SetIndex(1)
	tb.repeat = repeatOne
	tb.state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	tb.mediaURL = "http://x/media.mp4?t=1"

	cmd := m.handleCastEvent(tb, finishedEvent(1))
	if cmd == nil {
		t.Fatal("repeat-one did not schedule the current item")
	}
	runCmd(t, cmd)
	if !sess.has("Load:B") || tb.q.Index() != 1 {
		t.Fatalf("repeat-one calls=%v index=%d", sess.calls, tb.q.Index())
	}
}

func TestRepeatAllWrapsButAmbiguousStopDoesNotAdvance(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	startOwnedLoad(tb)
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"))
	tb.q.SetIndex(1)
	tb.repeat = repeatAll
	tb.state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	tb.mediaURL = "http://x/media.mp4?t=1"

	cmd := m.handleCastEvent(tb, finishedEvent(1))
	if cmd == nil {
		t.Fatal("repeat-all did not wrap at the end")
	}
	runCmd(t, cmd)
	if !sess.has("Load:A") || tb.q.Index() != 0 {
		t.Fatalf("repeat-all calls=%v index=%d", sess.calls, tb.q.Index())
	}

	other, otherSession := newTestModel(t)
	otherTab := other.tab()
	startOwnedLoad(otherTab)
	otherTab.q.Replace(qitem("a", "A"), qitem("b", "B"))
	otherTab.q.SetIndex(1)
	otherTab.repeat = repeatAll
	otherTab.state = cast.State{PlayerState: "IDLE", IdleReason: "STOPPED", MediaSessionID: 2}
	otherTab.mediaURL = "http://x/media.mp4?t=2"
	if cmd := other.handleCastEvent(otherTab, cast.Event{Type: cast.EventFinished, State: otherTab.state}); cmd != nil {
		t.Fatal("ambiguous STOPPED state triggered repeat")
	}
	if otherTab.q.Index() != 1 || len(otherSession.calls) != 0 {
		t.Fatalf("ambiguous STOPPED changed queue or playback: index=%d calls=%v", otherTab.q.Index(), otherSession.calls)
	}
}

func TestQueuePanelRepeatAndShuffleControlsAreSessionLocal(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"), qitem("c", "C"), qitem("d", "D"))
	m.openQueue(tb)
	for i, want := range []repeatMode{repeatAll, repeatOne, repeatOff} {
		update(t, m, key("r"))
		if tb.repeat != want {
			t.Fatalf("cycle %d repeat=%s want %s", i, tb.repeat, want)
		}
	}
	if !strings.Contains(m.queueView(), "repetir: off") {
		t.Fatalf("queue view did not expose repeat state: %q", m.queueView())
	}
	if m.queueIdx != 0 || tb.q.Index() != 0 {
		t.Fatalf("repeat controls changed selection/current item: selected=%d current=%d", m.queueIdx, tb.q.Index())
	}
	update(t, m, key("s"))
	if tb.q.Index() != 0 || mustQueueID(t, tb.q, 0) != "a" || len(sess.calls) != 0 {
		t.Fatalf("shuffle changed current playback: items=%v index=%d calls=%v", tb.q.Items(), tb.q.Index(), sess.calls)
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

func TestQueuePanelReordersWithoutChangingPlayback(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"), qitem("c", "C"))
	tb.q.SetIndex(1)
	tb.mediaTitle = "B"
	tb.mediaURL = "http://x/media.mp4?t=1"
	tb.state = cast.State{PlayerState: "PLAYING"}
	m.openQueue(tb)
	m.queueIdx = 2 // move C before B

	update(t, m, key("["))
	if got := []string{mustQueueID(t, tb.q, 0), mustQueueID(t, tb.q, 1), mustQueueID(t, tb.q, 2)}; fmt.Sprint(got) != "[a c b]" {
		t.Fatalf("queue after move up = %v", got)
	}
	if tb.q.Index() != 2 || tb.mediaTitle != "B" || tb.mediaURL == "" {
		t.Fatalf("playing item changed during reorder: index=%d title=%q url=%q", tb.q.Index(), tb.mediaTitle, tb.mediaURL)
	}
	if m.queueIdx != 1 || !m.queueOpen || len(sess.calls) != 0 {
		t.Fatalf("selection=%d open=%v transport calls=%v", m.queueIdx, m.queueOpen, sess.calls)
	}

	update(t, m, key("]"))
	if mustQueueID(t, tb.q, 2) != "c" || tb.q.Index() != 1 || len(sess.calls) != 0 {
		t.Fatalf("move down changed playback: items=%v index=%d calls=%v", tb.q.Items(), tb.q.Index(), sess.calls)
	}
}

func TestQueuePlayNextAndClearPendingPreserveOwnedPlayback(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"), qitem("c", "C"))
	tb.mediaURL = "http://x/current.mp4?t=1"
	tb.state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	m.openQueue(tb)
	m.queueIdx = 2
	update(t, m, key("n"))
	if got := []string{mustQueueID(t, tb.q, 0), mustQueueID(t, tb.q, 1), mustQueueID(t, tb.q, 2)}; fmt.Sprint(got) != "[a c b]" {
		t.Fatalf("play-next order = %v", got)
	}
	if tb.q.Index() != 0 || m.queueIdx != 1 || len(sess.calls) != 0 {
		t.Fatalf("play-next changed active playback: current=%d selected=%d calls=%v", tb.q.Index(), m.queueIdx, sess.calls)
	}
	update(t, m, keyMsgCtrl('x'))
	if tb.q.Len() != 1 || mustQueueID(t, tb.q, 0) != "a" || tb.q.Index() != 0 {
		t.Fatalf("clear-pending queue = %v index=%d", tb.q.Items(), tb.q.Index())
	}
	if tb.mediaURL != "http://x/current.mp4?t=1" || tb.state.PlayerState != "PLAYING" || len(sess.calls) != 0 {
		t.Fatalf("clear-pending interrupted playback: URL=%q state=%q calls=%v", tb.mediaURL, tb.state.PlayerState, sess.calls)
	}
}

func TestClearQueueWhenIdleDoesNotSendTransportCommands(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"))
	m.openQueue(tb)
	update(t, m, keyMsgCtrl('x'))
	if tb.q.Len() != 0 || tb.q.Index() != 0 || len(sess.calls) != 0 {
		t.Fatalf("idle clear left queue or sent commands: len=%d index=%d calls=%v", tb.q.Len(), tb.q.Index(), sess.calls)
	}
}

func mustQueueID(t *testing.T, q *queue.Queue, index int) string {
	t.Helper()
	it, ok := q.At(index)
	if !ok {
		t.Fatalf("queue has no item at %d", index)
	}
	return it.ID
}

func TestStaleFinishCannotAdvanceReloadedSameURL(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	startOwnedLoad(tb)
	tb.nextLoadGeneration = 1
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"))
	tb.mediaURL = "http://x/shared.mp4?t=stable"
	old := finishedEvent(0)
	old.State.LoadGeneration = tb.loadGeneration
	// A reload can have the same URL and duration; generation remains distinct.
	tb.loadGeneration = 2
	tb.nextLoadGeneration = 2
	if cmd := m.handleCastEvent(tb, old); cmd != nil {
		t.Fatal("stale FINISHED for prior generation advanced same-URL reload")
	}
	if tb.q.Index() != 0 || sess.has("Load") {
		t.Fatalf("stale finish changed queue: index=%d calls=%v", tb.q.Index(), sess.calls)
	}
}
