package dlna

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/streaming"
)

const (
	soapNamespace       = "http://schemas.xmlsoap.org/soap/envelope/"
	soapTimeout         = 5 * time.Second
	soapBodyLimit       = 1 << 20
	maxDIDLMetadataSize = 256 << 10
	startupWindow       = 30 * time.Second
)

// SessionConfig configures a renderer session. Service types and control URLs
// come from its validated UPnP description; Client and PollInterval are test seams.
type SessionConfig struct {
	AVTransportServiceType       string
	AVTransportControlURL        string
	ConnectionManagerServiceType string
	ConnectionManagerControlURL  string
	Client                       *http.Client
	PollInterval                 time.Duration
	AssumeNearEndStopIsFinish    bool
}

// Session controls one renderer's AVTransport service.
type Session struct {
	avTransportURL               string
	avTransportServiceType       string
	connectionManagerURL         string
	connectionManagerServiceType string
	client                       *http.Client
	protocolInfo                 []string
	caps                         streaming.Capabilities
	pollInterval                 time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	events chan streaming.Event

	opMu                       sync.Mutex
	mu                         sync.Mutex
	state                      streaming.State
	closed                     bool
	ownedURI                   string
	ownsPlayback               bool
	loadGeneration             uint64
	startPending               bool
	startDeadline              time.Time
	lastDisconnected           bool
	assumeNearEndStopIsFinish  bool
	finishedGeneration         uint64
	finishEventGeneration      uint64
	observedPlayingGeneration  uint64
	finishBaselinePosition     time.Duration
	finishBaselineSet          bool
	finishEligibleGeneration   uint64
	seekFinishAwaitingProgress bool
	seekFinishBaselineSet      bool
	seekFinishBaseline         time.Duration
	seekFinishTarget           time.Duration
}

type soapArgument struct {
	Name  string
	Value string
}

type soapFault struct {
	FaultString string `xml:"faultstring"`
	Detail      struct {
		UPnPError struct {
			Description string `xml:"errorDescription"`
		} `xml:"UPnPError"`
	} `xml:"detail"`
}

// NewSession queries the renderer's sink protocol list before accepting media.
func NewSession(ctx context.Context, config SessionConfig) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	avTransportURL, err := validateControlURL(config.AVTransportControlURL)
	if err != nil {
		return nil, fmt.Errorf("AVTransport control URL: %w", err)
	}
	connectionManagerURL, err := validateControlURL(config.ConnectionManagerControlURL)
	if err != nil {
		return nil, fmt.Errorf("ConnectionManager control URL: %w", err)
	}
	avTransportType, err := validateServiceType(config.AVTransportServiceType, "AVTransport", AVTransportServiceType)
	if err != nil {
		return nil, err
	}
	connectionManagerType, err := validateServiceType(config.ConnectionManagerServiceType, "ConnectionManager", ConnectionManagerServiceType)
	if err != nil {
		return nil, err
	}
	client := config.Client
	if client == nil {
		client = &http.Client{}
	}
	clientCopy := *client
	if clientCopy.Timeout <= 0 {
		clientCopy.Timeout = soapTimeout
	}
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	interval := config.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	sessionCtx, cancel := context.WithCancel(ctx)
	s := &Session{
		avTransportURL:               avTransportURL,
		avTransportServiceType:       avTransportType,
		connectionManagerURL:         connectionManagerURL,
		connectionManagerServiceType: connectionManagerType,
		client:                       &clientCopy,
		pollInterval:                 interval,
		ctx:                          sessionCtx,
		cancel:                       cancel,
		done:                         make(chan struct{}),
		events:                       make(chan streaming.Event, 16),
		state:                        streaming.State{PlayerState: "IDLE", UpdatedAt: time.Now()},
		assumeNearEndStopIsFinish:    config.AssumeNearEndStopIsFinish,
	}
	values, err := s.soap(ctx, connectionManagerURL, connectionManagerType, "GetProtocolInfo", nil)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("ConnectionManager GetProtocolInfo: %w", err)
	}
	s.protocolInfo = parseSinkProtocolInfo(values["Sink"])
	if len(s.protocolInfo) == 0 {
		cancel()
		return nil, errors.New("renderer advertised no HTTP media sink protocols")
	}
	s.caps = streaming.Capabilities{
		LoadLocal:           true,
		LoadURL:             true,
		Play:                true,
		Pause:               true,
		Stop:                true,
		Seek:                true,
		Status:              true,
		PushStatus:          true,
		DLNAContentFeatures: true,
		SupportedMIMETypes:  supportedMIMETypes(s.protocolInfo),
	}
	go s.pollLoop()
	return s, nil
}

