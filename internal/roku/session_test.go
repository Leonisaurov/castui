package roku

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
)

func bareSession(t *testing.T, c *Client) *Session {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		client: c,
		events: make(chan cast.Event, 64),
		done:   make(chan struct{}),
		ctx:    ctx,
		cancel: cancel,
		state:  cast.State{PlayerState: "IDLE"},
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func drainEvents(s *Session) []cast.Event {
	var out []cast.Event
	for {
		select {
		case ev := <-s.events:
			out = append(out, ev)
		default:
			return out
		}
	}
}

func countType(evs []cast.Event, typ cast.EventType) int {
	n := 0
	for _, ev := range evs {
		if ev.Type == typ {
			n++
		}
	}
	return n
}

func postQuery(t *testing.T, raw string) (string, url.Values) {
	t.Helper()
	u, err := url.Parse("http://x" + raw)
	if err != nil {
		t.Fatalf("post %q: %v", raw, err)
	}
	return u.Path, u.Query()
}

func postsAfter(f *fakeECP, n int) []string {
	all := f.postList()
	if n > len(all) {
		n = len(all)
	}
	return all[n:]
}

func countKey(t *testing.T, posts []string, keyName string) int {
	t.Helper()
	n := 0
	for _, p := range posts {
		path, _ := postQuery(t, p)
		if path == "/keypress/"+keyName {
			n++
		}
	}
	return n
}

func TestLoadMediaAssistantLaunch(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))

	mediaURL := "http://192.0.2.55:4000/media.mp4?t=1&x=2"
	err := s.Load(context.Background(), cast.Media{URL: mediaURL, MIME: "video/mp4", Title: "Mi & vídeo.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	if len(posts) != 1 {
		t.Fatalf("posts = %v", posts)
	}
	path, q := postQuery(t, posts[0])
	if path != "/launch/782875" {
		t.Fatalf("path = %q", path)
	}
	if got := q.Get("u"); got != mediaURL {
		t.Fatalf("u = %q, want the URL intact", got)
	}
	if q.Get("t") != "v" || q.Get("videoFormat") != "mp4" || q.Get("videoName") != "Mi & vídeo.mp4" {
		t.Fatalf("query = %v", q)
	}
	if st := s.Snapshot(time.Now()); st.PlayerState != "BUFFERING" {
		t.Fatalf("state = %q", st.PlayerState)
	}
}

func TestLoadWithoutChannelSendsNothing(t *testing.T) {
	f := newFakeECP()
	f.setApps(fixtureApps("12", "Netflix"))
	s := bareSession(t, fakeClient(t, f))

	err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m.mp4"})
	if err == nil || !strings.Contains(err.Error(), "782875") {
		t.Fatalf("err = %v", err)
	}
	if posts := f.postList(); len(posts) != 0 {
		t.Fatalf("sent %v without a player", posts)
	}
	if hint := s.Hint(); !strings.Contains(hint, "782875") {
		t.Fatalf("hint = %q", hint)
	}
}

func TestLoadLegacyPlayOnRoku(t *testing.T) {
	f := newFakeECP()
	f.setApps(fixtureApps("12", "Netflix"))
	s := bareSession(t, fakeClient(t, f))
	s.hasPlayOnRoku = true

	err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	if len(posts) != 1 {
		t.Fatalf("posts = %v", posts)
	}
	path, q := postQuery(t, posts[0])
	if path != "/input/15985" {
		t.Fatalf("path = %q", path)
	}
	if q.Get("t") != "v" || q.Get("u") != "http://x/m.mp4" || q.Get("videoName") != "m.mp4" || q.Get("videoFormat") != "mp4" {
		t.Fatalf("query = %v", q)
	}
}

func TestLoadUsesInputWhenMediaAssistantActive(t *testing.T) {
	f := newFakeECP()
	f.setActive("782875", "Media Assistant")
	s := bareSession(t, fakeClient(t, f))

	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m.mp4"}); err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	path, _ := postQuery(t, posts[len(posts)-1])
	if path != "/input/782875" {
		t.Fatalf("path = %q, want /input/782875", path)
	}
}

func TestLoadVideoFormatByExtension(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	cases := []struct {
		url  string
		mime string
		want string
	}{
		{"http://x/a.m3u8", "application/vnd.apple.mpegurl", "hls"},
		{"http://x/a.mkv", "video/x-matroska", "mkv"},
		{"http://x/a.webm", "video/webm", "webm"},
		{"http://x/a", "video/mp4", "mp4"},
	}
	for _, tc := range cases {
		if err := s.Load(context.Background(), cast.Media{URL: tc.url, MIME: tc.mime, Title: "t"}); err != nil {
			t.Fatalf("%s: %v", tc.url, err)
		}
		posts := f.postList()
		_, q := postQuery(t, posts[len(posts)-1])
		if got := q.Get("videoFormat"); got != tc.want {
			t.Errorf("%s: videoFormat = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestPlayPauseStopAndClose(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Play(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	if countKey(t, posts, "Play") != 1 || countKey(t, posts, "Pause") != 1 || countKey(t, posts, "Home") != 1 {
		t.Fatalf("posts = %v", posts)
	}

	before := len(posts)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if after := f.postList(); len(after) != before {
		t.Fatalf("Close sent commands: %v", after[before:])
	}
}

func TestStopWhenInactiveSendsNothing(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if posts := f.postList(); len(posts) != 0 {
		t.Fatalf("posts = %v", posts)
	}
}

func TestSeekForwardResumes(t *testing.T) {
	f := newFakeECP()
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state = cast.State{PlayerState: "PLAYING", Duration: 100 * time.Second}
	s.duration = 100 * time.Second
	s.lastAt = time.Now()
	s.mu.Unlock()

	before := len(f.postList())
	if err := s.Seek(ctx, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	posts := postsAfter(f, before)
	if got := countKey(t, posts, "Fwd"); got != 2 {
		t.Fatalf("Fwd presses = %d, want 2 from the fresh 10s receiver observation (%v)", got, posts)
	}
	if got := countKey(t, posts, "Play"); got != 1 {
		t.Fatalf("Play presses = %d, want 1 (%v)", got, posts)
	}
	if got := countKey(t, posts, "Left") + countKey(t, posts, "Right"); got != 0 {
		t.Fatalf("used Left/Right trickplay: %v", posts)
	}
}

func TestSeparateSeekGesturesDoNotRemainHeld(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 144}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.active = true
	s.ownGrace = 0
	s.ownDuration = 100 * time.Second
	s.hasOwnDuration = true
	s.duration = 100 * time.Second
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 144}
	s.lastAt = time.Now()
	s.mu.Unlock()

	for _, tc := range []struct {
		target time.Duration
		fwd    int
		rev    int
	}{{30 * time.Second, 2, 0}, {60 * time.Second, 3, 0}, {40 * time.Second, 0, 2}} {
		before := len(f.postList())
		if err := s.Seek(context.Background(), tc.target); err != nil {
			t.Fatalf("separate seek to %s failed: %v", tc.target, err)
		}
		posts := postsAfter(f, before)
		if got := countKey(t, posts, "Fwd"); got != tc.fwd {
			t.Fatalf("seek to %s sent Fwd=%d, want %d: %v", tc.target, got, tc.fwd, posts)
		}
		if got := countKey(t, posts, "Rev"); got != tc.rev {
			t.Fatalf("seek to %s sent Rev=%d, want %d: %v", tc.target, got, tc.rev, posts)
		}
		if got := countKey(t, posts, "Play"); got != 1 {
			t.Fatalf("seek to %s sent Play=%d, want one completion recovery: %v", tc.target, got, posts)
		}
		st := s.Snapshot(time.Now())
		if st.PositionUnknown || st.ObservedPosition != tc.target || st.PlayerState != "PLAYING" {
			t.Fatalf("seek to %s did not reconcile receiver observation: %+v", tc.target, st)
		}
		count := len(f.postList())
		time.Sleep(150 * time.Millisecond)
		if got := len(f.postList()); got != count {
			t.Fatalf("released gesture kept sending ECP commands after completion: before=%d after=%d", count, got)
		}
	}
}

func TestSeekDeadlineCancelsLastFwdWithoutLatePlay(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.delayPost("Fwd", 150*time.Millisecond)
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 71}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.active = true
	s.ownGrace = 0
	s.ownDuration = 100 * time.Second
	s.hasOwnDuration = true
	s.duration = 100 * time.Second
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 71}
	s.lastAt = time.Now()
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	err := s.Seek(ctx, 40*time.Second)
	if err == nil || !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("seek error = %v, want canceled/delayed Fwd deadline", err)
	}
	posts := f.postList()
	if got := countKey(t, posts, "Fwd"); got != 1 {
		t.Fatalf("timed-out gesture sent %d Fwd requests, want exactly one: %v", got, posts)
	}
	if got := countKey(t, posts, "Play"); got != 0 {
		t.Fatalf("deadline sent late Play request(s): %v", posts)
	}
	if s.seeking {
		t.Fatal("timed-out seek left the session in seeking state")
	}
	st, statusErr := s.Status(context.Background())
	if statusErr != nil || st.PlayerState != "UNKNOWN" || !st.PositionUnknown || !st.Stale {
		t.Fatalf("deadline did not freeze unconfirmed progress as unknown: state=%+v err=%v", st, statusErr)
	}
}

