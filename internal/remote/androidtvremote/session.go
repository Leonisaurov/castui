package androidtvremote

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/remote"
)

// keyCommandCode maps universal remote commands to Android KeyEvent
// keycodes (RemoteKeyCode in remotemessage.proto / Android KeyEvent).
var keyCommandCode = map[remote.Command]int32{
	remote.CmdUp:          19,  // KEYCODE_DPAD_UP
	remote.CmdDown:        20,  // KEYCODE_DPAD_DOWN
	remote.CmdLeft:        21,  // KEYCODE_DPAD_LEFT
	remote.CmdRight:       22,  // KEYCODE_DPAD_RIGHT
	remote.CmdOK:          23,  // KEYCODE_DPAD_CENTER
	remote.CmdBack:        4,   // KEYCODE_BACK
	remote.CmdHome:        3,   // KEYCODE_HOME
	remote.CmdMenu:        82,  // KEYCODE_MENU
	remote.CmdInfo:        165, // KEYCODE_INFO
	remote.CmdVolUp:       24,  // KEYCODE_VOLUME_UP
	remote.CmdVolDown:     25,  // KEYCODE_VOLUME_DOWN
	remote.CmdMute:        164, // KEYCODE_VOLUME_MUTE
	remote.CmdChannelUp:   166, // KEYCODE_CHANNEL_UP
	remote.CmdChannelDown: 167, // KEYCODE_CHANNEL_DOWN
	remote.CmdPlay:        126, // KEYCODE_MEDIA_PLAY
	remote.CmdPause:       127, // KEYCODE_MEDIA_PAUSE
	remote.CmdPlayPause:   85,  // KEYCODE_MEDIA_PLAY_PAUSE
	remote.CmdStop:        86,  // KEYCODE_MEDIA_STOP
	remote.CmdRewind:      89,  // KEYCODE_MEDIA_REWIND
	remote.CmdFastForward: 90,  // KEYCODE_MEDIA_FAST_FORWARD
	remote.CmdPrev:        88,  // KEYCODE_MEDIA_PREVIOUS
	remote.CmdNext:        87,  // KEYCODE_MEDIA_NEXT
	remote.CmdPower:       26,  // KEYCODE_POWER
	remote.CmdPowerOn:     224, // KEYCODE_WAKEUP
	remote.CmdPowerOff:    223, // KEYCODE_SLEEP
	remote.CmdInput:       178, // KEYCODE_TV_INPUT
}

var keyCommandOrder = []remote.Command{
	remote.CmdUp, remote.CmdDown, remote.CmdLeft, remote.CmdRight, remote.CmdOK,
	remote.CmdHome, remote.CmdBack, remote.CmdMenu, remote.CmdInfo,
	remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute,
	remote.CmdChannelUp, remote.CmdChannelDown,
	remote.CmdPlay, remote.CmdPause, remote.CmdPlayPause, remote.CmdStop,
	remote.CmdRewind, remote.CmdFastForward, remote.CmdPrev, remote.CmdNext,
	remote.CmdPower, remote.CmdPowerOn, remote.CmdPowerOff, remote.CmdInput,
}

func supportedCommands(features uint32) []remote.Command {
	out := make([]remote.Command, 0, len(keyCommandOrder)+3)
	if features&featureKey != 0 {
		for _, cmd := range keyCommandOrder {
			if _, ok := keyCommandCode[cmd]; ok {
				out = append(out, cmd)
			}
		}
		out = append(out, remote.CmdDigit)
	}
	if features&featureIME != 0 {
		out = append(out, remote.CmdText)
	}
	if features&featureAppLink != 0 {
		out = append(out, remote.CmdLaunchApp)
	}
	return out
}

// Session is one authenticated Android TV Remote Protocol v2 session.
type session struct {
	deviceID string
	conn     *tls.Conn
	br       *bufio.Reader

	writeMu sync.Mutex
	mu      sync.Mutex
	state   remote.SessionState
	caps    remote.Caps

	features    uint32
	deviceInfo  remoteDeviceInfo
	// pressed holds keycodes currently down in this session (start/long or
	// short that has not been matched by an end/long).
	pressed     map[int32]remote.Command
	isOn        bool
	currentApp  string
	imeCounter  int32
	imeFieldCtr int32
	volumeLevel uint32
	volumeMax   uint32
	volumeMuted bool
	volumeKnown bool

	ready     chan error
	readyOnce sync.Once
	done      chan struct{}
	closeOnce sync.Once
}

func newSession(deviceID string, conn *tls.Conn) *session {
	return &session{
		deviceID: deviceID,
		conn:     conn,
		br:       bufio.NewReader(conn),
		state:    remote.StateConnecting,
		ready:    make(chan error, 1),
		done:     make(chan struct{}),
	}
}

