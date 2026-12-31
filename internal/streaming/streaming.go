// Package streaming defines the protocol-independent playback contract.
package streaming

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const CapabilityMediaPlayback = "media_playback"

// ErrLoadRejected marks a definitive negative receiver response or an attempt
// known not to have reached the receiver. Transport errors are not rejection.
var ErrLoadRejected = errors.New("load rejected")

// Media is a source and the metadata needed to describe it to a renderer.
// Bitrate is bytes per second, as expected by UPnP DIDL-Lite.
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
	// LoadGeneration is an opaque sender-local identity copied to all status
	// and terminal events for this particular Load. It is never persisted.
	LoadGeneration uint64
}

// State is the normalized playback snapshot shared by all transports.
type State struct {
	PositionUnknown, Stale bool
	ObservedPosition       time.Duration
	PositionProjected      bool
	// SeekRecoveryUncertain means the receiver sample is fresh and visible, but
	// the last seek could not be reconciled safely with its requested target.
	// It is distinct from PositionUnknown: the sample itself may be known.
	SeekRecoveryUncertain bool
	LoadGeneration        uint64
	PlayerState           string
	IdleReason            string
	ErrorMessage          string
	MediaTitle            string
	Position              time.Duration
	Duration              time.Duration
	MediaSessionID        int
	ErrorCode             int
	UpdatedAt             time.Time
}

// EventType classifies asynchronous playback notifications.
type EventType int

const (
	EventStatus EventType = iota
	EventFinished
	EventFailed
	EventDisconnected
)

func (t EventType) String() string {
	switch t {
	case EventStatus:
		return "status"
	case EventFinished:
		return "finished"
	case EventFailed:
		return "failed"
	case EventDisconnected:
		return "disconnected"
	default:
		return fmt.Sprintf("event(%d)", int(t))
	}
}

// Event is one asynchronous notification from a renderer.
type Event struct {
	Type  EventType
	State State
	Err   error
}

// Capabilities describes playback features verified or supported by a
// transport. An empty SupportedMIMETypes list means the transport does not
// publish a MIME allowlist; it does not promise that every codec will decode.
type Capabilities struct {
	LoadLocal           bool
	LoadURL             bool
	Play                bool
	Pause               bool
	Stop                bool
	Seek                bool
	Status              bool
	PushStatus          bool
	AutoAdvance         bool
	DLNAContentFeatures bool
	SupportedMIMETypes  []string
}

// SupportsMedia reports whether the source kind and MIME type are accepted
// by this transport's advertised playback capabilities.
func (c Capabilities) SupportsMedia(m Media) bool {
	if m.URL == "" || m.MIME == "" {
		return false
	}
	if m.Local && !c.LoadLocal || !m.Local && !c.LoadURL {
		return false
	}
	mimeType := strings.ToLower(strings.TrimSpace(strings.SplitN(m.MIME, ";", 2)[0]))
	for _, supported := range c.SupportedMIMETypes {
		supported = strings.ToLower(strings.TrimSpace(strings.SplitN(supported, ";", 2)[0]))
		if supported == "*/*" || supported == mimeType ||
			strings.HasSuffix(supported, "/*") && strings.HasPrefix(mimeType, strings.TrimSuffix(supported, "*")) {
			return true
		}
	}
	return len(c.SupportedMIMETypes) == 0
}

// Session owns one renderer playback connection. Close releases local
// resources; it is deliberately not synonymous with Stop.
type Session interface {
	Protocol() string
	Capabilities() Capabilities
	Load(context.Context, Media) error
	Play(context.Context) error
	Pause(context.Context) error
	Stop(context.Context) error
	Seek(context.Context, time.Duration) error
	Status(context.Context) (State, error)
	Snapshot(time.Time) State
	Events() <-chan Event
	Close() error
}

// Endpoint is a discovered playback capability. Metadata carries protocol
// descriptors such as the UPnP control URL; it is not identity evidence.
type Endpoint struct {
	Protocol string
	Host     string
	Port     int
	Metadata map[string]string
}

