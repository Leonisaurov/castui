// Package rokuadapter binds the existing Roku ECP client/session to the
// universal remote contract. It is a thin translation layer: the ECP
// allowlist lives in internal/roku, and command mapping lives here, so the
// TUI never sends raw ECP key names.
package rokuadapter

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/roku"
)

const protocol = "roku-ecp"

// ProtocolName is the endpoint-protocol key under which the composition
// root registers this adapter's connector in devicesvc.
const ProtocolName = protocol

// commandKey maps a universal command to the ECP keypress name.
// Keypresses are validated against internal/roku's allowlist at use time
// (roku.Client / roku.Session allowlists are ECP-name based, independent
// of this universal mapping), so every value here must be an official ECP
// key name (Roku Developer, External Control Protocol). Commands without
// an entry are unsupported by this adapter and must surface as
// ErrUnsupported.
var commandKey = map[remote.Command]string{
	remote.CmdUp:            "Up",
	remote.CmdDown:          "Down",
	remote.CmdLeft:          "Left",
	remote.CmdRight:         "Right",
	remote.CmdOK:            "Select",
	remote.CmdHome:          "Home",
	remote.CmdBack:          "Back",
	remote.CmdInfo:          "Info",
	remote.CmdReplay:        "InstantReplay",
	remote.CmdTextBackspace: "Backspace",
	remote.CmdTextSubmit:    "Enter",
	remote.CmdVolUp:         "VolumeUp",
	remote.CmdVolDown:       "VolumeDown",
	remote.CmdMute:          "VolumeMute",
	remote.CmdPlay:          "Play",
	remote.CmdPause:         "Pause",
	remote.CmdRewind:        "Rev",
	remote.CmdFastForward:   "Fwd",
	remote.CmdPowerOn:       "PowerOn",
	remote.CmdPowerOff:      "PowerOff",
}

// sentCommands are the commands Send honours with a bare keypress (one
// entry of commandKey). Argument commands (digit, text, launch_app) are
// honoured by dedicated branches in Send and listed in extraCommands so
// SupportedCommands — and therefore Caps — still derive from exactly the
// set Send accepts, never from the coarse flags.
var extraCommands = []remote.Command{
	remote.CmdDigit, remote.CmdText, remote.CmdLaunchApp,
}

// commandOrder is the deterministic (non-map) order of SupportedCommands.
var commandOrder = []remote.Command{
	remote.CmdUp, remote.CmdDown, remote.CmdLeft, remote.CmdRight, remote.CmdOK,
	remote.CmdHome, remote.CmdBack, remote.CmdInfo,
	remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute,
	remote.CmdPlay, remote.CmdPause, remote.CmdRewind, remote.CmdFastForward, remote.CmdReplay,
	remote.CmdPowerOn, remote.CmdPowerOff,
	remote.CmdDigit, remote.CmdText, remote.CmdLaunchApp,
	remote.CmdTextBackspace, remote.CmdTextSubmit,
}