func TestFailedSeekRecoveryPreservesObservedPositionAsUncertain(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.delayPost("Fwd", 150*time.Millisecond)
	f.failPost("Fwd", 1)
	f.failPost("Play", 1)
	f.failPost("Play", 1)
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 73}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.active = true
	s.ownGrace = 0
	s.ownDuration = 100 * time.Second
	s.hasOwnDuration = true
	s.duration = 100 * time.Second
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 73}
	s.lastAt = time.Now()
	s.mu.Unlock()

	if err := s.Seek(context.Background(), 40*time.Second); err == nil {
		t.Fatal("failed Fwd unexpectedly succeeded")
	}
	st, err := s.Status(context.Background())
	if err != nil || st.PlayerState != "PAUSED" || st.PositionUnknown || st.Position != 20*time.Second || !st.SeekRecoveryUncertain || st.LoadGeneration != 73 {
		t.Fatalf("failed recovery did not preserve the fresh receiver sample as uncertain: state=%+v err=%v", st, err)
	}
}

func TestStopDuringSeekPreventsMoreFwdAndDoesNotResume(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.delayPost("Fwd", 100*time.Millisecond)
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 72}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.active = true
	s.ownGrace = 0
	s.ownDuration = 100 * time.Second
	s.hasOwnDuration = true
	s.duration = 100 * time.Second
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 72}
	s.lastAt = time.Now()
	s.mu.Unlock()

	seekDone := make(chan error, 1)
	go func() { seekDone <- s.Seek(context.Background(), 50*time.Second) }()
	deadline := time.Now().Add(time.Second)
	for countKey(t, f.postList(), "Fwd") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := countKey(t, f.postList(), "Fwd"); got != 1 {
		t.Fatalf("seek did not start with one Fwd: %v", f.postList())
	}
	if err := s.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-seekDone; err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("seek result after Stop = %v, want canceled in-flight request", err)
	}
	posts := f.postList()
	if got := countKey(t, posts, "Fwd"); got != 1 {
		t.Fatalf("Stop did not bound subsequent Fwd requests: %v", posts)
	}
	if got := countKey(t, posts, "Play"); got != 0 {
		t.Fatalf("seek recovery resumed after Stop: %v", posts)
	}
	if got := countKey(t, posts, "Home"); got != 1 {
		t.Fatalf("Stop command count = %d, want one: %v", got, posts)
	}
}

func TestLastFwdCannotResumeAfterStopOrReplacement(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop bool
	}{
		{name: "stop"},
		{name: "plugin replacement"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeECP()
			f.setActive(MediaAssistantAppID, "Media Assistant")
			f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
			f.delayPost("Fwd", 200*time.Millisecond)
			f.simulatePlaybackKeys()
			s := bareSession(t, fakeClient(t, f))
			if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 90}); err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			s.active = true
			s.ownGrace = 0
			s.ownDuration = 100 * time.Second
			s.hasOwnDuration = true
			s.duration = 100 * time.Second
			s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 90}
			s.lastAt = time.Now()
			s.mu.Unlock()

			seekDone := make(chan error, 1)
			go func() { seekDone <- s.Seek(context.Background(), 20*time.Second) }()
			deadline := time.Now().Add(time.Second)
			for countKey(t, f.postList(), "Fwd") == 0 && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if countKey(t, f.postList(), "Fwd") != 1 {
				t.Fatalf("single final Fwd did not start: %v", f.postList())
			}

			if tc.stop {
				if err := s.Stop(context.Background()); err != nil {
					t.Fatal(err)
				}
			} else {
				f.setMedia(fixtureMediaPlayerPlugin("play", false, "837", 20*time.Second, 100*time.Second))
				s.pollOnce()
			}
			select {
			case <-seekDone:
			case <-time.After(time.Second):
				t.Fatal("cancelled last Fwd did not return")
			}
			if got := countKey(t, f.postList(), "Play"); got != 0 {
				t.Fatalf("late Play requests=%d after %s: %v", got, tc.name, f.postList())
			}
			if tc.stop && countKey(t, f.postList(), "Home") != 1 {
				t.Fatalf("Stop Home request missing: %v", f.postList())
			}
		})
	}
}

func TestRemotePauseCancelsLastFwdWithoutResume(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.delayPost("Fwd", 200*time.Millisecond)
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 93}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.active = true
	s.ownGrace = 0
	s.ownDuration = 100 * time.Second
	s.hasOwnDuration = true
	s.duration = 100 * time.Second
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 93}
	s.lastAt = time.Now()
	s.mu.Unlock()
	seekDone := make(chan error, 1)
	go func() { seekDone <- s.Seek(context.Background(), 20*time.Second) }()
	deadline := time.Now().Add(time.Second)
	for countKey(t, f.postList(), "Fwd") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := s.Pause(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-seekDone; err == nil {
		t.Fatal("remote pause did not cancel the in-flight seek")
	}
	posts := f.postList()
	if countKey(t, posts, "Play") != 0 || countKey(t, posts, "Pause") != 1 {
		t.Fatalf("remote Pause was overridden by seek recovery: %v", posts)
	}
}

func TestConfirmedPlayingModeDoesNotSendRedundantPlay(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.simulateFwdWhilePlaying()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 96}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.ownGrace = 0
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second}
	s.duration = 100 * time.Second
	s.lastAt = time.Now()
	s.mu.Unlock()
	if err := s.Seek(context.Background(), 20*time.Second); err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	if countKey(t, posts, "Fwd") != 1 || countKey(t, posts, "Play") != 0 {
		t.Fatalf("confirmed PLAYING receiver received redundant mode correction: %v", posts)
	}
}

func TestLongSeekUsesBoundedBatchesAndFreshReobservation(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 1000*time.Second))
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 97}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.ownGrace = 0
	s.ownDuration = 1000 * time.Second
	s.hasOwnDuration = true
	s.duration = 1000 * time.Second
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 1000 * time.Second}
	s.lastAt = time.Now()
	s.mu.Unlock()
	started := time.Now()
	if err := s.Seek(context.Background(), 100*time.Second); err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	if got := countKey(t, posts, "Fwd"); got != 9 {
		t.Fatalf("long seek sent %d Fwd, want 9 receiver-paced keys: %v", got, posts)
	}
	if elapsed := time.Since(started); elapsed < 250*time.Millisecond {
		t.Fatalf("seek skipped the post-input settle/re-observation intervals: elapsed=%s", elapsed)
	}
	if st := s.Snapshot(time.Now()); st.ObservedPosition != 100*time.Second || st.PositionUnknown {
		t.Fatalf("long seek did not finish at confirmed receiver position: %+v", st)
	}
}

func TestLongSeekStopsWhenReceiverPositionBecomesUnknown(t *testing.T) {
	f := newFakeECP()
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 1000*time.Second))
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 99}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.ownGrace = 0
	s.ownDuration = 1000 * time.Second
	s.hasOwnDuration = true
	s.duration = 1000 * time.Second
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 1000 * time.Second}
	s.lastAt = time.Now()
	s.mu.Unlock()
	f.enqueueMedia(fixtureMediaPlayer("play", false, 10*time.Second, 1000*time.Second),
		fixtureMediaPlayerPlugin("pause", false, MediaAssistantAppID, -1, 1000*time.Second))
	if err := s.Seek(context.Background(), 200*time.Second); err == nil || !strings.Contains(err.Error(), "no se pudo reobservar") {
		t.Fatalf("unknown receiver sample did not stop long seek: %v", err)
	}
	if got := countKey(t, f.postList(), "Fwd"); got != 3 {
		t.Fatalf("unknown sample was followed by more Fwd requests: %d (%v)", got, f.postList())
	}
}