func validateServiceType(raw, name, fallback string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	prefix := "urn:schemas-upnp-org:service:" + name + ":"
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, strings.ToLower(prefix)) {
		return "", fmt.Errorf("invalid UPnP service type %q", raw)
	}
	version := lower[len(prefix):]
	if version == "" {
		return "", fmt.Errorf("invalid UPnP service type %q", raw)
	}
	for _, char := range version {
		if char < '0' || char > '9' {
			return "", fmt.Errorf("invalid UPnP service type %q", raw)
		}
	}
	parsed, err := strconv.Atoi(version)
	if err != nil || parsed < 1 {
		return "", fmt.Errorf("invalid UPnP service type %q", raw)
	}
	return raw, nil
}

func validateControlURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("expected absolute HTTP(S) URL without user information")
	}
	return u.String(), nil
}

func (s *Session) Protocol() string { return Protocol }

func (s *Session) Capabilities() streaming.Capabilities {
	s.mu.Lock()
	defer s.mu.Unlock()
	caps := s.caps
	caps.SupportedMIMETypes = append([]string(nil), caps.SupportedMIMETypes...)
	return caps
}

func (s *Session) Events() <-chan streaming.Event { return s.events }

func (s *Session) SupportsMedia(media streaming.Media) bool {
	if !s.Capabilities().SupportsMedia(media) {
		return false
	}
	return s.supportsMIME(media.MIME)
}

func (s *Session) supportsMIME(mimeType string) bool {
	mimeType = normalizeMIME(mimeType)
	for _, entry := range s.protocolInfo {
		parts := strings.SplitN(entry, ":", 4)
		if len(parts) != 4 || !strings.EqualFold(parts[0], "http-get") {
			continue
		}
		sinkMIME := strings.ToLower(strings.TrimSpace(parts[2]))
		if sinkMIME == "*" || sinkMIME == mimeType ||
			strings.HasSuffix(sinkMIME, "/*") && strings.HasPrefix(mimeType, strings.TrimSuffix(sinkMIME, "*")) {
			return true
		}
	}
	return false
}

func (s *Session) Load(ctx context.Context, media streaming.Media) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.SupportsMedia(media) {
		return fmt.Errorf("renderer sink protocol info has not advertised %q", normalizeMIME(media.MIME))
	}
	if err := validateMediaURL(media.URL); err != nil {
		return err
	}
	protocolInfo := "http-get:*:" + normalizeMIME(media.MIME) + ":*"
	metadata := buildDIDL(media, protocolInfo)
	if _, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "SetAVTransportURI", []soapArgument{
		{Name: "InstanceID", Value: "0"},
		{Name: "CurrentURI", Value: media.URL},
		{Name: "CurrentURIMetaData", Value: metadata},
	}); err != nil {
		return fmt.Errorf("AVTransport SetAVTransportURI: %w", err)
	}
	s.mu.Lock()
	s.ownedURI = media.URL
	s.ownsPlayback = true
	s.loadGeneration = media.LoadGeneration
	s.startPending = true
	s.startDeadline = time.Now().Add(startupWindow)
	s.finishedGeneration = 0
	s.finishEventGeneration = 0
	s.observedPlayingGeneration = 0
	s.finishBaselinePosition = 0
	s.finishBaselineSet = false
	s.finishEligibleGeneration = media.LoadGeneration
	s.seekFinishAwaitingProgress = false
	s.seekFinishBaselineSet = false
	s.state = streaming.State{PlayerState: "BUFFERING", Duration: media.Duration, UpdatedAt: time.Now(), LoadGeneration: media.LoadGeneration}
	s.mu.Unlock()
	if _, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "Play", []soapArgument{
		{Name: "InstanceID", Value: "0"},
		{Name: "Speed", Value: "1"},
	}); err != nil {
		if isTimeoutError(err) && ctx.Err() == nil {
			s.mu.Lock()
			s.state.PlayerState = "BUFFERING"
			s.state.IdleReason = ""
			s.state.UpdatedAt = time.Now()
			state := s.state
			s.mu.Unlock()
			s.emit(streaming.Event{Type: streaming.EventStatus, State: state})
			return nil
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*soapTimeout)
		stopped, stopErr := s.stopIfOwnedLocked(stopCtx)
		cancel()
		s.mu.Lock()
		if stopped {
			s.ownsPlayback = false
			s.ownedURI = ""
		}
		s.startPending = false
		s.state = streaming.State{PlayerState: "IDLE", IdleReason: "ERROR", ErrorMessage: err.Error(), UpdatedAt: time.Now()}
		state := s.state
		s.mu.Unlock()
		s.emit(streaming.Event{Type: streaming.EventStatus, State: state})
		return errors.Join(fmt.Errorf("AVTransport Play: %w", err), wrapSOAPError("cleanup Stop", stopErr))
	}
	s.emit(streaming.Event{Type: streaming.EventStatus, State: s.Snapshot(time.Now())})
	return nil
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var timeoutErr interface{ Timeout() bool }
	return errors.As(err, &timeoutErr) && timeoutErr.Timeout()
}

func (s *Session) Play(ctx context.Context) error {
	return s.transportAction(ctx, "Play", streaming.State{PlayerState: "BUFFERING"})
}

