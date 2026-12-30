package cast

import (
	"encoding/json"
	"testing"
	"time"
)

func newBareSession() *Session {
	return &Session{events: make(chan Event, 8)}
}

func push(t *testing.T, s *Session, payload string) {
	t.Helper()
	s.onMediaMessage("", json.RawMessage(payload))
}

func TestSparseMediaStatusKeepsDurationAndPosition(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":1,"playerState":"PLAYING","currentTime":10,"media":{"duration":66.4}}]}`)
	// A rebuffer push that omits the media object and reports 0 must not wipe
	// the known duration nor jump the position back to the start.
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":1,"playerState":"BUFFERING","currentTime":0}]}`)

	st := s.Snapshot(time.Now())
	if st.Duration < 66*time.Second || st.Duration > 67*time.Second {
		t.Fatalf("Duration = %v, want ~66.4s", st.Duration)
	}
	if st.Position < 10*time.Second {
		t.Fatalf("Position = %v, want >= 10s", st.Position)
	}
	if st.PlayerState != "BUFFERING" {
		t.Fatalf("PlayerState = %q", st.PlayerState)
	}
}

func TestSnapshotExtrapolatesWhilePlaying(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":1,"playerState":"PLAYING","currentTime":5,"media":{"duration":60}}]}`)
	now := time.Now()
	base := s.Snapshot(now)
	later := s.Snapshot(now.Add(3 * time.Second))
	if d := later.Position - base.Position; d < 2*time.Second || d > 4*time.Second {
		t.Fatalf("extrapolated by %v, want ~3s", d)
	}
	// Clamped at duration.
	far := s.Snapshot(now.Add(10 * time.Minute))
	if far.Position != 60*time.Second {
		t.Fatalf("Position = %v, want clamp at 60s", far.Position)
	}
}

func TestMediaEventsFinishedAndFailed(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":2,"playerState":"IDLE","idleReason":"FINISHED"}]}`)
	if ev := <-s.events; ev.Type != EventStatus {
		t.Fatalf("first event = %v, want status", ev.Type)
	}
	ev := <-s.events
	if ev.Type != EventFinished || ev.State.IdleReason != "FINISHED" || ev.State.MediaSessionID != 2 {
		t.Fatalf("second event = %+v, want finished", ev)
	}

	push(t, s, `{"type":"ERROR","detailedErrorCode":101}`)
	ev = <-s.events
	if ev.Type != EventFailed || ev.State.ErrorCode != 101 {
		t.Fatalf("error event = %+v, want failed with code 101", ev)
	}
}

func TestEmitDropsStatusWhenFullButKeepsTerminal(t *testing.T) {
	s := &Session{events: make(chan Event, 1)}
	s.events <- Event{Type: EventStatus}
	s.emit(Event{Type: EventStatus}) // dropped: buffer full, coalescible
	if ev := <-s.events; ev.Type != EventStatus {
		t.Fatalf("unexpected %v", ev.Type)
	}

	s.events <- Event{Type: EventStatus}
	s.emit(Event{Type: EventFinished}) // evicts the status
	if ev := <-s.events; ev.Type != EventFinished {
		t.Fatalf("terminal event was not kept: %v", ev.Type)
	}
}