func TestAuditLongSeekRejectsSamePluginDifferentKnownDuration(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 110}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(100 * time.Second)
	s.mu.Lock()
	s.active = true
	s.ownGrace = 0
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 110}
	s.lastAt = time.Now()
	s.mu.Unlock()

	// The receiver changes content after its previous poll but keeps the same
	// Media Assistant plugin. The first fresh query is the only chance to stop
	// before a batch; the plugin identity alone is insufficient.
	f.setMedia(fixtureMediaPlayerPlugin("play", false, MediaAssistantAppID, 10*time.Second, 300*time.Second))
	err := s.Seek(context.Background(), 70*time.Second)
	posts := f.postList()
	t.Logf("same plugin reports 300s vs owned 100s: err=%v owns=%v posts=%v", err, s.OwnsPlayback(), posts)
	if err == nil || s.OwnsPlayback() || countKey(t, posts, "Fwd") != 0 || countKey(t, posts, "Play") != 0 {
		t.Fatal("same-plugin different-duration media was treated as the owned seek target")
	}
}

func TestLongSeekDropsOwnershipWhenDurationChangesBetweenBatches(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 111}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(100 * time.Second)
	s.mu.Lock()
	s.active, s.ownGrace = true, 0
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 111}
	s.lastAt = time.Now()
	s.mu.Unlock()
	// The first query confirms the owned item. Before the next batch's query,
	// the same app now reports another item's incompatible known duration.
	f.enqueueMedia(fixtureMediaPlayerPlugin("play", false, MediaAssistantAppID, 10*time.Second, 100*time.Second),
		fixtureMediaPlayerPlugin("play", false, MediaAssistantAppID, 40*time.Second, 300*time.Second))
	err := s.Seek(context.Background(), 70*time.Second)
	posts := f.postList()
	t.Logf("duration changes between batches: err=%v owns=%v posts=%v", err, s.OwnsPlayback(), posts)
	if err == nil || s.OwnsPlayback() || countKey(t, posts, "Fwd") != 3 || countKey(t, posts, "Play") != 0 {
		t.Fatal("seek continued or resumed after ownership contradicted between batches")
	}
}

func TestLongSeekDoesNotPromoteUnknownDurationToOwnership(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 112}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(100 * time.Second)
	s.mu.Lock()
	s.active, s.ownGrace = true, 0
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 112}
	s.lastAt = time.Now()
	s.mu.Unlock()
	f.setMedia(fixtureMediaPlayerPlugin("play", false, MediaAssistantAppID, 10*time.Second, 0))
	err := s.Seek(context.Background(), 20*time.Second)
	posts := f.postList()
	t.Logf("unknown duration: err=%v owns=%v posts=%v", err, s.OwnsPlayback(), posts)
	if err == nil || !s.OwnsPlayback() || countKey(t, posts, "Fwd") != 0 || countKey(t, posts, "Play") != 0 {
		t.Fatal("unknown duration was used to renew seek ownership or send receiver keys")
	}
}

func TestLongSeekAllowsKnownDurationWithinTolerance(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 102*time.Second))
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 113}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(100 * time.Second)
	s.mu.Lock()
	s.active, s.ownGrace = true, 0
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 113}
	s.lastAt = time.Now()
	s.mu.Unlock()
	if err := s.Seek(context.Background(), 20*time.Second); err != nil {
		t.Fatalf("duration delta at the documented 2s tolerance was rejected: %v", err)
	}
	if !s.OwnsPlayback() || countKey(t, f.postList(), "Fwd") != 1 {
		t.Fatalf("tolerated duration did not preserve the owned seek: owns=%v posts=%v", s.OwnsPlayback(), f.postList())
	}
}

func TestLongSeekRejectsPastFiniteKeyBudget(t *testing.T) {
	f := newFakeECP()
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 3000*time.Second))
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 100}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 3000 * time.Second}
	s.duration = 3000 * time.Second
	s.lastAt = time.Now()
	s.mu.Unlock()
	if err := s.Seek(context.Background(), 2000*time.Second); err == nil || !strings.Contains(err.Error(), "presupuesto seguro") {
		t.Fatalf("seek exceeded the finite key budget without rejection: %v", err)
	}
	if got := countKey(t, f.postList(), "Fwd"); got != 0 {
		t.Fatalf("over-budget target sent receiver keys: %v", f.postList())
	}
}

func TestCloseCancelsLastFwdWithoutLatePlay(t *testing.T) {
	f := newFakeECP()
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.delayPost("Fwd", 200*time.Millisecond)
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 98}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second}
	s.duration = 100 * time.Second
	s.lastAt = time.Now()
	s.mu.Unlock()
	seekDone := make(chan error, 1)
	go func() { seekDone <- s.Seek(context.Background(), 20*time.Second) }()
	deadline := time.Now().Add(time.Second)
	for countKey(t, f.postList(), "Fwd") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-seekDone; err == nil {
		t.Fatal("Close did not cancel seek")
	}
	if countKey(t, f.postList(), "Play") != 0 {
		t.Fatalf("late Play followed Close: %v", f.postList())
	}
}

func TestReplacementLoadDuringLastFwdCannotResume(t *testing.T) {
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	f.delayPost("Fwd", 200*time.Millisecond)
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	load := func(url string, generation uint64) error {
		return s.Load(context.Background(), cast.Media{URL: url, MIME: "video/mp4", Title: url, LoadGeneration: generation})
	}
	if err := load("http://fixture.invalid/a.mp4", 94); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.active = true
	s.ownGrace = 0
	s.ownDuration = 100 * time.Second
	s.hasOwnDuration = true
	s.duration = 100 * time.Second
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second, LoadGeneration: 94}
	s.lastAt = time.Now()
	s.mu.Unlock()
	seekDone := make(chan error, 1)
	go func() { seekDone <- s.Seek(context.Background(), 20*time.Second) }()
	deadline := time.Now().Add(time.Second)
	for countKey(t, f.postList(), "Fwd") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := load("http://fixture.invalid/b.mp4", 95); err != nil {
		t.Fatal(err)
	}
	if err := <-seekDone; err == nil {
		t.Fatal("replacement Load did not cancel the in-flight seek")
	}
	if got := countKey(t, f.postList(), "Play"); got != 0 {
		t.Fatalf("late Play requests=%d after replacement: %v", got, f.postList())
	}
	if st := s.Snapshot(time.Now()); st.LoadGeneration != 95 || st.PlayerState != "BUFFERING" {
		t.Fatalf("replacement Load state overwritten: %+v", st)
	}
}

func TestRefreshStateFromOldLoadCannotOverwriteReplacement(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/a.mp4", MIME: "video/mp4", Title: "A", LoadGeneration: 91}); err != nil {
		t.Fatal(err)
	}
	f.setMedia(fixtureMediaPlayer("play", false, 30*time.Second, 100*time.Second))
	f.blockNextMediaRead()
	refreshDone := make(chan bool, 1)
	go func() { refreshDone <- s.refreshState(context.Background()) }()
	select {
	case <-f.mediaReadStarted:
	case <-time.After(time.Second):
		t.Fatal("refresh did not reach blocked media-player response")
	}
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/b.mp4", MIME: "video/mp4", Title: "B", LoadGeneration: 92}); err != nil {
		t.Fatal(err)
	}
	close(f.releaseMediaRead)
	if <-refreshDone {
		t.Fatal("stale refresh response was accepted after replacement Load")
	}
	if st := s.Snapshot(time.Now()); st.LoadGeneration != 92 || st.PlayerState != "BUFFERING" {
		t.Fatalf("stale refresh changed new load state: %+v", st)
	}
}

func TestRefreshStateFromBeforeStopCannotOverwriteStoppedSession(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/a.mp4", MIME: "video/mp4", Title: "A", LoadGeneration: 101}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second}
	s.duration = 100 * time.Second
	s.active = true
	s.lastAt = time.Now()
	s.mu.Unlock()
	f.setMedia(fixtureMediaPlayer("play", false, 30*time.Second, 100*time.Second))
	f.blockNextMediaRead()
	refreshDone := make(chan bool, 1)
	go func() { refreshDone <- s.refreshState(context.Background()) }()
	select {
	case <-f.mediaReadStarted:
	case <-time.After(time.Second):
		t.Fatal("refresh did not reach blocked media-player response")
	}
	if err := s.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(f.releaseMediaRead)
	if <-refreshDone {
		t.Fatal("stale refresh response was accepted after Stop")
	}
	s.mu.Lock()
	position := s.state.Position
	s.mu.Unlock()
	if position != 10*time.Second {
		t.Fatalf("stale refresh overwrote stopped state position: %s", position)
	}
}

