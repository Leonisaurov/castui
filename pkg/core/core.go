package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
	"github.com/leonisauro/castui/internal/playback"
	"github.com/leonisauro/castui/internal/streaming"
)

// Core owns discovery registrations, the shared playback dispatcher and every
// session opened through it. Construction performs no discovery, credential
// access, network connection or listener startup.
type Core struct {
	scanMu  sync.Mutex
	mu      sync.Mutex
	lifeCtx context.Context
	cancel  context.CancelFunc
	openWG  sync.WaitGroup

	closed    bool
	closeDone chan struct{}
	closeErr  error
	devices   map[string]Device
	native    map[string]device.Device
	sessions  map[*sessionHandle]struct{}
	registry  *devicesvc.Service
	streaming *streaming.Service
	options   Options
}

// New composes built-in discovery and Cast/Roku/DLNA playback adapters.
// Network work begins only through an explicit Discover, Resolve or
// OpenPlayback call. Remote credential providers/connectors are deliberately
// not initialized in this first extraction slice.
func New(options Options) (*Core, error) {
	service, err := playback.NewService(options.DLNANearEndStopAsFinish)
	if err != nil {
		return nil, failure(CodeFailed, "compose playback")
	}
	lifeCtx, cancel := context.WithCancel(context.Background())
	return &Core{
		lifeCtx:   lifeCtx,
		cancel:    cancel,
		closeDone: make(chan struct{}),
		devices:   make(map[string]Device),
		native:    make(map[string]device.Device),
		sessions:  make(map[*sessionHandle]struct{}),
		registry:  devicesvc.New(nil),
		streaming: service,
		options:   options,
	}, nil
}

// Discover performs one explicit scan. Partial observations are returned with
// Complete=false even if their source implementation reports no aggregate
// error. Results are copied and sorted by opaque ID.
func (c *Core) Discover(ctx context.Context) (DiscoverySnapshot, error) {
	if ctx == nil {
		return DiscoverySnapshot{}, failure(CodeInvalid, "discover")
	}
	c.scanMu.Lock()
	defer c.scanMu.Unlock()
	if err := c.checkOpen("discover"); err != nil {
		return DiscoverySnapshot{}, err
	}
	ctx, cancel := c.scopedContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return DiscoverySnapshot{}, failure(CodeCanceled, "discover")
	}
	if c.options.Discover != nil {
		result, err := c.options.Discover(ctx)
		result = normalizeDiscovery(result)
		if err != nil || ctx.Err() != nil {
			result.Complete = false
			c.replaceDevices(result.Devices, nil)
			if ctx.Err() != nil {
				return result, failure(CodeCanceled, "discover")
			}
			return result, failure(CodeUnavailable, "discover")
		}
		c.replaceDevices(result.Devices, nil)
		return result, nil
	}

	var found []device.Device
	var registryErr bool
	complete, discoverErr := device.DiscoverProgressWithCompleteness(ctx, func(batch []device.Device) {
		found = device.MergeDiscoveredDevices(found, batch)
		observedAt := time.Now()
		for _, candidate := range batch {
			source := strings.TrimSpace(candidate.Source)
			if source == "" {
				source = "discovery"
			}
			if _, err := c.registry.RegisterObservation(device.Observation{
				Source: source, Device: candidate.Physical(), ObservedAt: observedAt,
			}); err != nil {
				registryErr = true
			}
		}
	})
	result := DiscoverySnapshot{Devices: publicDevices(found), Complete: complete && discoverErr == nil && !registryErr}
	if registryErr {
		result.Complete = false
	}
	if err := c.checkOpen("discover"); err != nil {
		return result, err
	}
	c.replaceDevices(result.Devices, found)
	if ctx.Err() != nil {
		result.Complete = false
		return result, failure(CodeCanceled, "discover")
	}
	if discoverErr != nil || registryErr {
		if len(result.Devices) == 0 {
			return result, failure(CodeUnavailable, "discover")
		}
		// Partial observations remain useful; their incompleteness is carried
		// in the result and no source's error text escapes this API.
		result.Complete = false
		return result, nil
	}
	return result, nil
}

