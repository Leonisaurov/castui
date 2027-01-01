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

	mu                      sync.Mutex
	loadMu                  sync.Mutex
	commandOnce             sync.Once
	commandGate             chan struct{} // orders keypresses against Stop and Load
	state                   cast.State
	lastAt                  time.Time
	active                  bool
	stopping                bool
	loading                 bool
	statusQuerySeq          uint64
	statusRefreshInFlight   bool
	statusRefreshToken      uint64
	seekStatusQueryInFlight bool
	seekStatusQueryToken    uint64
	loadCancel              context.CancelFunc
	seeking                 bool
	seekCancel              context.CancelFunc
	observedPlay            bool // an active ECP state was seen since the last Load
	disconnected            bool
	failures                int
	duration                time.Duration
	hint                    string
	muted                   bool
	closed                  bool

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

// ConfirmsFinish revalidates the terminal identity without claiming live
// transport ownership. A later external observation or disconnect invalidates
// a queued finish even if the TUI has not processed its status event yet.
func (s *Session) ConfirmsFinish(generation uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return generation != 0 && !s.closed && !s.disconnected && !s.loading &&
		!s.stopping && s.state.PlayerState == "IDLE" && s.state.IdleReason == "FINISHED" &&
		s.state.LoadGeneration == generation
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

func (s *Session) cancelSeekLocked() {
	if s.seekCancel != nil {
		s.seekCancel()
		s.seekCancel = nil
	}
	s.seeking = false
}

func (s *Session) lockCommand(ctx context.Context) error {
	s.commandOnce.Do(func() {
		s.commandGate = make(chan struct{}, 1)
		s.commandGate <- struct{}{}
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.commandGate:
		if err := ctx.Err(); err != nil {
			s.commandGate <- struct{}{}
			return err
		}
		return nil
	}
}

func (s *Session) unlockCommand() { s.commandGate <- struct{}{} }

func (s *Session) seekValidLocked(epoch, generation uint64) bool {
	return !s.closed && !s.loading && s.ownLoaded && !s.legacyPlayback && s.ownPlugin != "" &&
		!s.stopping && s.seeking && s.loadEpoch == epoch && s.loadGeneration == generation
}

// ownedObservationLocked compares the receiver's current ECP identity with
// the immutable identity captured by Load. A missing duration is inconclusive;
// a different known duration is a contradiction even when the plugin matches.
func (s *Session) ownedObservationLocked(mp MediaPlayer) (confirmed, contradiction bool) {
	if !s.ownLoaded || s.ownPlugin == "" || mp.PluginID == "" {
		return false, false
	}
	if mp.PluginID != s.ownPlugin {
		return false, true
	}
	if s.hasOwnDuration && s.ownDuration > 0 {
		if mp.Duration <= 0 {
			return false, false
		}
		if absDuration(mp.Duration-s.ownDuration) > 2*time.Second {
			return false, true
		}
	}
	return true, false
}

func (s *Session) invalidateOwnedObservationLocked(now time.Time) {
	s.ownLoaded = false
	s.ownPlugin = ""
	s.hasOwnDuration = false
	s.ownGrace = 0
	s.loadEpoch++
	s.cancelSeekLocked()
	s.state.LoadGeneration = 0
	s.state.PositionUnknown = true
	s.state.Stale = true
	s.state.UpdatedAt = now
	s.lastAt = now
}

func (s *Session) sendSeekKey(ctx context.Context, key string, epoch, generation uint64) error {
	if err := s.lockCommand(ctx); err != nil {
		return err
	}
	defer s.unlockCommand()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	valid := s.seekValidLocked(epoch, generation)
	s.mu.Unlock()
	if !valid {
		return errors.New("Roku: búsqueda cancelada por cambio de sesión")
	}
	return s.client.Keypress(ctx, key)
}

// observeOwnedSeek queries and applies one receiver observation only when the
// load token and exact Media Assistant plugin still match after the HTTP call.
func (s *Session) observeOwnedSeek(ctx context.Context, epoch, generation uint64) (MediaPlayer, bool) {
	s.mu.Lock()
	if s.statusRefreshInFlight || s.seekStatusQueryInFlight {
		s.mu.Unlock()
		return MediaPlayer{}, false
	}
	s.statusQuerySeq++
	querySeq := s.statusQuerySeq
	s.seekStatusQueryToken++
	queryToken := s.seekStatusQueryToken
	s.seekStatusQueryInFlight = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.seekStatusQueryToken == queryToken {
			s.seekStatusQueryInFlight = false
		}
		s.mu.Unlock()
	}()
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	mp, err := s.client.GetMediaPlayer(rctx)
	cancel()
	if err != nil || !isActiveECPState(mp.State) || mp.Error {
		return mp, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.seekValidLocked(epoch, generation) || querySeq != s.statusQuerySeq {
		return mp, false
	}
	owned, contradiction := s.ownedObservationLocked(mp)
	if contradiction {
		s.invalidateOwnedObservationLocked(time.Now())
		return mp, false
	}
	if !owned {
		return mp, false
	}
	s.applyMediaObservationLocked(mp, time.Now())
	return mp, true
}

func (s *Session) applyMediaObservationLocked(mp MediaPlayer, now time.Time) {
	s.state.PositionUnknown = !mp.PositionKnown
	if mp.PositionKnown {
		s.state.Position = mp.Position
		// A known receiver position supersedes uncertainty from an older seek.
		s.state.SeekRecoveryUncertain = false
	}
	s.state.UpdatedAt = now
	s.lastAt = now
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
	s.state.PlayerState = mapECPState(mp.State)
	s.active = true
	s.observedPlay = true
}

func (s *Session) pollOnce() {
	s.mu.Lock()
	if s.statusRefreshInFlight || s.seekStatusQueryInFlight {
		s.mu.Unlock()
		return
	}
	pollEpoch := s.loadEpoch
	s.statusQuerySeq++
	querySeq := s.statusQuerySeq
	closed := s.closed
	loading := s.loading
	s.mu.Unlock()
	if closed || loading {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	mp, err := s.client.GetMediaPlayer(ctx)
	cancel()
	now := time.Now()

	s.mu.Lock()
	if s.closed || pollEpoch != s.loadEpoch || querySeq != s.statusQuerySeq {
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
		_, contradiction := s.ownedObservationLocked(mp)
		if contradiction {
			s.invalidateOwnedObservationLocked(now)
			logf("OWNERSHIP lost during seek: receiver identity contradicted the loaded media")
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
			_, contradiction := s.ownedObservationLocked(mp)
			if contradiction {
				s.invalidateOwnedObservationLocked(now)
				logf("OWNERSHIP lost: receiver identity contradicted the loaded media")
			}
		}
	}

	prevActive := s.active
	prevState := s.state.PlayerState
	seekRecoveryUncertain := s.state.SeekRecoveryUncertain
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
		if owned, _ := s.ownedObservationLocked(mp); owned {
			generation = s.loadGeneration
		}
		s.active = false
		s.stopping = false
		s.observedPlay = false
		s.ownLoaded = false
		s.loadEpoch++
		s.cancelSeekLocked()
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
			s.loadEpoch++
			s.cancelSeekLocked()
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
			if owned, _ := s.ownedObservationLocked(mp); owned {
				generation = s.loadGeneration
			}
			s.state = cast.State{PlayerState: mapECPState(mp.State), Position: pos, Duration: s.duration,
				UpdatedAt: now, PositionUnknown: !mp.PositionKnown, SeekRecoveryUncertain: seekRecoveryUncertain, LoadGeneration: generation}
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
			// Repeated close after an identified natural close is an echo,
			// not a new finish. A stop or contradictory identity is not.
			if mp.State == "close" && s.state.PlayerState == "IDLE" &&
				s.state.IdleReason == "FINISHED" && s.state.LoadGeneration != 0 &&
				(mp.PluginID == MediaAssistantAppID) &&
				(mp.Duration == 0 || absDuration(mp.Duration-s.state.Duration) <= 2*time.Second) {
				s.mu.Unlock()
				return
			}
			reason := ""
			if mp.State == "stop" {
				reason = "CANCELLED"
			}
			s.state = cast.State{PlayerState: "IDLE", IdleReason: reason, Position: pos, Duration: s.duration}
			s.ownLoaded = false
			s.loadEpoch++
			s.cancelSeekLocked()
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
		ownedFinish, contradiction := s.ownedObservationLocked(mp)
		if contradiction {
			s.invalidateOwnedObservationLocked(now)
		}
		if ownedFinish && s.loadGeneration == observedGeneration {
			generation = s.loadGeneration
		}
		finalTolerance := 2 * time.Second
		closeDuration := s.duration
		if mp.Duration > 0 && (closeDuration <= 0 || absDuration(mp.Duration-closeDuration) <= finalTolerance) {
			closeDuration = mp.Duration
		}
		nearConfirmedEnd := mp.PositionKnown && closeDuration > 0 && pos+finalTolerance >= closeDuration
		finished := mp.State == "close" && observed && !s.stopping && nearConfirmedEnd &&
			ownedFinish && s.ownLoaded && s.loadGeneration == observedGeneration && appErr == nil && app.ID == MediaAssistantAppID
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
		s.loadEpoch++
		s.cancelSeekLocked()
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
		ownedIdentity, _ := s.ownedObservationLocked(mp)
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
				// Retain the already-proven terminal generation while subsequent
				// polls do not contradict it. Live ownership remains false.
				generation := s.state.LoadGeneration
				if mp.PluginID != "" && mp.PluginID != MediaAssistantAppID ||
					mp.Duration > 0 && absDuration(mp.Duration-endDur) > 2*time.Second {
					generation = 0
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
				if owned, _ := s.ownedObservationLocked(mp); owned {
					generation = s.loadGeneration
				}
				s.state = cast.State{PlayerState: "IDLE", IdleReason: "FINISHED", Position: endDur, Duration: endDur, LoadGeneration: generation}
				s.active = false
				s.stopping = false
				s.observedPlay = false
				s.ownLoaded = false
				s.loadEpoch++
				s.cancelSeekLocked()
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
		if owned, _ := s.ownedObservationLocked(mp); owned {
			generation = s.loadGeneration
		}
		s.state = cast.State{PlayerState: mapECPState(mp.State), Position: pos, Duration: s.duration, UpdatedAt: now,
			PositionUnknown: !mp.PositionKnown, SeekRecoveryUncertain: seekRecoveryUncertain, LoadGeneration: generation}
		st := s.state
		s.mu.Unlock()
		s.emit(cast.Event{Type: cast.EventStatus, State: st})
		return
	}

	// Unknown state: report it, never synthesize FINISHED.
	generation := uint64(0)
	if owned, _ := s.ownedObservationLocked(mp); owned {
		generation = s.loadGeneration
	}
	s.state = cast.State{PlayerState: strings.ToUpper(mp.State), Position: pos, Duration: s.duration,
		PositionUnknown: !mp.PositionKnown, SeekRecoveryUncertain: seekRecoveryUncertain, LoadGeneration: generation}
	st := s.state
	s.mu.Unlock()
	s.emit(cast.Event{Type: cast.EventStatus, State: st})
}

// refreshState re-reads media-player after a seek without emitting events.
func (s *Session) refreshState(ctx context.Context) bool {
	s.mu.Lock()
	epoch, generation := s.loadEpoch, s.loadGeneration
	s.mu.Unlock()
	return s.refreshStateAt(ctx, epoch, generation, false)
}

func (s *Session) refreshStateAt(ctx context.Context, epoch, generation uint64, requireOwned bool) bool {
	s.mu.Lock()
	if s.statusRefreshInFlight || s.seekStatusQueryInFlight {
		s.mu.Unlock()
		return false
	}
	s.statusQuerySeq++
	querySeq := s.statusQuerySeq
	s.seekStatusQueryToken++
	queryToken := s.seekStatusQueryToken
	s.seekStatusQueryInFlight = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.seekStatusQueryToken == queryToken {
			s.seekStatusQueryInFlight = false
		}
		s.mu.Unlock()
	}()
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	mp, err := s.client.GetMediaPlayer(rctx)
	cancel()
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.loading || s.loadEpoch != epoch || s.loadGeneration != generation || querySeq != s.statusQuerySeq {
		return false
	}
	if requireOwned {
		if !s.seekValidLocked(epoch, generation) || mp.PluginID == "" || mp.PluginID != s.ownPlugin {
			return false
		}
	} else if s.ownLoaded && (s.ownPlugin == "" || mp.PluginID != s.ownPlugin) {
		return false
	}
	if !isActiveECPState(mp.State) || mp.Error {
		return false
	}
	s.applyMediaObservationLocked(mp, time.Now())
	return true
}

// RefreshStatus performs one explicit, bounded /query/media-player read. It
// leaves the cached Status path used by routine display polling untouched and
// only applies a response for the same session generation that issued it.
func (s *Session) RefreshStatus(ctx context.Context) (cast.State, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return cast.State{}, errors.New("sesión Roku cerrada")
	}
	if s.loading || s.seeking {
		st := s.state
		s.mu.Unlock()
		return st, errors.New("sesión Roku ocupada; no se actualizó el estado")
	}
	epoch, generation := s.loadEpoch, s.loadGeneration
	s.statusQuerySeq++
	querySeq := s.statusQuerySeq
	s.statusRefreshToken++
	refreshToken := s.statusRefreshToken
	s.statusRefreshInFlight = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.statusRefreshToken == refreshToken {
			s.statusRefreshInFlight = false
		}
		s.mu.Unlock()
	}()

	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	mp, err := s.client.GetMediaPlayer(rctx)
	cancel()
	if err != nil {
		return s.Snapshot(time.Now()), err
	}

	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.loading || s.seeking || s.loadEpoch != epoch ||
		s.loadGeneration != generation || s.statusQuerySeq != querySeq {
		return s.state, errors.New("respuesta Roku descartada por cambio de sesión o estado más reciente")
	}
	if mp.Error || !isActiveECPState(mp.State) {
		return s.state, errors.New("Roku no confirmó una reproducción activa")
	}

	fresh := cast.State{
		PlayerState: mapECPState(mp.State), Position: mp.Position,
		Duration: mp.Duration, UpdatedAt: now, PositionUnknown: !mp.PositionKnown,
	}
	if s.ownLoaded {
		owned, contradiction := s.ownedObservationLocked(mp)
		if owned {
			s.applyMediaObservationLocked(mp, now)
			s.state.LoadGeneration = generation
			s.failures = 0
			s.disconnected = false
			return s.state, nil
		}
		if !contradiction {
			// Missing receiver identity is not proof that the same item is still
			// loaded. Keep the prior sample and its uncertainty marker intact.
			return s.state, errors.New("Roku no confirmó la identidad del medio cargado")
		}
		s.invalidateOwnedObservationLocked(now)
		// A contradictory but fresh active observation is visible as external
		// playback, with no owner generation and no autonomous queue event.
		fresh.SeekRecoveryUncertain = false
		s.state = fresh
		s.duration = fresh.Duration
		s.lastAt = now
		s.active = true
		s.observedPlay = true
		s.failures = 0
		s.disconnected = false
		return s.state, nil
	}

	if s.endLatched {
		// A refresh is not evidence that a finished item started again.
		return s.state, nil
	}
	s.state = fresh
	s.duration = fresh.Duration
	s.lastAt = now
	s.active = true
	s.observedPlay = true
	s.failures = 0
	s.disconnected = false
	return s.state, nil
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
	s.state.SeekRecoveryUncertain = false
	s.state.Stale = true
	s.state.UpdatedAt = now
	s.lastAt = now
	st := s.state
	s.mu.Unlock()
	s.emit(cast.Event{Type: cast.EventStatus, State: st})
}