func (s *Session) Pause(ctx context.Context) error {
	return s.transportAction(ctx, "Pause", streaming.State{PlayerState: "PAUSED"})
}

func (s *Session) Stop(ctx context.Context) error {
	return s.transportAction(ctx, "Stop", streaming.State{PlayerState: "IDLE", IdleReason: "CANCELLED"})
}

func (s *Session) transportAction(ctx context.Context, action string, state streaming.State) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, action, []soapArgument{{Name: "InstanceID", Value: "0"}}); err != nil {
		if action == "Play" && isTimeoutError(err) && ctx.Err() == nil {
			s.mu.Lock()
			state.Duration = s.state.Duration
			state.Position = s.state.Position
			state.UpdatedAt = time.Now()
			if s.ownedURI != "" {
				s.startPending = true
				s.startDeadline = time.Now().Add(startupWindow)
			}
			s.state = state
			s.mu.Unlock()
			s.emit(streaming.Event{Type: streaming.EventStatus, State: s.Snapshot(time.Now())})
			return nil
		}
		return fmt.Errorf("AVTransport %s: %w", action, err)
	}
	s.mu.Lock()
	if action == "Pause" || action == "Stop" {
		// A later PLAYING poll can be a delayed or externally resumed transport
		// state. Require an explicit Play after the user's Pause before a
		// STOPPED sample can be considered natural completion again.
		s.finishEligibleGeneration = 0
		s.observedPlayingGeneration = 0
		s.finishBaselinePosition = 0
		s.finishBaselineSet = false
	}
	state.Duration = s.state.Duration
	state.Position = s.state.Position
	state.UpdatedAt = time.Now()
	s.state = state
	switch action {
	case "Play":
		if s.ownedURI != "" {
			s.startPending = true
			s.startDeadline = time.Now().Add(startupWindow)
			s.ownsPlayback = true
			s.finishedGeneration = 0
			s.finishEventGeneration = 0
			s.observedPlayingGeneration = 0
			s.finishBaselinePosition = 0
			s.finishBaselineSet = false
			s.finishEligibleGeneration = s.loadGeneration
			s.seekFinishAwaitingProgress = false
			s.seekFinishBaselineSet = false
		}
	case "Pause", "Stop":
		s.startPending = false
		s.observedPlayingGeneration = 0
		s.finishEligibleGeneration = 0
		s.seekFinishAwaitingProgress = false
		s.seekFinishBaselineSet = false
		s.finishBaselinePosition = 0
		s.finishBaselineSet = false
	}
	if action == "Stop" {
		s.ownsPlayback = false
		s.ownedURI = ""
		s.finishedGeneration = 0
		s.observedPlayingGeneration = 0
	}
	s.mu.Unlock()
	s.emit(streaming.Event{Type: streaming.EventStatus, State: s.Snapshot(time.Now())})
	return nil
}

func (s *Session) Seek(ctx context.Context, position time.Duration) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.seekLocked(ctx, position)
}

// SeekIfOwned rechecks the URI under the operation lock. UPnP does not
// provide an atomic compare-and-seek against independent controllers.
func (s *Session) SeekIfOwned(ctx context.Context, url string, pos time.Duration) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	valid := url != "" && s.ownsPlayback && s.ownedURI == url && s.caps.Seek && pos > 0 && (s.state.Duration <= 0 || pos < s.state.Duration)
	s.mu.Unlock()
	if !valid {
		return errors.New("DLNA resume unavailable")
	}
	args := []soapArgument{{Name: "InstanceID", Value: "0"}}
	actions, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "GetCurrentTransportActions", args)
	if err != nil {
		return err
	}
	canSeek := false
	for _, action := range strings.Split(actions["Actions"], ",") {
		if strings.EqualFold(strings.TrimSpace(action), "Seek") {
			canSeek = true
		}
	}
	if !canSeek {
		return errors.New("DLNA seek not confirmed")
	}
	info, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "GetMediaInfo", args)
	if err != nil {
		return err
	}
	if info["CurrentURI"] != url {
		return errors.New("DLNA media changed")
	}
	return s.seekLocked(ctx, pos)
}

func (s *Session) seekLocked(ctx context.Context, position time.Duration) error {
	if position < 0 {
		position = 0
	}
	// A terminal STOPPED sample immediately after a user seek can describe a
	// seek-to-end or receiver-side completion from the new position. Do not let
	// PLAYING evidence from before the seek, or a poll that races immediately
	// after the SOAP action while the receiver still reports the old timeline,
	// authorize natural-finish inference. Require observed forward progress.
	s.mu.Lock()
	s.observedPlayingGeneration = 0
	s.finishBaselinePosition = 0
	s.finishBaselineSet = false
	s.seekFinishAwaitingProgress = true
	s.seekFinishBaselineSet = false
	s.seekFinishTarget = position
	s.mu.Unlock()
	target := formatUPnPTime(position)
	if _, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "Seek", []soapArgument{
		{Name: "InstanceID", Value: "0"},
		{Name: "Unit", Value: "REL_TIME"},
		{Name: "Target", Value: target},
	}); err != nil {
		return fmt.Errorf("AVTransport Seek: %w", err)
	}
	// An accepted SOAP action does not confirm the new position.
	return nil
}

