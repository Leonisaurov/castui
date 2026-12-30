package cast

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Media is one item to load on the receiver.
type Media struct {
	URL     string
	MIME    string
	Title   string
	StartAt time.Duration
}

// State is the media status as the receiver reported it (plus local
// extrapolation for the position).
type State struct {
	PlayerState    string
	IdleReason     string
	Position       time.Duration
	Duration       time.Duration
	MediaSessionID int
	ErrorCode      int
	UpdatedAt      time.Time
}

// EventType classifies pushes on the Events channel.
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

// Event is one asynchronous notification from the receiver.
type Event struct {
	Type  EventType
	State State
	Err   error
}

// mediaStatus is the interesting slice of one MEDIA_STATUS entry.
type mediaStatus struct {
	MediaSessionID    int     `json:"mediaSessionId"`
	PlayerState       string  `json:"playerState"` // IDLE/BUFFERING/PLAYING/PAUSED
	IdleReason        string  `json:"idleReason"`  // FINISHED/CANCELLED/ERROR/INTERRUPTED
	CurrentTime       float64 `json:"currentTime"`
	DetailedErrorCode int     `json:"detailedErrorCode"`
	Media             *struct {
		Duration float64 `json:"duration"`
	} `json:"media"`
}

// eventBuffer is large enough that a slow TUI never blocks the read loop;
// status events are coalesced if it does fill up.
const eventBuffer = 64

// Session drives the Default Media Receiver over one TLS connection. Status is
// served from pushed MEDIA_STATUS messages (with position extrapolation),
// refreshed with GET_STATUS when the cache goes stale.
type Session struct {
	c           *conn
	sessionID   string // receiver app session, for LOAD
	transportID string // destination for media-namespace messages

	mu             sync.Mutex
	mediaSessionID int
	duration       time.Duration // fallback when a status carries none
	last           mediaStatus
	errorCode      int
	lastAt         time.Time
	haveStatus     bool
	closing        bool

	events chan Event
	done   chan struct{} // closed when the underlying connection is gone
}

// NewSession dials dev and performs the establishment handshake.
func NewSession(ctx context.Context, dev Device) (*Session, error) {
	return NewSessionAddr(ctx, dev.Addr())
}

// NewSessionAddr dials host (host or host:port) and performs the handshake.
func NewSessionAddr(ctx context.Context, host string) (*Session, error) {
	return newSession(ctx, host)
}

// newSession: CONNECT to the platform receiver, launch (or adopt) the media
// app, then CONNECT to its transportId so media messages are routed to it.
func newSession(ctx context.Context, host string) (*Session, error) {
	c, err := dial(ctx, host)
	if err != nil {
		return nil, err
	}
	s := &Session{
		c:      c,
		events: make(chan Event, eventBuffer),
		done:   make(chan struct{}),
	}
	// Media status is pushed on state changes; keep the cache current whether
	// or not a request is waiting on it.
	c.handle(nsMedia, s.onMediaMessage)
	go s.watchConn()

	if err := c.connectPlatform(); err != nil {
		c.close(err)
		return nil, err
	}
	hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sessionID, transportID, err := c.ensureApp(hctx, defaultMediaAppID)
	if err != nil {
		c.close(err)
		return nil, err
	}
	if err := c.connectApp(transportID); err != nil {
		c.close(err)
		return nil, err
	}
	s.sessionID, s.transportID = sessionID, transportID
	logf("SESSION ready app=%s session=%s transport=%s", defaultMediaAppID, sessionID, transportID)
	return s, nil
}

// watchConn turns an unexpected connection loss into an EventDisconnected.
func (s *Session) watchConn() {
	defer close(s.done)
	<-s.c.done
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if closing {
		return
	}
	err := s.c.err()
	logf("SESSION connection lost: %v", err)
	s.emit(Event{Type: EventDisconnected, Err: err})
}

// Events is the push stream. It is never closed (a close could race with the
// read loop sending); consumers select on their own context instead.
func (s *Session) Events() <-chan Event { return s.events }

