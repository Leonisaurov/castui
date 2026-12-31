package roku

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/streaming"
)

// Session drives one Roku over ECP. Playback goes through Media Assistant
// (channel 782875); media state is polled once a second while something is
// active because ECP has no push channel.
//
// It intentionally implements only the optional capabilities Roku supports:
// RelativeVolume (VolumeStep/ToggleMute), SetDuration, Key and Hint. It does
// NOT implement the absolute VolumeController interface.
type Session struct {
	client *Client
	name   string
	model  string

	// hasPlayOnRoku enables the legacy /input/15985 fallback.
	hasPlayOnRoku bool

	ctx    context.Context
	cancel context.CancelFunc

	mu           sync.Mutex
	loadMu       sync.Mutex
	state        cast.State
	lastAt       time.Time
	active       bool
	stopping     bool
	seeking      bool
	observedPlay bool // an active ECP state was seen since the last Load
	disconnected bool
	failures     int
	duration     time.Duration
	hint         string
	muted        bool
	closed       bool

	// Ownership of the current playback: set by Load, cleared when the
	// receiver is seen playing something else (different plugin or a
	// duration that cannot be ours).
	ownLoaded      bool
	loadGeneration uint64
	loadEpoch      uint64
	ownDuration    time.Duration
	hasOwnDuration bool
	ownPlugin      string
	legacyPlayback bool
	ownGrace       int // polls left where stale receiver state is tolerated after Load
	endCount       int // consecutive polls at the natural end (position >= duration)
	endLatched     bool
	endDuration    time.Duration // duration recorded when FINISHED latched (survives cleanup)

	events chan cast.Event
	done   chan struct{}
	wg     sync.WaitGroup
}

// Protocol identifies the Roku Media Assistant/ECP playback transport.
func (s *Session) Protocol() string { return "roku-ecp" }

// Capabilities reports Roku's implemented media operations independently of
// its autonomous ECP remote-control adapter.
func (s *Session) Capabilities() streaming.Capabilities {
	s.mu.Lock()
	defer s.mu.Unlock()
	return streaming.Capabilities{
		LoadLocal: true, LoadURL: true, Play: true, Pause: true,
		Stop: true, Seek: !s.legacyPlayback, Status: true, PushStatus: true,
		AutoAdvance: true,
	}
}

// NewSession connects to host:8060 and starts the state poller. It fails with
// a clear error when the Roku is off or unreachable.
func NewSession(ctx context.Context, host string) (*Session, error) {
	return NewSessionClient(ctx, NewClient(host, ECPPort))
}

// NewSessionClient is NewSession with an injected client (tests).
func NewSessionClient(ctx context.Context, c *Client) (*Session, error) {
	info, err := c.GetDeviceInfo(ctx)
	if err != nil {
		return nil, err
	}
	s := &Session{
		client:        c,
		name:          info.Name,
		model:         modelLabel(info),
		hasPlayOnRoku: info.HasPlayOnRoku,
		events:        make(chan cast.Event, 64),
		done:          make(chan struct{}),
	}
	if apps, err := c.Apps(ctx); err == nil {
		s.hint = HintForApps(apps)
	}
	s.state = cast.State{PlayerState: "IDLE"}
	// Reflect an already-playing session (e.g. the user cast something from
	// another sender) without claiming ownership: mediaURL stays empty in the
	// tab, so stop/close never sends Home.
	if mp, err := c.GetMediaPlayer(ctx); err == nil {
		s.lastAt = time.Now()
		s.duration = mp.Duration
		s.state = cast.State{Position: mp.Position, Duration: mp.Duration, PositionUnknown: !mp.PositionKnown}
		switch {
		case mp.Error:
			s.state.PlayerState = "IDLE"
			s.state.IdleReason = "ERROR"
		case isActiveECPState(mp.State):
			s.active = true
			s.observedPlay = true
			s.state.PlayerState = mapECPState(mp.State)
		default:
			s.state.PlayerState = "IDLE"
		}
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.wg.Add(1)
	go s.pollLoop()
	return s, nil
}

// Name is the Roku's friendly name.
func (s *Session) Name() string { return s.name }

// Hint is the permanent instruction while Media Assistant is missing ("" once
// it appears).
func (s *Session) Hint() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hint
}

