package roku

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

type independentSeekCancelTransport struct {
	first     atomic.Bool
	reads     atomic.Int32
	cancelled chan struct{}
	release   chan struct{}
}

func (rt *independentSeekCancelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/query/media-player" {
		rt.reads.Add(1)
		if rt.first.CompareAndSwap(false, true) {
			// Execute real loopback HTTP and deliberately delay the canceled
			// operation's return, modeling an unscheduled old goroutine.
			resp, err := http.DefaultTransport.RoundTrip(req)
			close(rt.cancelled)
			<-rt.release
			return resp, err
		}
	}
	return http.DefaultTransport.RoundTrip(req)
}
func TestIndependentCancelledSeekRefreshDoesNotFreezePoller(t *testing.T) {
	s, f := ownedStatusRefreshFixture(t)
	f.blockNextMediaRead()
	rt := &independentSeekCancelTransport{cancelled: make(chan struct{}), release: make(chan struct{})}
	s.client.HTTP.Transport = rt
	done := make(chan error, 1)
	released := false
	defer func() {
		if !released {
			close(rt.release)
		}
		close(f.releaseMediaRead)
	}()
	go func() { done <- s.Seek(context.Background(), 50*time.Second) }()
	select {
	case <-f.mediaReadStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("seek did not reach real loopback")
	}
	if err := s.Pause(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-rt.cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled transport did not return")
	}
	f.setMedia(fixtureMediaPlayer("pause", false, 92*time.Second, 100*time.Second))
	st, err := s.RefreshStatus(context.Background())
	if err != nil || st.Position != 92*time.Second {
		t.Fatalf("explicit refresh: %+v %v", st, err)
	}
	close(rt.release)
	released = true
	select {
	case err = <-done:
		if err == nil {
			t.Fatal("seek unexpectedly succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("seek hung")
	}
	f.setMedia(fixtureMediaPlayer("play", false, 93*time.Second, 100*time.Second))
	before := rt.reads.Load()
	s.pollOnce()
	after := rt.reads.Load()
	got := s.Snapshot(time.Now())
	t.Logf("cancelled_seek=true refresh=92s real_receiver=93s poll_queries_before=%d after=%d observed=%s player_state=%s keys=%v", before, after, got.Position, got.PlayerState, f.postList())
	if after != before+1 || got.Position < 93*time.Second || got.Position > 93*time.Second+250*time.Millisecond || got.PlayerState != "PLAYING" {
		t.Fatal("cancelled seek left the poller frozen after successful refresh")
	}
}