// Done is closed when the connection is gone and no more events will arrive.
func (s *Session) Done() <-chan struct{} { return s.done }

// emit delivers an event without ever blocking the read loop. If the buffer is
// full, status events are dropped (they are coalescible snapshots); a terminal
// event evicts the OLDEST queued event and takes its place at the tail.
// Consecutive terminal events (e.g. Finished then Disconnected) therefore
// both survive: the second evicts the oldest queued event, not the first
// terminal (which sits at the tail, away from the head).
func (s *Session) emit(ev Event) {
	select {
	case s.events <- ev:
		return
	default:
	}
	if ev.Type == EventStatus {
		return
	}
	// Buffer full and this is terminal: evict exactly one (oldest) slot.
	select {
	case <-s.events:
	default:
	}
	select {
	case s.events <- ev:
	default:
		// Consumer drained nothing but also accepted nothing (full
		// again between the two selects is impossible on a single
		// producer, so this is unreachable in practice); drop rather
		// than block the read loop.
	}
}

// onMediaMessage keeps the status cache current from pushed MEDIA_STATUS, and
// records the code of a pushed ERROR. A receiver that cannot decode the media
// sends ERROR (detailedErrorCode 102 on the TCL) and then MEDIA_STATUS
// IDLE/ERROR; the code is the only hint at why.
func (s *Session) onMediaMessage(_ string, payload json.RawMessage) {
	var msg struct {
		Type              string        `json:"type"`
		DetailedErrorCode int           `json:"detailedErrorCode"`
		Status            []mediaStatus `json:"status"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		return
	}
	now := time.Now()

	s.mu.Lock()
	switch msg.Type {
	case "ERROR":
		s.errorCode = msg.DetailedErrorCode
		st := s.snapshotLocked(now)
		s.mu.Unlock()
		logf("MEDIA ERROR detailedErrorCode=%d playerState=%s idleReason=%s", msg.DetailedErrorCode, st.PlayerState, st.IdleReason)
		s.emit(Event{Type: EventFailed, State: st,
			Err: fmt.Errorf("receiver media error (code %d): %s", msg.DetailedErrorCode, loadErrorText(msg.DetailedErrorCode))})
		return
	case "MEDIA_STATUS":
		if len(msg.Status) == 0 {
			s.mu.Unlock()
			return
		}
		prev := s.last
		s.last = msg.Status[0]
		// Sparse pushes (BUFFERING/PLAYING without the media object) must not
		// erase what we already know: keep the media (duration, tracks) and
		// the last position instead of regressing to 0 / --:--.
		if s.last.Media == nil {
			if s.haveStatus && s.last.CurrentTime == 0 && prev.CurrentTime > 0 {
				s.last.CurrentTime = prev.CurrentTime
			}
			s.last.Media = prev.Media
		}
		s.lastAt = now
		s.haveStatus = true
		if s.last.MediaSessionID != 0 {
			s.mediaSessionID = s.last.MediaSessionID
		}
		if s.last.DetailedErrorCode != 0 {
			s.errorCode = s.last.DetailedErrorCode
		}
		st := s.snapshotLocked(now)
		s.mu.Unlock()
		logf("MEDIA_STATUS playerState=%s idleReason=%s pos=%s dur=%s mediaSessionId=%d errorCode=%d",
			st.PlayerState, st.IdleReason, st.Position, st.Duration, st.MediaSessionID, st.ErrorCode)
		s.emit(Event{Type: EventStatus, State: st})
		if st.PlayerState == "IDLE" {
			switch st.IdleReason {
			case "FINISHED":
				s.emit(Event{Type: EventFinished, State: st})
			case "ERROR":
				s.emit(Event{Type: EventFailed, State: st,
					Err: fmt.Errorf("playback failed (code %d): %s", st.ErrorCode, loadErrorText(st.ErrorCode))})
			}
		}
	default:
		s.mu.Unlock()
	}
}

// snapshotLocked builds a State and extrapolates the position while playing.
// Callers hold s.mu.
func (s *Session) snapshotLocked(now time.Time) State {
	st := State{
		PlayerState:    s.last.PlayerState,
		IdleReason:     s.last.IdleReason,
		MediaSessionID: s.mediaSessionID,
		ErrorCode:      s.errorCode,
		UpdatedAt:      s.lastAt,
	}
	if st.PlayerState == "" {
		st.PlayerState = "IDLE"
	}
	st.Position = secondsToDuration(s.last.CurrentTime)
	if s.last.Media != nil && s.last.Media.Duration > 0 {
		st.Duration = secondsToDuration(s.last.Media.Duration)
	} else {
		st.Duration = s.duration
	}
	if st.PlayerState == "PLAYING" && !s.lastAt.IsZero() {
		st.Position += now.Sub(s.lastAt)
	}
	if st.Position < 0 {
		st.Position = 0
	}
	if st.Duration > 0 && st.Position > st.Duration {
		st.Position = st.Duration
	}
	return st
}

// Snapshot returns the current state without touching the network: the last
// receiver status plus local extrapolation. The TUI calls this every tick.
func (s *Session) Snapshot(now time.Time) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.haveStatus {
		return State{PlayerState: "IDLE", ErrorCode: s.errorCode}
	}
	return s.snapshotLocked(now)
}

func secondsToDuration(sec float64) time.Duration {
	return time.Duration(sec * float64(time.Second))
}

// loadErrorText maps the receiver's LOAD failure codes to something readable.
// detailedErrorCode is the only useful debugging signal a failed LOAD gives.
func loadErrorText(code int) string {
	switch code {
	case 100:
		return "media unknown"
	case 101:
		return "media load failed (usually network or CORS)"
	case 102:
		return "media decode error"
	case 104:
		return "source not supported"
	case 110:
		return "media decode error"
	case 905:
		return "load failed"
	default:
		if code == 0 {
			return "load failed (no error code reported)"
		}
		return "load failed"
	}
}

// Load points the receiver at the media and waits for its acknowledgement. It
// returns once the receiver has accepted the LOAD (the fast half); playback
// then starts on its own because autoplay is set.
func (s *Session) Load(ctx context.Context, m Media) error {
	if m.URL == "" {
		return errors.New("load: empty media URL")
	}
	media := map[string]any{
		"contentId":   m.URL,
		"contentType": m.MIME,
		"streamType":  "BUFFERED",
		"metadata":    map[string]any{"metadataType": 1, "title": m.Title},
	}
	payload := map[string]any{
		"type":      "LOAD",
		"sessionId": s.sessionID,
		"media":     media,
		"autoplay":  true,
	}
	if m.StartAt > 0 {
		payload["currentTime"] = m.StartAt.Seconds()
	}

	// A new media item starts with a clean error slate.
	s.mu.Lock()
	s.errorCode = 0
	s.mu.Unlock()

	lctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := s.c.request(lctx, s.transportID, nsMedia, payload)
	if err != nil {
		return fmt.Errorf("LOAD: %w", err)
	}
	var resp struct {
		Type              string        `json:"type"`
		DetailedErrorCode int           `json:"detailedErrorCode"`
		Status            []mediaStatus `json:"status"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("LOAD reply: %w", err)
	}
	switch resp.Type {
	case "MEDIA_STATUS":
		// Accepted; the push handler has already cached the status. An ERROR
		// idle state in the same reply means the receiver gave up immediately.
		if len(resp.Status) > 0 && resp.Status[0].PlayerState == "IDLE" && resp.Status[0].IdleReason == "ERROR" {
			code := resp.Status[0].DetailedErrorCode
			if code == 0 {
				code = resp.DetailedErrorCode
			}
			return fmt.Errorf("receiver rejected the media: %s (code %d)", loadErrorText(code), code)
		}
	case "LOAD_FAILED", "LOAD_CANCELLED", "INVALID_REQUEST":
		code := resp.DetailedErrorCode
		logf("LOAD failed: type=%s detailedErrorCode=%d", resp.Type, code)
		return fmt.Errorf("receiver rejected the media: %s (code %d)", loadErrorText(code), code)
	default:
		return fmt.Errorf("unexpected LOAD reply %q", resp.Type)
	}
	return nil
}