// SetDuration lets the TUI inject ffprobe's duration. While castui owns the
// playback it becomes the ownership fingerprint (the ECP-reported duration
// must not overwrite it); duplicates are ignored.
func (s *Session) SetDuration(d time.Duration) {
	if d <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.ownLoaded && s.hasOwnDuration:
		return // already fingerprinted by an earlier probe
	case s.ownLoaded:
		s.ownDuration = d
		s.hasOwnDuration = true
		s.duration = d
		s.state.Duration = d
	default:
		s.duration = d
		if s.state.Duration == 0 {
			s.state.Duration = d
		}
	}
}

// OwnsPlayback reports whether the current playback is still the media this
// session loaded (false once the TV shows something else).
func (s *Session) OwnsPlayback() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ownLoaded
}

// Events is the push stream (never closed; consumers select on their ctx).
func (s *Session) Events() <-chan cast.Event { return s.events }

// emit mirrors cast.Session.emit: never blocks the poller; status events
// are dropped when full (coalescible snapshots, refreshed next poll),
// terminal events (Finished/Failed/Disconnected) evict the OLDEST queued
// event and take its place at the tail, so a slow consumer cannot lose
// auto-advance triggers. Single producer (the poller goroutine).
func (s *Session) emit(ev cast.Event) {
	select {
	case s.events <- ev:
		return
	default:
	}
	if ev.Type == cast.EventStatus {
		return
	}
	select {
	case <-s.events:
	default:
	}
	select {
	case s.events <- ev:
	default:
	}
}

func (s *Session) pollLoop() {
	defer s.wg.Done()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
		}
		if !s.shouldPoll() {
			continue
		}
		s.pollOnce()
	}
}

// shouldPoll reports whether the poller should query the receiver: always
// while the session is open. Polling in idle as well is what notices external
// playback starting later, releases a latched FINISHED on a new reproduction,
// and lets the receiver recover from a disconnect.
func (s *Session) shouldPoll() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed
}

func isActiveECPState(state string) bool {
	switch state {
	case "play", "pause", "buffer", "startup":
		return true
	}
	return false
}