func (s *Session) Status(ctx context.Context) (streaming.State, error) {
	if err := s.ensureOpen(); err != nil {
		return streaming.State{}, err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return streaming.State{}, err
	}
	transport, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "GetTransportInfo", []soapArgument{{Name: "InstanceID", Value: "0"}})
	if err != nil {
		s.invalidateFinishEvidenceAfterQueryFailure()
		return streaming.State{}, fmt.Errorf("AVTransport GetTransportInfo: %w", err)
	}
	position, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "GetPositionInfo", []soapArgument{{Name: "InstanceID", Value: "0"}})
	if err != nil {
		s.invalidateFinishEvidenceAfterQueryFailure()
		return streaming.State{}, fmt.Errorf("AVTransport GetPositionInfo: %w", err)
	}
	mediaInfo, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "GetMediaInfo", []soapArgument{{Name: "InstanceID", Value: "0"}})
	if err != nil {
		s.invalidateFinishEvidenceAfterQueryFailure()
		return streaming.State{}, fmt.Errorf("AVTransport GetMediaInfo: %w", err)
	}
	positionValue, positionKnown := parseUPnPTimeKnown(position["RelTime"])
	trackDuration, trackDurationKnown := parseUPnPTimeKnown(position["TrackDuration"])
	mediaDuration, mediaDurationKnown := parseUPnPTimeKnown(mediaInfo["MediaDuration"])
	durationValue, durationKnown := trackDuration, trackDurationKnown && trackDuration > 0
	if !durationKnown {
		durationValue, durationKnown = mediaDuration, mediaDurationKnown && mediaDuration > 0
	}
	durationContradictory := trackDurationKnown && trackDuration > 0 && mediaDurationKnown && mediaDuration > 0 &&
		!compatibleDurations(trackDuration, mediaDuration)
	state := streaming.State{
		PlayerState: mapTransportState(transport["CurrentTransportState"]),
		MediaTitle:  parseDIDLTitle(mediaInfo["CurrentURIMetaData"]),
		Position:    positionValue,
		Duration:    parseUPnPTime(position["TrackDuration"]),
		UpdatedAt:   time.Now(),
	}
	s.mu.Lock()
	if durationKnown && state.Duration <= 0 {
		state.Duration = durationValue
	}
	if state.Duration <= 0 {
		state.Duration = parseUPnPTime(mediaInfo["MediaDuration"])
		if state.Duration <= 0 {
			state.Duration = s.state.Duration
		}
	}
	if durationContradictory {
		// Do not present either conflicting receiver duration as authoritative.
		state.Duration = 0
	}
	state.PositionUnknown = !positionKnown
	if s.ownedURI != "" {
		if mediaInfo["CurrentURI"] != s.ownedURI {
			s.ownsPlayback = false
			s.ownedURI = ""
			s.startPending = false
			s.observedPlayingGeneration = 0
			s.finishEligibleGeneration = 0
			if state.PlayerState == "IDLE" {
				state.IdleReason = "CANCELLED"
			}
		} else {
			s.ownsPlayback = true
			state.LoadGeneration = s.loadGeneration
			transportStatus := strings.ToUpper(strings.TrimSpace(transport["CurrentTransportStatus"]))
			transportState := strings.ToUpper(strings.TrimSpace(transport["CurrentTransportState"]))
			trackURI := strings.TrimSpace(position["TrackURI"])
			trackURIContradictory := trackURI != "" && trackURI != s.ownedURI
			if strings.EqualFold(transportStatus, "ERROR_OCCURRED") {
				s.startPending = false
				state.PlayerState = "IDLE"
				state.IdleReason = "ERROR"
				s.observedPlayingGeneration = 0
				s.finishEligibleGeneration = 0
				state.ErrorMessage = "El renderer DLNA informó ERROR_OCCURRED para el medio solicitado"
			} else if s.finishedGeneration != 0 && s.finishedGeneration == s.loadGeneration {
				s.ownsPlayback = false
				state.PlayerState = "IDLE"
				state.IdleReason = "FINISHED"
				state.LoadGeneration = s.finishedGeneration
			} else if transportState == "NO_MEDIA_PRESENT" {
				// A renderer's explicit no-media state ends the owned run even if
				// stale GetMediaInfo still echoes CurrentURI.
				s.ownsPlayback = false
				s.ownedURI = ""
				s.startPending = false
				s.observedPlayingGeneration = 0
				s.finishEligibleGeneration = 0
				state.LoadGeneration = 0
				state.PlayerState = "IDLE"
				state.IdleReason = "CANCELLED"
			} else if durationContradictory || trackURIContradictory {
				// Conflicting duration or track identity is insufficient evidence
				// to infer completion later in the same run.
				s.observedPlayingGeneration = 0
				s.finishEligibleGeneration = 0
			} else if state.PlayerState == "PLAYING" || state.PlayerState == "PAUSED" {
				s.startPending = false
				if state.PlayerState == "PLAYING" && transportStatus == "OK" && s.finishEligibleGeneration == s.loadGeneration {
					if s.seekFinishAwaitingProgress {
						// The first PLAYING poll after Seek may still describe the
						// pre-seek timeline. Require a later authoritative position
						// increase before it can authorize natural-finish inference.
						if positionKnown && s.seekFinishBaselineSet && positionValue > s.seekFinishBaseline {
							s.seekFinishAwaitingProgress = false
							s.seekFinishBaselineSet = false
							s.observedPlayingGeneration = s.loadGeneration
						} else {
							if positionKnown && !s.seekFinishBaselineSet && absDuration(positionValue-s.seekFinishTarget) <= time.Second {
								s.seekFinishBaseline = positionValue
								s.seekFinishBaselineSet = true
							}
							s.observedPlayingGeneration = 0
						}
					} else {
						// A newly loaded URI can inherit a stale PLAYING transport
						// state and position from the previous item. Require two
						// authoritative, increasing positions for this generation
						// before STOPPED can be inferred as natural completion.
						if !positionKnown {
							s.finishBaselineSet = false
							s.observedPlayingGeneration = 0
						} else if !s.finishBaselineSet {
							s.finishBaselinePosition = positionValue
							s.finishBaselineSet = true
							s.observedPlayingGeneration = 0
						} else if positionValue > s.finishBaselinePosition {
							s.finishBaselinePosition = positionValue
							s.observedPlayingGeneration = s.loadGeneration
						} else if positionValue < s.finishBaselinePosition {
							// A backwards jump invalidates the motion proof and becomes
							// a new baseline; an equal repeated sample is harmless.
							s.finishBaselinePosition = positionValue
							s.observedPlayingGeneration = 0
						}
					}
				} else {
					s.observedPlayingGeneration = 0
					if state.PlayerState == "PAUSED" || transportStatus != "OK" {
						s.finishEligibleGeneration = 0
					}
				}
				state.ErrorMessage = ""
			} else if s.assumeNearEndStopIsFinish && transportState == "STOPPED" && transportStatus == "OK" &&
				s.observedPlayingGeneration == s.loadGeneration && s.loadGeneration != 0 &&
				s.finishEligibleGeneration == s.loadGeneration &&
				positionKnown && durationKnown && !durationContradictory && nearEndEvidence(positionValue, durationValue) {
				s.startPending = false
				s.finishedGeneration = s.loadGeneration
				state.PlayerState = "IDLE"
				state.IdleReason = "FINISHED"
				state.LoadGeneration = s.loadGeneration
			} else if transportState == "STOPPED" && !s.startPending {
				// A STOPPED observation consumes the playback proof even when it
				// is too early, malformed, or otherwise ambiguous. Later position
				// samples cannot retroactively turn the same stopped run into a
				// natural finish; an explicit Play is required.
				s.observedPlayingGeneration = 0
				s.finishEligibleGeneration = 0
			} else if s.startPending {
				if time.Now().Before(s.startDeadline) {
					state.PlayerState = "BUFFERING"
				} else {
					s.startPending = false
					state.PlayerState = "IDLE"
					state.IdleReason = "START_TIMEOUT"
					state.ErrorMessage = "Inicio DLNA no confirmado tras 30 segundos; la URI sigue servida mientras el renderer la mantenga"
				}
			} else if s.state.ErrorMessage != "" {
				if state.PlayerState != "BUFFERING" {
					state.PlayerState = "IDLE"
				}
				state.IdleReason = s.state.IdleReason
				state.ErrorMessage = s.state.ErrorMessage
			} else if (transportState == "UNKNOWN" || transportState == "RECORDING") && !s.startPending {
				// Unknown/non-playback states cannot preserve a prior finish proof.
				s.observedPlayingGeneration = 0
				s.finishEligibleGeneration = 0
			}
		}
	} else if state.PlayerState == "IDLE" {
		state.IdleReason = "CANCELLED"
	}

	s.state = state
	s.lastDisconnected = false
	s.mu.Unlock()
	return state, nil
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

