package roku

import (
	"context"
	"github.com/leonisauro/castui/internal/cast"
	"testing"
	"time"
)

func TestAuditRokuEarlyCloseIsAmbiguousNotFinished(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/m.mp4", MIME: "video/mp4", Title: "m", LoadGeneration: 73}); err != nil {
		t.Fatal(err)
	}
	f.setActive("782875", "Media Assistant")
	for i := 0; i < 3; i++ {
		f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
		s.pollOnce()
	}
	drainEvents(s)
	f.setMedia(fixtureMediaPlayer("close", false, 11*time.Second, 100*time.Second))
	s.pollOnce()
	evs := drainEvents(s)
	t.Logf("close at 11/100s, FINISHED events=%d", countType(evs, cast.EventFinished))
	if countType(evs, cast.EventFinished) != 0 {
		t.Fatal("early receiver close is ambiguous; cannot advance owned queue")
	}
}
