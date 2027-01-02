// Package core exposes CastUI's first presentation-neutral device and
// playback API. Its values intentionally omit network endpoints, protocol
// names, credentials, media URLs and terminal types.
package core

import (
	"context"
	"errors"
	"time"
)

// ErrorCode is a stable, presentation-neutral category. Adapter error text is
// not included in Error so tokens, endpoints and protocol internals cannot
// leak through logs or UI messages by accident.
type ErrorCode string

const (
	CodeInvalid     ErrorCode = "invalid"
	CodeNotFound    ErrorCode = "not_found"
	CodeUnsupported ErrorCode = "unsupported"
	CodeUnavailable ErrorCode = "unavailable"
	CodeCanceled    ErrorCode = "canceled"
	CodeClosed      ErrorCode = "closed"
	CodeFailed      ErrorCode = "failed"
)

var (
	ErrInvalid     = errors.New("castui core: invalid")
	ErrNotFound    = errors.New("castui core: not found")
	ErrUnsupported = errors.New("castui core: unsupported")
	ErrUnavailable = errors.New("castui core: unavailable")
	ErrCanceled    = errors.New("castui core: canceled")
	ErrClosed      = errors.New("castui core: closed")
	ErrFailed      = errors.New("castui core: failed")
)

// Error has a fixed safe string and supports errors.Is against the exported
// category sentinels. It never retains an adapter error or its sensitive text.
type Error struct {
	Code      ErrorCode
	Operation string
}

func (e *Error) Error() string {
	if e == nil {
		return "castui core: error"
	}
	if e.Operation == "" {
		return "castui core: " + string(e.Code)
	}
	return "castui core: " + e.Operation + ": " + string(e.Code)
}

func (e *Error) Is(target error) bool {
	return e != nil && target == sentinel(e.Code)
}

func sentinel(code ErrorCode) error {
	switch code {
	case CodeInvalid:
		return ErrInvalid
	case CodeNotFound:
		return ErrNotFound
	case CodeUnsupported:
		return ErrUnsupported
	case CodeUnavailable:
		return ErrUnavailable
	case CodeCanceled:
		return ErrCanceled
	case CodeClosed:
		return ErrClosed
	case CodeFailed:
		return ErrFailed
	default:
		return nil
	}
}

func failure(code ErrorCode, operation string) error {
	return &Error{Code: code, Operation: operation}
}

// DeviceKind is a protocol-independent class.
type DeviceKind string

const (
	KindTelevision   DeviceKind = "television"
	KindReceiver     DeviceKind = "receiver"
	KindStreamingBox DeviceKind = "streaming_box"
	KindSpeaker      DeviceKind = "speaker"
	KindUnknown      DeviceKind = "unknown"
)

// DeviceCapabilities is a value snapshot of capabilities observed in the
// current discovery result; callers may copy it freely. It is not a promise
// that an endpoint will remain reachable or accept a particular operation.
type DeviceCapabilities struct {
	Playback      bool
	RemoteControl bool
}

// Device is a presentation-neutral snapshot. ID is opaque and stable for the
// lifetime of the identity record; it is not a protocol serial or endpoint.
type Device struct {
	ID           string
	Name         string
	Model        string
	Kind         DeviceKind
	Provisional  bool
	Capabilities DeviceCapabilities
}

// DiscoverySnapshot keeps source coverage separate from useful observations.
// Complete=false with nil error means a partial scan returned usable devices.
type DiscoverySnapshot struct {
	Devices  []Device
	Complete bool
}

// DiscoverFunc lets a host provide a discovery implementation without
// coupling its consumer to CastUI internals. New and import are side-effect
// free; the function runs only when Discover is explicitly called.
type DiscoverFunc func(context.Context) (DiscoverySnapshot, error)

// PlaybackCapabilities is a value snapshot of controls accepted by the
// opened playback session.
type PlaybackCapabilities struct {
	LoadLocal bool
	LoadURL   bool
	Play      bool
	Pause     bool
	Stop      bool
	Seek      bool
	Status    bool
}

// Media describes a load request. URL is input-only and is never copied into
// a state snapshot or error string.
type Media struct {
	URL      string
	MIME     string
	Title    string
	StartAt  time.Duration
	Size     int64
	Duration time.Duration
	Bitrate  int64
	Width    int
	Height   int
	Local    bool
}

// PlaybackState is a receiver-facing, normalized state snapshot. It contains
// no endpoint, protocol or source URL.
type PlaybackState struct {
	PositionUnknown       bool
	Stale                 bool
	PositionProjected     bool
	SeekRecoveryUncertain bool
	PlayerState           string
	NaturalEnd            bool
	HasError              bool
	MediaTitle            string
	Position              time.Duration
	ObservedPosition      time.Duration
	Duration              time.Duration
	LoadGeneration        uint64
	UpdatedAt             time.Time
}

// PlaybackSession is one independently owned playback connection. Close
// releases the connection; it does not mean Stop.
type PlaybackSession interface {
	Capabilities() PlaybackCapabilities
	Load(context.Context, Media) error
	Play(context.Context) error
	Pause(context.Context) error
	Stop(context.Context) error
	Seek(context.Context, time.Duration) error
	Status(context.Context) (PlaybackState, error)
	Snapshot(time.Time) PlaybackState
	Close() error
}

// PlaybackOpener is an explicit test/host injection point. Its constructor is
// never invoked implicitly by importing the package.
type PlaybackOpener func(context.Context, Device) (PlaybackSession, error)

// Options controls optional integration points. A nil Discover uses CastUI's
// built-in discovery on an explicit Discover call. A nil PlaybackOpener uses
// built-in Cast/Roku/DLNA playback for a device returned by built-in discovery.
// No credential provider is created by this first core slice.
type Options struct {
	Discover                DiscoverFunc
	OpenPlayback            PlaybackOpener
	DLNANearEndStopAsFinish func() bool
}