func TestSeekBackwardPausedNoResume(t *testing.T) {
	f := newFakeECP()
	f.setMedia(fixtureMediaPlayer("pause", false, 30*time.Second, 100*time.Second))
	f.simulatePlaybackKeys()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state = cast.State{PlayerState: "PAUSED", Position: 30 * time.Second, Duration: 100 * time.Second}
	s.duration = 100 * time.Second
	s.lastAt = time.Now()
	s.mu.Unlock()

	before := len(f.postList())
	if err := s.Seek(ctx, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	posts := postsAfter(f, before)
	if got := countKey(t, posts, "Rev"); got != 2 {
		t.Fatalf("Rev presses = %d, want 2 (%v)", got, posts)
	}
	if got := countKey(t, posts, "Play"); got != 0 {
		t.Fatalf("Play sent from PAUSED: %v", posts)
	}
}

func TestSeekClampsToDuration(t *testing.T) {
	f := newFakeECP()
	f.setMedia(fixtureMediaPlayer("play", false, 0, 65*time.Second))
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state = cast.State{PlayerState: "PLAYING", Duration: 65 * time.Second}
	s.duration = 65 * time.Second
	s.lastAt = time.Now()
	s.mu.Unlock()

	before := len(f.postList())
	if err := s.Seek(ctx, 100*time.Second); err == nil || !strings.Contains(err.Error(), "incierta") {
		t.Fatalf("unmoving fake receiver should stop at first bounded batch: %v", err)
	}
	posts := postsAfter(f, before)
	if got := countKey(t, posts, "Fwd"); got != 3 {
		t.Fatalf("Fwd presses = %d, want one 3-key batch before no-progress stop (%v)", got, posts)
	}
	if st := s.Snapshot(time.Now()); st.Position >= time.Second {
		t.Fatalf("unconfirmed target reported: %v", st.Position)
	}
}

func TestSeekingPublishesFreshPositionAndCloseCancels(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	drainEvents(s)
	s.mu.Lock()
	s.active = true
	s.observedPlay = true
	s.seeking = true
	s.state = cast.State{PlayerState: "PLAYING"}
	s.lastAt = time.Now()
	s.mu.Unlock()

	f.setMedia(fixtureMediaPlayer("pause", false, 27*time.Second, 100*time.Second))
	s.pollOnce()
	evs := drainEvents(s)
	if len(evs) != 1 || evs[0].Type != cast.EventStatus || evs[0].State.Position != 27*time.Second {
		t.Fatalf("fresh position was hidden during seeking: %+v", evs)
	}
	f.setMedia(fixtureMediaPlayer("close", false, 5*time.Second, 100*time.Second))
	s.pollOnce()

	for _, ev := range drainEvents(s) {
		if ev.Type == cast.EventFinished {
			t.Fatal("FINISHED emitted during a seek")
		}
		if ev.Type == cast.EventStatus && ev.State.IdleReason == "CANCELLED" {
			return
		}
	}
	t.Fatal("close during seek did not emit a cancellation status")
}

func TestPluginReplacementDuringSeekDropsOwnershipAndCannotFinish(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Title: "owned", LoadGeneration: 74}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(100 * time.Second)
	drainEvents(s)
	s.mu.Lock()
	s.active = true
	s.observedPlay = true
	s.ownGrace = 0
	s.seeking = true
	s.mu.Unlock()
	f.setMedia(fixtureMediaPlayerPlugin("play", false, "837", 30*time.Second, 100*time.Second))
	s.pollOnce()
	if s.OwnsPlayback() || s.seeking {
		t.Fatalf("replacement receiver content kept seek ownership: owns=%v seeking=%v", s.OwnsPlayback(), s.seeking)
	}
	for _, ev := range drainEvents(s) {
		if ev.Type == cast.EventFinished || ev.Type == cast.EventStatus && ev.State.LoadGeneration == 74 {
			t.Fatalf("external replacement inherited owned generation during seek: %+v", ev)
		}
	}
}

func TestPollFinishedExactlyOnce(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	f.setActive("782875", "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	s.pollOnce()
	f.setMedia(fixtureMediaPlayer("pause", false, 20*time.Second, 100*time.Second))
	s.pollOnce()
	drainEvents(s)

	f.setMedia(fixtureMediaPlayer("close", false, 99*time.Second, 100*time.Second))
	s.pollOnce()
	evs := drainEvents(s)
	if got := countType(evs, cast.EventFinished); got != 1 {
		t.Fatalf("EventFinished count = %d, events = %+v", got, evs)
	}

	s.pollOnce() // close again: no second FINISHED
	if got := countType(drainEvents(s), cast.EventFinished); got != 0 {
		t.Fatalf("duplicate FINISHED: %d", got)
	}
}

func TestPollCloseWithAppGoneIsCancelled(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	s.pollOnce()
	s.pollOnce() // second in-grace poll: grace now consumed
	drainEvents(s)

	f.setActive("562859", "Home")
	f.setMedia(fixtureMediaPlayer("close", false, 90*time.Second, 100*time.Second))
	s.pollOnce()
	evs := drainEvents(s)
	if got := countType(evs, cast.EventFinished); got != 0 {
		t.Fatalf("FINISHED after leaving the app: %+v", evs)
	}
	found := false
	for _, ev := range evs {
		if ev.Type == cast.EventStatus && ev.State.IdleReason == "CANCELLED" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no CANCELLED event: %+v", evs)
	}
}

func TestPollStopStateIsCancelled(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
	s.pollOnce()
	s.pollOnce() // second in-grace poll: grace now consumed
	drainEvents(s)

	f.setMedia(fixtureMediaPlayer("stop", false, 10*time.Second, 100*time.Second))
	s.pollOnce()
	evs := drainEvents(s)
	if got := countType(evs, cast.EventFinished); got != 0 {
		t.Fatalf("FINISHED from stop: %+v", evs)
	}
	found := false
	for _, ev := range evs {
		if ev.Type == cast.EventStatus && ev.State.IdleReason == "CANCELLED" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no CANCELLED event: %+v", evs)
	}
}

func TestPollErrorIsFailed(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	drainEvents(s)
	f.setMedia(fixtureMediaPlayer("play", true, 0, 0))
	s.pollOnce()
	if got := countType(drainEvents(s), cast.EventFailed); got != 1 {
		t.Fatalf("EventFailed count = %d", got)
	}
}

func TestPollDisconnectedOnceAndRecovers(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	f.setMediaErr(true)
	for i := 0; i < 5; i++ {
		s.pollOnce()
	}
	if got := countType(drainEvents(s), cast.EventDisconnected); got != 1 {
		t.Fatalf("EventDisconnected count = %d", got)
	}
	s.pollOnce()
	if got := countType(drainEvents(s), cast.EventDisconnected); got != 0 {
		t.Fatalf("EventDisconnected repeated: %d", got)
	}
	if _, err := s.Status(context.Background()); err == nil {
		t.Fatal("Status must fail while disconnected")
	}

	f.setMediaErr(false)
	f.setMedia(fixtureMediaPlayer("play", false, time.Second, 100*time.Second))
	s.pollOnce()
	if _, err := s.Status(context.Background()); err != nil {
		t.Fatalf("Status after recovery: %v", err)
	}
}

func TestSnapshotExtrapolatesAndClamps(t *testing.T) {
	now := time.Now()
	s := &Session{state: cast.State{PlayerState: "PLAYING", Position: 5 * time.Second}, lastAt: now.Add(-2 * time.Second), duration: 60 * time.Second}
	st := s.Snapshot(now)
	if st.Position < 6*time.Second || st.Position > 8*time.Second {
		t.Fatalf("position = %v, want ~7s", st.Position)
	}
	if st := s.Snapshot(now.Add(10 * time.Minute)); !st.Stale || st.Position != 12*time.Second {
		t.Fatalf("unbounded extrapolation: %+v", st)
	}
}

func TestSetDuration(t *testing.T) {
	s := &Session{}
	s.SetDuration(42 * time.Second)
	if st := s.Snapshot(time.Now()); st.Duration != 42*time.Second {
		t.Fatalf("duration = %v", st.Duration)
	}
}

// absoluteVolume mirrors tui.VolumeController without importing tui.
type absoluteVolume interface {
	SetVolume(ctx context.Context, percent int) error
	SetMuted(ctx context.Context, muted bool) error
	ReceiverVolume(ctx context.Context) (int, bool, error)
}

// relativeVolume mirrors tui.RelativeVolume.
type relativeVolume interface {
	VolumeStep(ctx context.Context, up bool) error
	ToggleMute(ctx context.Context) error
}

func TestCloseInGraceIgnored(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	drainEvents(s)

	// Poll 1 right after Load still reports the previous item's close.
	f.enqueueMedia(fixtureMediaPlayer("close", false, 0, 5263847*time.Millisecond))
	s.pollOnce()
	if !s.OwnsPlayback() {
		t.Fatal("grace close dropped ownership")
	}
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("grace close emitted events: %+v", evs)
	}
	if st := s.Snapshot(time.Now()); st.PlayerState != "BUFFERING" || st.Duration < 66*time.Second || st.Duration > 67*time.Second {
		t.Fatalf("state after grace close = %+v", st)
	}
	t.Logf("CLOSE-IN-GRACE owns=%v", s.OwnsPlayback())

	// Poll 2: our media starts playing.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66*time.Second))
	s.pollOnce()
	if st := s.Snapshot(time.Now()); st.PlayerState != "PLAYING" || !s.OwnsPlayback() {
		t.Fatalf("poll2 state=%q owns=%v", st.PlayerState, s.OwnsPlayback())
	}

	// Poll 3 (grace over): an 87-minute movie means someone else is playing.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 5263847*time.Millisecond))
	s.pollOnce()
	if s.OwnsPlayback() {
		t.Fatal("ownership kept with an external movie after grace")
	}
}

