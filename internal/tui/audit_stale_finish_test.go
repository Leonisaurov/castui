package tui

import (
	"github.com/leonisauro/castui/internal/cast"
	"testing"
	"time"
)

func TestAuditLateFinishedPreservesCurrentOwnedLoad(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	tb.session = &ownershipTestSession{fakeSession: sess, owned: true}
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"), qitem("c", "C"))
	tb.q.SetIndex(1)
	tb.loadGeneration = 2
	tb.nextLoadGeneration = 2
	tb.mediaURL = "http://fixture.invalid/b.mp4"
	tb.filePath = "/videos/b.mp4"
	tb.mediaTitle = "B"
	now := time.Now()
	tb.acceptSample(cast.State{PlayerState: "PLAYING", LoadGeneration: 2, Position: 20 * time.Second, Duration: time.Minute, UpdatedAt: now})
	old := finishedEvent(1)
	old.State.LoadGeneration = 1
	if cmd := m.handleCastEvent(tb, old); cmd != nil {
		t.Fatal("stale event advanced")
	}
	t.Logf("after old FINISHED: generation=%d URL=%q state=%s", tb.loadGeneration, tb.mediaURL, tb.state.PlayerState)
	if tb.loadGeneration != 2 || tb.mediaURL == "" || tb.state.PlayerState != "PLAYING" {
		t.Fatal("old FINISHED erased current owned load")
	}
	current := finishedEvent(2)
	current.State.LoadGeneration = 2
	if cmd := m.handleCastEvent(tb, current); cmd == nil {
		t.Fatal("current natural finish did not advance")
	}
}

func TestStaleFailureCannotClearCurrentOwnedLoad(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.loadGeneration = 2
	tb.nextLoadGeneration = 2
	tb.mediaURL = "http://fixture.invalid/b.mp4"
	tb.mediaTitle = "B"
	tb.state = cast.State{PlayerState: "PLAYING", LoadGeneration: 2}
	m.handleCastEvent(tb, cast.Event{Type: cast.EventFailed, State: cast.State{PlayerState: "IDLE", IdleReason: "ERROR", LoadGeneration: 1}})
	if tb.loadGeneration != 2 || tb.mediaURL == "" || tb.mediaTitle != "B" {
		t.Fatalf("stale failure cleared current load: generation=%d URL=%q title=%q", tb.loadGeneration, tb.mediaURL, tb.mediaTitle)
	}
}