// SupportedCommands is the adapter's precise command-level support: exactly
// the keys of commandKey, in deterministic order, so Caps can never
// advertise a command Send would reject (the previous coarse
// Transport/HomeBackInfo flags implied CmdMenu/CmdPlayPause/CmdStop/
// CmdPrev/CmdNext, which have no ECP key).
func SupportedCommands() []remote.Command {
	out := make([]remote.Command, 0, len(commandOrder))
	for _, cmd := range commandOrder {
		if _, ok := commandKey[cmd]; ok {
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

// isAppID reports whether arg is a plausible ECP app id (numeric channel
// id as /query/apps reports, or the hex-style ids some channels carry):
// non-empty, bounded, and containing no path/query separators, so a
// launch argument can never become an arbitrary ECP path. The receiver
// remains authoritative for unknown ids (HTTP error surfaces).
func isAppID(arg string) bool {
	if arg == "" || len(arg) > 64 {
		return false
	}
	for _, r := range arg {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F', r == '-':
		default:
			return false
		}
	}
	return true
}

// isLiteralText reports whether arg can be typed through Lit_<char>
// keypresses: printable, non-control runes only. Newlines/tabs are
// editing controls of the local input, never text payload.
func isLiteralText(arg string) bool {
	for _, r := range arg {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

type connector struct{}

// NewConnector returns the Roku ECP remote Connector. It does not open a
// Cast/streaming session: the returned Session talks only to ECP.
func NewConnector() remote.Connector { return connector{} }

func (connector) Connect(ctx context.Context, deviceID string, host string, port int) (remote.Session, error) {
	if port == 0 {
		port = roku.ECPPort
	}
	// ECP is stateless HTTP; the "session" scopes commands to one device
	// endpoint and owns nothing else. No polling, no playback ownership:
	// commands route only through this adapter's client.
	client := roku.NewClient(host, port)
	dctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	info, err := client.GetDeviceInfo(dctx)
	if err != nil {
		return nil, remote.Unreachable(protocol, err)
	}
	// Wrong-device guard: for a persistent Roku ID (serial namespace) the
	// endpoint must answer with a serial that derives to this deviceID.
	// Endpoint-derived (provisional) IDs carry no serial evidence and are
	// never guessed at; the ECP reachability check above is all they get.
	if !device.IsProvisionalID(deviceID) && !strings.HasPrefix(deviceID, protocol+":") {
		// Cross-namespace ID (e.g. a future merged physical device): no
		// Roku serial evidence to compare, do not guess.
	} else if !device.IsProvisionalID(deviceID) {
		if info.Serial == "" || !device.RokuSerialMatches(deviceID, info.Serial) {
			return nil, &remote.KindError{Kind: "invalid", Protocol: protocol,
				Err: fmt.Errorf("%w: endpoint %s responde como %q, no como el dispositivo registrado", remote.ErrInvalid, host, info.Serial)}
		}
	}
	return &session{deviceID: deviceID, client: client, state: remote.StateConnected}, nil
}

// session is a Roku ECP remote session.
type session struct {
	deviceID string
	client   *roku.Client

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

// Caps advertises only what ECP genuinely offers. Commands is the precise
// per-command set (keypress table + the digit/text/launch branches of
// Send); the coarse flags are an accurate summary of it (Transport covers
// Play/Pause/Rev/Fwd only — prev/next/stop have no ECP keypress and are
// playback-queue concerns; Power covers PowerOn/PowerOff — note some Roku
// TV models ignore PowerOff, which surfaces as a device-side no-op, not an
// error; Channel additionally covers CmdDigit, whose argument Send
// validates to a single ASCII digit before typing Lit_<digit>).
// TextInput/AppLaunch are claimed because Send honours CmdText/CmdLaunchApp
// and the session implements remote.AppLister (/query/apps); without a TUI
// surface dispatching them the claims would be dead — the TUI now has
// those surfaces (see internal/tui remote text/app modes).
func (s *session) Caps() remote.Caps {
	return remote.Caps{
		Navigation:   true,
		HomeBackInfo: true,
		Volume:       true,
		Transport:    true, // commands enum below is authoritative
		Channel:      true,
		Power:        true,
		TextInput:    true,
		AppLaunch:    true,
		Commands:     SupportedCommands(),
	}
}

// CapabilityStatus reports the ECP text limitation precisely: the adapter
// can issue printable keypresses, but Roku does not expose whether an
// on-screen text field currently owns keyboard focus.
func (s *session) CapabilityStatus(cmd remote.Command) remote.CapabilityStatus {
	if s.State() == remote.StateDisconnected {
		return remote.CapabilityStatus{State: remote.CapabilityUnavailable, Transport: protocol, Reason: "mando desconectado"}
	}
	if cmd == remote.CmdText {
		return remote.CapabilityStatus{State: remote.CapabilityPartial, Transport: protocol,
			Reason: "requiere un campo de texto enfocado en el televisor; ECP no informa si el teclado está activo"}
	}
	if s.Caps().Supported(cmd) {
		return remote.CapabilityStatus{State: remote.CapabilitySupported, Transport: protocol}
	}
	return remote.CapabilityStatus{State: remote.CapabilityUnsupported, Transport: protocol, Reason: "ECP no ofrece este comando"}
}

// invalidArg builds the KindError for a malformed command argument.
func invalidArg(detail string) error {
	return &remote.KindError{Kind: "invalid", Protocol: protocol,
		Err: fmt.Errorf("%w: %s", remote.ErrInvalid, detail)}
}

// Send translates one universal command. Keypress commands map through
// commandKey; CmdDigit/CmdText type Lit_<char> keypresses; CmdLaunchApp
// POSTs /launch/<id>. Arguments are validated fail-closed BEFORE any HTTP:
// a bad digit/text/app id is ErrInvalid, never a guessed keypress or an
// arbitrary ECP path. Unsupported commands return ErrUnsupported rather
// than guessing.
func (s *session) Send(ctx context.Context, cmd remote.Command, arg string) error {
	key, isKey := commandKey[cmd]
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
	switch cmd {
	case remote.CmdDigit:
		if len(arg) != 1 || arg[0] < '0' || arg[0] > '9' {
			return invalidArg(fmt.Sprintf("digit argument must be exactly one of 0-9, got %q", arg))
		}
	case remote.CmdText:
		if arg == "" || !isLiteralText(arg) {
			return invalidArg("text argument must be non-empty printable text without control characters")
		}
	case remote.CmdLaunchApp:
		if !isAppID(arg) {
			return invalidArg(fmt.Sprintf("launch_app argument is not a valid app id: %q", arg))
		}
	}
	// Hold mu across the closed-state check and the dispatch so Close
	// cannot interleave between check and send (TOCTOU): the check and
	// the keypress are one atomic decision under the session lock.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == remote.StateDisconnected {
		return &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: remote.ErrNotConnected}
	}
	var err error
	switch cmd {
	case remote.CmdDigit, remote.CmdText:
		err = s.client.KeypressLiteral(ctx, arg)
	case remote.CmdLaunchApp:
		err = s.client.Launch(ctx, arg, nil)
	default:
		err = s.client.Keypress(ctx, key)
	}
	if err != nil {
		return remote.Unreachable(protocol, err)
	}
	return nil
}

// Apps implements remote.AppLister: it reads /query/apps on the live
// session (the same stateless client Send uses). Closed sessions refuse
// before any HTTP; transport failures surface as unreachable.
func (s *session) Apps(ctx context.Context) ([]remote.App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == remote.StateDisconnected {
		return nil, &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: remote.ErrNotConnected}
	}
	raw, err := s.client.Apps(ctx)
	if err != nil {
		return nil, remote.Unreachable(protocol, err)
	}
	out := make([]remote.App, 0, len(raw))
	for _, a := range raw {
		out = append(out, remote.App{ID: a.ID, Name: a.Name})
	}
	return out, nil
}

// AppIcon returns artwork for an app ID on this verified Roku ECP session.
func (s *session) AppIcon(ctx context.Context, appID string) ([]byte, error) {
	s.mu.Lock()
	if s.state == remote.StateDisconnected {
		s.mu.Unlock()
		return nil, &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: remote.ErrNotConnected}
	}
	client := s.client
	s.mu.Unlock()

	// Icon artwork is optional and may be slow. Do not hold the session
	// mutex across ECP HTTP: state reads and control keypresses must remain
	// responsive while a thumbnail is being fetched.
	data, err := client.AppIcon(ctx, appID)
	s.mu.Lock()
	stillConnected := s.state != remote.StateDisconnected && s.client == client
	s.mu.Unlock()
	if !stillConnected {
		return nil, &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: remote.ErrNotConnected}
	}
	if err != nil {
		return nil, remote.Unreachable(protocol, err)
	}
	return data, nil
}

// Close releases only this remote session. ECP has no persistent
// connection to close; playback position (if any) is untouched.
func (s *session) Close() error {
	s.mu.Lock()
	s.state = remote.StateDisconnected
	s.mu.Unlock()
	return nil
}

// Physical converts an ECP discovery result into a universal physical device.
func Physical(d roku.Device) device.PhysicalDevice {
	return device.FromRokuDevice(d.Name, d.Host, d.Model, d.ID, d.Port)
}

var _ remote.Session = (*session)(nil)
var _ remote.AppLister = (*session)(nil)
var _ remote.AppIconLister = (*session)(nil)
