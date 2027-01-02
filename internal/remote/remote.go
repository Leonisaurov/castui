// Package remote defines the manufacturer-independent remote-control
// contract: commands, capabilities, errors and sessions. Adapters (Roku
// ECP today; Android TV, LG webOS, Samsung Tizen in future phases) map
// these commands onto their protocol. The TUI must never branch on
// manufacturer names: it asks the session what it supports.
//
// A RemoteSession is autonomous: it exists whether or not any streaming
// (Cast) session exists for the same physical device, and closing one
// never closes the other.
package remote

import (
	"context"
	"errors"
	"fmt"
)

// Command is a manufacturer-independent remote action.
type Command string

const (
	CmdUp          Command = "up"
	CmdDown        Command = "down"
	CmdLeft        Command = "left"
	CmdRight       Command = "right"
	CmdOK          Command = "ok"
	CmdHome        Command = "home"
	CmdBack        Command = "back"
	CmdMenu        Command = "menu"
	CmdInfo        Command = "info"
	CmdVolUp       Command = "vol_up"
	CmdVolDown     Command = "vol_down"
	CmdMute        Command = "mute"
	CmdUnmute      Command = "unmute"
	CmdChannelUp   Command = "channel_up"
	CmdChannelDown Command = "channel_down"
	CmdPlay        Command = "play"
	CmdPause       Command = "pause"
	CmdPlayPause   Command = "play_pause"
	CmdStop        Command = "stop"
	CmdRewind      Command = "rewind"
	CmdFastForward Command = "fast_forward"
	CmdPrev        Command = "prev"
	CmdNext        Command = "next"
	CmdReplay      Command = "replay" // instant replay where the receiver advertises it
	CmdPower       Command = "power"
	CmdPowerOn     Command = "power_on"
	CmdPowerOff    Command = "power_off"
	CmdInput       Command = "input"
	CmdDigit       Command = "digit" // argument: "0".."9"
	CmdText        Command = "text"  // argument: text payload
	// Text navigation is separate from the D-pad and Select/Back commands.
	// Adapters advertise these only when their text-entry protocol semantics
	// are explicit and independently implemented.
	CmdTextBackspace Command = "text_backspace"
	CmdTextSubmit    Command = "text_submit"
	CmdLaunchApp     Command = "launch_app"
)

// Caps is the capability advertisement of a remote session. Adapters report
// only a subset; the UI enables controls from this set, never from the
// manufacturer name.
//
// Commands, when non-empty, is the authoritative per-command support set:
// Supported reports membership in it and ignores the coarse group flags.
// Adapters must set Commands to exactly the commands their Send honours
// (the Roku adapter derives it from its mapping table) so a group flag can
// never imply a command that Send would reject with ErrUnsupported. The
// coarse flags remain as a summary for legacy/future adapters that cannot
// yet enumerate commands.
type Caps struct {
	Navigation   bool     // up/down/left/right/ok
	HomeBackInfo bool     // home/back/menu/info
	Volume       bool     // vol_up/vol_down/mute (unmute is independently gated)
	Channel      bool     // channel_up/down + digits
	Transport    bool     // play/pause/stop/rew/ff/prev/next/replay
	Power        bool     // power on/off
	Input        bool     // source selection
	TextInput    bool     // CmdText
	AppLaunch    bool     // CmdLaunchApp
	Apps         []string // launchable app ids when known
	// Commands is the precise per-command support set (see type comment).
	Commands []Command
}

// Supported reports whether cmd is advertised. When Commands is set it is
// authoritative; otherwise the coarse group flags decide. Digit/Text/
// LaunchApp need an argument and are gated by Channel/TextInput/AppLaunch
// respectively in the coarse representation.
func (c Caps) Supported(cmd Command) bool {
	if len(c.Commands) > 0 {
		for _, supported := range c.Commands {
			if supported == cmd {
				return true
			}
		}
		return false
	}
	switch cmd {
	case CmdUp, CmdDown, CmdLeft, CmdRight, CmdOK:
		return c.Navigation
	case CmdHome, CmdBack, CmdMenu, CmdInfo:
		return c.HomeBackInfo
	case CmdVolUp, CmdVolDown, CmdMute:
		return c.Volume
	case CmdChannelUp, CmdChannelDown, CmdDigit:
		return c.Channel
	case CmdPlay, CmdPause, CmdPlayPause, CmdStop, CmdRewind, CmdFastForward, CmdPrev, CmdNext:
		return c.Transport
	case CmdPower, CmdPowerOn, CmdPowerOff:
		return c.Power
	case CmdInput:
		return c.Input
	case CmdText:
		return c.TextInput
	case CmdTextBackspace, CmdTextSubmit:
		return false // never inferred from the coarse IME flag
	case CmdLaunchApp:
		return c.AppLaunch
	}
	return false
}