func mapECPState(state string) string {
	switch state {
	case "play":
		return "PLAYING"
	case "pause":
		return "PAUSED"
	case "buffer", "startup":
		return "BUFFERING"
	default:
		return strings.ToUpper(state)
	}
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func (s *Session) pollOnce() {
	s.mu.Lock()
	pollEpoch := s.loadEpoch
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	mp, err := s.client.GetMediaPlayer(ctx)
	cancel()
	now := time.Now()

	s.mu.Lock()
	if s.closed || pollEpoch != s.loadEpoch {
		s.mu.Unlock()
		return // response raced a replacement Load; never apply old playback state
	}
	if err != nil {
		s.failures++
		emitDisc := false
		if s.failures >= 5 && !s.disconnected {
			s.disconnected = true
			emitDisc = true
		}
		addr := s.client.Addr()
		s.mu.Unlock()
		if emitDisc {
			s.emit(cast.Event{Type: cast.EventDisconnected,
				Err: fmt.Errorf("Roku no responde en %s: %w", addr, err)})
		}
		return
	}
	s.failures = 0
	wasDisconnected := s.disconnected
	s.disconnected = false

	// Even while Fwd/Rev is in flight, a fresh ECP poll can reveal that the
	// receiver changed plugin or media duration. Drop the owned generation
	// immediately so a late seek response cannot act on the replacement.
	if s.ownLoaded && s.seeking && s.ownGrace == 0 && isActiveECPState(mp.State) {
		pluginChanged := s.ownPlugin != "" && mp.PluginID != "" && mp.PluginID != s.ownPlugin
		durationChanged := s.hasOwnDuration && s.ownDuration > 0 && mp.Duration > 0 && absDuration(mp.Duration-s.ownDuration) > 2*time.Second
		if pluginChanged || durationChanged {
			s.ownLoaded = false
			s.ownPlugin = ""
			s.hasOwnDuration = false
			s.ownGrace = 0
			s.seeking = false
			s.loadEpoch++
			logf("OWNERSHIP lost during seek: pluginChanged=%v durationChanged=%v", pluginChanged, durationChanged)
		}
	}

	// Grace period right after a Load: the receiver may still report the
	// previous item for one or two polls. A residual close/stop is ignored
	// entirely (no state change, no event); the receiver will switch to OUR
	// media on a later poll.
	if s.ownLoaded && s.ownGrace > 0 && !s.seeking && !mp.Error &&
		(mp.State == "close" || mp.State == "stop") {
		s.ownGrace--
		logf("OWNERSHIP grace ignores residual %q", mp.State)
		s.mu.Unlock()
		return
	}

	// If castui loaded this media, verify the TV is still playing it: a
	// different plugin or a duration that cannot be ours means the receiver
	// moved on to external content, so ownership is dropped. While the grace
	// lasts, active polls are accepted without judging plugin/duration. A
	// seek in progress shows a transient pause and must not consume the grace
	// nor judge ownership.
	graceSkip := false
	if s.ownLoaded && isActiveECPState(mp.State) && !s.seeking {
		if s.ownGrace > 0 {
			s.ownGrace--
			graceSkip = true
			if s.hasOwnDuration {
				s.duration = s.ownDuration
			}
		} else {
			switch {
			case s.ownPlugin != "" && mp.PluginID != "" && mp.PluginID != s.ownPlugin:
				s.ownLoaded = false
				logf("OWNERSHIP lost: plugin %s != %s", mp.PluginID, s.ownPlugin)
			case s.hasOwnDuration && s.ownDuration > 0 && mp.Duration > 0 && absDuration(mp.Duration-s.ownDuration) > 2*time.Second:
				s.ownLoaded = false
				logf("OWNERSHIP lost: duration %s != %s", mp.Duration, s.ownDuration)
			}
		}
	}

	prevActive := s.active
	prevState := s.state.PlayerState
	pos := s.state.Position
	if prevState == "PLAYING" && !s.lastAt.IsZero() && !s.state.PositionUnknown {
		pos += min(7*time.Second, max(0, now.Sub(s.lastAt)))
	}
	// Media Assistant reports the real position and duration in ms.
	if mp.PositionKnown {
		pos = mp.Position
	}
	if s.ownLoaded && s.hasOwnDuration {
		// Our probe duration is authoritative while we own the media.
		s.duration = s.ownDuration
	} else if mp.Duration > 0 && !s.endLatched {
		// A latched FINISHED keeps its recorded duration; another item's
		// duration must not corrupt it.
		s.duration = mp.Duration
	}
	if s.duration > 0 && pos > s.duration {
		pos = s.duration
	}
	stopping := s.stopping
	seeking := s.seeking
	s.lastAt = now

	if mp.Error {
		generation := uint64(0)
		if s.ownLoaded && s.ownPlugin != "" && mp.PluginID == s.ownPlugin {
			generation = s.loadGeneration
		}
		s.active = false
		s.stopping = false
		s.observedPlay = false
		s.ownLoaded = false
		s.ownPlugin = ""
		s.hasOwnDuration = false
		s.ownGrace = 0
		s.endCount = 0
		s.endLatched = false
		s.endDuration = 0
		s.state = cast.State{PlayerState: "IDLE", IdleReason: "ERROR", Position: pos, Duration: s.duration, LoadGeneration: generation}
		st := s.state
		s.mu.Unlock()
		s.emit(cast.Event{Type: cast.EventFailed, State: st, Err: errors.New("Roku: error de reproducción")})
		return
	}

	if seeking {
		// Keep receiver observations flowing while a bounded seek is active.
		// Media Assistant can pause during Fwd/Rev and remain in trickplay if
		// a later request times out; hiding these polls leaves the TUI frozen
		// and conceals that receiver state. A close/stop cancels the generation
		// without being promoted to FINISHED.
		s.endCount = 0
		if mp.State == "close" || mp.State == "stop" {
			s.seeking = false
			s.loadEpoch++
			s.active = false
			s.stopping = false
			s.ownLoaded = false
			s.ownPlugin = ""
			s.hasOwnDuration = false
			s.ownGrace = 0
			reason := "CANCELLED"
			if mp.State == "stop" {
				reason = "CANCELLED"
			}
			s.state = cast.State{PlayerState: "IDLE", IdleReason: reason, Position: pos, Duration: s.duration, UpdatedAt: now}
		} else {
			generation := uint64(0)
			if s.ownLoaded && s.ownPlugin != "" && mp.PluginID == s.ownPlugin {
				generation = s.loadGeneration
			}
			s.state = cast.State{PlayerState: mapECPState(mp.State), Position: pos, Duration: s.duration,
				UpdatedAt: now, PositionUnknown: !mp.PositionKnown, LoadGeneration: generation}
			s.active = true
			s.observedPlay = true
		}
		st := s.state
		s.mu.Unlock()
		s.emit(cast.Event{Type: cast.EventStatus, State: st})
		return
	}

	if mp.State == "close" || mp.State == "stop" {
		if !prevActive {
			reason := ""
			if mp.State == "stop" {
				reason = "CANCELLED"
			}
			s.state = cast.State{PlayerState: "IDLE", IdleReason: reason, Position: pos, Duration: s.duration}
			s.ownLoaded = false
			s.ownPlugin = ""
			s.hasOwnDuration = false
			s.ownGrace = 0
			s.endCount = 0
			s.endLatched = false
			s.endDuration = 0
			st := s.state
			s.mu.Unlock()
			if wasDisconnected {
				s.emit(cast.Event{Type: cast.EventStatus, State: st})
			}
			return
		}
		observed := s.observedPlay
		observedGeneration := s.loadGeneration
		observedEpoch := s.loadEpoch
		s.mu.Unlock()

		// Only an observed active→close transition can be FINISHED, and only
		// if Media Assistant is still the active app. "stop" and any ECP
		// failure are CANCELLED, never FINISHED.
		appCtx, appCancel := context.WithTimeout(s.ctx, 2*time.Second)
		app, appErr := s.client.ActiveApp(appCtx)
		appCancel()

		s.mu.Lock()
		if s.closed || observedEpoch != s.loadEpoch {
			s.mu.Unlock()
			return // ActiveApp lookup completed after another Load/Stop transition
		}
		generation := uint64(0)
		if s.ownLoaded && s.loadGeneration == observedGeneration && s.ownPlugin != "" && mp.PluginID == s.ownPlugin {
			generation = s.loadGeneration
		}
		finalTolerance := 2 * time.Second
		closeDuration := s.duration
		if mp.Duration > 0 && (closeDuration <= 0 || absDuration(mp.Duration-closeDuration) <= finalTolerance) {
			closeDuration = mp.Duration
		}
		nearConfirmedEnd := mp.PositionKnown && closeDuration > 0 && pos+finalTolerance >= closeDuration
		finished := mp.State == "close" && observed && !s.stopping && nearConfirmedEnd &&
			s.ownLoaded && s.loadGeneration == observedGeneration &&
			s.ownPlugin != "" && mp.PluginID == s.ownPlugin && appErr == nil && app.ID == MediaAssistantAppID
		if finished {
			if s.duration > 0 {
				pos = s.duration
			}
			s.state = cast.State{PlayerState: "IDLE", IdleReason: "FINISHED", Position: pos, Duration: s.duration, LoadGeneration: generation}
		} else {
			s.state = cast.State{PlayerState: "IDLE", IdleReason: "CANCELLED", Position: pos, Duration: s.duration}
		}
		s.active = false
		s.stopping = false
		s.observedPlay = false
		s.ownLoaded = false
		s.ownPlugin = ""
		s.hasOwnDuration = false
		s.ownGrace = 0
		s.endCount = 0
		s.endLatched = false
		s.endDuration = 0
		st := s.state
		s.mu.Unlock()
		typ := cast.EventStatus
		if finished {
			typ = cast.EventFinished
		}
		s.emit(cast.Event{Type: typ, State: st})
		return
	}

	if isActiveECPState(mp.State) {
		// Natural end detection: Media Assistant does not switch to close or
		// stop when a video finishes; it stays in state "play" with the
		// position at (or a few ms past) the duration. Two consecutive polls
		// at the end latch a single EventFinished.
		dur := mp.Duration
		if dur == 0 && s.ownLoaded && s.hasOwnDuration {
			dur = s.ownDuration
		}
		ownedIdentity := s.ownLoaded && s.ownPlugin != "" && mp.PluginID == s.ownPlugin
		atEnd := ownedIdentity && mp.State == "play" && dur > 0 && mp.PositionKnown && mp.Position > 0 &&
			mp.Position+200*time.Millisecond >= dur && !graceSkip && !stopping

		if s.endLatched {
			// The latch is kept (no events, state stays IDLE/FINISHED with the
			// recorded end duration) while the receiver is still active at
			// the end, even if mp.Duration vanishes or the state toggles
			// pause/buffer/play there. Only a clear backward jump (new
			// playback or a real rewind) releases it.
			endDur := s.endDuration
			if endDur <= 0 {
				endDur = s.duration
			}
			// Adaptive margin: a clear backward jump is at least one second
			// (or half the clip for clips of a second or less).
			margin := time.Second
			if endDur > 0 && endDur/2 < margin {
				margin = endDur / 2
			}
			backward := mp.PositionKnown && endDur > 0 && mp.Position+margin < endDur
			if !backward {
				s.active = false
				generation := uint64(0)
				if s.ownLoaded && s.ownPlugin != "" && mp.PluginID == s.ownPlugin {
					generation = s.loadGeneration
				}
				s.state = cast.State{PlayerState: "IDLE", IdleReason: "FINISHED", Position: endDur, Duration: endDur, LoadGeneration: generation}
				s.mu.Unlock()
				return
			}
			// Position moved clearly back: release the latch and process this
			// poll normally.
			s.endLatched = false
			s.endCount = 0
			s.endDuration = 0
			if mp.Duration > 0 {
				s.duration = mp.Duration
			}
			if mp.Position == 0 {
				// A fresh playback reports 0; show the start, not the old end.
				pos = 0
			}
		}

		if atEnd {
			s.endCount++
			if s.endCount >= 2 {
				endDur := s.duration
				if endDur <= 0 {
					endDur = dur
				}
				generation := uint64(0)
				if s.ownLoaded && s.ownPlugin != "" && mp.PluginID == s.ownPlugin {
					generation = s.loadGeneration
				}
				s.state = cast.State{PlayerState: "IDLE", IdleReason: "FINISHED", Position: endDur, Duration: endDur, LoadGeneration: generation}
				s.active = false
				s.stopping = false
				s.observedPlay = false
				s.ownLoaded = false
				s.ownPlugin = ""
				s.hasOwnDuration = false
				s.ownGrace = 0
				s.endLatched = true
				s.endDuration = endDur
				s.duration = endDur
				st := s.state
				s.mu.Unlock()
				s.emit(cast.Event{Type: cast.EventFinished, State: st})
				return
			}
		} else {
			s.endCount = 0
		}

		s.active = true
		s.observedPlay = true
		generation := uint64(0)
		if s.ownLoaded && s.ownPlugin != "" && mp.PluginID == s.ownPlugin {
			generation = s.loadGeneration
		}
		s.state = cast.State{PlayerState: mapECPState(mp.State), Position: pos, Duration: s.duration, UpdatedAt: now, PositionUnknown: !mp.PositionKnown, LoadGeneration: generation}
		st := s.state
		s.mu.Unlock()
		s.emit(cast.Event{Type: cast.EventStatus, State: st})
		return
	}

	// Unknown state: report it, never synthesize FINISHED.
	s.state = cast.State{PlayerState: strings.ToUpper(mp.State), Position: pos, Duration: s.duration}
	st := s.state
	s.mu.Unlock()
	s.emit(cast.Event{Type: cast.EventStatus, State: st})
}

// refreshState re-reads media-player after a seek without emitting events.
func (s *Session) refreshState(ctx context.Context) bool {
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	mp, err := s.client.GetMediaPlayer(rctx)
	cancel()
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !isActiveECPState(mp.State) || mp.Error {
		return false
	}
	s.state.PositionUnknown = !mp.PositionKnown
	if mp.PositionKnown {
		s.state.Position = mp.Position
	}
	s.lastAt = time.Now()
	// The receiver's duration must not overwrite our probe duration while we
	// own the playback (a residual external movie's duration may still be
	// reported right after Load or after a seek).
	if s.ownLoaded && s.hasOwnDuration {
		s.duration = s.ownDuration
		s.state.Duration = s.ownDuration
		if s.duration > 0 && s.state.Position > s.duration {
			s.state.Position = s.duration
		}
	} else if mp.Duration > 0 && !s.endLatched {
		s.duration = mp.Duration
		s.state.Duration = mp.Duration
	}
	if isActiveECPState(mp.State) {
		s.state.PlayerState = mapECPState(mp.State)
		s.active = true
		s.observedPlay = true
	}
	s.lastAt = time.Now()
	return true
}

// markSeekUnknown freezes progress after a seek result could not be observed.
// It only updates the still-owned generation; a replacement is left alone.
func (s *Session) markSeekUnknown(epoch, generation uint64) {
	now := time.Now()
	s.mu.Lock()
	if s.closed || !s.ownLoaded || s.loadEpoch != epoch || s.loadGeneration != generation {
		s.mu.Unlock()
		return
	}
	s.state.PlayerState = "UNKNOWN"
	s.state.PositionUnknown = true
	s.state.Stale = true
	s.state.UpdatedAt = now
	s.lastAt = now
	st := s.state
	s.mu.Unlock()
	s.emit(cast.Event{Type: cast.EventStatus, State: st})
}

// Snapshot extrapolates the position locally without any network access.
func (s *Session) Snapshot(now time.Time) cast.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state

	if s.endLatched {
		// The latched FINISHED state keeps the recorded end duration; a later
		// poll's mp.Duration must not corrupt it.
		endDur := s.endDuration
		if endDur <= 0 {
			endDur = s.duration
		}
		st.PlayerState = "IDLE"
		st.IdleReason = "FINISHED"
		if endDur > 0 {
			st.Position = endDur
			st.Duration = endDur
		}
	} else if s.duration > 0 {
		st.Duration = s.duration
		if st.Position > s.duration {
			st.Position = s.duration
		}
	}
	if st.Position < 0 {
		st.Position = 0
	}
	st.UpdatedAt = s.lastAt
	return st.ProgressAt(now)
}