func (s *Session) invalidateFinishEvidenceAfterQueryFailure() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadGeneration != 0 && s.observedPlayingGeneration == s.loadGeneration {
		s.observedPlayingGeneration = 0
		s.finishEligibleGeneration = 0
	}
}

func (s *Session) Snapshot(now time.Time) streaming.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.ProgressAt(now)
}

// OwnsPlayback is consumed by the TUI's stop-if-owned policy.
func (s *Session) OwnsPlayback() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ownsPlayback
}

// ConfirmsFinish lets the TUI reject a queued finish after opt-out or a newer
// Load superseded it.
func (s *Session) ConfirmsFinish(generation uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return generation != 0 && generation == s.loadGeneration && generation == s.finishedGeneration && generation == s.finishEventGeneration
}

// SetNearEndStopAsFinish changes the explicit policy for this session. When
// enabled, it accepts the remaining ambiguity of a renderer STOPPED result
// only after an owned PLAYING sample, fresh near-end timing and OK transport
// status. Manual CastUI Stop clears ownership before this can qualify.
func (s *Session) SetNearEndStopAsFinish(enabled bool) {
	s.mu.Lock()
	if s.assumeNearEndStopIsFinish != enabled {
		s.observedPlayingGeneration = 0
		s.finishEligibleGeneration = 0
		if enabled && s.state.PlayerState == "PLAYING" && s.loadGeneration != 0 {
			// Require a fresh PLAYING observation after enabling the policy.
			s.finishEligibleGeneration = s.loadGeneration
		}
	}
	s.assumeNearEndStopIsFinish = enabled
	if !enabled {
		s.finishedGeneration = 0
	}
	s.mu.Unlock()
}