// markSeekRecoveryUncertain preserves the latest known receiver position and
// state while flagging that the requested seek could not be safely reconciled.
func (s *Session) markSeekRecoveryUncertain(epoch, generation uint64) {
	now := time.Now()
	s.mu.Lock()
	if s.closed || !s.ownLoaded || s.loadEpoch != epoch || s.loadGeneration != generation {
		s.mu.Unlock()
		return
	}
	s.state.SeekRecoveryUncertain = true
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
// A receiver's explicit client-error refusal is distinct from a timeout or
// transport error after submitting the playback URL. The latter stays ambiguous.
func rokuLoadPostError(err error) error {
	var status ecpPostStatus
	if errors.As(err, &status) {
		switch status.status {
		case 400, 401, 403, 404, 405, 415, 422:
			return fmt.Errorf("%w: %w", streaming.ErrLoadRejected, err)
		}
	}
	return err
}

func (s *Session) Load(ctx context.Context, m cast.Media) error {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	// Invalidate polls already in flight before any receiver calls. Bump again
	// when the accepted Load commits so queries started during setup are stale.
	loadCtx, loadCancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		loadCancel()
		return errors.New("sesión Roku cerrada")
	}
	s.loadEpoch++
	loadEpoch := s.loadEpoch
	s.cancelSeekLocked()
	s.loading = true
	s.loadCancel = loadCancel
	s.mu.Unlock()
	defer func() {
		loadCancel()
		s.mu.Lock()
		if s.loadEpoch == loadEpoch {
			s.loading = false
			s.loadCancel = nil
		}
		s.mu.Unlock()
	}()
	apps, err := s.client.Apps(loadCtx)
	if err != nil {
		return fmt.Errorf("%w: Roku apps: %w", streaming.ErrLoadRejected, err)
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

	if err := s.lockCommand(loadCtx); err != nil {
		return fmt.Errorf("Roku: carga cancelada: %w", err)
	}
	defer s.unlockCommand()
	s.mu.Lock()
	loadValid := !s.closed && s.loading && s.loadEpoch == loadEpoch
	if loadValid {
		s.stopping = false
	}
	s.mu.Unlock()
	if !loadValid {
		return errors.New("Roku: carga cancelada por cambio de sesión")
	}

	ownPlugin := ""
	legacyPlayback := false
	switch {
	case HasApp(apps, MediaAssistantAppID):
		ownPlugin = MediaAssistantAppID
		active, activeErr := s.client.ActiveApp(loadCtx)
		if activeErr == nil && active.ID == MediaAssistantAppID {
			if err := s.client.Input(loadCtx, MediaAssistantAppID, q); err != nil {
				return fmt.Errorf("Media Assistant input: %w", rokuLoadPostError(err))
			}
		} else {
			if err := s.client.Launch(loadCtx, MediaAssistantAppID, q); err != nil {
				return fmt.Errorf("Media Assistant launch: %w", rokuLoadPostError(err))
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
		if err := s.client.Input(loadCtx, LegacyPlayOnRokuID, legacy); err != nil {
			return fmt.Errorf("PlayOnRoku input: %w", rokuLoadPostError(err))
		}
	default:
		return fmt.Errorf(`no hay reproductor Roku: instala Media Assistant (canal 782875) y activa "Control by mobile apps → Network access"`)
	}

	s.mu.Lock()
	if s.closed || !s.loading || s.loadEpoch != loadEpoch || s.stopping {
		s.mu.Unlock()
		return errors.New("Roku: carga cancelada por cambio de sesión")
	}
	s.active = true
	s.stopping = false
	s.loading = false
	s.loadCancel = nil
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
	return s.userPlaybackKey(ctx, "Play")
}

// Pause pauses the active media.
func (s *Session) Pause(ctx context.Context) error {
	return s.userPlaybackKey(ctx, "Pause")
}

func (s *Session) userPlaybackKey(ctx context.Context, key string) error {
	return s.sendRemotePlaybackKey(ctx, key, true)
}

func (s *Session) sendRemotePlaybackKey(ctx context.Context, key string, requireActive bool) error {
	s.mu.Lock()
	active := s.active
	if !requireActive || active {
		s.loadEpoch++
		s.cancelSeekLocked()
		if s.loading {
			s.loading = false
			if s.loadCancel != nil {
				s.loadCancel()
				s.loadCancel = nil
			}
		}
		if key == "Home" {
			s.stopping = true
		}
	}
	s.mu.Unlock()
	if requireActive && !active {
		return errors.New("Roku: sin medio activo")
	}
	if err := s.lockCommand(ctx); err != nil {
		return err
	}
	defer s.unlockCommand()
	return s.client.Keypress(ctx, key)
}

// Stop sends Home only when something is active. Close never does this.
func (s *Session) Stop(ctx context.Context) error {
	s.mu.Lock()
	active := s.active
	if s.loading {
		s.loadEpoch++
		s.loading = false
		if s.loadCancel != nil {
			s.loadCancel()
			s.loadCancel = nil
		}
	}
	if active {
		s.stopping = true
		s.loadEpoch++
		s.cancelSeekLocked()
	} else if s.seeking {
		s.loadEpoch++
		s.cancelSeekLocked()
	}
	s.mu.Unlock()
	if !active {
		return nil
	}
	if err := s.lockCommand(ctx); err != nil {
		return err
	}
	defer s.unlockCommand()
	return s.client.Keypress(ctx, "Home")
}

func (s *Session) isActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// Seek uses Media Assistant Fwd/Rev (approximately ten seconds per press).
// Long gestures run in three-key batches, re-observe the owned receiver after
// every batch, and stop on unknown/no-progress state. The hard budget is 120
// keypresses and the whole operation has a 45-second deadline.
func (s *Session) Seek(ctx context.Context, pos time.Duration) error {
	if pos < 0 {
		pos = 0
	}
	seekCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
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
	if s.legacyPlayback || s.loading || s.seeking || s.stopping || !s.ownLoaded || s.ownPlugin == "" || s.state.PositionUnknown ||
		(!s.lastAt.IsZero() && time.Since(s.lastAt) > 7*time.Second) {
		s.mu.Unlock()
		cancel()
		return errors.New("Roku: posición o búsqueda no disponible")
	}
	if !s.active {
		s.mu.Unlock()
		cancel()
		return errors.New("Roku: sin medio activo")
	}
	epoch, generation := s.loadEpoch, s.loadGeneration
	previousState := s.state.PlayerState
	s.seeking = true
	s.seekCancel = cancel
	s.endCount = 0
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		if s.loadEpoch == epoch && s.loadGeneration == generation {
			s.seeking = false
			s.seekCancel = nil
		}
		s.mu.Unlock()
	}()

	first, ok := s.observeOwnedSeek(seekCtx, epoch, generation)
	if !ok || !first.PositionKnown {
		s.markSeekUnknown(epoch, generation)
		return fmt.Errorf("Roku: posición del receptor desconocida o sesión reemplazada (ok=%v state=%q known=%v plugin=%q)", ok, first.State, first.PositionKnown, first.PluginID)
	}
	remaining := pos - first.Position
	if absDuration(remaining) <= 5*time.Second {
		return nil
	}
	budget := int(math.Round(math.Abs(remaining.Seconds()) / 10))
	if budget > 120 {
		return errors.New("Roku: el ajuste excede el presupuesto seguro de 120 pasos")
	}
	used := 0
	current := first
	for used < budget {
		if err := seekCtx.Err(); err != nil {
			return err
		}
		remaining = pos - current.Position
		if absDuration(remaining) <= 5*time.Second {
			break
		}
		stepBudget := int(math.Round(math.Abs(remaining.Seconds()) / 10))
		if stepBudget == 0 {
			break
		}
		batch := min(3, min(stepBudget, budget-used))
		key := "Fwd"
		if remaining < 0 {
			key = "Rev"
		}
		before := current.Position
		for i := 0; i < batch; i++ {
			if err := s.sendSeekKey(seekCtx, key, epoch, generation); err != nil {
				if seekCtx.Err() == nil {
					attempted := i + 1
					if !definiteSeekRefusal(err) && !s.reconcileSeekModeAfterProgress(seekCtx, epoch, generation, previousState, before, pos, time.Duration(attempted)*15*time.Second) {
						s.markSeekUnknown(epoch, generation)
					}
				} else {
					s.markSeekUnknown(epoch, generation)
				}
				return err
			}
			used++
		}
		settle := time.NewTimer(100 * time.Millisecond)
		select {
		case <-seekCtx.Done():
			if !settle.Stop() {
				select {
				case <-settle.C:
				default:
				}
			}
			s.markSeekUnknown(epoch, generation)
			return seekCtx.Err()
		case <-settle.C:
		}
		var observed bool
		current, observed = s.observeOwnedSeek(seekCtx, epoch, generation)
		if !observed || !current.PositionKnown {
			s.markSeekUnknown(epoch, generation)
			return errors.New("Roku: no se pudo reobservar la posición de la sesión propia")
		}
		if !seekProgressConfirmed(before, pos, current.Position, time.Duration(batch)*15*time.Second) {
			// A changed but implausible position, movement away from the goal,
			// or overshoot beyond tolerance is visible as the receiver reported
			// it, but never authorizes another batch or mode recovery.
			s.markSeekRecoveryUncertain(epoch, generation)
			return fmt.Errorf("Roku: búsqueda incierta; el receptor no confirmó un paso plausible hacia el objetivo")
		}
	}
	if absDuration(pos-current.Position) > 5*time.Second && used >= budget {
		// Exhausting the finite budget does not prove the requested position
		// was reached. Keep the observed receiver position and mode; do not
		// send Play/Pause as a cosmetic recovery.
		s.markSeekRecoveryUncertain(epoch, generation)
		return errors.New("Roku: búsqueda detenida al alcanzar el presupuesto de pasos")
	}
	if !s.reconcileSeekMode(seekCtx, epoch, generation, previousState) {
		s.markSeekUnknown(epoch, generation)
		return errors.New("Roku: no se pudo confirmar el estado tras la búsqueda")
	}
	return nil
}

// reconcileSeekMode reobserves the same owned load and sends at most one
// explicit key only if the receiver is in a confirmed mode different from the
// mode that was active before seeking. It never guesses through BUFFERING or
// a missing plugin identity.
func (s *Session) reconcileSeekMode(ctx context.Context, epoch, generation uint64, desired string) bool {
	mp, ok := s.observeOwnedSeek(ctx, epoch, generation)
	if !ok {
		return false
	}
	return s.reconcileSeekModeFromObservation(ctx, epoch, generation, desired, mp)
}

func (s *Session) reconcileSeekModeAfterProgress(ctx context.Context, epoch, generation uint64, desired string, from, target, maxDisplacement time.Duration) bool {
	mp, ok := s.observeOwnedSeek(ctx, epoch, generation)
	if !ok || !mp.PositionKnown {
		return false
	}
	if !seekProgressConfirmed(from, target, mp.Position, maxDisplacement) {
		s.markSeekRecoveryUncertain(epoch, generation)
		return true
	}
	if !s.reconcileSeekModeFromObservation(ctx, epoch, generation, desired, mp) {
		s.markSeekRecoveryUncertain(epoch, generation)
	}
	return true
}

func seekProgressConfirmed(from, target, actual, maxDisplacement time.Duration) bool {
	displacement := absDuration(actual - from)
	if displacement < 5*time.Second || maxDisplacement <= 0 || displacement > maxDisplacement {
		return false
	}
	beforeDistance := absDuration(target - from)
	afterDistance := absDuration(target - actual)
	if beforeDistance-afterDistance < 5*time.Second {
		return false
	}
	// Accept only coarse step rounding at the target. Passing it by more than
	// Roku's approximate tolerance is an overshoot, not a successful seek.
	if (target > from && actual > target || target < from && actual < target) && afterDistance > 5*time.Second {
		return false
	}
	return true
}

func definiteSeekRefusal(err error) bool {
	var status ecpPostStatus
	return errors.As(err, &status) && status.status >= 400 && status.status < 500
}

func (s *Session) reconcileSeekModeFromObservation(ctx context.Context, epoch, generation uint64, desired string, mp MediaPlayer) bool {
	want := ""
	switch desired {
	case "PLAYING":
		want = "play"
	case "PAUSED":
		want = "pause"
	default:
		return false
	}
	if mp.State == want {
		return true
	}
	key := ""
	if desired == "PLAYING" && mp.State == "pause" {
		key = "Play"
	} else if desired == "PAUSED" && mp.State == "play" {
		key = "Pause"
	} else {
		return false
	}
	if err := s.sendSeekKey(ctx, key, epoch, generation); err != nil {
		return false
	}
	confirmed, ok := s.observeOwnedSeek(ctx, epoch, generation)
	return ok && confirmed.State == want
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
	if key == "Play" || key == "Pause" {
		return s.sendRemotePlaybackKey(ctx, key, false)
	}
	if key == "Home" {
		return s.sendRemotePlaybackKey(ctx, key, false)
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
	s.loadEpoch++
	s.cancelSeekLocked()
	if s.loadCancel != nil {
		s.loadCancel()
		s.loadCancel = nil
	}
	s.loading = false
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
