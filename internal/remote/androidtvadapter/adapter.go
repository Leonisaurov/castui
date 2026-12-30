// Package androidtvadapter binds Android TV / Google TV remote control to
// the universal remote contract over ADB (`internal/adb`).
//
// Scope and honesty:
//   - Connection uses the injectable ADB CLI boundary (see internal/adb for
//     why the subprocess design was chosen). Pairing/authorization is kept
//     out of Connect: no credential is invented, and an unauthorized device
//     returns ErrAuthRequired instead of a connected-looking session.
//   - Commands are the documented Android `input keyevent` map plus
//     `input text` and digits. App launch enumeration/launching is NOT
//     advertised: the universal CmdLaunchApp argument has no sufficiently
//     established package/intent mapping in the project evidence base.
//   - ADB authorization persists in the adb server's own key store, not in
//     CastUI's CredentialProvider; the adapter never reads or writes that
//     material. Wireless-debugging pairing is exposed separately from
//     Connect through remote.InputPairer: the generic UI collects the
//     adapter-declared fields (transient pairing code + optional pairing
//     port), and the code is never logged, persisted, or echoed in errors.
//   - No hardware validation has been performed; this is source behaviour
//     only. CastUI's Cast streaming path remains independent.
package androidtvadapter

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/adb"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

const protocol = "androidtv-adb"

// ProtocolName is the endpoint-protocol key used to register this adapter.
const ProtocolName = protocol

// commandKeycode maps universal commands to Android KeyEvent keycodes
// (official Android `KeyEvent` constants, driven by `adb shell input
// keyevent <code>`). Commands without an entry are unsupported. In
// particular CmdLaunchApp/CmdInput/CmdPowerOn are not claimed.
var commandKeycode = map[remote.Command]int{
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
	remote.CmdPowerOff:    223, // KEYCODE_SLEEP
}

// extraCommands are argument commands honoured by dedicated Send branches.
var extraCommands = []remote.Command{remote.CmdDigit, remote.CmdText}

// commandOrder is the deterministic ordering used by SupportedCommands.
var commandOrder = []remote.Command{
	remote.CmdUp, remote.CmdDown, remote.CmdLeft, remote.CmdRight, remote.CmdOK,
	remote.CmdHome, remote.CmdBack, remote.CmdMenu, remote.CmdInfo,
	remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute,
	remote.CmdChannelUp, remote.CmdChannelDown,
	remote.CmdPlay, remote.CmdPause, remote.CmdPlayPause, remote.CmdStop,
	remote.CmdRewind, remote.CmdFastForward, remote.CmdPrev, remote.CmdNext,
	remote.CmdPower, remote.CmdPowerOff,
	remote.CmdDigit, remote.CmdText,
}

// SupportedCommands returns exactly the commands Send honours, derived from
// the mapping table plus the digit/text branches. Caps advertise this set.
func SupportedCommands() []remote.Command {
	out := make([]remote.Command, 0, len(commandOrder))
	for _, cmd := range commandOrder {
		if _, ok := commandKeycode[cmd]; ok {
			out = append(out, cmd)
			continue
		}
		for _, extra := range extraCommands {
			if cmd == extra {
				out = append(out, cmd)
				break
			}
		}
	}
	return out
}

// Options configures the connector. Zero values use the production defaults
// (the `adb` binary on PATH via os/exec).
type Options struct {
	Binary string
	Runner adb.Runner
	// DisconnectOnClose releases the adb server's TCP connection for this
	// endpoint (default true). It is a session resource-ownership decision;
	// it never touches Cast streaming.
	NoDisconnectOnClose bool
}

// PairField IDs declared by PairFields. Generic pairing UI code uses the
// returned field metadata, never these constants, but exported IDs keep
// tests and integrations explicit.
const (
	PairFieldCode        = "code"
	PairFieldPairingPort = "pairing_port"
)