// mediaRequest sends a media-namespace request carrying the current media
// session id and surfaces receiver-level INVALID_REQUEST replies.
func (s *Session) mediaRequest(ctx context.Context, typ string, extra map[string]any) error {
	s.mu.Lock()
	id := s.mediaSessionID
	s.mu.Unlock()

	payload := map[string]any{"type": typ}
	if id != 0 {
		payload["mediaSessionId"] = id
	} else if typ != "GET_STATUS" {
		return nil // nothing loaded; every transport op is a no-op
	}
	for k, v := range extra {
		payload[k] = v
	}
	raw, err := s.c.request(ctx, s.transportID, nsMedia, payload)
	if err != nil {
		return err
	}
	var env struct {
		Type   string `json:"type"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(raw, &env) == nil && env.Type == "INVALID_REQUEST" {
		if env.Reason != "" {
			return fmt.Errorf("%s: %s", env.Type, env.Reason)
		}
		return errors.New("INVALID_REQUEST")
	}
	return nil
}

// Play resumes playback (a no-op error-wise when already playing).
func (s *Session) Play(ctx context.Context) error { return s.mediaRequest(ctx, "PLAY", nil) }

// Pause pauses playback.
func (s *Session) Pause(ctx context.Context) error { return s.mediaRequest(ctx, "PAUSE", nil) }

// Stop stops the media session. The app stays up; Close decides about the app.
func (s *Session) Stop(ctx context.Context) error { return s.mediaRequest(ctx, "STOP", nil) }

// Seek jumps to an absolute position.
func (s *Session) Seek(ctx context.Context, pos time.Duration) error {
	if pos < 0 {
		pos = 0
	}
	return s.mediaRequest(ctx, "SEEK", map[string]any{"currentTime": pos.Seconds()})
}

// SetVolume sets the receiver volume, 0-100 (clamped).
func (s *Session) SetVolume(ctx context.Context, percent int) error {
	return s.c.setVolume(ctx, percentToVolume(percent))
}

// SetMuted sets the receiver mute state.
func (s *Session) SetMuted(ctx context.Context, muted bool) error {
	return s.c.setMuted(ctx, muted)
}

// ReceiverVolume reads the platform receiver's volume.
func (s *Session) ReceiverVolume(ctx context.Context) (level int, muted bool, err error) {
	st, err := s.c.getReceiverStatus(ctx)
	if err != nil {
		return 0, false, err
	}
	return volumeToPercent(st.Status.Volume.Level), st.Status.Volume.Muted, nil
}

// Status serves the last pushed MEDIA_STATUS, extrapolating the position from
// wall time while playing. A cache older than 5s is refreshed with GET_STATUS;
// if that refresh fails but a cached status exists, the cache is returned so a
// flaky network does not blank the UI.
func (s *Session) Status(ctx context.Context) (State, error) {
	s.mu.Lock()
	stale := !s.haveStatus || time.Since(s.lastAt) > 5*time.Second
	have := s.haveStatus
	s.mu.Unlock()
	if stale {
		gctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := s.mediaRequest(gctx, "GET_STATUS", nil)
		cancel()
		if err != nil {
			if !have {
				return State{PlayerState: "IDLE"}, err
			}
			logf("STATUS refresh failed, serving cache: %v", err)
		}
	}
	return s.Snapshot(time.Now()), nil
}

// Close sends CLOSE on the app and platform channels, then tears down TLS.
// It does not stop the receiver app: Stop is the caller's business and only
// makes sense while the media is still loaded.
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return nil
	}
	s.closing = true
	transport := s.transportID
	s.mu.Unlock()

	if transport != "" {
		if err := s.c.send(transport, nsConnection, map[string]any{"type": "CLOSE"}); err != nil {
			logf("SESSION close app-channel send: %v", err)
		}
	}
	if err := s.c.send(receiverID, nsConnection, map[string]any{"type": "CLOSE"}); err != nil {
		logf("SESSION close receiver-channel send: %v", err)
	}
	s.c.close(nil)
	return nil
}