// Status returns the snapshot, or an error when the Roku stopped answering.
func (s *Session) Status(context.Context) (cast.State, error) {
	s.mu.Lock()
	closed := s.closed
	disc := s.disconnected
	addr := s.client.Addr()
	s.mu.Unlock()
	if closed {
		return cast.State{}, errors.New("sesión Roku cerrada")
	}
	if disc {
		return cast.State{}, fmt.Errorf("Roku no responde en %s", addr)
	}
	return s.Snapshot(time.Now()), nil
}

// Load starts media on Media Assistant (or the legacy PlayOnRoku input when
// available). Without either it returns an instructional error and sends
// nothing.
func (s *Session) Load(ctx context.Context, m cast.Media) error {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	// Invalidate polls already in flight before any receiver calls. Bump again
	// when the accepted Load commits so queries started during setup are stale.
	s.mu.Lock()
	s.loadEpoch++
	s.mu.Unlock()
	apps, err := s.client.Apps(ctx)
	if err != nil {
		return fmt.Errorf("Roku apps: %w", err)
	}
	s.mu.Lock()
	s.hint = HintForApps(apps)
	s.mu.Unlock()

	isAudio := strings.HasPrefix(m.MIME, "audio/")
	q := url.Values{}
	q.Set("u", m.URL)
	if isAudio {
		q.Set("t", "a")
		q.Set("songFormat", formatFor(m))
		q.Set("songName", m.Title)
	} else {
		q.Set("t", "v")
		q.Set("videoFormat", videoFormatFor(m))
		q.Set("videoName", m.Title)
	}

	ownPlugin := ""
	legacyPlayback := false
	switch {
	case HasApp(apps, MediaAssistantAppID):
		ownPlugin = MediaAssistantAppID
		active, activeErr := s.client.ActiveApp(ctx)
		if activeErr == nil && active.ID == MediaAssistantAppID {
			if err := s.client.Input(ctx, MediaAssistantAppID, q); err != nil {
				return fmt.Errorf("Media Assistant input: %w", err)
			}
		} else {
			if err := s.client.Launch(ctx, MediaAssistantAppID, q); err != nil {
				return fmt.Errorf("Media Assistant launch: %w", err)
			}
		}
	case s.hasPlayOnRoku:
		legacyPlayback = true
		legacy := url.Values{}
		legacy.Set("t", q.Get("t"))
		legacy.Set("u", m.URL)
		if isAudio {
			legacy.Set("songName", m.Title)
		} else {
			legacy.Set("videoName", m.Title)
			legacy.Set("videoFormat", videoFormatFor(m))
		}
		if err := s.client.Input(ctx, LegacyPlayOnRokuID, legacy); err != nil {
			return fmt.Errorf("PlayOnRoku input: %w", err)
		}
	default:
		return fmt.Errorf(`no hay reproductor Roku: instala Media Assistant (canal 782875) y activa "Control by mobile apps → Network access"`)
	}

	s.mu.Lock()
	s.active = true
	s.stopping = false
	s.observedPlay = false
	// A fresh Load owns the playback. The previous duration (possibly an
	// external movie's) is discarded; SetDuration repopulates it from ffprobe.
	s.ownLoaded = true
	s.loadEpoch++
	s.loadGeneration = m.LoadGeneration
	s.seeking = false
	s.ownPlugin = ownPlugin
	s.legacyPlayback = legacyPlayback
	s.ownDuration = 0
	s.hasOwnDuration = false
	s.ownGrace = 2
	s.endCount = 0
	s.endLatched = false
	s.endDuration = 0
	s.duration = 0
	s.state = cast.State{PlayerState: "BUFFERING", LoadGeneration: s.loadGeneration}
	s.lastAt = time.Now()
	st := s.state
	s.mu.Unlock()
	s.emit(cast.Event{Type: cast.EventStatus, State: st})
	return nil
}