// StopIfOwned rechecks the receiver's CurrentURI immediately before stopping,
// so teardown declines to stop a URI already observed to be external. UPnP
// exposes the recheck and Stop as separate actions, so another controller can
// still change the URI between them.
func (s *Session) StopIfOwned(ctx context.Context) (bool, error) {
	if err := s.ensureOpen(); err != nil {
		return false, err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	stopped, err := s.stopIfOwnedLocked(ctx)
	if err != nil || !stopped {
		return stopped, err
	}
	s.mu.Lock()
	s.ownedURI = ""
	s.ownsPlayback = false
	s.startPending = false
	s.state = streaming.State{PlayerState: "IDLE", IdleReason: "CANCELLED", UpdatedAt: time.Now()}
	state := s.state
	s.mu.Unlock()
	s.emit(streaming.Event{Type: streaming.EventStatus, State: state})
	return true, nil
}

// stopIfOwnedLocked revalidates CurrentURI immediately before Stop. The caller
// holds opMu to exclude this session's own operations; UPnP has no atomic
// compare-and-Stop, so an independent controller can still race in the gap.
func (s *Session) stopIfOwnedLocked(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.Lock()
	ownedURI, owns := s.ownedURI, s.ownsPlayback
	s.mu.Unlock()
	if !owns || ownedURI == "" {
		return false, nil
	}
	mediaInfo, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "GetMediaInfo", []soapArgument{{Name: "InstanceID", Value: "0"}})
	if err != nil {
		return false, fmt.Errorf("AVTransport GetMediaInfo before Stop: %w", err)
	}
	if mediaInfo["CurrentURI"] != ownedURI {
		s.mu.Lock()
		if s.ownedURI == ownedURI {
			s.ownedURI = ""
			s.ownsPlayback = false
			s.startPending = false
		}
		s.mu.Unlock()
		return false, nil
	}
	if _, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "Stop", []soapArgument{{Name: "InstanceID", Value: "0"}}); err != nil {
		return false, fmt.Errorf("AVTransport Stop: %w", err)
	}
	return true, nil
}

// SetDuration records a known probe duration without requiring renderer data.
func (s *Session) SetDuration(duration time.Duration) {
	if duration <= 0 {
		return
	}
	s.mu.Lock()
	s.state.Duration = duration
	s.mu.Unlock()
}

// Close cancels polling and releases local resources. It never sends Stop;
// callers decide whether their owned playback should be stopped first.
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	<-s.done
	return nil
}

func (s *Session) ensureOpen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("DLNA session closed")
	}
	return nil
}

func (s *Session) pollLoop() {
	defer close(s.done)
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
		ctx, cancel := context.WithTimeout(s.ctx, soapTimeout*3)
		_, err := s.Status(ctx)
		cancel()
		if err != nil {
			s.mu.Lock()
			if !s.lastDisconnected && !s.closed {
				s.lastDisconnected = true
				s.state.PlayerState = "IDLE"
				s.state.IdleReason = "ERROR"
				s.state.UpdatedAt = time.Now()
				state := s.state
				s.mu.Unlock()
				s.emit(streaming.Event{Type: streaming.EventDisconnected, State: state, Err: err})
			} else {
				s.mu.Unlock()
			}
			continue
		}
		state := s.Snapshot(time.Now())
		s.emit(streaming.Event{Type: streaming.EventStatus, State: state})
		if state.PlayerState == "IDLE" && state.IdleReason == "FINISHED" && state.LoadGeneration != 0 {
			s.mu.Lock()
			emitFinish := s.finishedGeneration == state.LoadGeneration && s.finishEventGeneration != state.LoadGeneration
			if emitFinish {
				s.finishEventGeneration = state.LoadGeneration
				s.ownsPlayback = false
			}
			s.mu.Unlock()
			if emitFinish {
				s.emit(streaming.Event{Type: streaming.EventFinished, State: state})
			}
		}
	}
}

