package dlna

import (
	"context"
	"testing"
	"time"
)

func TestIndependentDLNASeekToEndRequiresFreshPlaybackEvidence(t *testing.T) {
	s, renderer := newAmbiguousFinishFixture(t, true)
	renderer.set("PLAYING", "OK", "00:00:01.000", "00:00:10.000", "")
	if state, err := s.Status(context.Background()); err != nil || state.PlayerState != "PLAYING" {
		t.Fatalf("pre-seek owned playback sample=%+v err=%v", state, err)
	}
	if err := s.Seek(context.Background(), 10*time.Second); err != nil {
		t.Fatal(err)
	}
	renderer.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
	state, err := s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.IdleReason == "FINISHED" || s.ConfirmsFinish(73) {
		t.Fatalf("seek-to-end reused pre-seek playback proof: state=%+v confirms=%v", state, s.ConfirmsFinish(73))
	}
	assertNoDLNAFinish(t, s)

	if err := s.Play(context.Background()); err != nil {
		t.Fatal(err)
	}
	renderer.set("PLAYING", "OK", "00:00:09.000", "00:00:10.000", "")
	if state, err := s.Status(context.Background()); err != nil || state.PlayerState != "PLAYING" {
		t.Fatalf("post-seek explicit playback sample=%+v err=%v", state, err)
	}
	renderer.set("PLAYING", "OK", "00:00:09.500", "00:00:10.000", "")
	if state, err := s.Status(context.Background()); err != nil || state.PlayerState != "PLAYING" {
		t.Fatalf("post-seek advancing playback sample=%+v err=%v", state, err)
	}
	renderer.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
	state, err = s.Status(context.Background())
	if err != nil || state.IdleReason != "FINISHED" {
		t.Fatalf("fresh post-seek playback did not qualify natural finish: state=%+v confirms=%v err=%v", state, s.ConfirmsFinish(73), err)
	}
	if got := waitForDLNAFinish(t, s, 73); got != 1 || !s.ConfirmsFinish(73) {
		t.Fatalf("fresh post-seek finish event count=%d confirmed=%v", got, s.ConfirmsFinish(73))
	}
}
