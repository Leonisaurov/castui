package tui

import (
	"context"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
)

type auditBlockingSeekSession struct {
	*fakeSession
	started chan struct{}
	release chan struct{}
	count   int
}

func (s *auditBlockingSeekSession) Seek(ctx context.Context, pos time.Duration) error {
	s.count++
	s.record("Seek:" + pos.String())
	if s.count == 1 {
		close(s.started)
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func TestAuditSeekCannotBeConfirmedByExtrapolatedPosition(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	sent := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	tb.seek = &seekPlan{target: 30 * time.Second, sent: sent, url: tb.mediaURL}
	sample := cast.State{PlayerState: "PLAYING", Position: 24 * time.Second, Duration: time.Minute, UpdatedAt: sent.Add(time.Second)}
	now := sent.Add(5 * time.Second)
	projected := sample.ProgressAt(now)
	tb.acceptSample(projected)
	m.advanceSeek(tb, now)
	t.Logf("receiver=%s projected=%s target=30s pending=%v", sample.Position, projected.Position, tb.seek != nil)
	if tb.seek == nil {
		t.Fatal("seek was marked confirmed from extrapolation, not receiver observation")
	}
}

func TestAuditOlderOutOfOrderPositionCannotReplaceObservedSample(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	newer := cast.State{PlayerState: "PLAYING", Position: 40 * time.Second, Duration: time.Minute, UpdatedAt: time.Date(2026, 12, 31, 7, 0, 2, 0, time.UTC)}
	older := newer
	older.Position = 20 * time.Second
	older.UpdatedAt = newer.UpdatedAt.Add(-time.Second)
	if !tb.acceptSample(newer) || tb.acceptSample(older) {
		t.Fatal("out-of-order receiver sample was accepted")
	}
	if tb.observed.Position != 40*time.Second {
		t.Fatalf("observed position regressed to %s", tb.observed.Position)
	}
}

func TestAuditSeekRequiresKnownFreshPositionIncludingZero(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	sent := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	tb.seek = &seekPlan{target: 0, sent: sent}
	unknown := cast.State{PlayerState: "PLAYING", PositionUnknown: true, UpdatedAt: sent.Add(time.Second)}
	tb.acceptSample(unknown)
	m.advanceSeek(tb, sent.Add(2*time.Second))
	if tb.seek == nil {
		t.Fatal("missing receiver position confirmed seek-to-zero")
	}
	explicitZero := cast.State{PlayerState: "PLAYING", Position: 0, UpdatedAt: sent.Add(2 * time.Second)}
	tb.acceptSample(explicitZero)
	m.advanceSeek(tb, sent.Add(3*time.Second))
	if tb.seek != nil {
		t.Fatal("fresh explicit receiver zero did not confirm seek-to-zero")
	}
}

func TestAuditCancelledInFlightSeekKeepsSingleFlightSlot(t *testing.T) {
	m, base := newTestModel(t)
	session := &auditBlockingSeekSession{fakeSession: base, started: make(chan struct{}), release: make(chan struct{})}
	tb := m.tab()
	tb.session = session
	now := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	tb.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: time.Minute, UpdatedAt: now}
	m.requestSeek(tb, 20*time.Second)
	now = now.Add(time.Second)
	cmd := m.advanceSeek(tb, now)
	if cmd == nil {
		t.Fatal("initial seek did not start")
	}
	result := make(chan any, 1)
	go func() { result <- cmd() }()
	<-session.started
	tb.cancelSeek()
	m.requestSeek(tb, 40*time.Second)
	if next := m.advanceSeek(tb, now.Add(time.Second)); next != nil {
		t.Fatal("admitted another seek while the cancelled command was still executing")
	}
	close(session.release)
	msg := <-result
	now = now.Add(300 * time.Millisecond)
	if reply, ok := msg.(seekReply); ok {
		_, next := m.Update(reply)
		runCmdUpdate(t, m, next)
	} else {
		t.Fatalf("first seek returned %T, want seekReply", msg)
	}
	if session.count != 2 {
		t.Fatalf("seek count after first command settled = %d, want first then latest intent", session.count)
	}
}
