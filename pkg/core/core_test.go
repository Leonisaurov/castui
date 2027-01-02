package core_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leonisauro/castui/pkg/core"
)

func TestConstructionIsSideEffectFreeAndCloseIsIdempotent(t *testing.T) {
	var scans, opens atomic.Int32
	app, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			scans.Add(1)
			return core.DiscoverySnapshot{}, nil
		},
		OpenPlayback: func(context.Context, core.Device) (core.PlaybackSession, error) {
			opens.Add(1)
			return newFakeSession(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if scans.Load() != 0 || opens.Load() != 0 {
		t.Fatalf("construction performed work: scans=%d opens=%d", scans.Load(), opens.Load())
	}
	native, err := core.New(core.Options{})
	if err != nil {
		t.Fatalf("built-in composition: %v", err)
	}
	if err := native.Close(); err != nil {
		t.Fatalf("built-in close: %v", err)
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	if err := app.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := app.Discover(context.Background()); !errors.Is(err, core.ErrClosed) {
		t.Fatalf("discover after close = %v", err)
	}
}

func TestPartialDiscoveryAndCopies(t *testing.T) {
	items := []core.Device{{ID: "opaque-a", Name: "Alpha", Capabilities: core.DeviceCapabilities{Playback: true}}}
	app, err := core.New(core.Options{Discover: func(context.Context) (core.DiscoverySnapshot, error) {
		return core.DiscoverySnapshot{Devices: items, Complete: false}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	got, err := app.Discover(context.Background())
	if err != nil || got.Complete || len(got.Devices) != 1 {
		t.Fatalf("partial result = %+v, %v", got, err)
	}
	got.Devices[0].Name = "caller mutation"
	items[0].Name = "provider mutation"
	again, err := app.Discover(context.Background())
	if err != nil || again.Devices[0].Name != "provider mutation" {
		t.Fatalf("provider snapshot was unexpectedly aliased: %+v, %v", again, err)
	}
}

func TestIndependentSessionsAndTypedSafeErrors(t *testing.T) {
	var mu sync.Mutex
	opened := map[string]*fakeSession{}
	app, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			return core.DiscoverySnapshot{Complete: true, Devices: []core.Device{
				{ID: "alpha", Name: "Alpha", Capabilities: core.DeviceCapabilities{Playback: true}},
				{ID: "beta", Name: "Beta", Capabilities: core.DeviceCapabilities{Playback: true}},
			}}, nil
		},
		OpenPlayback: func(_ context.Context, device core.Device) (core.PlaybackSession, error) {
			f := newFakeSession()
			mu.Lock()
			opened[device.ID] = f
			mu.Unlock()
			return f, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err := app.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	a, err := app.OpenPlayback(context.Background(), "alpha")
	if err != nil {
		t.Fatal(err)
	}
	b, err := app.OpenPlayback(context.Background(), "beta")
	if err != nil {
		t.Fatal(err)
	}
	secretURL := "http://127.0.0.1:9000/media?token=private-fixture"
	fail := errors.New("transport failed at " + secretURL)
	mu.Lock()
	opened["alpha"].loadErr = fmt.Errorf("wrapped: %w", fail)
	mu.Unlock()
	err = a.Load(context.Background(), core.Media{URL: secretURL, MIME: "video/mp4", Local: true})
	if err == nil || !errors.Is(err, core.ErrFailed) || strings.Contains(err.Error(), "private-fixture") {
		t.Fatalf("unsafe/untyped load error: %v", err)
	}
	if err := b.Load(context.Background(), core.Media{URL: "http://fixture.invalid/b.mp4", MIME: "video/mp4", Local: true}); err != nil {
		t.Fatal(err)
	}
	state, err := b.Status(context.Background())
	if err != nil || state.MediaTitle != "synthetic" {
		t.Fatalf("beta status = %+v, %v", state, err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	aCloses := opened["alpha"].closes
	mu.Unlock()
	if aCloses != 1 {
		t.Fatalf("Alpha close count = %d", aCloses)
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	bCloses := opened["beta"].closes
	mu.Unlock()
	if bCloses != 1 {
		t.Fatalf("Beta shutdown close count = %d", bCloses)
	}
	if _, err := b.Status(context.Background()); !errors.Is(err, core.ErrClosed) {
		t.Fatalf("status after shutdown = %v", err)
	}
}

func TestCanceledAndUnsupportedOperationsAreTyped(t *testing.T) {
	f := newFakeSession()
	f.caps.Seek = false
	app, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			return core.DiscoverySnapshot{Complete: true, Devices: []core.Device{{ID: "d", Capabilities: core.DeviceCapabilities{Playback: true}}}}, nil
		},
		OpenPlayback: func(context.Context, core.Device) (core.PlaybackSession, error) { return f, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	_, _ = app.Discover(context.Background())
	s, err := app.OpenPlayback(context.Background(), "d")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Seek(context.Background(), time.Second); !errors.Is(err, core.ErrUnsupported) {
		t.Fatalf("unsupported seek = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := app.Discover(ctx); !errors.Is(err, core.ErrCanceled) {
		t.Fatalf("canceled scan = %v", err)
	}
}

func TestTypedOpenErrorsStayTypedAndRawTextIsRedacted(t *testing.T) {
	app, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			return core.DiscoverySnapshot{Complete: true, Devices: []core.Device{{ID: "d", Capabilities: core.DeviceCapabilities{Playback: true}}}}, nil
		},
		OpenPlayback: func(context.Context, core.Device) (core.PlaybackSession, error) {
			return nil, errors.New("http://fixture.invalid/?token=must-not-escape")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	_, _ = app.Discover(context.Background())
	if _, err := app.OpenPlayback(context.Background(), "d"); err == nil || !errors.Is(err, core.ErrFailed) || strings.Contains(err.Error(), "must-not-escape") {
		t.Fatalf("raw opener error escaped: %v", err)
	}
	typed, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			return core.DiscoverySnapshot{Complete: true, Devices: []core.Device{{ID: "d", Capabilities: core.DeviceCapabilities{Playback: true}}}}, nil
		},
		OpenPlayback: func(context.Context, core.Device) (core.PlaybackSession, error) {
			return nil, &core.Error{Code: core.CodeUnsupported, Operation: "provider"}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer typed.Close()
	_, _ = typed.Discover(context.Background())
	if _, err := typed.OpenPlayback(context.Background(), "d"); !errors.Is(err, core.ErrUnsupported) {
		t.Fatalf("typed opener error lost: %v", err)
	}
}

func TestShutdownRacingOpenClosesLateSession(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	f := newFakeSession()
	app, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			return core.DiscoverySnapshot{Complete: true, Devices: []core.Device{{ID: "d", Capabilities: core.DeviceCapabilities{Playback: true}}}}, nil
		},
		OpenPlayback: func(ctx context.Context, _ core.Device) (core.PlaybackSession, error) {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return f, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = app.Discover(context.Background())
	openDone := make(chan error, 1)
	go func() { _, err := app.OpenPlayback(context.Background(), "d"); openDone <- err }()
	<-started
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-openDone; !errors.Is(err, core.ErrClosed) && !errors.Is(err, core.ErrCanceled) {
		t.Fatalf("racing open = %v", err)
	}
	if f.closeCount() != 1 {
		t.Fatalf("late session close count = %d", f.closeCount())
	}
}

type closeBarrierSession struct {
	*fakeSession
	entered    chan struct{}
	release    chan struct{}
	closeErr   error
	closeCalls atomic.Int32
}

func (f *closeBarrierSession) Close() error {
	f.closeCalls.Add(1)
	close(f.entered)
	<-f.release
	return f.closeErr
}

func TestConcurrentCoreCloseWaitsForSharedTeardownResult(t *testing.T) {
	f := &closeBarrierSession{
		fakeSession: newFakeSession(),
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
		closeErr:    errors.New("synthetic close failure"),
	}
	app, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			return core.DiscoverySnapshot{Complete: true, Devices: []core.Device{{ID: "d", Capabilities: core.DeviceCapabilities{Playback: true}}}}, nil
		},
		OpenPlayback: func(context.Context, core.Device) (core.PlaybackSession, error) { return f, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := app.OpenPlayback(context.Background(), "d"); err != nil {
		t.Fatal(err)
	}

	firstDone := make(chan error, 1)
	go func() { firstDone <- app.Close() }()
	<-f.entered

	secondDone := make(chan error, 1)
	go func() { secondDone <- app.Close() }()
	select {
	case err := <-secondDone:
		t.Fatalf("second Close returned before teardown finished: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	close(f.release)
	firstErr := <-firstDone
	secondErr := <-secondDone
	if !errors.Is(firstErr, core.ErrFailed) || !errors.Is(secondErr, core.ErrFailed) {
		t.Fatalf("close errors not shared: first=%v second=%v", firstErr, secondErr)
	}
	if calls := f.closeCalls.Load(); calls != 1 {
		t.Fatalf("session teardown called %d times, want 1", calls)
	}
	if err := app.Close(); !errors.Is(err, core.ErrFailed) {
		t.Fatalf("later Close did not retain teardown error: %v", err)
	}
}

func TestCoreCloseCancelsAndWaitsForDiscovery(t *testing.T) {
	started := make(chan struct{})
	app, err := core.New(core.Options{Discover: func(ctx context.Context) (core.DiscoverySnapshot, error) {
		close(started)
		<-ctx.Done()
		return core.DiscoverySnapshot{Complete: false}, ctx.Err()
	}})
	if err != nil {
		t.Fatal(err)
	}
	discoverDone := make(chan error, 1)
	go func() {
		_, err := app.Discover(context.Background())
		discoverDone <- err
	}()
	<-started
	closeDone := make(chan error, 1)
	go func() { closeDone <- app.Close() }()
	select {
	case err := <-discoverDone:
		if !errors.Is(err, core.ErrCanceled) && !errors.Is(err, core.ErrClosed) {
			t.Fatalf("discovery interrupted by Close returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not cancel the active discovery")
	}
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("successful discovery teardown returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not wait for discovery teardown")
	}
}

func TestShutdownCancelsInFlightSessionOperation(t *testing.T) {
	blocked := &blockingSession{started: make(chan struct{})}
	app, err := core.New(core.Options{
		Discover: func(context.Context) (core.DiscoverySnapshot, error) {
			return core.DiscoverySnapshot{Complete: true, Devices: []core.Device{{ID: "d", Capabilities: core.DeviceCapabilities{Playback: true}}}}, nil
		},
		OpenPlayback: func(context.Context, core.Device) (core.PlaybackSession, error) { return blocked, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = app.Discover(context.Background())
	session, err := app.OpenPlayback(context.Background(), "d")
	if err != nil {
		t.Fatal(err)
	}
	operationDone := make(chan error, 1)
	go func() {
		operationDone <- session.Load(context.Background(), core.Media{URL: "fixture://synthetic", MIME: "video/mp4", Local: true})
	}()
	<-blocked.started
	closeDone := make(chan error, 1)
	go func() { closeDone <- app.Close() }()
	select {
	case err := <-operationDone:
		if !errors.Is(err, core.ErrCanceled) && !errors.Is(err, core.ErrClosed) {
			t.Fatalf("operation cancellation = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not cancel an in-flight operation")
	}
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not complete after cancellation")
	}
	if blocked.closeCount() != 1 {
		t.Fatalf("session close count = %d", blocked.closeCount())
	}
}

type fakeSession struct {
	mu      sync.Mutex
	caps    core.PlaybackCapabilities
	loadErr error
	closes  int
	state   core.PlaybackState
}

type blockingSession struct {
	started   chan struct{}
	startOnce sync.Once
	closed    atomic.Int32
}

func (*blockingSession) Capabilities() core.PlaybackCapabilities {
	return core.PlaybackCapabilities{LoadLocal: true}
}
func (s *blockingSession) Load(ctx context.Context, _ core.Media) error {
	s.startOnce.Do(func() { close(s.started) })
	<-ctx.Done()
	return ctx.Err()
}
func (*blockingSession) Play(context.Context) error                { return nil }
func (*blockingSession) Pause(context.Context) error               { return nil }
func (*blockingSession) Stop(context.Context) error                { return nil }
func (*blockingSession) Seek(context.Context, time.Duration) error { return nil }
func (*blockingSession) Status(context.Context) (core.PlaybackState, error) {
	return core.PlaybackState{}, nil
}
func (*blockingSession) Snapshot(time.Time) core.PlaybackState { return core.PlaybackState{} }
func (s *blockingSession) Close() error                        { s.closed.Add(1); return nil }
func (s *blockingSession) closeCount() int32                   { return s.closed.Load() }

func newFakeSession() *fakeSession {
	return &fakeSession{caps: core.PlaybackCapabilities{LoadLocal: true, LoadURL: true, Play: true, Pause: true, Stop: true, Seek: true, Status: true}, state: core.PlaybackState{PlayerState: "PAUSED", MediaTitle: "synthetic", Position: 4 * time.Second, ObservedPosition: 4 * time.Second}}
}
func (f *fakeSession) Capabilities() core.PlaybackCapabilities {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.caps
}
func (f *fakeSession) Load(ctx context.Context, m core.Media) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loadErr != nil {
		return f.loadErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f.state.MediaTitle = m.Title
	if f.state.MediaTitle == "" {
		f.state.MediaTitle = "synthetic"
	}
	return nil
}
func (f *fakeSession) Play(context.Context) error                { return nil }
func (f *fakeSession) Pause(context.Context) error               { return nil }
func (f *fakeSession) Stop(context.Context) error                { return nil }
func (f *fakeSession) Seek(context.Context, time.Duration) error { return nil }
func (f *fakeSession) Status(context.Context) (core.PlaybackState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, nil
}
func (f *fakeSession) Snapshot(time.Time) core.PlaybackState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}
func (f *fakeSession) Close() error    { f.mu.Lock(); defer f.mu.Unlock(); f.closes++; return nil }
func (f *fakeSession) closeCount() int { f.mu.Lock(); defer f.mu.Unlock(); return f.closes }
