package cast

import (
	"testing"
	"time"
)

func TestAuditExternalContentWithReusedSessionIDIsNotOwnedFinish(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":7,"playerState":"PLAYING","media":{"contentId":"http://fixture.invalid/owned.mp4","metadata":{"title":"Owned"}}}]}`)
	s.ownedContentID = "http://fixture.invalid/owned.mp4"
	s.ownedMediaSessionID = 7
	s.ownedLoadGeneration = 23
	if st := s.Snapshot(time.Now()); st.LoadGeneration != 23 {
		t.Fatalf("owned content generation=%d", st.LoadGeneration)
	}
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":7,"playerState":"BUFFERING"}]}`)
	if st := s.Snapshot(time.Now()); st.LoadGeneration != 23 || st.MediaTitle != "Owned" {
		t.Fatalf("sparse status for owned content lost coherent identity: %+v", st)
	}

	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":7,"playerState":"IDLE","idleReason":"FINISHED","media":{"contentId":"http://fixture.invalid/other.mp4","metadata":{"title":"External"}}}]}`)
	st := s.Snapshot(time.Now())
	t.Logf("OwnsPlayback=%v, external FINISHED generation=%d", s.OwnsPlayback(), st.LoadGeneration)
	if s.OwnsPlayback() || st.LoadGeneration != 0 || st.MediaTitle != "External" {
		t.Fatalf("replacement inherited owned state: %+v", st)
	}

	// A sparse status may keep metadata from the replacement, but must not
	// revive the old owned content merely because the receiver reused ID 7.
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":7,"playerState":"IDLE","idleReason":"FINISHED"}]}`)
	st = s.Snapshot(time.Now())
	if st.LoadGeneration != 0 || st.MediaTitle != "External" {
		t.Fatalf("sparse replacement status revived stale owner metadata: %+v", st)
	}
}