func TestGraceIgnoresStopAndCloseThenClassifiesAfter(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	drainEvents(s)

	f.enqueueMedia(fixtureMediaPlayer("close", false, 0, 66*time.Second))
	f.enqueueMedia(fixtureMediaPlayer("stop", false, 0, 66*time.Second))
	s.pollOnce()
	s.pollOnce()
	if !s.OwnsPlayback() {
		t.Fatal("grace close/stop dropped ownership")
	}
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("grace polls emitted events: %+v", evs)
	}

	// After the grace a close is classified (BUFFERING→close, never observed
	// playing) as CANCELLED and drops ownership.
	f.enqueueMedia(fixtureMediaPlayer("close", false, 0, 66*time.Second))
	s.pollOnce()
	if s.OwnsPlayback() {
		t.Fatal("ownership kept after post-grace close")
	}
	evs := drainEvents(s)
	if len(evs) != 1 || evs[0].Type != cast.EventStatus || evs[0].State.PlayerState != "IDLE" || evs[0].State.IdleReason != "CANCELLED" {
		t.Fatalf("post-grace close events = %+v", evs)
	}
}

func TestReloadResetsGraceAndOwnership(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	load := func() {
		if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
			t.Fatal(err)
		}
		s.SetDuration(66 * time.Second)
	}
	load()
	// Two in-grace polls, then a losing external poll.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66*time.Second))
	f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66*time.Second))
	f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 5263847*time.Millisecond))
	s.pollOnce()
	s.pollOnce()
	s.pollOnce()
	if s.OwnsPlayback() {
		t.Fatal("ownership kept after external poll")
	}
	drainEvents(s)

	// Reloading resets both ownership and the grace counter; a residual close
	// from the previous load must not bite.
	load()
	drainEvents(s)
	if !s.OwnsPlayback() {
		t.Fatal("ownership not restored on reload")
	}
	f.enqueueMedia(fixtureMediaPlayer("close", false, 0, 5263847*time.Millisecond))
	s.pollOnce()
	if !s.OwnsPlayback() {
		t.Fatal("residual close after reload dropped ownership")
	}
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("residual close after reload emitted: %+v", evs)
	}
}

func TestRefreshStateKeepsOwnDuration(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)

	f.enqueueMedia(fixtureMediaPlayer("close", false, 0, 5263847*time.Millisecond))
	s.refreshState(ctx)
	st := s.Snapshot(time.Now())
	t.Logf("REFRESH s.duration=%s state.duration=%s owns=%v", s.duration, st.Duration, s.OwnsPlayback())
	if st.Duration < 66*time.Second || st.Duration > 67*time.Second {
		t.Fatalf("refreshState overwrote our duration: %v", st.Duration)
	}
	if !s.OwnsPlayback() {
		t.Fatal("refreshState dropped ownership")
	}

	// Seek (which refreshes state) must keep our duration too.
	f.setMedia(fixtureMediaPlayer("play", false, 60*time.Second, 66*time.Second))
	f.simulatePlaybackKeys()
	s.mu.Lock()
	s.state.PlayerState = "PLAYING"
	s.active = true
	s.observedPlay = true
	s.lastAt = time.Now()
	s.mu.Unlock()
	if err := s.Seek(ctx, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if st := s.Snapshot(time.Now()); st.Duration < 66*time.Second || st.Duration > 67*time.Second {
		t.Fatalf("Seek overwrote our duration: %v", st.Duration)
	}

	// Without ownership the ECP duration is used again.
	s.mu.Lock()
	s.ownLoaded = false
	s.mu.Unlock()
	f.enqueueMedia(fixtureMediaPlayer("play", false, 5*time.Second, 5263847*time.Millisecond))
	s.refreshState(ctx)
	if st := s.Snapshot(time.Now()); st.Duration < 5263*time.Second || st.Duration > 5264*time.Second {
		t.Fatalf("refreshState without ownership: duration=%v", st.Duration)
	}

	// Owned but without a probe duration: ECP duration is still accepted.
	s.mu.Lock()
	s.ownLoaded = true
	s.hasOwnDuration = false
	s.mu.Unlock()
	f.enqueueMedia(fixtureMediaPlayer("play", false, 5*time.Second, 100*time.Second))
	s.refreshState(ctx)
	if st := s.Snapshot(time.Now()); st.Duration != 100*time.Second {
		t.Fatalf("refreshState without probe duration: duration=%v", st.Duration)
	}
}

func TestSeekingDoesNotConsumeGrace(t *testing.T) {
	f := newFakeECP()
	f.setActive("782875", "Media Assistant")
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	drainEvents(s)

	s.mu.Lock()
	s.seeking = true
	s.mu.Unlock()
	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayerPlugin("play", false, "837", 10*time.Second, 5263847*time.Millisecond))
		s.pollOnce()
	}
	s.mu.Lock()
	grace := s.ownGrace
	s.mu.Unlock()
	if grace != 2 || !s.OwnsPlayback() {
		t.Fatalf("seeking consumed grace: ownGrace=%d owns=%v", grace, s.OwnsPlayback())
	}
	if evs := drainEvents(s); len(evs) != 2 || evs[0].Type != cast.EventStatus || evs[1].Type != cast.EventStatus {
		t.Fatalf("fresh grace-period positions were not published: %+v", evs)
	}
	s.mu.Lock()
	s.seeking = false
	s.mu.Unlock()

	// Residual close right after a seek is still inside the grace: ignored.
	f.enqueueMedia(fixtureMediaPlayer("close", false, 0, 66*time.Second))
	s.pollOnce()
	if !s.OwnsPlayback() {
		t.Fatal("residual close after seek dropped ownership")
	}
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("residual close after seek emitted: %+v", evs)
	}

	// Our own playback starts: consumes the last grace poll.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 5*time.Second, 66457*time.Millisecond))
	s.pollOnce()
	if st := s.Snapshot(time.Now()); st.PlayerState != "PLAYING" || !s.OwnsPlayback() {
		t.Fatalf("own playback after seek: state=%q owns=%v", st.PlayerState, s.OwnsPlayback())
	}
	drainEvents(s)

	// Grace exhausted; a real close with Media Assistant still active is
	// FINISHED as before.
	f.enqueueMedia(fixtureMediaPlayer("close", false, 66*time.Second, 66457*time.Millisecond))
	s.pollOnce()
	if s.OwnsPlayback() {
		t.Fatal("ownership kept after real close")
	}
	evs := drainEvents(s)
	if countType(evs, cast.EventFinished) != 1 {
		t.Fatalf("after grace, close events = %+v, want one FINISHED", evs)
	}
}