// Connector is the concrete Android TV ADB connector. It implements
// remote.Connector and remote.InputPairer; PairWithCode remains available
// for direct callers with an explicit port.
type Connector struct {
	client       *adb.Client
	noDisconnect bool

	// mu serializes ADB connection lifecycle operations (Connect,
	// VerifyEndpoint, session Close) so a temporary verification
	// connection can never disconnect an active session sharing the same
	// endpoint, and active refcounts stay consistent. It is held across
	// the bounded adb subprocess calls (CLI boundary, short timeouts).
	mu     sync.Mutex
	active map[string]int
}

// NewConnector returns the Android TV ADB remote connector. It owns only the
// process boundary; it opens no streaming session and stores no credentials.
func NewConnector(opts Options) *Connector {
	return &Connector{
		client:       adb.NewClient(opts.Binary, opts.Runner),
		noDisconnect: opts.NoDisconnectOnClose,
		active:       map[string]int{},
	}
}

// mapError converts an ADB failure into a protocol-facing KindError.
// Context cancellation propagates as-is.
func mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	switch {
	case errors.Is(err, adb.ErrUnauthorized):
		return &remote.KindError{Kind: "auth", Protocol: protocol,
			Err: fmt.Errorf("%w: %v", remote.ErrAuthRequired, err)}
	case errors.Is(err, adb.ErrOffline), errors.Is(err, adb.ErrNotFound):
		return &remote.KindError{Kind: "not_connected", Protocol: protocol,
			Err: fmt.Errorf("%w: %v", remote.ErrNotConnected, err)}
	default:
		return &remote.KindError{Kind: "unreachable", Protocol: protocol,
			Err: fmt.Errorf("%w: %v", remote.ErrUnreachable, err)}
	}
}

func (c *Connector) Connect(ctx context.Context, deviceID string, host string, port int) (remote.Session, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: host vacío", remote.ErrInvalid)}
	}
	if port < 0 || port > 65535 {
		return nil, &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: puerto inválido", remote.ErrInvalid)}
	}
	if port == 0 {
		port = adb.DefaultPort
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.client.Connect(ctx, addr); err != nil {
		return nil, mapError(err)
	}
	// Post-connect shell probe: verifies the connection is actually usable
	// (authorized, online) and gives wrong-device evidence when a persistent
	// identity was registered. An unauthorized probe releases the connection
	// only when no other session is using this endpoint.
	serial, err := c.client.GetProp(ctx, addr, "ro.serialno")
	if err != nil {
		c.releaseIfUnusedLocked(addr)
		return nil, mapError(err)
	}
	serial = strings.TrimSpace(serial)
	if serial != "" && !device.IsProvisionalID(deviceID) && strings.HasPrefix(deviceID, protocol+":") {
		if device.PersistentID(protocol, serial) != deviceID {
			c.releaseIfUnusedLocked(addr)
			return nil, &remote.KindError{Kind: "invalid", Protocol: protocol,
				Err: fmt.Errorf("%w: endpoint %s responde con serial %q, no como el dispositivo registrado",
					remote.ErrInvalid, addr, serial)}
		}
	}
	if c.active == nil {
		c.active = map[string]int{}
	}
	c.active[addr]++
	return &session{
		deviceID: deviceID,
		addr:     addr,
		conn:     c,
		state:    remote.StateConnected,
	}, nil
}

