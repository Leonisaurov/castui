package cast

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/streaming"
)

// These aliases preserve the original Cast package API while the common
// streaming contract owns media, state and event types.
type Media = streaming.Media
type State = streaming.State
type EventType = streaming.EventType
type Event = streaming.Event

const (
	EventStatus       = streaming.EventStatus
	EventFinished     = streaming.EventFinished
	EventFailed       = streaming.EventFailed
	EventDisconnected = streaming.EventDisconnected
)

// mediaStatus is the interesting slice of one MEDIA_STATUS entry.
type mediaStatus struct {
	MediaSessionID    int     `json:"mediaSessionId"`
	SupportedCommands *int64  `json:"supportedMediaCommands"`
	PlayerState       string  `json:"playerState"` // IDLE/BUFFERING/PLAYING/PAUSED
	IdleReason        string  `json:"idleReason"`  // FINISHED/CANCELLED/ERROR/INTERRUPTED
	CurrentTime       float64 `json:"currentTime"`
	DetailedErrorCode int     `json:"detailedErrorCode"`
	Media             *struct {
		ContentID string  `json:"contentId"`
		Duration  float64 `json:"duration"`
		Metadata  *struct {
			Title string `json:"title"`
		} `json:"metadata"`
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

	appMu               sync.Mutex
	mu                  sync.Mutex
	mediaSessionID      int
	ownedContentID      string
	ownedMediaSessionID int
	ownedLoadGeneration uint64
	appCheckedAt        time.Time
	duration            time.Duration // fallback when a status carries none
	last                mediaStatus
	errorCode           int
	lastAt              time.Time
	haveStatus          bool
	closing             bool

	events chan Event
	done   chan struct{} // closed when the underlying connection is gone
}

// Protocol identifies this sender transport without exposing it through the
// TUI playback contract.
func (s *Session) Protocol() string { return "cast" }

// Capabilities reports the operations supported by Cast v2 media sessions.
func (s *Session) Capabilities() streaming.Capabilities {
	return streaming.Capabilities{
		LoadLocal: true, LoadURL: true, Play: true, Pause: true,
		Stop: true, Seek: true, Status: true, PushStatus: true,
		AutoAdvance: true,
	}
}

// NewSession connects to dev without launching a receiver application.
func NewSession(ctx context.Context, dev Device) (*Session, error) {
	return NewSessionAddr(ctx, dev.Addr())
}

// NewSessionAddr connects to host (host or host:port) without launching an app.
func NewSessionAddr(ctx context.Context, host string) (*Session, error) {
	return newSession(ctx, host)
}

// newSession connects to the platform receiver and adopts the Default Media
// Receiver only if it is already running. A new receiver app is launched later
// by Load, after an explicit playback request.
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
	attached, err := s.connectMediaApp(hctx, false)
	if err != nil {
		c.close(err)
		return nil, err
	}
	logf("SESSION ready app=%s attached=%t", defaultMediaAppID, attached)
	return s, nil
}

// connectMediaApp adopts an already-running media app, or launches one when
// launchIfMissing is true. Read-only status refreshes are throttled when no
// app is present; Load is the only caller that permits launching one.
func (s *Session) connectMediaApp(ctx context.Context, launchIfMissing bool) (bool, error) {
	s.appMu.Lock()
	defer s.appMu.Unlock()
	return s.connectMediaAppLocked(ctx, launchIfMissing)
}

