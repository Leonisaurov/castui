package main_test

import (
	"context"
	"testing"
	"time"

	"github.com/leonisauro/castui/pkg/core"
)

func TestHeadlessConsumerUsesOnlyPublicCoreContracts(t *testing.T) {
	app, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			return core.DiscoverySnapshot{Complete: true, Devices: []core.Device{{
				ID: "synthetic-receiver", Name: "Fixture Receiver", Kind: core.KindReceiver,
				Capabilities: core.DeviceCapabilities{Playback: true},
			}}}, nil
		},
		OpenPlayback: func(context.Context, core.Device) (core.PlaybackSession, error) {
			return &fixtureSession{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	scan, err := app.Discover(context.Background())
	if err != nil || !scan.Complete || len(scan.Devices) != 1 {
		t.Fatalf("scan=%+v err=%v", scan, err)
	}
	session, err := app.OpenPlayback(context.Background(), scan.Devices[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Load(context.Background(), core.Media{URL: "fixture://synthetic/media", MIME: "video/mp4", Local: true}); err != nil {
		t.Fatal(err)
	}
	if err := session.Play(context.Background()); err != nil {
		t.Fatal(err)
	}
	state, err := session.Status(context.Background())
	if err != nil || state.PlayerState != "PLAYING" {
		t.Fatalf("state=%+v err=%v", state, err)
	}
}

type fixtureSession struct{ state core.PlaybackState }

func (*fixtureSession) Capabilities() core.PlaybackCapabilities {
	return core.PlaybackCapabilities{LoadLocal: true, Play: true, Status: true}
}
func (s *fixtureSession) Load(ctx context.Context, media core.Media) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.state.MediaTitle = media.Title
	return nil
}
func (s *fixtureSession) Play(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.state.PlayerState = "PLAYING"
	s.state.Position = 2 * time.Second
	return nil
}
func (*fixtureSession) Pause(context.Context) error                          { return nil }
func (*fixtureSession) Stop(context.Context) error                           { return nil }
func (*fixtureSession) Seek(context.Context, time.Duration) error            { return nil }
func (s *fixtureSession) Status(context.Context) (core.PlaybackState, error) { return s.state, nil }
func (s *fixtureSession) Snapshot(time.Time) core.PlaybackState              { return s.state }
func (*fixtureSession) Close() error                                         { return nil }