func (e Endpoint) Addr() string {
	if e.Port == 0 {
		return e.Host
	}
	return net.JoinHostPort(e.Host, strconv.Itoa(e.Port))
}

// Target groups the streaming endpoints belonging to one physical device.
type Target struct {
	ID        string
	Name      string
	Endpoints []Endpoint
}

// Connector creates a session for one endpoint without guessing another
// transport when connection fails.
type Connector func(context.Context, Target, Endpoint) (Session, error)

// Service dispatches playback by the advertised endpoint protocol.
// Tabs remain the owners of opened sessions and close them independently.
type Service struct {
	mu         sync.RWMutex
	connectors map[string]Connector
}

func New() *Service { return &Service{connectors: make(map[string]Connector)} }

func (s *Service) Register(protocol string, connector Connector) error {
	protocol = strings.TrimSpace(protocol)
	if protocol == "" || connector == nil {
		return errors.New("streaming connector requires protocol and implementation")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.connectors[protocol]; exists {
		return fmt.Errorf("streaming connector already registered for %q", protocol)
	}
	s.connectors[protocol] = connector
	return nil
}

// Protocols reports the registered protocols represented by target, in
// deterministic order. It does not probe or connect to a device.
func (s *Service) Protocols(target Target) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := make(map[string]bool)
	var protocols []string
	for _, endpoint := range target.Endpoints {
		if endpoint.Protocol != "" && endpoint.Host != "" && s.connectors[endpoint.Protocol] != nil && !seen[endpoint.Protocol] {
			seen[endpoint.Protocol] = true
			protocols = append(protocols, endpoint.Protocol)
		}
	}
	sort.Strings(protocols)
	return protocols
}

// Open selects the first registered playback endpoint in target order and
// returns it with the session so callers can bind local media to that route.
func (s *Service) Open(ctx context.Context, target Target) (Session, Endpoint, error) {
	for _, endpoint := range target.Endpoints {
		if endpoint.Protocol == "" || endpoint.Host == "" {
			continue
		}
		s.mu.RLock()
		connector := s.connectors[endpoint.Protocol]
		s.mu.RUnlock()
		if connector == nil {
			continue
		}
		session, err := connector(ctx, target, endpoint)
		if err != nil {
			return nil, Endpoint{}, fmt.Errorf("connect %s streaming: %w", endpoint.Protocol, err)
		}
		if session == nil {
			return nil, Endpoint{}, fmt.Errorf("%s streaming connector returned a nil session", endpoint.Protocol)
		}
		protocol := session.Protocol()
		if protocol != endpoint.Protocol {
			_ = session.Close()
			return nil, Endpoint{}, fmt.Errorf("%s streaming connector returned protocol %q", endpoint.Protocol, protocol)
		}
		caps := session.Capabilities()
		if !caps.LoadLocal && !caps.LoadURL {
			_ = session.Close()
			return nil, Endpoint{}, fmt.Errorf("%s streaming endpoint cannot load media", endpoint.Protocol)
		}
		return session, endpoint, nil
	}
	return nil, Endpoint{}, fmt.Errorf("device %q has no registered media-playback endpoint", target.ID)
}

// ProgressAt projects one receiver sample for display. Never feed the
// projection back into the sample, history confirmation or end detection.
func (s State) ProgressAt(now time.Time) State {
	if !s.PositionProjected {
		s.ObservedPosition = s.Position
	}
	s.Position = s.ObservedPosition
	if s.PlayerState == "PLAYING" && !s.UpdatedAt.IsZero() && !s.PositionUnknown {
		age := max(time.Duration(0), now.Sub(s.UpdatedAt))
		const horizon = 7 * time.Second
		s.Stale = age > horizon
		s.Position += min(age, horizon)
	}
	s.Position = max(0, s.Position)
	if s.Duration > 0 {
		s.Position = min(s.Duration, s.Position)
	}
	s.PositionProjected = true
	return s
}