func TestNaturalEndPlayAtDuration(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	drainEvents(s)

	// Two own polls to leave the grace, far from the end.
	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 10*time.Second, 66457*time.Millisecond))
		s.pollOnce()
	}
	drainEvents(s)

	// 500 ms before the end: no finish.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 65957*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	if evs := drainEvents(s); countType(evs, cast.EventFinished) != 0 {
		t.Fatalf("finish at dur-500ms: %+v", evs)
	}

	// 100 ms before the end (inside the 200 ms tolerance): count 1, still
	// reported as PLAYING.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 66357*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	evs := drainEvents(s)
	if countType(evs, cast.EventFinished) != 0 {
		t.Fatalf("finish at first at-end poll: %+v", evs)
	}
	if len(evs) != 1 || evs[0].Type != cast.EventStatus || evs[0].State.PlayerState != "PLAYING" {
		t.Fatalf("first at-end poll events = %+v", evs)
	}

	// 15 ms past the end: second consecutive at-end poll -> one FINISHED.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	evs = drainEvents(s)
	if len(evs) != 1 || evs[0].Type != cast.EventFinished {
		t.Fatalf("second at-end poll events = %+v, want one EventFinished", evs)
	}
	if st := evs[0].State; st.PlayerState != "IDLE" || st.IdleReason != "FINISHED" || st.Position != 66*time.Second || st.Duration != 66*time.Second {
		t.Fatalf("finished state = %+v", st)
	}
	if s.OwnsPlayback() {
		t.Fatal("ownership kept after natural end")
	}

	// Latch: the receiver keeps reporting play at the end; nothing more is
	// emitted and the state stays IDLE/FINISHED.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("latched poll emitted: %+v", evs)
	}
	if st := s.Snapshot(time.Now()); st.PlayerState != "IDLE" || st.IdleReason != "FINISHED" {
		t.Fatalf("latched state = %+v", st)
	}

	// A new Load resets the latch and the grace: our new media plays with no
	// residual FINISHED.
	if err := s.Load(ctx, cast.Media{URL: "http://x/m2.mp4", MIME: "video/mp4", Title: "m2"}); err != nil {
		t.Fatal(err)
	}
	drainEvents(s)
	f.enqueueMedia(fixtureMediaPlayer("play", false, 5*time.Second, 66457*time.Millisecond))
	s.pollOnce()
	evs = drainEvents(s)
	if countType(evs, cast.EventFinished) != 0 {
		t.Fatalf("FINISHED leaked after reload: %+v", evs)
	}
	if st := s.Snapshot(time.Now()); st.PlayerState != "PLAYING" || !s.OwnsPlayback() {
		t.Fatalf("after reload: state=%q owns=%v", st.PlayerState, s.OwnsPlayback())
	}
}

func TestExternalNaturalEndDoesNotEmitOwnedFinish(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	drainEvents(s)

	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 100*time.Second, 100*time.Second))
		s.pollOnce()
	}
	for _, ev := range drainEvents(s) {
		if ev.Type == cast.EventFinished {
			t.Fatalf("external natural end emitted FINISHED without owned load: %+v", ev)
		}
	}
	if st := s.Snapshot(time.Now()); st.LoadGeneration != 0 {
		t.Fatalf("external playback state inherited generation %d", st.LoadGeneration)
	}
}

func TestLatchSurvivesLostDurationAndPause(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	drainEvents(s)

	// Leave the grace, then two consecutive at-end polls latch FINISHED.
	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 10*time.Second, 66457*time.Millisecond))
		s.pollOnce()
	}
	drainEvents(s)
	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
		s.pollOnce()
	}
	evs := drainEvents(s)
	if countType(evs, cast.EventFinished) != 1 {
		t.Fatalf("events = %+v, want one FINISHED", evs)
	}

	// Latch with mp.Duration == 0: must keep IDLE/FINISHED and emit nothing.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 0))
	s.pollOnce()
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("lost-duration poll emitted: %+v", evs)
	}
	if st := s.Snapshot(time.Now()); st.PlayerState != "IDLE" || st.IdleReason != "FINISHED" || st.Duration != 66*time.Second {
		t.Fatalf("lost-duration state = %+v", st)
	}

	// Pause at the end: latch kept, no event.
	f.enqueueMedia(fixtureMediaPlayer("pause", false, 66457*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("pause-at-end emitted: %+v", evs)
	}
	if st := s.Snapshot(time.Now()); st.PlayerState != "IDLE" || st.IdleReason != "FINISHED" {
		t.Fatalf("pause-at-end state = %+v", st)
	}

	// Play at the end again: still latched, still nothing.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("latched play-at-end emitted: %+v", evs)
	}

	// New playback from the start (position 0): the latch releases and a
	// normal PLAYING status is emitted, no extra FINISHED.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66457*time.Millisecond))
	s.pollOnce()
	evs = drainEvents(s)
	if len(evs) != 1 || evs[0].Type != cast.EventStatus || evs[0].State.PlayerState != "PLAYING" || evs[0].State.Position != 0 {
		t.Fatalf("new playback events = %+v, want one PLAYING at position 0", evs)
	}
}

func TestSeekResetsEndCount(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	drainEvents(s)

	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 10*time.Second, 66457*time.Millisecond))
		s.pollOnce()
	}
	drainEvents(s)

	// First at-end poll: counter 1, PLAYING, no FINISHED.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	evs := drainEvents(s)
	if countType(evs, cast.EventFinished) != 0 {
		t.Fatalf("finished on the first at-end poll: %+v", evs)
	}
	if len(evs) != 1 || evs[0].State.PlayerState != "PLAYING" {
		t.Fatalf("first at-end events = %+v", evs)
	}

	// A seek poll resets the counter but still publishes confirmed pause/position.
	s.mu.Lock()
	s.seeking = true
	s.mu.Unlock()
	f.enqueueMedia(fixtureMediaPlayer("pause", false, 66472*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	if evs := drainEvents(s); len(evs) != 1 || evs[0].Type != cast.EventStatus || evs[0].State.PlayerState != "PAUSED" || evs[0].State.Position != 66*time.Second {
		t.Fatalf("seeking poll hid the receiver state: %+v", evs)
	}
	s.mu.Lock()
	if s.endCount != 0 {
		s.mu.Unlock()
		t.Fatalf("seek did not reset endCount: %d", s.endCount)
	}
	s.seeking = false
	s.mu.Unlock()

	// One at-end poll after the seek is not enough: PLAYING, no FINISHED.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	evs = drainEvents(s)
	if countType(evs, cast.EventFinished) != 0 {
		t.Fatalf("FINISHED after a single post-seek at-end poll: %+v", evs)
	}
	if len(evs) != 1 || evs[0].State.PlayerState != "PLAYING" {
		t.Fatalf("post-seek events = %+v", evs)
	}

	// The second consecutive at-end poll latches FINISHED once.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
	s.pollOnce()
	if evs := drainEvents(s); countType(evs, cast.EventFinished) != 1 {
		t.Fatalf("expected one FINISHED, got %+v", evs)
	}
}

func TestShouldPoll(t *testing.T) {
	s := bareSession(t, NewClient("127.0.0.1", ECPPort))
	if !s.shouldPoll() {
		t.Fatal("closed=false: shouldPoll false")
	}
	s.mu.Lock()
	s.active = false
	s.endLatched = true
	s.mu.Unlock()
	if !s.shouldPoll() {
		t.Fatal("shouldPoll must stay true while idle/latched (poll loop keeps probing)")
	}
	closed := &Session{closed: true}
	if closed.shouldPoll() {
		t.Fatal("closed session should not poll")
	}
}

// startPollLoop runs the real poller (1 s tick) on top of bareSession.
func startPollLoop(s *Session) {
	s.wg.Add(1)
	go s.pollLoop()
}

func waitEvent(t *testing.T, s *Session, timeout time.Duration, pred func(cast.Event) bool) cast.Event {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev := <-s.events:
			if pred(ev) {
				return ev
			}
		case <-deadline:
			t.Fatalf("no matching event within %v", timeout)
		}
	}
}

func waitGraceConsumed(t *testing.T, s *Session) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		g := s.ownGrace
		s.mu.Unlock()
		if g == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("grace was not consumed by the real poller")
}

func TestPollLoopLatchReleaseWithRealPoller(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 66457*time.Millisecond))
	startPollLoop(s)
	waitGraceConsumed(t, s)

	// Two consecutive at-end polls latch FINISHED.
	f.setMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
	waitEvent(t, s, 5*time.Second, func(ev cast.Event) bool { return ev.Type == cast.EventFinished })

	// A new playback from 0 must be noticed by the real poller (no direct
	// pollOnce call): latch is released and a PLAYING status arrives at pos 0.
	f.setMedia(fixtureMediaPlayer("play", false, 0, 66457*time.Millisecond))
	ev := waitEvent(t, s, 5*time.Second, func(ev cast.Event) bool {
		return ev.Type == cast.EventStatus && ev.State.PlayerState == "PLAYING" && ev.State.Position == 0
	})
	if ev.State.Duration != 66457*time.Millisecond {
		t.Fatalf("duration after latch release = %v", ev.State.Duration)
	}
	if s.OwnsPlayback() {
		t.Fatal("ownership should be gone after the finished item")
	}
}