// releaseLocked disconnects addr on the adb server. Caller holds c.mu.
func (c *Connector) releaseLocked(addr string) {
	if c.noDisconnect {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = c.client.Disconnect(ctx, addr)
}

// releaseIfUnusedLocked releases a temporary connection only when no active
// session owns this endpoint. Caller holds c.mu.
func (c *Connector) releaseIfUnusedLocked(addr string) {
	if c.active[addr] == 0 {
		c.releaseLocked(addr)
	}
}

// releaseSession drops one session reference and disconnects addr once the
// last session on the endpoint is closed. It serializes with
// VerifyEndpoint/Connect so a probe cannot tear down a live session.
func (c *Connector) releaseSession(addr string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active[addr] > 0 {
		c.active[addr]--
		if c.active[addr] == 0 {
			delete(c.active, addr)
		}
	}
	if c.active[addr] > 0 || c.noDisconnect {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.client.Disconnect(ctx, addr); err != nil {
		return mapError(err)
	}
	return nil
}

// VerifyEndpoint implements remote.EndpointVerifier: it runs an explicit
// adb connect plus authorized shell probe (getprop ro.serialno) and
// releases its temporary adb connection before returning, unless an active
// session is already using the same endpoint (in which case the session
// keeps owning that connection). An unauthorized reply is mapped to
// ErrAuthRequired, which devicesvc treats as positive protocol
// identification (the endpoint is an ADB device awaiting authorization),
// not as an unreachable host. Successful verification returns the TV's
// serial (possibly empty) as protocol identity evidence; it never creates
// a remote.Session.
func (c *Connector) VerifyEndpoint(ctx context.Context, host string, port int) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: host vacío", remote.ErrInvalid)}
	}
	if port < 0 || port > 65535 {
		return "", &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: puerto inválido", remote.ErrInvalid)}
	}
	if port == 0 {
		port = adb.DefaultPort
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.client.Connect(ctx, addr); err != nil {
		return "", mapError(err)
	}
	serial, err := c.client.GetProp(ctx, addr, "ro.serialno")
	c.releaseIfUnusedLocked(addr)
	if err != nil {
		return "", mapError(err)
	}
	return strings.TrimSpace(serial), nil
}

// PairFields declares the adapter-specific wireless-debugging inputs. The
// code is secret (masked by UI surfaces, never logged/persisted); the
// pairing port is optional because Android 11+ shows a temporary pairing
// port distinct from the connection endpoint. When omitted, the request's
// endpoint port (or adb.DefaultPort) is used.
func (c *Connector) PairFields() []remote.PairField {
	return []remote.PairField{
		{ID: PairFieldCode, Label: "Código de emparejamiento", Secret: true, Required: true},
		{ID: PairFieldPairingPort, Label: "Puerto de emparejamiento (opcional)", Required: false},
	}
}

func validPairingCode(code string) bool {
	if len(code) < 6 || len(code) > 12 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}

// PairWithInput implements remote.InputPairer. All validation happens
// before any process/network boundary is touched; error messages name the
// field/key but never echo a pairing code or any input value.
func (c *Connector) PairWithInput(ctx context.Context, req remote.PairRequest) error {
	allowed := map[string]bool{PairFieldCode: true, PairFieldPairingPort: true}
	for key := range req.Input {
		if !allowed[key] {
			return &remote.KindError{Kind: "invalid", Protocol: protocol,
				Err: fmt.Errorf("%w: campo de emparejamiento desconocido %q", remote.ErrInvalid, key)}
		}
	}
	code := strings.TrimSpace(req.Input[PairFieldCode])
	if code == "" {
		return &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: el código de emparejamiento es requerido", remote.ErrInvalid)}
	}
	if !validPairingCode(code) {
		return &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: el código de emparejamiento debe tener 6-12 dígitos", remote.ErrInvalid)}
	}
	port := req.Port
	if raw := strings.TrimSpace(req.Input[PairFieldPairingPort]); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil || p < 1 || p > 65535 {
			return &remote.KindError{Kind: "invalid", Protocol: protocol,
				Err: fmt.Errorf("%w: puerto de emparejamiento inválido", remote.ErrInvalid)}
		}
		port = p
	}
	return c.PairWithCode(ctx, req.Host, port, code)
}

