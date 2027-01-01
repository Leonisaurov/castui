package roku

import (
	"context"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
)

func ownedStatusRefreshFixture(t *testing.T) (*Session, *fakeECP) {
	t.Helper()
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 90*time.Second, 100*time.Second))
	s := bareSession(t, fakeClient(t, f))
	s.mu.Lock()
	s.ownLoaded = true
	s.ownPlugin = MediaAssistantAppID
	s.ownDuration = 100 * time.Second
	s.hasOwnDuration = true
	s.loadGeneration = 95
	s.loadEpoch = 7
	s.duration = 100 * time.Second
	s.active = true
	s.observedPlay = true
	s.lastAt = time.Now()
	s.state = cast.State{
		PlayerState: "PAUSED", Position: 90 * time.Second, Duration: 100 * time.Second,
		LoadGeneration: 95, SeekRecoveryUncertain: true, UpdatedAt: s.lastAt,
	}
	s.mu.Unlock()
	return s, f
}

func TestExplicitStatusRefreshReadsAndAppliesFreshOwnedReceiverSample(t *testing.T) {
	s, f := ownedStatusRefreshFixture(t)
	f.setMedia(fixtureMediaPlayer("pause", false, 92*time.Second, 100*time.Second))
	before := s.Snapshot(time.Now())
	st, err := s.RefreshStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Position != 92*time.Second || st.PositionUnknown || st.PlayerState != "PAUSED" ||
		st.LoadGeneration != 95 || st.SeekRecoveryUncertain || !st.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("fresh receiver sample was not applied with the same owned generation: before=%+v after=%+v", before, st)
	}
}

func TestExplicitStatusRefreshUnknownPositionDoesNotResolveSeekUncertainty(t *testing.T) {
	s, f := ownedStatusRefreshFixture(t)
	f.setMedia(`<player state="pause" error="false"><plugin id="782875" name="Media Assistant"/><duration>100000 ms</duration></player>`)
	st, err := s.RefreshStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.PositionUnknown || !st.SeekRecoveryUncertain || st.LoadGeneration != 95 {
		t.Fatalf("unknown position was treated as seek confirmation: %+v", st)
	}
}

func TestRokuPollRetainsSeekRecoveryUncertaintyUntilExplicitRefresh(t *testing.T) {
	s, f := ownedStatusRefreshFixture(t)
	f.setMedia(fixtureMediaPlayer("pause", false, 90*time.Second, 100*time.Second))
	s.pollOnce()
	st := s.Snapshot(time.Now())
	if !st.SeekRecoveryUncertain || st.Position != 90*time.Second || st.LoadGeneration != 95 {
		t.Fatalf("background poll silently erased seek uncertainty: %+v", st)
	}
}

func TestRokuUnknownPollDoesNotEraseSeekRecoveryUncertainty(t *testing.T) {
	s, f := ownedStatusRefreshFixture(t)
	f.setMedia(`<player state="mystery" error="false"><plugin id="782875" name="Media Assistant"/><duration>100000 ms</duration></player>`)
	s.pollOnce()
	st := s.Snapshot(time.Now())
	if !st.PositionUnknown || !st.SeekRecoveryUncertain || st.LoadGeneration != 95 {
		t.Fatalf("unknown poll was treated as confirmation: %+v", st)
	}
}