func TestPollLoopIdleReflectsExternalPlayback(t *testing.T) {
	f := newFakeECP() // media-player close, active-app Home
	s := bareSession(t, fakeClient(t, f))
	startPollLoop(s)

	time.Sleep(1500 * time.Millisecond) // at least one idle poll
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("idle polls emitted garbage events: %+v", evs)
	}

	f.setMedia(fixtureMediaPlayer("play", false, 5*time.Second, 100*time.Second))
	ev := waitEvent(t, s, 5*time.Second, func(ev cast.Event) bool {
		return ev.Type == cast.EventStatus && ev.State.PlayerState == "PLAYING" && ev.State.Position >= 5*time.Second
	})
	if ev.State.Duration != 100*time.Second {
		t.Fatalf("external duration = %v", ev.State.Duration)
	}
}

func TestLatchIgnoresLaterDuration(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	drainEvents(s)
	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 10*time.Second, 66457*time.Millisecond))
		s.pollOnce()
	}
	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 66472*time.Millisecond, 66457*time.Millisecond))
		s.pollOnce()
	}
	if countType(drainEvents(s), cast.EventFinished) != 1 {
		t.Fatal("expected a latched FINISHED")
	}

	// Another item's duration (50 s) while still near OUR end (66 s): the
	// latched state must keep 66 s in both the session and the snapshot.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 65957*time.Millisecond, 50*time.Second))
	s.pollOnce()
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("poll with foreign duration emitted: %+v", evs)
	}
	st := s.Snapshot(time.Now())
	if st.PlayerState != "IDLE" || st.IdleReason != "FINISHED" || st.Position != 66*time.Second || st.Duration != 66*time.Second {
		t.Fatalf("snapshot corrupted by foreign duration: %+v", st)
	}
	s.mu.Lock()
	dur := s.duration
	s.mu.Unlock()
	if dur != 66*time.Second {
		t.Fatalf("s.duration = %v, want 66s", dur)
	}

	// A new playback from 0 releases the latch and takes the new duration.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66457*time.Millisecond))
	s.pollOnce()
	evs := drainEvents(s)
	if len(evs) != 1 || evs[0].Type != cast.EventStatus || evs[0].State.PlayerState != "PLAYING" || evs[0].State.Position != 0 {
		t.Fatalf("release events = %+v", evs)
	}
	if evs[0].State.Duration != 66457*time.Millisecond {
		t.Fatalf("released duration = %v, want 66457ms", evs[0].State.Duration)
	}
}

func TestLatchBackwardMarginSmallClip(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(800 * time.Millisecond)
	drainEvents(s)
	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 100*time.Millisecond, 800*time.Millisecond))
		s.pollOnce()
	}
	drainEvents(s)
	for i := 0; i < 2; i++ {
		f.enqueueMedia(fixtureMediaPlayer("play", false, 800*time.Millisecond, 800*time.Millisecond))
		s.pollOnce()
	}
	if countType(drainEvents(s), cast.EventFinished) != 1 {
		t.Fatal("expected a latched FINISHED for the 800ms clip")
	}

	// 700 ms of an 800 ms clip is not a clear backward jump (half-clip margin).
	f.enqueueMedia(fixtureMediaPlayer("play", false, 700*time.Millisecond, 800*time.Millisecond))
	s.pollOnce()
	if evs := drainEvents(s); len(evs) != 0 {
		t.Fatalf("near-end poll emitted: %+v", evs)
	}
	if st := s.Snapshot(time.Now()); st.IdleReason != "FINISHED" || st.Duration != 800*time.Millisecond {
		t.Fatalf("snapshot = %+v", st)
	}

	// Position 0 does release the latch even on a sub-second clip.
	f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 800*time.Millisecond))
	s.pollOnce()
	evs := drainEvents(s)
	if len(evs) != 1 || evs[0].Type != cast.EventStatus || evs[0].State.PlayerState != "PLAYING" {
		t.Fatalf("release on small clip = %+v", evs)
	}
}

func TestOwnershipTracking(t *testing.T) {
	ctx := context.Background()
	load := func(t *testing.T, s *Session) {
		t.Helper()
		if err := s.Load(ctx, cast.Media{URL: "http://x/m.mp4", MIME: "video/mp4", Title: "m"}); err != nil {
			t.Fatal(err)
		}
	}

	// (a) Overlay: right after Load the first poll may still report the
	// previous external movie. It must not clobber our probe duration nor
	// drop ownership.
	t.Run("overlay keeps our duration", func(t *testing.T) {
		f := newFakeECP()
		s := bareSession(t, fakeClient(t, f))
		load(t, s)
		s.SetDuration(66 * time.Second)
		s.SetDuration(100 * time.Second) // duplicate: ignored
		s.mu.Lock()
		got := s.ownDuration
		s.mu.Unlock()
		if got != 66*time.Second {
			t.Fatalf("ownDuration = %v, want 66s", got)
		}

		f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 5263847*time.Millisecond))
		s.pollOnce()
		if !s.OwnsPlayback() {
			t.Fatal("ownership lost on the first (stale) poll")
		}
		if st := s.Snapshot(time.Now()); st.Duration < 66*time.Second || st.Duration > 67*time.Second {
			t.Fatalf("duration = %v, want our 66s", st.Duration)
		}
	})

	// (b) Grace: two active polls after Load are not used to judge ownership.
	t.Run("grace then external", func(t *testing.T) {
		f := newFakeECP()
		s := bareSession(t, fakeClient(t, f))
		load(t, s)
		s.SetDuration(66 * time.Second)
		for i := 0; i < 2; i++ {
			f.enqueueMedia(fixtureMediaPlayerPlugin("play", false, "837", 0, 5263847*time.Millisecond))
			s.pollOnce()
			if !s.OwnsPlayback() {
				t.Fatalf("ownership lost during grace poll %d", i+1)
			}
		}
		f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 5263847*time.Millisecond))
		s.pollOnce()
		if s.OwnsPlayback() {
			t.Fatal("ownership kept after grace with an 87min movie")
		}
	})

	// (c) Plugin mismatch after the grace period.
	t.Run("plugin mismatch after grace", func(t *testing.T) {
		f := newFakeECP()
		s := bareSession(t, fakeClient(t, f))
		load(t, s)
		for i := 0; i < 3; i++ {
			f.enqueueMedia(fixtureMediaPlayerPlugin("play", false, "837", 0, 66*time.Second))
			s.pollOnce()
		}
		if s.OwnsPlayback() {
			t.Fatal("ownership kept with another plugin after grace")
		}
	})

	// (d) A close/stop/error ends ownership.
	t.Run("close clears", func(t *testing.T) {
		f := newFakeECP()
		s := bareSession(t, fakeClient(t, f))
		load(t, s)
		// Two in-grace active polls, then a close once the grace is over.
		f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66*time.Second))
		f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66*time.Second))
		s.pollOnce()
		s.pollOnce()
		if !s.OwnsPlayback() {
			t.Fatal("ownership lost during own playback")
		}
		f.enqueueMedia(fixtureMediaPlayer("close", false, 0, 66*time.Second))
		s.pollOnce()
		if s.OwnsPlayback() {
			t.Fatal("ownership kept after close")
		}
	})

	t.Run("stop clears", func(t *testing.T) {
		f := newFakeECP()
		s := bareSession(t, fakeClient(t, f))
		load(t, s)
		f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66*time.Second))
		f.enqueueMedia(fixtureMediaPlayer("play", false, 0, 66*time.Second))
		s.pollOnce()
		s.pollOnce()
		f.enqueueMedia(fixtureMediaPlayer("stop", false, 0, 66*time.Second))
		s.pollOnce()
		if s.OwnsPlayback() {
			t.Fatal("ownership kept after stop")
		}
	})

	t.Run("error clears", func(t *testing.T) {
		f := newFakeECP()
		s := bareSession(t, fakeClient(t, f))
		load(t, s)
		f.enqueueMedia(fixtureMediaPlayer("play", true, 0, 66*time.Second))
		s.pollOnce()
		if s.OwnsPlayback() {
			t.Fatal("ownership kept after error")
		}
	})

	t.Run("legacy has no plugin check", func(t *testing.T) {
		f := newFakeECP()
		s := bareSession(t, fakeClient(t, f))
		s.hasPlayOnRoku = true
		f.setApps(fixtureApps("12", "Netflix"))
		load(t, s)
		s.SetDuration(66 * time.Second)
		for i := 0; i < 3; i++ {
			f.enqueueMedia(fixtureMediaPlayerPlugin("play", false, "837", 0, 66*time.Second))
			s.pollOnce()
		}
		if !s.OwnsPlayback() {
			t.Fatal("legacy ownership was dropped by a plugin id")
		}
	})
}