// Resolve explicitly performs the built-in selector lookup and retains the
// resulting verified discovery record for a subsequent OpenPlayback call.
func (c *Core) Resolve(ctx context.Context, selector string) (Device, error) {
	if ctx == nil || strings.TrimSpace(selector) == "" {
		return Device{}, failure(CodeInvalid, "resolve")
	}
	c.scanMu.Lock()
	defer c.scanMu.Unlock()
	if err := c.checkOpen("resolve"); err != nil {
		return Device{}, err
	}
	ctx, cancel := c.scopedContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return Device{}, failure(CodeCanceled, "resolve")
	}
	resolved, err := device.Resolve(ctx, selector)
	if err != nil {
		if ctx.Err() != nil {
			return Device{}, failure(CodeCanceled, "resolve")
		}
		return Device{}, failure(CodeNotFound, "resolve")
	}
	p := publicDevice(resolved.Physical())
	if _, err := c.registry.RegisterObservation(device.Observation{
		Source: "resolve", Device: resolved.Physical(), ObservedAt: time.Now(),
	}); err != nil {
		return Device{}, failure(CodeFailed, "register discovery")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Device{}, failure(CodeClosed, "resolve")
	}
	c.devices[p.ID] = p
	c.native[p.ID] = resolved
	return p, nil
}

// OpenPlayback opens one explicitly selected device's advertised playback
// capability. It does not probe any other endpoint after a connector failure.
func (c *Core) OpenPlayback(ctx context.Context, deviceID string) (PlaybackSession, error) {
	if ctx == nil || strings.TrimSpace(deviceID) == "" {
		return nil, failure(CodeInvalid, "open playback")
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, failure(CodeClosed, "open playback")
	}
	selected, ok := c.devices[deviceID]
	native, hasNative := c.native[deviceID]
	if !ok {
		c.mu.Unlock()
		return nil, failure(CodeNotFound, "open playback")
	}
	if !selected.Capabilities.Playback {
		c.mu.Unlock()
		return nil, failure(CodeUnsupported, "open playback")
	}
	c.openWG.Add(1)
	c.mu.Unlock()
	defer c.openWG.Done()
	sessionCtx, finishOpen, cancelSession := c.sessionContext(ctx)
	if sessionCtx.Err() != nil {
		_ = finishOpen(false)
		return nil, failure(CodeCanceled, "open playback")
	}

	var opened PlaybackSession
	var err error
	if c.options.OpenPlayback != nil {
		opened, err = c.options.OpenPlayback(sessionCtx, selected)
	} else if hasNative {
		var session streaming.Session
		session, _, err = playback.Open(sessionCtx, c.streaming, native)
		if err == nil {
			opened = &streamingHandle{inner: session}
		}
	} else {
		_ = finishOpen(false)
		return nil, failure(CodeUnavailable, "open playback")
	}
	if err != nil {
		wasCanceled := sessionCtx.Err() != nil
		_ = finishOpen(false)
		if wasCanceled {
			return nil, failure(CodeCanceled, "open playback")
		}
		return nil, operationError("open playback", err)
	}
	if opened == nil {
		_ = finishOpen(false)
		return nil, failure(CodeUnavailable, "open playback")
	}
	if err := finishOpen(true); err != nil {
		cancelSession()
		_ = opened.Close()
		return nil, err
	}

	handle := &sessionHandle{owner: c, inner: opened, cancelLife: cancelSession}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = handle.Close()
		return nil, failure(CodeClosed, "open playback")
	}
	c.sessions[handle] = struct{}{}
	c.mu.Unlock()
	return handle, nil
}

// Close is idempotent. Concurrent and later callers wait for the single
// teardown and receive its same result. It prevents new operations, closes all
// owned playback sessions and then closes the independent device lifecycle.
func (c *Core) Close() error {
	c.mu.Lock()
	if c.closed {
		done := c.closeDone
		c.mu.Unlock()
		if done != nil {
			<-done
		}
		c.mu.Lock()
		err := c.closeErr
		c.mu.Unlock()
		return err
	}
	c.closed = true
	if c.closeDone == nil {
		c.closeDone = make(chan struct{})
	}
	done := c.closeDone
	c.cancel()
	sessions := make([]*sessionHandle, 0, len(c.sessions))
	for session := range c.sessions {
		sessions = append(sessions, session)
	}
	c.mu.Unlock()
	// Discovery and resolution use caller contexts linked to the core lifecycle.
	// Wait for canceled in-flight scans before releasing the registry.
	c.scanMu.Lock()
	c.scanMu.Unlock()
	c.openWG.Wait()

	failed := false
	for _, session := range sessions {
		if err := session.Close(); err != nil {
			failed = true
		}
	}
	if err := c.registry.CloseAll(); err != nil {
		failed = true
	}
	var closeErr error
	if failed {
		closeErr = failure(CodeFailed, "close")
	}
	c.mu.Lock()
	c.closeErr = closeErr
	close(done)
	c.mu.Unlock()
	return closeErr
}