func TestExplicitStatusRefreshCannotOverwriteStopOrReplacement(t *testing.T) {
	for _, test := range []struct {
		name string
		move func(*testing.T, *Session)
	}{
		{name: "stop", move: func(t *testing.T, s *Session) {
			t.Helper()
			if err := s.Stop(context.Background()); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "replacement", move: func(t *testing.T, s *Session) {
			t.Helper()
			if err := s.Load(context.Background(), cast.Media{
				URL: "http://fixture.invalid/replacement.mp4", MIME: "video/mp4", Title: "replacement", LoadGeneration: 96,
			}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, f := ownedStatusRefreshFixture(t)
			f.blockNextMediaRead()
			result := make(chan error, 1)
			go func() {
				_, err := s.RefreshStatus(context.Background())
				result <- err
			}()
			<-f.mediaReadStarted
			test.move(t, s)
			want := s.Snapshot(time.Now())
			close(f.releaseMediaRead)
			if err := <-result; err == nil {
				t.Fatal("late status response was accepted after the session changed")
			}
			got := s.Snapshot(time.Now())
			if got.LoadGeneration != want.LoadGeneration || got.PlayerState != want.PlayerState || got.Position != want.Position {
				t.Fatalf("late status response overwrote newer session state: want=%+v got=%+v", want, got)
			}
		})
	}
}

func TestExplicitStatusRefreshFailureLeavesUncertaintyAndPlaybackUntouched(t *testing.T) {
	s, f := ownedStatusRefreshFixture(t)
	f.setMediaErr(true)
	before := s.Snapshot(time.Now())
	f.mu.Lock()
	postsBefore := len(f.posts)
	f.mu.Unlock()
	if _, err := s.RefreshStatus(context.Background()); err == nil {
		t.Fatal("expected ECP status failure")
	}
	after := s.Snapshot(time.Now())
	if !after.SeekRecoveryUncertain || after.Position != before.Position || after.LoadGeneration != before.LoadGeneration {
		t.Fatalf("failed refresh changed confirmed state or uncertainty: before=%+v after=%+v", before, after)
	}
	f.mu.Lock()
	postsAfter := len(f.posts)
	f.mu.Unlock()
	if postsAfter != postsBefore {
		t.Fatalf("read-only refresh sent ECP playback commands: before=%d after=%d", postsBefore, postsAfter)
	}
}

func TestExplicitStatusRefreshHonorsCallerCancellation(t *testing.T) {
	s, f := ownedStatusRefreshFixture(t)
	f.blockNextMediaRead()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := s.RefreshStatus(ctx)
		result <- err
	}()
	select {
	case <-f.mediaReadStarted:
	case <-time.After(2 * time.Second):
		cancel()
		close(f.releaseMediaRead)
		t.Fatal("explicit status query did not reach the loopback receiver")
	}
	cancel()
	var err error
	select {
	case err = <-result:
	case <-time.After(2 * time.Second):
		close(f.releaseMediaRead)
		t.Fatal("explicit status refresh did not return after caller cancellation")
	}
	close(f.releaseMediaRead)
	if err == nil {
		t.Fatal("explicit status refresh ignored caller cancellation")
	}
	st := s.Snapshot(time.Now())
	if !st.SeekRecoveryUncertain || st.Position != 90*time.Second || st.LoadGeneration != 95 {
		t.Fatalf("cancelled refresh changed receiver state: %+v", st)
	}
}

func TestExplicitStatusRefreshSupersedesOlderBlockedPoll(t *testing.T) {
	s, f := ownedStatusRefreshFixture(t)
	f.setMedia(fixtureMediaPlayer("pause", false, 90*time.Second, 100*time.Second))
	f.blockNextMediaRead()
	pollDone := make(chan struct{})
	go func() {
		s.pollOnce()
		close(pollDone)
	}()
	select {
	case <-f.mediaReadStarted:
	case <-time.After(2 * time.Second):
		close(f.releaseMediaRead)
		t.Fatal("older poll did not reach the loopback receiver")
	}
	f.setMedia(fixtureMediaPlayer("pause", false, 92*time.Second, 100*time.Second))
	st, err := s.RefreshStatus(context.Background())
	if err != nil {
		close(f.releaseMediaRead)
		t.Fatal(err)
	}
	if st.Position != 92*time.Second || st.SeekRecoveryUncertain {
		close(f.releaseMediaRead)
		t.Fatalf("explicit refresh did not apply the newer observation: %+v", st)
	}
	close(f.releaseMediaRead)
	<-pollDone
	if got := s.Snapshot(time.Now()); got.Position != 92*time.Second || got.SeekRecoveryUncertain {
		t.Fatalf("older poll overwrote the explicit fresh observation: %+v", got)
	}
}