func TestNewSessionReflectsExternalPlayback(t *testing.T) {
	f := newFakeECP()
	f.setActive("782875", "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 45*time.Second, 100*time.Second))
	c := fakeClient(t, f)

	s, err := NewSessionClient(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	st := s.Snapshot(time.Now())
	if st.PlayerState != "PLAYING" {
		t.Fatalf("state = %q, want PLAYING", st.PlayerState)
	}
	if st.Position < 45*time.Second || st.Position > 46*time.Second || st.Duration != 100*time.Second {
		t.Fatalf("position/duration = %v/%v", st.Position, st.Duration)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if posts := f.postList(); len(posts) != 0 {
		t.Fatalf("Close sent commands: %v", posts)
	}
}

func TestKeyAllowlist(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	ctx := context.Background()
	allowed := []string{
		"Home", "Rev", "Fwd", "Play", "Pause", "Select", "Left", "Right",
		"Down", "Up", "Back", "InstantReplay", "Info", "Backspace", "Search",
		"Enter", "VolumeDown", "VolumeUp", "VolumeMute",
	}
	for _, k := range allowed {
		if err := s.Key(ctx, k); err != nil {
			t.Fatalf("Key(%q): %v", k, err)
		}
	}
	if posts := f.postList(); len(posts) != len(allowed) {
		t.Fatalf("sent %d keypresses, want %d", len(posts), len(allowed))
	}
	for _, bad := range []string{"../x", "Power", "foo", "", "home"} {
		if err := s.Key(ctx, bad); err == nil || !strings.Contains(err.Error(), "no permitida") {
			t.Fatalf("Key(%q) err = %v", bad, err)
		}
	}
	if posts := f.postList(); len(posts) != len(allowed) {
		t.Fatalf("a rejected key touched HTTP: %v", posts[len(allowed):])
	}
}

func TestRelativeVolumeOnly(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))

	if _, ok := any(s).(absoluteVolume); ok {
		t.Fatal("Roku must not implement absolute volume")
	}
	if _, ok := any(s).(relativeVolume); !ok {
		t.Fatal("Roku must implement relative volume")
	}

	ctx := context.Background()
	if err := s.VolumeStep(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := s.VolumeStep(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := s.ToggleMute(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Muted() {
		t.Fatal("mute flag did not flip")
	}
	if err := s.ToggleMute(ctx); err != nil {
		t.Fatal(err)
	}
	if s.Muted() {
		t.Fatal("mute flag did not flip back")
	}
	posts := f.postList()
	if countKey(t, posts, "VolumeUp") != 1 || countKey(t, posts, "VolumeDown") != 1 || countKey(t, posts, "VolumeMute") != 2 {
		t.Fatalf("posts = %v", posts)
	}
}

func TestReceiverPositionOverridesSeekIntent(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://example.invalid/fixture.mp4", MIME: "video/mp4"}); err != nil {
		t.Fatal(err)
	}
	f.setMedia(fixtureMediaPlayer("pause", false, 11*time.Second, time.Minute))
	s.pollOnce()
	if err := s.Seek(context.Background(), 31*time.Second); err == nil || !strings.Contains(err.Error(), "incierta") {
		t.Fatalf("no-progress receiver should reject the seek: %v", err)
	}
	if got := s.Snapshot(time.Now()).Position; got != 11*time.Second {
		t.Fatalf("receiver reported 11s, got %s", got)
	}
}
func TestReceiverReportsZeroAfterRewind(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	f.setMedia(fixtureMediaPlayer("pause", false, 11*time.Second, time.Minute))
	s.pollOnce()
	f.setMedia(`<player state="pause"><position>0 ms</position></player>`)
	s.pollOnce()
	if got := s.Snapshot(time.Now()).Position; got != 0 {
		t.Fatalf("reported zero became %s", got)
	}
}

func TestExternalSameDurationNeverEmitsOwnedNaturalFinish(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://x/a.mp4", MIME: "video/mp4", Title: "A", LoadGeneration: 41}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(66 * time.Second)
	f.setActive("782875", "Media Assistant")
	f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 66*time.Second))
	s.pollOnce()
	s.pollOnce()
	drainEvents(s)
	// ECP has no content URI. A different plugin identity is the available
	// evidence that this same-duration playback belongs to another sender.
	f.setMedia(fixtureMediaPlayerPlugin("play", false, "837", 66*time.Second, 66*time.Second))
	s.pollOnce()
	f.setMedia(fixtureMediaPlayerPlugin("play", false, "837", 66*time.Second, 66*time.Second))
	s.pollOnce()
	for _, ev := range drainEvents(s) {
		if ev.Type == cast.EventFinished && ev.State.LoadGeneration == 41 {
			t.Fatalf("external same-duration media inherited owned generation: %+v", ev)
		}
	}
}

func newBlockedClosePoll(t *testing.T) (*Session, *fakeECP, <-chan struct{}, chan struct{}) {
	t.Helper()
	f := newFakeECP()
	f.setActive(MediaAssistantAppID, "Media Assistant")
	entered := make(chan struct{})
	release := make(chan struct{})
	var activeCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/query/active-app" && activeCalls.Add(1) == 2 {
			close(entered)
			<-release
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	c := NewClient("127.0.0.1", ECPPort)
	c.BaseURL = server.URL
	s := bareSession(t, c)
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/a.mp4", MIME: "video/mp4", Title: "A", LoadGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(100 * time.Second)
	for i := 0; i < 2; i++ {
		f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
		s.pollOnce()
	}
	drainEvents(s)
	f.setMedia(fixtureMediaPlayer("close", false, 99*time.Second, 100*time.Second))
	return s, f, entered, release
}

func TestClosePollFromPreviousLoadCannotFinishReplacement(t *testing.T) {
	s, _, entered, release := newBlockedClosePoll(t)
	done := make(chan struct{})
	go func() { s.pollOnce(); close(done) }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("poll did not reach blocked ActiveApp query")
	}
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/b.mp4", MIME: "video/mp4", Title: "B", LoadGeneration: 2}); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stale close poll did not return")
	}
	if st := s.Snapshot(time.Now()); st.LoadGeneration != 2 || st.PlayerState != "BUFFERING" {
		t.Fatalf("old close overwrote replacement load: %+v", st)
	}
	if got := countType(drainEvents(s), cast.EventFinished); got != 0 {
		t.Fatalf("old close emitted %d FINISHED events", got)
	}
}

func TestManualStopRacingClosePollCannotFinish(t *testing.T) {
	s, _, entered, release := newBlockedClosePoll(t)
	done := make(chan struct{})
	go func() { s.pollOnce(); close(done) }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("poll did not reach blocked ActiveApp query")
	}
	if err := s.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stale close poll did not return")
	}
	if got := countType(drainEvents(s), cast.EventFinished); got != 0 {
		t.Fatalf("manual stop race emitted %d FINISHED events", got)
	}
}

func TestCloseWithUnknownPositionIsNotFinished(t *testing.T) {
	f := newFakeECP()
	s := bareSession(t, fakeClient(t, f))
	if err := s.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/m.mp4", MIME: "video/mp4", Title: "m", LoadGeneration: 73}); err != nil {
		t.Fatal(err)
	}
	s.SetDuration(100 * time.Second)
	f.setActive(MediaAssistantAppID, "Media Assistant")
	for i := 0; i < 3; i++ {
		f.setMedia(fixtureMediaPlayer("play", false, 10*time.Second, 100*time.Second))
		s.pollOnce()
	}
	drainEvents(s)
	f.setMedia(fixtureMediaPlayer("close", false, -1, 100*time.Second))
	s.pollOnce()
	if evs := drainEvents(s); countType(evs, cast.EventFinished) != 0 {
		t.Fatalf("unknown close position emitted FINISHED: %+v", evs)
	}
}