// videoFormatFor picks the Media Assistant format from the URL extension
// (falling back to the MIME), e.g. mp4/mkv/webm and hls for m3u8.
func videoFormatFor(m cast.Media) string {
	p := m.URL
	if u, err := url.Parse(m.URL); err == nil {
		p = u.Path
	}
	switch strings.TrimPrefix(strings.ToLower(path.Ext(p)), ".") {
	case "mp4", "m4v":
		return "mp4"
	case "mkv":
		return "mkv"
	case "webm":
		return "webm"
	case "mov":
		return "mov"
	case "ts":
		return "ts"
	case "m3u8":
		return "hls"
	}
	switch m.MIME {
	case "video/mp4":
		return "mp4"
	case "video/webm":
		return "webm"
	case "video/x-matroska":
		return "mkv"
	case "application/vnd.apple.mpegurl":
		return "hls"
	}
	return "mp4"
}

func formatFor(m cast.Media) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(m.URL)), ".")
	switch ext {
	case "mp3", "m4a", "aac", "flac", "wav", "ogg":
		return ext
	}
	switch m.MIME {
	case "audio/mpeg":
		return "mp3"
	case "audio/mp4", "audio/aac":
		return "m4a"
	case "audio/flac":
		return "flac"
	case "audio/wav":
		return "wav"
	case "audio/ogg":
		return "ogg"
	}
	return "mp3"
}