// CapabilityState models why an operation is or is not usable. An
// unsupported operation is explicitly distinct from one that needs
// authorization, a specific transport, additional hardware, or is
// device-dependent/unavailable on the current device.
type CapabilityState string

const (
	CapabilitySupported         CapabilityState = "supported"
	CapabilityPartial           CapabilityState = "partial"
	CapabilityUnsupported       CapabilityState = "unsupported"
	CapabilityRequiresAuth      CapabilityState = "requires_auth"
	CapabilityRequiresTransport CapabilityState = "requires_transport"
	CapabilityRequiresHardware  CapabilityState = "requires_hardware"
	CapabilityUnavailable       CapabilityState = "unavailable"
)

// CapabilityStatus is the explicit availability report for one command.
// Transport names the protocol that can honour it (when relevant) and
// Reason is user-presentable without leaking secrets or internals.
type CapabilityStatus struct {
	State     CapabilityState
	Transport string
	Reason    string
}

// CapabilityReporter is an optional Session capability that explains the
// availability of commands beyond a boolean. Sessions without it remain
// fully usable via Caps.Supported (supported/unsupported only).
type CapabilityReporter interface {
	CapabilityStatus(cmd Command) CapabilityStatus
}

// KeyAction expresses the press lifecycle of a key command. Protocols with
// explicit press/release semantics (e.g. Android TV Remote Protocol v2
// SHORT vs START_LONG/END_LONG) implement KeyEventSession so a long-press is
// not conflated with a complete tap.
type KeyAction string

const (
	KeyActionShort     KeyAction = "short"
	KeyActionLongStart KeyAction = "long_start"
	KeyActionLongEnd   KeyAction = "long_end"
)

// KeyEventSession is an optional Session extension for key events that
// preserve press/release/long-press semantics. Send remains the complete
// tap operation.
type KeyEventSession interface {
	SendKeyEvent(ctx context.Context, cmd Command, action KeyAction) error
}

// Capability availability (Phase A contract). A command's usability is a
// function of THREE layers, and conflating them produces lying UI:
//
//   - Supported:   the protocol/session can ever honour it (Caps).
//   - Usable now:  a live session exists and is not closed/errored
//     (Session.State). Caps of a disconnected session describe nothing.
//   - Enabled now: usable AND the applicable state-dependent condition
//     holds (e.g. Play vs Pause from player state) — decided by the
//     consumer (TUI) from the target device's own state, then re-checked
//     at dispatch by devicesvc.SendRemote against the live session.
//
// Unknown (no session / no caps known) must render disabled, never
// permissive. Authentication-required is distinct from unsupported:
// PairRemote + retry is the remedy, not a different protocol.
//
// Errors are protocol-facing error kinds. Adapters wrap their native errors
// with these so the UI can react without manufacturer conditionals.
var (
	ErrUnsupported  = errors.New("remote: comando no soportado por este dispositivo")
	ErrNotConnected = errors.New("remote: sesión no conectada")
	ErrAuthRequired = errors.New("remote: autenticación/emparejamiento requerido")
	ErrUnreachable  = errors.New("remote: dispositivo inalcanzable")
	ErrInvalid      = errors.New("remote: comando inválido")
	ErrUnverified   = errors.New("remote: endpoint de control no verificado")
)

// KindError annotates an error with a stable kind and protocol name.
type KindError struct {
	Kind     string // "unsupported", "not_connected", "auth", "unreachable", "invalid"
	Protocol string
	Err      error
}

func (e *KindError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s (%s): %v", e.Kind, e.Protocol, e.Err)
	}
	return e.Kind + " (" + e.Protocol + ")"
}

func (e *KindError) Unwrap() error { return e.Err }

// Unreachable builds a KindError wrapping ErrUnreachable plus the cause.
func Unreachable(protocol string, err error) error {
	if err != nil {
		err = fmt.Errorf("%w: %v", ErrUnreachable, err)
	} else {
		err = ErrUnreachable
	}
	return &KindError{Kind: "unreachable", Protocol: protocol, Err: err}
}