// PairWithCode performs the wireless-debugging pairing step separately from
// Connect. The code is the on-TV pairing code; it is transient and is never
// stored, logged, or included in errors. The resulting ADB key material is
// owned by the adb server, not by CastUI.
func (c *Connector) PairWithCode(ctx context.Context, host string, port int, code string) error {
	host = strings.TrimSpace(host)
	code = strings.TrimSpace(code)
	if host == "" || code == "" {
		return &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: host y código de emparejamiento requeridos", remote.ErrInvalid)}
	}
	if !validPairingCode(code) {
		return &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: el código de emparejamiento debe tener 6-12 dígitos", remote.ErrInvalid)}
	}
	if port < 0 || port > 65535 {
		return &remote.KindError{Kind: "invalid", Protocol: protocol,
			Err: fmt.Errorf("%w: puerto de emparejamiento inválido", remote.ErrInvalid)}
	}
	if port == 0 {
		port = adb.DefaultPort
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	if err := c.client.Pair(ctx, addr, code); err != nil {
		return mapError(err)
	}
	return nil
}

type session struct {
	deviceID string
	addr     string
	conn     *Connector

	mu    sync.Mutex
	state remote.SessionState
}

func (s *session) DeviceID() string { return s.deviceID }
func (s *session) Protocol() string { return protocol }
func (s *session) State() remote.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Caps advertises exactly the keyevent table plus digit/text branches. The
// coarse flags are accurate summaries; Commands is authoritative.
func (s *session) Caps() remote.Caps {
	return remote.Caps{
		Navigation:   true,
		HomeBackInfo: true,
		Volume:       true,
		Channel:      true,
		Transport:    true,
		Power:        true,
		TextInput:    true,
		AppLaunch:    false,
		Commands:     SupportedCommands(),
	}
}

func invalidArg(detail string) error {
	return &remote.KindError{Kind: "invalid", Protocol: protocol,
		Err: fmt.Errorf("%w: %s", remote.ErrInvalid, detail)}
}

func (s *session) Send(ctx context.Context, cmd remote.Command, arg string) error {
	code, isKey := commandKeycode[cmd]
	isArg := false
	for _, extra := range extraCommands {
		if cmd == extra {
			isArg = true
			break
		}
	}
	if !isKey && !isArg {
		return remote.Unsupported(protocol, cmd)
	}
	// Validate arguments fail-closed before any process/network activity.
	switch cmd {
	case remote.CmdDigit:
		if len(arg) != 1 || arg[0] < '0' || arg[0] > '9' {
			return invalidArg(fmt.Sprintf("digit argument must be exactly one of 0-9, got %q", arg))
		}
	case remote.CmdText:
		if arg == "" || !isPrintableText(arg) {
			return invalidArg("text argument must be non-empty printable text without control characters")
		}
	}
	// Hold mu across the state check and dispatch so Close cannot
	// interleave between check and send (same TOCTOU rule as rokuadapter).
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != remote.StateConnected {
		return &remote.KindError{Kind: "not_connected", Protocol: protocol,
			Err: remote.ErrNotConnected}
	}
	var err error
	switch cmd {
	case remote.CmdDigit:
		err = s.conn.client.Keyevent(ctx, s.addr, 7+int(arg[0]-'0'))
	case remote.CmdText:
		err = s.conn.client.Text(ctx, s.addr, arg)
	default:
		err = s.conn.client.Keyevent(ctx, s.addr, code)
	}
	if err != nil {
		// Connection-level failures invalidate the live-session claim so the
		// UI cannot keep enabling controls on a dead session.
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			s.state = remote.StateError
		}
		return mapError(err)
	}
	return nil
}

func isPrintableText(arg string) bool {
	for _, r := range arg {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// Close releases only this remote session and, by default, the adb server's
// connection for this endpoint. Idempotent.
func (s *session) Close() error {
	s.mu.Lock()
	wasOpen := s.state != remote.StateDisconnected
	s.state = remote.StateDisconnected
	s.mu.Unlock()
	if !wasOpen {
		return nil
	}
	return s.conn.releaseSession(s.addr)
}

var _ remote.Session = (*session)(nil)
var _ remote.Connector = (*Connector)(nil)
var _ remote.InputPairer = (*Connector)(nil)
var _ remote.EndpointVerifier = (*Connector)(nil)