// connectMediaAppLocked is the app attachment path for operations that already
// hold appMu, such as Load's complete request/response sequence.
func (s *Session) connectMediaAppLocked(ctx context.Context, launchIfMissing bool) (bool, error) {
	s.mu.Lock()
	if s.transportID != "" {
		s.mu.Unlock()
		return true, nil
	}
	if !launchIfMissing && time.Since(s.appCheckedAt) < 5*time.Second {
		s.mu.Unlock()
		return false, nil
	}
	s.mu.Unlock()

	var sessionID, transportID string
	var err error
	if launchIfMissing {
		sessionID, transportID, err = s.c.ensureApp(ctx, defaultMediaAppID)
	} else {
		var found bool
		sessionID, transportID, found, err = s.c.findApp(ctx, defaultMediaAppID)
		if err == nil && !found {
			s.mu.Lock()
			s.appCheckedAt = time.Now()
			s.mu.Unlock()
			return false, nil
		}
	}
	if err != nil {
		return false, err
	}
	if err := s.c.connectApp(transportID); err != nil {
		return false, err
	}
	s.mu.Lock()
	s.sessionID, s.transportID = sessionID, transportID
	s.appCheckedAt = time.Now()
	s.mu.Unlock()
	return true, nil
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
		if s.last.Media == nil && (s.last.MediaSessionID == 0 || s.last.MediaSessionID == s.mediaSessionID) {
			if s.haveStatus && s.last.PlayerState == "BUFFERING" && s.last.CurrentTime == 0 && prev.CurrentTime > 0 {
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
	if s.ownedContentID != "" && s.ownedMediaSessionID != 0 &&
		s.mediaSessionID == s.ownedMediaSessionID && s.last.Media != nil &&
		s.last.Media.ContentID == s.ownedContentID {
		st.LoadGeneration = s.ownedLoadGeneration
	}
	if st.PlayerState == "" {
		st.PlayerState = "IDLE"
	}
	if s.last.Media != nil && s.last.Media.Metadata != nil {
		st.MediaTitle = s.last.Media.Metadata.Title
	}
	st.Position = secondsToDuration(s.last.CurrentTime)
	if s.last.Media != nil && s.last.Media.Duration > 0 {
		st.Duration = secondsToDuration(s.last.Media.Duration)
	} else {
		st.Duration = s.duration
	}
	return st.ProgressAt(now)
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

// OwnsPlayback reports whether the receiver still has the content and media
// session accepted by the most recent successful Load. A newly connected
// session never claims media that was already playing.
func (s *Session) OwnsPlayback() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ownedContentID == "" || s.last.Media == nil || s.last.Media.ContentID != s.ownedContentID {
		return false
	}
	return s.ownedMediaSessionID == 0 || s.mediaSessionID == s.ownedMediaSessionID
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
	s.appMu.Lock()
	defer s.appMu.Unlock()

	lctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := s.connectMediaAppLocked(lctx, true); err != nil {
		return fmt.Errorf("prepare media receiver: %w", err)
	}
	s.mu.Lock()
	sessionID, transportID := s.sessionID, s.transportID
	s.mu.Unlock()
	media := map[string]any{
		"contentId":   m.URL,
		"contentType": m.MIME,
		"streamType":  "BUFFERED",
		"metadata":    map[string]any{"metadataType": 1, "title": m.Title},
	}
	payload := map[string]any{
		"type":      "LOAD",
		"sessionId": sessionID,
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

	raw, err := s.c.request(lctx, transportID, nsMedia, payload)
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
			return fmt.Errorf("%w: receiver rejected the media: %s (code %d)", streaming.ErrLoadRejected, loadErrorText(code), code)
		}
	case "LOAD_FAILED", "LOAD_CANCELLED", "INVALID_REQUEST":
		code := resp.DetailedErrorCode
		logf("LOAD failed: type=%s detailedErrorCode=%d", resp.Type, code)
		return fmt.Errorf("%w: receiver rejected the media: %s (code %d)", streaming.ErrLoadRejected, loadErrorText(code), code)
	default:
		return fmt.Errorf("unexpected LOAD reply %q", resp.Type)
	}
	mediaSessionID := 0
	if len(resp.Status) > 0 {
		mediaSessionID = resp.Status[0].MediaSessionID
	}
	s.mu.Lock()
	s.ownedContentID = m.URL
	s.ownedMediaSessionID = mediaSessionID
	s.ownedLoadGeneration = m.LoadGeneration
	s.mu.Unlock()
	return nil
}

// mediaRequest sends a media-namespace request carrying the current media
// session id and surfaces receiver-level INVALID_REQUEST replies.
func (s *Session) mediaRequest(ctx context.Context, typ string, extra map[string]any) error {
	s.appMu.Lock()
	defer s.appMu.Unlock()

	s.mu.Lock()
	id := s.mediaSessionID
	transportID := s.transportID
	s.mu.Unlock()
	if transportID == "" {
		return nil // no media receiver is attached
	}

	payload := map[string]any{"type": typ}
	if id != 0 {
		payload["mediaSessionId"] = id
	} else if typ != "GET_STATUS" {
		return nil // nothing loaded; every transport op is a no-op
	}
	for k, v := range extra {
		payload[k] = v
	}
	raw, err := s.c.request(ctx, transportID, nsMedia, payload)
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

// StopIfOwned refreshes the receiver status and scopes STOP to the media
// session accepted by the most recent successful Load. A replacement that
// races after the refresh cannot be stopped through the old session ID.
func (s *Session) StopIfOwned(ctx context.Context) (bool, error) {
	return s.controlOwned(ctx, "", 0)
}

// SeekIfOwned scopes a resume to this exact Load, even if another load has
// succeeded before the command acquired appMu.
func (s *Session) SeekIfOwned(ctx context.Context, url string, pos time.Duration) error {
	if url == "" || pos <= 0 || !s.Capabilities().Seek {
		return errors.New("invalid resume")
	}
	_, err := s.controlOwned(ctx, url, pos)
	return err
}

func (s *Session) controlOwned(ctx context.Context, url string, pos time.Duration) (bool, error) {
	s.appMu.Lock()
	defer s.appMu.Unlock()

	s.mu.Lock()
	expectedContentID := s.ownedContentID
	expectedMediaSessionID := s.ownedMediaSessionID
	transportID := s.transportID
	currentOwns := expectedContentID != "" && s.last.Media != nil &&
		s.last.Media.ContentID == expectedContentID &&
		(expectedMediaSessionID == 0 || s.mediaSessionID == expectedMediaSessionID)
	s.mu.Unlock()
	if !currentOwns || (url != "" && url != expectedContentID) {
		return false, errors.New("Cast media ownership changed; control skipped")
	}
	if expectedMediaSessionID == 0 || transportID == "" {
		return false, errors.New("Cast media identity unavailable; control skipped")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}

	statusRaw, err := s.c.request(ctx, transportID, nsMedia, map[string]any{
		"type": "GET_STATUS", "mediaSessionId": expectedMediaSessionID,
	})
	if err != nil {
		return false, err
	}
	var status struct {
		Type   string        `json:"type"`
		Status []mediaStatus `json:"status"`
	}
	if err := json.Unmarshal(statusRaw, &status); err != nil {
		return false, fmt.Errorf("Cast ownership status: %w", err)
	}
	if status.Type != "MEDIA_STATUS" || len(status.Status) == 0 {
		return false, errors.New("Cast media status unavailable; control skipped")
	}
	current := status.Status[0]
	if current.Media == nil || current.Media.ContentID != expectedContentID ||
		current.MediaSessionID != expectedMediaSessionID {
		return false, errors.New("Cast receiver media changed; control skipped")
	}

	if url != "" {
		// Cast MediaCommand.SEEK is bit 1. An omitted mask does not
		// explicitly confirm that this particular stream supports seek.
		if current.SupportedCommands == nil || *current.SupportedCommands&2 == 0 ||
			(current.PlayerState != "PLAYING" && current.PlayerState != "PAUSED" && current.PlayerState != "BUFFERING") ||
			(current.Media.Duration > 0 && pos.Seconds() >= current.Media.Duration) {
			return false, errors.New("Cast resume unavailable")
		}
		raw, err := s.c.request(ctx, transportID, nsMedia, map[string]any{"type": "SEEK", "mediaSessionId": expectedMediaSessionID, "currentTime": pos.Seconds()})
		if err != nil {
			return false, err
		}
		var reply struct {
			Type   string        `json:"type"`
			Status []mediaStatus `json:"status"`
		}
		if json.Unmarshal(raw, &reply) != nil || reply.Type != "MEDIA_STATUS" || len(reply.Status) == 0 || reply.Status[0].MediaSessionID != expectedMediaSessionID {
			return false, errors.New("Cast seek unconfirmed")
		}
		return true, nil
	}
	stopRaw, err := s.c.request(ctx, transportID, nsMedia, map[string]any{
		"type": "STOP", "mediaSessionId": expectedMediaSessionID,
	})
	if err != nil {
		return false, err
	}
	var stopReply struct {
		Type   string        `json:"type"`
		Reason string        `json:"reason"`
		Status []mediaStatus `json:"status"`
	}
	if err := json.Unmarshal(stopRaw, &stopReply); err != nil {
		return false, fmt.Errorf("Cast STOP reply: %w", err)
	}
	switch stopReply.Type {
	case "STOP_DONE":
	case "MEDIA_STATUS":
		if len(stopReply.Status) == 0 || stopReply.Status[0].PlayerState != "IDLE" {
			return false, errors.New("Cast STOP was not confirmed by an IDLE media status")
		}
	case "INVALID_REQUEST":
		if stopReply.Reason != "" {
			return false, fmt.Errorf("STOP: %s", stopReply.Reason)
		}
		return false, errors.New("STOP: INVALID_REQUEST")
	default:
		return false, fmt.Errorf("unexpected Cast STOP reply %q", stopReply.Type)
	}
	s.mu.Lock()
	if s.ownedContentID == expectedContentID && s.ownedMediaSessionID == expectedMediaSessionID {
		s.ownedContentID = ""
		s.ownedMediaSessionID = 0
	}
	s.mu.Unlock()
	return true, nil
}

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
	transportID := s.transportID
	stale := !s.haveStatus || time.Since(s.lastAt) > 5*time.Second
	have := s.haveStatus
	s.mu.Unlock()
	if transportID == "" {
		gctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		attached, err := s.connectMediaApp(gctx, false)
		cancel()
		if err != nil {
			return State{PlayerState: "IDLE"}, err
		}
		if !attached {
			return State{PlayerState: "IDLE"}, nil
		}
	}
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

// IdleForHistory bypasses Status's cache and declines to replace another app.
func (s *Session) IdleForHistory(ctx context.Context) bool {
	s.appMu.Lock()
	defer s.appMu.Unlock()
	st, err := s.c.getReceiverStatus(ctx)
	if err != nil || st.Type != "RECEIVER_STATUS" {
		return false
	}
	apps := st.Status.Applications
	if len(apps) == 0 {
		return true
	}
	if len(apps) != 1 || apps[0].AppID != defaultMediaAppID {
		return false
	}
	s.mu.Lock()
	transport := s.transportID
	s.mu.Unlock()
	if transport == "" || apps[0].TransportID != transport {
		return false
	}
	raw, err := s.c.request(ctx, transport, nsMedia, map[string]any{"type": "GET_STATUS"})
	var reply struct {
		Type   string        `json:"type"`
		Status []mediaStatus `json:"status"`
	}
	if err != nil || json.Unmarshal(raw, &reply) != nil || reply.Type != "MEDIA_STATUS" || reply.Status == nil {
		return false
	}
	for _, media := range reply.Status {
		if media.PlayerState != "IDLE" {
			return false
		}
	}
	return true
}