// Play/Pause send the matching ECP keypress; they require active media.
func (s *Session) Play(ctx context.Context) error {
	if !s.isActive() {
		return errors.New("Roku: sin medio activo")
	}
	return s.client.Keypress(ctx, "Play")
}

// Pause pauses the active media.
func (s *Session) Pause(ctx context.Context) error {
	if !s.isActive() {
		return errors.New("Roku: sin medio activo")
	}
	return s.client.Keypress(ctx, "Pause")
}

// Stop sends Home only when something is active. Close never does this.
func (s *Session) Stop(ctx context.Context) error {
	s.mu.Lock()
	active := s.active
	if active {
		s.stopping = true
	}
	s.mu.Unlock()
	if !active {
		return nil
	}
	return s.client.Keypress(ctx, "Home")
}

func (s *Session) isActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// Seek uses Media Assistant Fwd/Rev (approximately ten seconds per press).
// Limit each gesture to six keys. The target is clamped to
// [0, duration-5s] when the duration is known.
func (s *Session) Seek(ctx context.Context, pos time.Duration) error {
	if pos < 0 {
		pos = 0
	}
	s.mu.Lock()
	dur := s.duration
	if s.state.Duration > dur {
		dur = s.state.Duration
	}
	if dur > 0 {
		maxPos := dur - 5*time.Second
		if maxPos < 0 {
			maxPos = 0
		}
		if pos > maxPos {
			pos = maxPos
		}
	}
	if s.legacyPlayback || s.seeking || s.state.PositionUnknown || (!s.lastAt.IsZero() && time.Since(s.lastAt) > 7*time.Second) {
		s.mu.Unlock()
		return errors.New("Roku: posición o búsqueda no disponible")
	}
	cur := s.state.Position
	if s.state.PlayerState == "PLAYING" && !s.lastAt.IsZero() {
		cur += time.Since(s.lastAt)
	}
	active := s.active
	prevState := s.state.PlayerState
	s.mu.Unlock()
	if !active {
		return errors.New("Roku: sin medio activo")
	}

	delta := pos - cur
	steps := int(math.Round(math.Abs(delta.Seconds()) / 10))
	if steps > 6 {
		return errors.New("Roku: máximo 60 s por ajuste")
	}
	if steps == 0 {
		return nil
	}
	// Media Assistant maps Fwd/Rev to seek ±10s (overrideControls); Left and
	// Right are Roku's native trickplay and leave the player in odd states.
	keyName := "Fwd"
	if delta < 0 {
		keyName = "Rev"
	}

	s.mu.Lock()
	seekEpoch := s.loadEpoch
	seekGeneration := s.loadGeneration
	s.seeking = true
	s.endCount = 0
	s.mu.Unlock()
	recoveryNeeded := false
	defer func() {
		defer func() {
			s.mu.Lock()
			if s.loadEpoch == seekEpoch && s.loadGeneration == seekGeneration {
				s.seeking = false
			}
			s.mu.Unlock()
		}()
		s.mu.Lock()
		samePlayback := !s.closed && s.ownLoaded && !s.stopping && s.loadEpoch == seekEpoch && s.loadGeneration == seekGeneration
		s.mu.Unlock()
		if !recoveryNeeded || !samePlayback {
			return
		}
		// ECP keypress is a press-and-release, but Media Assistant can remain
		// in its Fwd/Rev trickplay state after an interrupted seek. Re-query
		// the still-owned generation and issue at most one explicit mode
		// correction. Never send Play to a replacement/unknown session.
		recoverCtx, recoverCancel := context.WithTimeout(s.ctx, 1200*time.Millisecond)
		defer recoverCancel()
		mp, err := s.client.GetMediaPlayer(recoverCtx)
		if err != nil || !isActiveECPState(mp.State) {
			s.markSeekUnknown(seekEpoch, seekGeneration)
			return
		}
		s.mu.Lock()
		stillSame := !s.closed && s.ownLoaded && !s.stopping && s.loadEpoch == seekEpoch && s.loadGeneration == seekGeneration &&
			(s.ownPlugin == "" || mp.PluginID == "" || mp.PluginID == s.ownPlugin)
		s.mu.Unlock()
		if !stillSame {
			return
		}
		key := "Play"
		if prevState == "PAUSED" {
			if mp.State != "play" {
				return // preserve a confirmed pause; never resume it blindly
			}
			key = "Pause" // explicit pause restores the pre-seek intent
		}
		if err := s.client.Keypress(recoverCtx, key); err != nil || !s.refreshState(recoverCtx) {
			s.markSeekUnknown(seekEpoch, seekGeneration)
		}
	}()

	for i := 0; i < steps; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.mu.Lock()
		valid := !s.closed && s.ownLoaded && !s.stopping && s.loadEpoch == seekEpoch && s.loadGeneration == seekGeneration
		s.mu.Unlock()
		if !valid {
			return errors.New("Roku: búsqueda cancelada por cambio de sesión")
		}
		recoveryNeeded = true
		if err := s.client.Keypress(ctx, keyName); err != nil {
			return err
		}
	}
	// Fwd/Rev pause the video: resume only if it was playing before.
	if prevState == "PLAYING" {
		if err := s.client.Keypress(ctx, "Play"); err != nil {
			return err
		}
		recoveryNeeded = false
	}
	if !s.refreshState(ctx) {
		s.markSeekUnknown(seekEpoch, seekGeneration)
		return errors.New("Roku: no se pudo confirmar el estado tras la búsqueda")
	}
	return nil
}