func (c *Core) checkOpen(operation string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return failure(CodeClosed, operation)
	}
	return nil
}

func (c *Core) scopedContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(c.lifeCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// sessionContext links request cancellation only until OpenPlayback has
// successfully returned. The opened adapter's poller/session lifetime then
// remains bound to Core and PlaybackSession.Close, not to the caller's short
// request context.
func (c *Core) sessionContext(request context.Context) (context.Context, func(bool) error, context.CancelFunc) {
	sessionCtx, cancelSession := context.WithCancel(c.lifeCtx)
	requestDone := make(chan struct{})
	stopRequest := context.AfterFunc(request, func() {
		cancelSession()
		close(requestDone)
	})
	finish := func(opened bool) error {
		if !opened {
			if !stopRequest() {
				<-requestDone
			}
			cancelSession()
			return nil
		}
		if !stopRequest() {
			<-requestDone
		}
		if request.Err() != nil || sessionCtx.Err() != nil {
			cancelSession()
			return failure(CodeCanceled, "open playback")
		}
		return nil
	}
	return sessionCtx, finish, cancelSession
}

func (c *Core) replaceDevices(public []Device, native []device.Device) {
	devices := make(map[string]Device, len(public))
	for _, item := range public {
		devices[item.ID] = item
	}
	nativeByID := make(map[string]device.Device, len(native))
	for _, item := range native {
		id := publicDevice(item.Physical()).ID
		nativeByID[id] = item
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.devices = devices
	c.native = nativeByID
}

func normalizeDiscovery(in DiscoverySnapshot) DiscoverySnapshot {
	seen := make(map[string]bool, len(in.Devices))
	out := make([]Device, 0, len(in.Devices))
	for _, item := range in.Devices {
		item.ID = strings.TrimSpace(item.ID)
		if item.ID == "" || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return DiscoverySnapshot{Devices: out, Complete: in.Complete}
}

func publicDevices(found []device.Device) []Device {
	out := make([]Device, 0, len(found))
	for _, item := range found {
		out = append(out, publicDevice(item.Physical()))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func publicDevice(p device.PhysicalDevice) Device {
	var caps DeviceCapabilities
	for _, capability := range p.Capabilities {
		switch capability.Kind {
		case device.CapStreaming, device.CapCastStreaming, device.CapMediaPlayback:
			caps.Playback = true
		case device.CapRemoteControl:
			caps.RemoteControl = true
		}
	}
	kind := KindUnknown
	switch p.Type {
	case device.TypeTelevision:
		kind = KindTelevision
	case device.TypeReceiver:
		kind = KindReceiver
	case device.TypeStreamingBox:
		kind = KindStreamingBox
	case device.TypeSpeaker:
		kind = KindSpeaker
	}
	return Device{
		ID: opaqueID(p.ID), Name: p.PreferredName(), Model: p.Model,
		Kind: kind, Provisional: p.Provisional(), Capabilities: caps,
	}
}

func opaqueID(internalID string) string {
	sum := sha256.Sum256([]byte(internalID))
	return "device_" + hex.EncodeToString(sum[:])
}

func mapCapabilities(in streaming.Capabilities) PlaybackCapabilities {
	return PlaybackCapabilities{LoadLocal: in.LoadLocal, LoadURL: in.LoadURL, Play: in.Play, Pause: in.Pause, Stop: in.Stop, Seek: in.Seek, Status: in.Status}
}

func mapState(in streaming.State) PlaybackState {
	return PlaybackState{
		PositionUnknown: in.PositionUnknown, Stale: in.Stale,
		PositionProjected: in.PositionProjected, SeekRecoveryUncertain: in.SeekRecoveryUncertain,
		PlayerState: in.PlayerState, NaturalEnd: in.IdleReason == "FINISHED",
		HasError:   in.ErrorMessage != "" || in.ErrorCode != 0,
		MediaTitle: in.MediaTitle, Position: in.Position, ObservedPosition: in.ObservedPosition,
		Duration: in.Duration, LoadGeneration: in.LoadGeneration, UpdatedAt: in.UpdatedAt,
	}
}
