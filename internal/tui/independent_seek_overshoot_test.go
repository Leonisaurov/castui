package tui

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/roku"
	"github.com/leonisauro/castui/internal/streaming"
)

func newOwnedSeekFixtureSession(t *testing.T, f *seekECPFixture, generation uint64, start, duration time.Duration) *roku.Session {
	t.Helper()
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client := roku.NewClient("127.0.0.1", roku.ECPPort)
	client.BaseURL = server.URL
	session, err := roku.NewSessionClient(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/seek.mp4", MIME: "video/mp4", LoadGeneration: generation}); err != nil {
		t.Fatal(err)
	}
	session.SetDuration(duration)
	deadline := time.Now().Add(2 * time.Second)
	for {
		state := session.Snapshot(time.Now())
		if state.PlayerState == "PLAYING" && state.LoadGeneration == generation {
			return session
		}
		if time.Now().After(deadline) {
			t.Fatalf("fixture did not confirm owned PLAYING: %+v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestIndependentRokuOvershootNotConfirmedProgress(t *testing.T) {
	for _, tt := range []struct {
		name, key             string
		start, target, actual time.Duration
	}{
		{"forward", "Fwd", 10 * time.Second, 40 * time.Second, 90 * time.Second},
		{"reverse", "Rev", 90 * time.Second, 60 * time.Second, 10 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &seekECPFixture{state: "play", position: tt.start, duration: 100 * time.Second,
				failSeekKey: tt.key, failSeekStatus: 502, postOverrideKey: tt.key, postOverrideAt: 1,
				postOverridePos: tt.actual, postOverrideState: "pause"}
			session := newOwnedSeekFixtureSession(t, f, 91, tt.start, 100*time.Second)
			err := session.Seek(context.Background(), tt.target)
			state := session.Snapshot(time.Now())
			keys := f.keys()
			t.Logf("from=%s target=%s receiver=%s seek_error=%v commands=%v final_state=%s unknown=%t uncertain=%t",
				tt.start, tt.target, state.Position, err, keys, state.PlayerState, state.PositionUnknown, state.SeekRecoveryUncertain)
			if err == nil || countSeekKey(keys, tt.key) != 1 || countSeekKey(keys, "Play") != 0 {
				t.Fatalf("overshoot authorized recovery: err=%v commands=%v", err, keys)
			}
			if state.Position != tt.actual || state.PositionUnknown || state.PlayerState != "PAUSED" || !state.SeekRecoveryUncertain {
				t.Fatalf("fresh overshoot observation was not preserved as uncertain: %+v", state)
			}
		})
	}
}

func TestRokuAcknowledgedOvershootStopsWithoutCorrectionOrRecovery(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second,
		postOverrideKey: "Fwd", postOverrideAt: 3, postOverridePos: 60 * time.Second, postOverrideState: "pause"}
	session := newOwnedSeekFixtureSession(t, f, 92, 10*time.Second, 100*time.Second)
	err := session.Seek(context.Background(), 40*time.Second)
	state, keys := session.Snapshot(time.Now()), f.keys()
	if err == nil || countSeekKey(keys, "Fwd") != 3 || countSeekKey(keys, "Rev") != 0 || countSeekKey(keys, "Play") != 0 {
		t.Fatalf("acknowledged overshoot caused correction/recovery: err=%v commands=%v", err, keys)
	}
	if state.Position != 60*time.Second || state.PositionUnknown || state.PlayerState != "PAUSED" || !state.SeekRecoveryUncertain {
		t.Fatalf("overshoot sample not preserved: %+v", state)
	}
}

func TestRokuBudgetExhaustionDoesNotResumeOrClaimSuccess(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second, seekStep: 5 * time.Second}
	session := newOwnedSeekFixtureSession(t, f, 93, 10*time.Second, 100*time.Second)
	err := session.Seek(context.Background(), 80*time.Second)
	state, keys := session.Snapshot(time.Now()), f.keys()
	if err == nil || !strings.Contains(err.Error(), "presupuesto") || countSeekKey(keys, "Fwd") != 7 || countSeekKey(keys, "Play") != 0 {
		t.Fatalf("budget exhaustion reported success or resumed: err=%v commands=%v", err, keys)
	}
	if state.Position != 45*time.Second || state.PositionUnknown || state.PlayerState != "PAUSED" || !state.SeekRecoveryUncertain {
		t.Fatalf("budget exhaustion lost fresh observed position/state: %+v", state)
	}
}

func TestRokuDefiniteSeekRefusalDoesNotAttemptRecovery(t *testing.T) {
	f := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second,
		failSeekKey: "Fwd", failSeekStatus: 403}
	session := newOwnedSeekFixtureSession(t, f, 94, 10*time.Second, 100*time.Second)
	err := session.Seek(context.Background(), 40*time.Second)
	state, keys := session.Snapshot(time.Now()), f.keys()
	if err == nil || countSeekKey(keys, "Fwd") != 1 || countSeekKey(keys, "Play") != 0 {
		t.Fatalf("definite refusal triggered recovery: err=%v commands=%v", err, keys)
	}
	if state.ObservedPosition != 10*time.Second || state.PositionUnknown || state.PlayerState != "PLAYING" || state.SeekRecoveryUncertain {
		t.Fatalf("definite refusal corrupted the last confirmed state: %+v", state)
	}
}

func TestProgressLabelDistinguishesKnownSeekRecoveryUncertainty(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.state = streaming.State{PlayerState: "PAUSED", Position: 90 * time.Second, Duration: 100 * time.Second,
		UpdatedAt: time.Now(), SeekRecoveryUncertain: true}
	tb.observed = tb.state
	label := m.progressLabel(tb)
	if !strings.Contains(label, "TV "+formatDuration(90*time.Second)) || !strings.Contains(label, "recuperación incierta") || !strings.Contains(label, "r consultar TV") || strings.Contains(label, "Posición desconocida") {
		t.Fatalf("known receiver sample was hidden or mislabeled: %q", label)
	}
	tb.state.PositionUnknown = true
	label = m.progressLabel(tb)
	if !strings.Contains(label, "Posición desconocida") || !strings.Contains(label, "recuperación incierta") || !strings.Contains(label, "r consultar TV") {
		t.Fatalf("unknown sample and recovery uncertainty were conflated: %q", label)
	}
}