// Unverified builds a KindError for an endpoint that has not been verified
// at runtime (see internal/device EndpointCapability.Verified).
func Unverified(protocol string) error {
	return &KindError{Kind: "unverified", Protocol: protocol,
		Err: fmt.Errorf("%w: %s", ErrUnverified, protocol)}
}

// Unsupported builds a KindError for a command the adapter cannot honour.
func Unsupported(protocol string, cmd Command) error {
	return &KindError{Kind: "unsupported", Protocol: protocol,
		Err: fmt.Errorf("%w: %s", ErrUnsupported, cmd)}
}

// SessionState is the lifecycle state of one remote-control session.
type SessionState string

const (
	StateUnknown      SessionState = "unknown"
	StateDisconnected SessionState = "disconnected"
	StateConnecting   SessionState = "connecting"
	StateConnected    SessionState = "connected"
	StatePaired       SessionState = "paired" // authenticated (LG/Samsung/Android TV where applicable)
	StateError        SessionState = "error"
)

// Usable reports whether a session in this state may dispatch commands
// and enable controls. Unknown/disconnected/errored sessions describe
// nothing (their caps, if any, are stale). Connecting/paired are usable
// only insofar as the adapter itself advertises caps in those states;
// consumers must still caps-check every command. Single definition:
// devicesvc and the TUI both call this.
func (s SessionState) Usable() bool {
	switch s {
	case StateDisconnected, StateError, StateUnknown:
		return false
	}
	return true
}

// App is one launchable application reported by a session that implements
// AppLister. ID is the adapter/protocol app identifier (the exact value
// CmdLaunchApp expects as its argument); Name is display-only and must
// never be used for launch routing.
type App struct {
	ID   string
	Name string
}

// AppLister is the optional capability a session implements when it can
// enumerate launchable apps (Roku ECP /query/apps). Enumeration is a
// query on the live session, never a separate connection: it must fail
// exactly like Send on a closed/unreachable session, and devicesvc
// refuses to call it unless the session is usable and advertises
// CmdLaunchApp. A session without AppLister simply has no app surface;
// the TUI shows the launch control disabled with that reason.
type AppLister interface {
	Apps(ctx context.Context) ([]App, error)
}

// AppIconLister optionally returns a small icon for an enumerated app. The
// identifier is the exact ID from AppLister; callers never supply a URL.
// Implementations route through the already-open, verified session.
type AppIconLister interface {
	AppIcon(ctx context.Context, appID string) ([]byte, error)
}

// Session is one autonomous remote-control connection to one physical
// device. It is independent from any streaming session for that device:
// creating/destroying either session must not affect the other.
type Session interface {
	// DeviceID is the stable physical-device identity (see internal/device).
	DeviceID() string
	Protocol() string
	State() SessionState
	Caps() Caps
	// Send executes one command. arg carries the digit/text/app id where the
	// command needs one. Unsupported commands return ErrUnsupported (wrapped)
	// and never fall back to another protocol or session.
	Send(ctx context.Context, cmd Command, arg string) error
	// Close releases only this remote session.
	Close() error
}

// Connector opens remote sessions. Implementations live in adapters; the
// composition root (cmd/castui) binds protocols to endpoints.
type Connector interface {
	Connect(ctx context.Context, deviceID string, host string, port int) (Session, error)
}

// EndpointVerifier is an optional connector capability for protocols
// whose discovery observation cannot be runtime-verified without an
// explicit handshake (e.g. Android TV mDNS advertises only a host and
// port, with no identity TXT field). devicesvc calls it only on an
// explicit user-initiated OpenRemote, never from discovery, and never
// keeps a remote.Session open from it. Implementations must release any
// temporary connection before returning.
//
// The returned persistentID, when non-empty, is the protocol's own
// persistent identifier (Android serial) for metadata/identity checks;
// it is never a display name or address. Returning an error matching
// ErrAuthRequired means the endpoint was positively identified as the
// protocol's device but requires pairing/auth; devicesvc marks the
// endpoint verified before propagating that error so the generic pairing
// flow can proceed. Any other error leaves the endpoint unverified.
// Releasing a temporary connection must never tear down an active
// session sharing the same endpoint.
type EndpointVerifier interface {
	VerifyEndpoint(ctx context.Context, host string, port int) (persistentID string, err error)
}