func (s *session) DeviceID() string { return s.deviceID }
func (s *session) Protocol() string { return ProtocolName }
func (s *session) State() remote.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *session) Caps() remote.Caps {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.caps
}

func (s *session) signalReady(err error) {
	s.readyOnce.Do(func() { s.ready <- err })
}

func (s *session) readLoop() {
	defer close(s.done)
	connected := false
	for {
		deadline := 20 * time.Second
		if !connected {
			deadline = 10 * time.Second
		}
		_ = s.conn.SetReadDeadline(time.Now().Add(deadline))
		frame, err := readFrame(s.br, s.br)
		if err != nil {
			s.mu.Lock()
			wasClosed := s.state == remote.StateDisconnected
			if !wasClosed {
				s.state = remote.StateError
			}
			s.mu.Unlock()
			if !connected {
				s.signalReady(kindError("unreachable", "conexión remota cerrada antes de iniciar", nil))
			}
			_ = s.conn.Close()
			return
		}
		msg, derr := decodeRemoteMessage(frame)
		if derr != nil {
			continue
		}
		if msg.hasPingReq {
			s.writeMessage(encodePingResponse(msg.pingReq.val1))
			continue
		}
		if msg.hasError {
			s.mu.Lock()
			s.state = remote.StateError
			s.mu.Unlock()
			if !connected {
				s.signalReady(kindError("unreachable", "el dispositivo rechazó la conexión remota", nil))
			}
			_ = s.conn.Close()
			return
		}
		if msg.hasConfigure && !connected {
			supported := uint32(msg.configure.code1)
			active := uint32(clientFeaturesDefault) & supported
			s.mu.Lock()
			s.features = active
			s.deviceInfo = msg.configure.deviceInfo
			s.caps = capsForFeatures(active)
			s.mu.Unlock()
			s.writeMessage(encodeRemoteConfigure(int32(active)))
			continue
		}
		if msg.hasSetActive {
			s.mu.Lock()
			active := int32(s.features)
			s.mu.Unlock()
			s.writeMessage(encodeRemoteSetActive(active))
			continue
		}
		if msg.hasImeKey {
			s.mu.Lock()
			if msg.imeAppCounter != 0 {
				s.imeCounter = msg.imeAppCounter
			}
			if msg.imeFieldCtr != 0 {
				s.imeFieldCtr = msg.imeFieldCtr
			}
			s.currentApp = msg.imeAppPackage
			s.mu.Unlock()
			continue
		}
		if msg.hasImeShow {
			if msg.imeShowField != 0 {
				s.mu.Lock()
				s.imeFieldCtr = msg.imeShowField
				s.mu.Unlock()
			}
			continue
		}
		if msg.hasImeBatch {
			s.mu.Lock()
			if s.imeCounter == 0 && msg.imeBatchCtr != 0 {
				s.imeCounter = msg.imeBatchCtr
			}
			if s.imeFieldCtr == 0 && msg.imeFieldBatch != 0 {
				s.imeFieldCtr = msg.imeFieldBatch
			}
			s.mu.Unlock()
			continue
		}
		if msg.hasVolume {
			s.mu.Lock()
			s.volumeMax = msg.volumeMax
			s.volumeLevel = msg.volumeLevel
			s.volumeMuted = msg.volumeMuted
			s.volumeKnown = true
			s.mu.Unlock()
			continue
		}
		if msg.hasStart {
			s.mu.Lock()
			s.isOn = msg.started
			if !connected {
				s.state = remote.StateConnected
				connected = true
			}
			s.mu.Unlock()
			if !connected {
				continue
			}
			s.signalReady(nil)
			continue
		}
	}
}

func capsForFeatures(features uint32) remote.Caps {
	commands := supportedCommands(features)
	var c remote.Caps
	c.Commands = commands
	for _, cmd := range commands {
		switch cmd {
		case remote.CmdUp, remote.CmdDown, remote.CmdLeft, remote.CmdRight, remote.CmdOK:
			c.Navigation = true
		case remote.CmdHome, remote.CmdBack, remote.CmdMenu, remote.CmdInfo:
			c.HomeBackInfo = true
		case remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute:
			c.Volume = true
		case remote.CmdChannelUp, remote.CmdChannelDown, remote.CmdDigit:
			c.Channel = true
		case remote.CmdPlay, remote.CmdPause, remote.CmdPlayPause, remote.CmdStop,
			remote.CmdRewind, remote.CmdFastForward, remote.CmdPrev, remote.CmdNext:
			c.Transport = true
		case remote.CmdPower, remote.CmdPowerOn, remote.CmdPowerOff:
			c.Power = true
		case remote.CmdInput:
			c.Input = true
		case remote.CmdText:
			c.TextInput = true
		case remote.CmdLaunchApp:
			c.AppLaunch = true
		}
	}
	return c
}

