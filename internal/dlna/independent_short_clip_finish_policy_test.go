package dlna

import (
	"context"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/streaming"
)

func TestIndependentDLNAShortClipStopAtStartNotFinish(t *testing.T) {
	s, r := newAmbiguousFinishFixture(t, true)
	// A new 2-second clip is actually playing near the start, then stops
	// at position zero. Even an opt-in near-end policy cannot infer completion
	// at the beginning of a clip.
	r.set("PLAYING", "OK", "00:00:00.200", "00:00:02.000", "")
	if err := s.Load(context.Background(), streaming.Media{URL: "http://127.0.0.1/short.mp4", MIME: "video/mp4", Duration: 2 * time.Second, LoadGeneration: 74}); err != nil {
		t.Fatal(err)
	}
	r.set("PLAYING", "OK", "00:00:00.200", "00:00:02.000", "")
	st, err := s.Status(context.Background())
	if err != nil || st.PlayerState != "PLAYING" || st.LoadGeneration != 74 {
		t.Fatalf("playing=%+v err=%v", st, err)
	}
	r.set("STOPPED", "OK", "00:00:00.000", "00:00:02.000", "")
	st, err = s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	if st.IdleReason == "FINISHED" {
		count = waitForDLNAFinish(t, s, 74)
	}
	t.Logf("opt_in=true duration=%s stop_position=%s idle_reason=%s finish_events=%d confirms_generation=%t", st.Duration, st.Position, st.IdleReason, count, s.ConfirmsFinish(74))
	if st.IdleReason == "FINISHED" || count != 0 || s.ConfirmsFinish(74) {
		t.Fatal("stop at zero was promoted to natural completion")
	}
}

func TestIndependentDLNAEarlyStopCannotLaterQualifyWithoutPlay(t *testing.T) {
	s, r := newAmbiguousFinishFixture(t, true)
	r.set("STOPPED", "OK", "00:00:01.000", "00:00:10.000", "")
	st, err := s.Status(context.Background())
	if err != nil || st.IdleReason == "FINISHED" {
		t.Fatalf("first stop: %+v %v", st, err)
	}
	r.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
	st, err = s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	if st.IdleReason == "FINISHED" {
		count = waitForDLNAFinish(t, s, 73)
	}
	t.Logf("early_stop=1s later_stopped=10s intervening_play=false idle_reason=%s finish_events=%d", st.IdleReason, count)
	if st.IdleReason == "FINISHED" || count != 0 {
		t.Fatal("stopped generation was reclassified without new playback")
	}
}

func TestIndependentDLNAContradictoryDurationAndUnknownPositionDoNotFinish(t *testing.T) {
	for _, tc := range []struct {
		name     string
		position string
		mediaDur string
	}{
		{name: "contradictory duration", position: "00:00:10.000", mediaDur: "00:00:20.000"},
		{name: "unknown position", position: "NOT_A_TIME", mediaDur: "00:00:10.000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r := newAmbiguousFinishFixture(t, true)
			r.set("PLAYING", "OK", "00:00:08.000", "00:00:10.000", "")
			if _, err := s.Status(context.Background()); err != nil {
				t.Fatal(err)
			}
			r.setMediaDuration(tc.mediaDur)
			r.set("STOPPED", "OK", tc.position, "00:00:10.000", "")
			st, err := s.Status(context.Background())
			if err != nil || st.IdleReason == "FINISHED" || s.ConfirmsFinish(73) {
				t.Fatalf("implausible timing qualified: %+v err=%v confirms=%t", st, err, s.ConfirmsFinish(73))
			}
			if tc.name == "contradictory duration" && st.Duration != 0 {
				t.Fatalf("conflicting duration was presented as authoritative: %+v", st)
			}
			assertNoDLNAFinish(t, s)
		})
	}
}

func TestIndependentDLNAPolicyToggleRequiresFreshPlaybackObservation(t *testing.T) {
	s, r := newAmbiguousFinishFixture(t, true)
	s.SetNearEndStopAsFinish(false)
	s.SetNearEndStopAsFinish(true)
	r.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
	st, err := s.Status(context.Background())
	if err != nil || st.IdleReason == "FINISHED" {
		t.Fatalf("toggle reused stale PLAYING evidence: %+v err=%v", st, err)
	}
	assertNoDLNAFinish(t, s)

	if err := s.Play(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.set("PLAYING", "OK", "00:00:08.000", "00:00:10.000", "")
	if st, err = s.Status(context.Background()); err != nil || st.PlayerState != "PLAYING" {
		t.Fatalf("fresh explicit playback observation=%+v err=%v", st, err)
	}
	r.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
	st, err = s.Status(context.Background())
	if err != nil || st.IdleReason != "FINISHED" {
		t.Fatalf("fresh playback was not eligible: %+v err=%v", st, err)
	}
}

func TestIndependentDLNANearEndEvidenceBoundsMicroclipsAndZero(t *testing.T) {
	for _, tc := range []struct {
		name     string
		position time.Duration
		duration time.Duration
		want     bool
	}{
		{name: "two-second zero", position: 0, duration: 2 * time.Second, want: false},
		{name: "two-second near end", position: 1900 * time.Millisecond, duration: 2 * time.Second, want: true},
		{name: "two-second early", position: 1500 * time.Millisecond, duration: 2 * time.Second, want: false},
		{name: "ten-second early", position: time.Second, duration: 10 * time.Second, want: false},
		{name: "implausible overshoot", position: 12 * time.Second, duration: 10 * time.Second, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nearEndEvidence(tc.position, tc.duration); got != tc.want {
				t.Fatalf("nearEndEvidence(%s, %s)=%t want %t", tc.position, tc.duration, got, tc.want)
			}
		})
	}
}
