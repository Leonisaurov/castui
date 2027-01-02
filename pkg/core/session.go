package core

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/streaming"
)

type streamingHandle struct{ inner streaming.Session }

func (h *streamingHandle) Capabilities() PlaybackCapabilities {
	return mapCapabilities(h.inner.Capabilities())
}

func (h *streamingHandle) Load(ctx context.Context, media Media) error {
	return h.load(ctx, media, 0)
}

func (h *streamingHandle) load(ctx context.Context, media Media, generation uint64) error {
	if ctx == nil {
		return failure(CodeInvalid, "load")
	}
	return operationError("load", h.inner.Load(ctx, streaming.Media{
		URL: media.URL, MIME: media.MIME, Title: media.Title, StartAt: media.StartAt,
		Size: media.Size, Duration: media.Duration, Bitrate: media.Bitrate,
		Width: media.Width, Height: media.Height, Local: media.Local,
		LoadGeneration: generation,
	}))
}

func (h *streamingHandle) Play(ctx context.Context) error {
	if ctx == nil {
		return failure(CodeInvalid, "play")
	}
	return operationError("play", h.inner.Play(ctx))
}

func (h *streamingHandle) Pause(ctx context.Context) error {
	if ctx == nil {
		return failure(CodeInvalid, "pause")
	}
	return operationError("pause", h.inner.Pause(ctx))
}

func (h *streamingHandle) Stop(ctx context.Context) error {
	if ctx == nil {
		return failure(CodeInvalid, "stop")
	}
	return operationError("stop", h.inner.Stop(ctx))
}

func (h *streamingHandle) Seek(ctx context.Context, position time.Duration) error {
	if ctx == nil {
		return failure(CodeInvalid, "seek")
	}
	return operationError("seek", h.inner.Seek(ctx, position))
}

func (h *streamingHandle) Status(ctx context.Context) (PlaybackState, error) {
	if ctx == nil {
		return PlaybackState{}, failure(CodeInvalid, "status")
	}
	state, err := h.inner.Status(ctx)
	return mapState(state), operationError("status", err)
}

func (h *streamingHandle) Snapshot(now time.Time) PlaybackState {
	return mapState(h.inner.Snapshot(now))
}

func (h *streamingHandle) Close() error {
	return operationError("close session", h.inner.Close())
}

type sessionHandle struct {
	owner          *Core
	inner          PlaybackSession
	cancelLife     context.CancelFunc
	nextGeneration uint64
	once           sync.Once
	err            error
	opMu           sync.Mutex
}

func (h *sessionHandle) withOpen(parent context.Context, operation string, fn func(context.Context) error) error {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	if err := h.owner.checkOpen(operation); err != nil {
		return err
	}
	h.owner.mu.Lock()
	_, owned := h.owner.sessions[h]
	h.owner.mu.Unlock()
	if !owned {
		return failure(CodeClosed, operation)
	}
	ctx, cancel := h.owner.scopedContext(parent)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return operationError(operation, err)
	}
	return operationError(operation, fn(ctx))
}

func (h *sessionHandle) Capabilities() PlaybackCapabilities {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	if !h.isOwned() {
		return PlaybackCapabilities{}
	}
	return h.inner.Capabilities()
}

func (h *sessionHandle) Load(ctx context.Context, media Media) error {
	if ctx == nil {
		return failure(CodeInvalid, "load")
	}
	caps := h.Capabilities()
	if media.URL == "" || media.MIME == "" {
		return failure(CodeInvalid, "load")
	}
	if media.Local && !caps.LoadLocal || !media.Local && !caps.LoadURL {
		return failure(CodeUnsupported, "load")
	}
	return h.withOpen(ctx, "load", func(ctx context.Context) error {
		h.nextGeneration++
		if h.nextGeneration == 0 {
			h.nextGeneration++
		}
		if native, ok := h.inner.(*streamingHandle); ok {
			return native.load(ctx, media, h.nextGeneration)
		}
		return h.inner.Load(ctx, media)
	})
}

func (h *sessionHandle) Play(ctx context.Context) error {
	if ctx == nil {
		return failure(CodeInvalid, "play")
	}
	if !h.Capabilities().Play {
		return failure(CodeUnsupported, "play")
	}
	return h.withOpen(ctx, "play", func(ctx context.Context) error { return h.inner.Play(ctx) })
}

func (h *sessionHandle) Pause(ctx context.Context) error {
	if ctx == nil {
		return failure(CodeInvalid, "pause")
	}
	if !h.Capabilities().Pause {
		return failure(CodeUnsupported, "pause")
	}
	return h.withOpen(ctx, "pause", func(ctx context.Context) error { return h.inner.Pause(ctx) })
}

func (h *sessionHandle) Stop(ctx context.Context) error {
	if ctx == nil {
		return failure(CodeInvalid, "stop")
	}
	if !h.Capabilities().Stop {
		return failure(CodeUnsupported, "stop")
	}
	return h.withOpen(ctx, "stop", func(ctx context.Context) error { return h.inner.Stop(ctx) })
}

func (h *sessionHandle) Seek(ctx context.Context, position time.Duration) error {
	if ctx == nil {
		return failure(CodeInvalid, "seek")
	}
	if position < 0 {
		return failure(CodeInvalid, "seek")
	}
	if !h.Capabilities().Seek {
		return failure(CodeUnsupported, "seek")
	}
	return h.withOpen(ctx, "seek", func(ctx context.Context) error { return h.inner.Seek(ctx, position) })
}

func (h *sessionHandle) Status(ctx context.Context) (PlaybackState, error) {
	if ctx == nil {
		return PlaybackState{}, failure(CodeInvalid, "status")
	}
	var state PlaybackState
	err := h.withOpen(ctx, "status", func(ctx context.Context) error {
		var err error
		state, err = h.inner.Status(ctx)
		return err
	})
	return state, err
}

func (h *sessionHandle) Snapshot(now time.Time) PlaybackState {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	if !h.isOwned() {
		return PlaybackState{}
	}
	return h.inner.Snapshot(now)
}

func (h *sessionHandle) Close() error {
	h.once.Do(func() {
		h.opMu.Lock()
		defer h.opMu.Unlock()
		if h.cancelLife != nil {
			h.cancelLife()
		}
		h.err = operationError("close session", h.inner.Close())
		h.owner.mu.Lock()
		delete(h.owner.sessions, h)
		h.owner.mu.Unlock()
	})
	return h.err
}

func (h *sessionHandle) isOwned() bool {
	if h.owner.checkOpen("session") != nil {
		return false
	}
	h.owner.mu.Lock()
	defer h.owner.mu.Unlock()
	_, ok := h.owner.sessions[h]
	return ok
}

func operationError(operation string, err error) error {
	if err == nil {
		return nil
	}
	var coreErr *Error
	if errors.As(err, &coreErr) {
		return failure(coreErr.Code, operation)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return failure(CodeCanceled, operation)
	}
	return failure(CodeFailed, operation)
}