func (s *Session) emit(event streaming.Event) {
	select {
	case s.events <- event:
		return
	default:
	}
	if event.Type == streaming.EventStatus {
		return
	}
	select {
	case <-s.events:
	default:
	}
	select {
	case s.events <- event:
	default:
	}
}

func (s *Session) soap(ctx context.Context, endpoint, serviceType, action string, args []soapArgument) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	body, err := marshalSOAP(serviceType, action, args)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	request.Header.Set("SOAPACTION", `"`+serviceType+"#"+action+`"`)
	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(response.Body, soapBodyLimit+1))
	_ = response.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	if len(data) > soapBodyLimit {
		return nil, errors.New("SOAP response exceeds size limit")
	}
	values, fault, parseErr := parseSOAPResponse(data)
	if parseErr != nil {
		return nil, parseErr
	}
	if fault != nil {
		description := fault.Detail.UPnPError.Description
		if description == "" {
			description = fault.FaultString
		}
		if description == "" {
			description = "UPnP SOAP fault"
		}
		return nil, errors.New(description)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("SOAP HTTP status %d", response.StatusCode)
	}
	return values, nil
}

func marshalSOAP(serviceType, action string, args []soapArgument) ([]byte, error) {
	var body strings.Builder
	body.WriteString(xml.Header)
	body.WriteString(`<s:Envelope xmlns:s="` + soapNamespace + `" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` + action + ` xmlns:u="` + serviceType + `">`)
	for _, arg := range args {
		body.WriteByte('<')
		body.WriteString(arg.Name)
		body.WriteByte('>')
		if err := xml.EscapeText(&body, []byte(arg.Value)); err != nil {
			return nil, err
		}
		body.WriteString(`</` + arg.Name + `>`)
	}
	body.WriteString(`</u:` + action + `></s:Body></s:Envelope>`)
	return []byte(body.String()), nil
}

func parseSOAPResponse(data []byte) (map[string]string, *soapFault, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	values := make(map[string]string)
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return values, nil, nil
		}
		if err != nil {
			return nil, nil, fmt.Errorf("decode SOAP response: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == "Fault" {
			var fault soapFault
			if err := decoder.DecodeElement(&fault, &start); err != nil {
				return nil, nil, fmt.Errorf("decode SOAP fault: %w", err)
			}
			return nil, &fault, nil
		}
		if start.Name.Local == "Envelope" || start.Name.Local == "Body" || strings.HasSuffix(start.Name.Local, "Response") {
			continue
		}
		var value string
		if err := decoder.DecodeElement(&value, &start); err != nil {
			return nil, nil, fmt.Errorf("decode SOAP field %s: %w", start.Name.Local, err)
		}
		values[start.Name.Local] = strings.TrimSpace(value)
	}
}

func parseDIDLTitle(raw string) string {
	if raw == "" || len(raw) > maxDIDLMetadataSize {
		return ""
	}
	var metadata struct {
		Items []struct {
			Title string `xml:"title"`
		} `xml:"item"`
	}
	if err := xml.Unmarshal([]byte(raw), &metadata); err != nil {
		return ""
	}
	for _, item := range metadata.Items {
		if title := strings.TrimSpace(item.Title); title != "" {
			return title
		}
	}
	return ""
}

func parseSinkProtocolInfo(raw string) []string {
	var out []string
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		parts := strings.SplitN(entry, ":", 4)
		if len(parts) == 4 && strings.EqualFold(parts[0], "http-get") {
			out = append(out, entry)
		}
	}
	return out
}

func supportedMIMETypes(protocolInfo []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, entry := range protocolInfo {
		parts := strings.SplitN(entry, ":", 4)
		mimeType := normalizeMIME(parts[2])
		if mimeType == "*" {
			mimeType = "*/*"
		}
		if mimeType != "" && !seen[mimeType] {
			seen[mimeType] = true
			out = append(out, mimeType)
		}
	}
	return out
}

func normalizeMIME(raw string) string {
	return strings.ToLower(strings.TrimSpace(strings.SplitN(raw, ";", 2)[0]))
}

func validateMediaURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("DLNA media URL must be an absolute HTTP(S) URL without user information")
	}
	return nil
}