// Pairing may be required before Connect succeeds (Samsung token, LG
// client-key, Android TV ADB authorization). Adapters that need it
// implement Pairer; absence means no on-screen pairing step. Pairing is
// reached explicitly via devicesvc.PairRemote under the same protocol
// key as the connector; it never opens a session.
type Pairer interface {
	Pair(ctx context.Context, deviceID string, host string, port int) error
}

// PairField describes one adapter-specific pairing input. The generic
// service/UI collect values by ID without knowing which manufacturer
// declared them. Secret fields must be masked by UI surfaces and must
// never be logged or persisted (transient pairing codes belong here, not
// in a CredentialProvider).
type PairField struct {
	ID       string
	Label    string
	Secret   bool
	Required bool
	Default  string
}

// PairSession is an interactive pairing attempt whose first phase has
// already been initiated (for example, an Android TV has been asked to show
// its pairing code). Finish receives the adapter-declared input and Close
// cancels/releases the temporary connection. Finish must honor context
// cancellation and check it before committing credentials. Close must be
// idempotent, interrupt blocked Finish I/O, and be safe when called
// concurrently with Finish.
type PairSession interface {
	Finish(ctx context.Context, input map[string]string) error
	Close() error
}

// PairSessionStarter is an optional connector extension for protocols whose
// pairing code is only displayed after the client starts the pairing
// handshake. StartPair opens the temporary pairing connection, advances the
// handshake until the device is ready for the code, and returns the inputs
// to collect plus the live PairSession. It never opens a remote-control
// session. StartPair must honor context cancellation during the handshake.
type PairSessionStarter interface {
	StartPair(ctx context.Context, req PairRequest) (PairSession, []PairField, error)
}

// PairRequest carries the endpoint plus adapter-specific pairing input.
// Host/Port identify the registered endpoint; Input is keyed by
// PairField.ID (for protocols whose pairing needs a different port, e.g.
// Android TV wireless debugging, the adapter declares its own field
// instead of overloading the connection endpoint).
type PairRequest struct {
	DeviceID string
	Host     string
	Port     int
	Input    map[string]string
}

// InputPairer is the extended pairing contract for adapters that need
// adapter-specific input (e.g. a wireless-debugging code and pairing
// port). PairFields declares the inputs so generic UI code can render a
// form without manufacturer conditionals; PairWithInput receives the
// collected values. Implementations must validate every required value
// fail-closed before touching the network/process boundary, and must not
// include input values (especially Secret ones) in errors or logs. PairWithInput
// must honor context cancellation before committing credentials.
//
// A connector may implement Pairer (no input), InputPairer (input), or
// both; devicesvc.PairRemoteWithInput supports all three and keeps
// PairRemote compatible with existing Pairer-only adapters.
type InputPairer interface {
	PairFields() []PairField
	PairWithInput(ctx context.Context, req PairRequest) error
}

// CredentialProvider is the contract adapters use to obtain, store and
// invalidate pairing material (LG client-key, Samsung token, ADB key)
// without any of it entering state.json, device metadata visible to the
// UI, or logs. Credentials are keyed by (deviceID, protocol): identity
// is the physical device, material is per-protocol.
//
// CastUI ships an ephemeral Memory provider plus an injectable persistent
// boundary (credential.Persistent requiring an OS-keyring/Keychain/
// Credential-Manager backend); a plaintext file is NOT secure credential
// storage and is never a fallback. Until a platform secure-storage backend
// is chosen/wired, pairing-capable adapters are non-persistent and must
// re-pair after restart; Connect must surface ErrAuthRequired rather than
// silently succeeding without material, and rejected/expired material is
// invalidated so the next step is an explicit re-pair.
type CredentialProvider interface {
	// Get returns the stored material for (deviceID, protocol), or
	// ("", false, nil) when none is stored. The bool distinguishes
	// "absent" from "stored but empty" (corrupt store entry).
	Get(deviceID, protocol string) (material string, present bool, err error)
	// Put stores material, replacing any previous value.
	Put(deviceID, protocol, material string) error
	// Delete invalidates stored material (device removal, revoked
	// pairing, rotation). Deleting absent material is a no-op.
	Delete(deviceID, protocol string) error
	// DeleteAllForDevice removes every protocol's material for a device
	// (called on device removal so credentials never outlive identity).
	DeleteAllForDevice(deviceID string) error
}