// allowedKeys is the exact ECP keypress allowlist exposed to the remote UI.
// Anything else is rejected before touching HTTP (no arbitrary ECP paths).
var allowedKeys = map[string]bool{
	"Home": true, "Rev": true, "Fwd": true, "Play": true, "Pause": true,
	"Select": true, "Left": true, "Right": true, "Down": true, "Up": true,
	"Back": true, "InstantReplay": true, "Info": true, "Backspace": true,
	"Search": true, "Enter": true, "VolumeDown": true, "VolumeUp": true,
	"VolumeMute": true, "PowerOn": true, "PowerOff": true,
}

// Key sends one allowlisted ECP keypress.
func (s *Session) Key(ctx context.Context, key string) error {
	if !allowedKeys[key] {
		return fmt.Errorf("tecla ECP no permitida: %q", key)
	}
	return s.client.Keypress(ctx, key)
}

// VolumeStep implements RelativeVolume: Roku only exposes volume keys.
func (s *Session) VolumeStep(ctx context.Context, up bool) error {
	if up {
		return s.client.Keypress(ctx, "VolumeUp")
	}
	return s.client.Keypress(ctx, "VolumeDown")
}

// ToggleMute implements RelativeVolume: it sends VolumeMute and flips the
// locally tracked mute flag.
func (s *Session) ToggleMute(ctx context.Context) error {
	if err := s.client.Keypress(ctx, "VolumeMute"); err != nil {
		return err
	}
	s.mu.Lock()
	s.muted = !s.muted
	s.mu.Unlock()
	return nil
}

// Muted is the locally tracked mute flag.
func (s *Session) Muted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.muted
}

// Close stops the poller and releases resources. It never sends Home or any
// keypress: stopping playback is Stop's job.
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	close(s.done)
	s.wg.Wait()
	return nil
}

// IdleForHistory requires a fresh ECP observation before an explicit restart.
func (s *Session) IdleForHistory(ctx context.Context) bool {
	mp, err := s.client.GetMediaPlayer(ctx)
	return err == nil && !mp.Error && (mp.State == "close" || mp.State == "stop")
}