func buildDIDL(media streaming.Media, protocolInfo string) string {
	title := strings.TrimSpace(media.Title)
	if title == "" {
		title = "Media"
	}
	class := "object.item.videoItem"
	if strings.HasPrefix(normalizeMIME(media.MIME), "audio/") {
		class = "object.item.audioItem.musicTrack"
	} else if strings.HasPrefix(normalizeMIME(media.MIME), "image/") {
		class = "object.item.imageItem.photo"
	}
	var out strings.Builder
	out.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/"><item id="0" parentID="-1" restricted="1"><dc:title>`)
	writeXMLEscaped(&out, title)
	out.WriteString(`</dc:title><upnp:class>` + class + `</upnp:class><res protocolInfo="`)
	writeXMLEscaped(&out, protocolInfo)
	out.WriteByte('"')
	if media.Size > 0 {
		out.WriteString(` size="` + strconv.FormatInt(media.Size, 10) + `"`)
	}
	if media.Duration > 0 {
		out.WriteString(` duration="` + formatUPnPTime(media.Duration) + `"`)
	}
	if media.Bitrate > 0 {
		out.WriteString(` bitrate="` + strconv.FormatInt(media.Bitrate, 10) + `"`)
	}
	if media.Width > 0 && media.Height > 0 {
		out.WriteString(` resolution="` + strconv.Itoa(media.Width) + "x" + strconv.Itoa(media.Height) + `"`)
	}
	out.WriteByte('>')
	writeXMLEscaped(&out, media.URL)
	out.WriteString(`</res></item></DIDL-Lite>`)
	return out.String()
}

func writeXMLEscaped(out *strings.Builder, value string) {
	_ = xml.EscapeText(out, []byte(value))
}

func formatUPnPTime(duration time.Duration) string {
	if duration < 0 {
		duration = 0
	}
	totalMillis := duration.Milliseconds()
	hours := totalMillis / 3_600_000
	minutes := totalMillis / 60_000 % 60
	seconds := totalMillis / 1_000 % 60
	millis := totalMillis % 1_000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", hours, minutes, seconds, millis)
}

func parseUPnPTime(raw string) time.Duration {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 3 {
		return 0
	}
	hours, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return 0
	}
	minutes, err := strconv.ParseFloat(parts[1], 64)
	if err != nil {
		return 0
	}
	seconds, err := strconv.ParseFloat(parts[2], 64)
	if err != nil {
		return 0
	}
	return time.Duration((hours*3600 + minutes*60 + seconds) * float64(time.Second))
}

// parseUPnPTimeKnown is stricter than the display parser: policy decisions
// must not treat malformed timestamps as a confirmed zero or duration.
func parseUPnPTimeKnown(raw string) (time.Duration, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 3 {
		return 0, false
	}
	hours, err := strconv.ParseFloat(parts[0], 64)
	if err != nil || math.IsNaN(hours) || math.IsInf(hours, 0) || hours < 0 {
		return 0, false
	}
	minutes, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || math.IsNaN(minutes) || math.IsInf(minutes, 0) || minutes < 0 || minutes >= 60 {
		return 0, false
	}
	seconds, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 || seconds >= 60 {
		return 0, false
	}
	total := (hours*3600 + minutes*60 + seconds) * float64(time.Second)
	if math.IsNaN(total) || math.IsInf(total, 0) || total > float64(math.MaxInt64) {
		return 0, false
	}
	return time.Duration(total), true
}

func nearEndEvidence(position, duration time.Duration) bool {
	if position <= 0 || duration <= 0 {
		return false
	}
	overshoot := duration / 100
	if overshoot < 100*time.Millisecond {
		overshoot = 100 * time.Millisecond
	}
	if overshoot > 2*time.Second {
		overshoot = 2 * time.Second
	}
	if position > duration+overshoot {
		return false
	}
	margin := duration / 100 // one percent
	if margin < 5*time.Second {
		margin = 5 * time.Second
	}
	if margin > 15*time.Second {
		margin = 15 * time.Second
	}
	// The legacy five-second floor can span an entire short clip. Bound the
	// accepted end window to ten percent of the reported duration.
	durationBound := duration / 10
	if margin > durationBound {
		margin = durationBound
	}
	return duration-position <= margin
}

func compatibleDurations(a, b time.Duration) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	delta := a - b
	if delta < 0 {
		delta = -delta
	}
	tolerance := a / 100
	if tolerance < 250*time.Millisecond {
		tolerance = 250 * time.Millisecond
	}
	if tolerance > 2*time.Second {
		tolerance = 2 * time.Second
	}
	return delta <= tolerance
}

func mapTransportState(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "PLAYING":
		return "PLAYING"
	case "PAUSED_PLAYBACK", "PAUSED_RECORDING":
		return "PAUSED"
	case "TRANSITIONING":
		return "BUFFERING"
	case "STOPPED", "NO_MEDIA_PRESENT", "RECORDING", "UNKNOWN":
		return "IDLE"
	default:
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

func wrapSOAPError(action string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", action, err)
}

// IdleForHistory rejects ambiguous transport states including UNKNOWN.
func (s *Session) IdleForHistory(ctx context.Context) bool {
	if s.ensureOpen() != nil {
		return false
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	info, err := s.soap(ctx, s.avTransportURL, s.avTransportServiceType, "GetTransportInfo", []soapArgument{{Name: "InstanceID", Value: "0"}})
	state := info["CurrentTransportState"]
	return err == nil && (state == "STOPPED" || state == "NO_MEDIA_PRESENT")
}