func (s *session) writeMessage(payload []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return writeFrame(s.conn, payload)
}

func invalidArg(detail string) error {
	return &remote.KindError{Kind: "invalid", Protocol: ProtocolName,
		Err: fmt.Errorf("%w: %s", remote.ErrInvalid, detail)}
}

func (s *session) sendKey(ctx context.Context, cmd remote.Command, keyCode int32, direction int32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	closed := s.state != remote.StateConnected
	hasKey := s.features&featureKey != 0
	s.mu.Unlock()
	if closed {
		return &remote.KindError{Kind: "not_connected", Protocol: ProtocolName,
			Err: fmt.Errorf("%w: sesión en estado %s", remote.ErrNotConnected, s.State())}
	}
	if !hasKey {
		return remote.Unsupported(ProtocolName, cmd)
	}
	if err := s.writeMessage(encodeKeyInject(keyCode, direction)); err != nil {
		s.fail()
		return s.mapTransportError(err)
	}
	_ = s.conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	return nil
}

func (s *session) fail() {
	s.mu.Lock()
	if s.state == remote.StateConnected {
		s.state = remote.StateError
	}
	s.mu.Unlock()
}

func (s *session) mapTransportError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, net.ErrClosed) {
		return &remote.KindError{Kind: "not_connected", Protocol: ProtocolName,
			Err: fmt.Errorf("%w: conexión cerrada", remote.ErrNotConnected)}
	}
	return kindError("unreachable", "envío falló", nil)
}

func (s *session) Send(ctx context.Context, cmd remote.Command, arg string) error {
	s.mu.Lock()
	connected := s.state == remote.StateConnected
	features := s.features
	s.mu.Unlock()
	if !connected {
		return &remote.KindError{Kind: "not_connected", Protocol: ProtocolName,
			Err: fmt.Errorf("%w: sesión %s", remote.ErrNotConnected, s.State())}
	}
	if !s.Caps().Supported(cmd) {
		return remote.Unsupported(ProtocolName, cmd)
	}
	switch cmd {
	case remote.CmdText:
		if arg == "" || !isPrintableText(arg) {
			return invalidArg("text argument must be non-empty printable text without control characters")
		}
		if features&featureIME == 0 {
			return remote.Unsupported(ProtocolName, cmd)
		}
		s.mu.Lock()
		imeCtr, fieldCtr := s.imeCounter, s.imeFieldCtr
		s.mu.Unlock()
		if err := s.writeMessage(encodeBatchEdit(imeCtr, fieldCtr, arg)); err != nil {
			s.fail()
			return s.mapTransportError(err)
		}
		return nil
	case remote.CmdLaunchApp:
		link := strings.TrimSpace(arg)
		if link == "" {
			return invalidArg("launch_app argument must be non-empty")
		}
		if features&featureAppLink == 0 {
			return remote.Unsupported(ProtocolName, cmd)
		}
		u, err := url.Parse(link)
		if err != nil || u.Scheme == "" {
			link = "market://launch?id=" + link
		}
		if err := s.writeMessage(encodeAppLaunch(link)); err != nil {
			s.fail()
			return s.mapTransportError(err)
		}
		return nil
	case remote.CmdDigit:
		if len(arg) != 1 || arg[0] < '0' || arg[0] > '9' {
			return invalidArg("digit argument must be exactly one of 0-9")
		}
		code := int32(7 + int(arg[0]-'0'))
		return s.sendKey(ctx, cmd, code, directionShort)
	default:
		code, ok := keyCommandCode[cmd]
		if !ok {
			return remote.Unsupported(ProtocolName, cmd)
		}
		return s.sendKey(ctx, cmd, code, directionShort)
	}
}

// SendKeyEvent implements remote.KeyEventSession. SHORT is a complete tap;
// START_LONG/END_LONG represent a held key with explicit press/release,
// which is the protocol's RemoteDirection semantics.
//
// The key identity (the mapped keycode) is the same for every phase of one
// interaction, so start/long and end/long always address the same physical
// key. A session never sends start/long for a key that was already pressed:
// the previous end/long is written first, so a new hold cannot stack on a
// key that is logically down. If that release cannot be sent the new hold is
// refused instead, because a stuck key is worse than a lost press.
func (s *session) SendKeyEvent(ctx context.Context, cmd remote.Command, action remote.KeyAction) error {
	code, ok := keyCommandCode[cmd]
	if !ok {
		if cmd == remote.CmdDigit {
			return remote.Unsupported(ProtocolName, cmd)
		}
		return remote.Unsupported(ProtocolName, cmd)
	}
	var dir int32
	switch action {
	case remote.KeyActionShort:
		dir = directionShort
	case remote.KeyActionLongStart:
		dir = directionStartLong
	case remote.KeyActionLongEnd:
		dir = directionEndLong
	default:
		return invalidArg("unknown key action")
	}
	if dir == directionStartLong {
		if _, ok := s.pressedKey(code); ok {
			// Release the previous press of the SAME key first: the
			// protocol has one logical press per keycode.
			if err := s.sendKey(ctx, cmd, code, directionEndLong); err != nil {
				return err
			}
			s.clearPressed(code)
		}
	}
	if err := s.sendKey(ctx, cmd, code, dir); err != nil {
		return err
	}
	if dir == directionStartLong || dir == directionShort {
		s.addPressed(code, cmd)
	}
	if dir == directionEndLong {
		s.clearPressed(code)
	}
	return nil
}

// releaseAllPressedIdle sends end/long for every key still recorded down
// and clears the record. It is the cleanup for cancellation and for the
// path where the transport dies between start/long and end/long: the
// protocol keeps a key pressed on the device until an end/long arrives, so
// sending the releases is the only way to leave no key logically pressed.
// Failures are reported, never swallowed, because they mean the device may
// still hold a key. It writes with a fresh context so it also works when
// Close() is called from a shutdown path whose context is already cancelled.
func (s *session) releaseAllPressedIdle() error {
	s.mu.Lock()
	if len(s.pressed) == 0 {
		s.mu.Unlock()
		return nil
	}
	// Snapshot code->command and empty the record first: the releases are
	// then the single owner of the logical state, so a concurrent send
	// cannot re-press a key whose release is already in flight.
	down := make(map[int32]remote.Command, len(s.pressed))
	for code, cmd := range s.pressed {
		down[code] = cmd
	}
	s.pressed = map[int32]remote.Command{}
	s.mu.Unlock()

	ctx := context.Background()
	var firstErr error
	for code, cmd := range down {
		if err := s.sendKey(ctx, cmd, code, directionEndLong); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// pressedKeys tracks the keycodes logically down for this session. It is
// session-local and exists only so start/long cannot stack on itself; the
// authoritative press state lives on the television.
func (s *session) pressedKeys() map[int32]remote.Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pressed == nil {
		s.pressed = map[int32]remote.Command{}
	}
	return s.pressed
}

func (s *session) addPressed(code int32, cmd remote.Command) {
	p := s.pressedKeys()
	p[code] = cmd
}

func (s *session) clearPressed(code int32) {
	s.mu.Lock()
	delete(s.pressed, code)
	s.mu.Unlock()
}

func (s *session) pressedKey(code int32) (remote.Command, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cmd, ok := s.pressed[code]
	return cmd, ok
}

func isPrintableText(arg string) bool {
	for _, r := range arg {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// Close releases only this remote session. Idempotent.
func (s *session) Close() error {
	var err error
	s.closeOnce.Do(func() {
		// Leave no key logically pressed on the television: any recorded
		// press gets its end/long before the transport closes. A failure
		// here is reported so a caller can see that cleanup is incomplete.
		releaseErr := s.releaseAllPressedIdle()
		s.mu.Lock()
		s.state = remote.StateDisconnected
		s.mu.Unlock()
		err = s.conn.Close()
		<-s.done
		if releaseErr != nil && err == nil {
			err = releaseErr
		}
	})
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// Volume reports the last RemoteSetVolumeLevel received, when known.
func (s *session) Volume() (level, max uint32, muted bool, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.volumeLevel, s.volumeMax, s.volumeMuted, s.volumeKnown
}

// CapabilityStatus implements remote.CapabilityReporter. The Remote
// Protocol v2 advertises its feature set in RemoteConfigure; an operation
// outside the negotiated feature set is explicitly unsupported (not a
// transport failure).
func (s *session) CapabilityStatus(cmd remote.Command) remote.CapabilityStatus {
	if s.State() != remote.StateConnected {
		return remote.CapabilityStatus{State: remote.CapabilityRequiresAuth, Transport: ProtocolName, Reason: "sesión remota no conectada"}
	}
	if s.Caps().Supported(cmd) {
		return remote.CapabilityStatus{State: remote.CapabilitySupported, Transport: ProtocolName}
	}
	return remote.CapabilityStatus{State: remote.CapabilityUnsupported, Transport: ProtocolName, Reason: "la TV no anunció esta capacidad en RemoteConfigure"}
}

// DeviceInfo returns the model/vendor reported by RemoteConfigure when known.
func (s *session) DeviceInfo() (model, vendor string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deviceInfo.model, s.deviceInfo.vendor
}

// CurrentApp returns the foreground package reported by the IME channel.
func (s *session) CurrentApp() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentApp
}

var (
	_ remote.Session         = (*session)(nil)
	_ remote.KeyEventSession = (*session)(nil)
)

// parseIntPort is used only in tests/helpers.
func parseIntPort(s string) (int, error) { return strconv.Atoi(s) }
