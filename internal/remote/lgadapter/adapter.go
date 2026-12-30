// Package lgadapter implements the LG webOS SSAP remote-control foundation on
// top of CastUI's generic remote contracts.
//
// Evidence and boundaries:
//   - SSAP is the semi-official, community-documented Second Screen
//     WebSocket surface (ws://host:3000, wss://host:3001). This package uses
//     an injectable Transport/Dialer boundary; the default dialer is the
//     standard-library RFC 6455 client in internal/websocket.
//   - Registration/pairing is a separate explicit step (Pair) that shows the
//     TV approval prompt, obtains the client-key and stores it in a
//     remote.CredentialProvider. Connect only authenticates with material
//     already stored: it never prompts, never invents a key, and returns
//     ErrAuthRequired when material is absent. No credential is kept in the
//     session object or written to state.json/logs.
//   - Credential persistence is only as secure as the injected provider.
//     CastUI ships an ephemeral Memory provider; no plaintext file store is
//     silently substituted (see internal/remote/credential and docs/BLOCKERS.md).
//   - Commands are limited to the SSAP URIs supported by the project research
//     evidence: volume up/down/mute, power off, app launch, and app listing.
//     Pointer-socket navigation/text/digit keys are isolated in pointer.go
//     and NOT advertised: their separate networkinput permission/socket and
//     version-varying sendRemoteKey URIs are not implemented here.
//   - No hardware validation has been performed. Advertised capabilities are
//     source behavior only and the support matrix keeps LG marked unverified.
package lgadapter

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/websocket"
)

const protocol = "lg-ssap"

// ProtocolName is the endpoint-protocol key used to register this adapter.
const ProtocolName = protocol

// Default ports for the SSAP WebSocket surface.
const (
	DefaultWSPort  = 3000
	DefaultWSSPort = 3001
)

// commandURI maps universal commands to SSAP request URIs. Only URIs with
// project research evidence are mapped; commands without an entry (including
// all pointer/navigation/text/digit controls) return ErrUnsupported.
var commandURI = map[remote.Command]string{
	remote.CmdVolUp:     "ssap://audio/volumeUp",
	remote.CmdVolDown:   "ssap://audio/volumeDown",
	remote.CmdMute:      "ssap://audio/setMute", // payload {"mute": true}
	remote.CmdUnmute:    "ssap://audio/setMute", // payload {"mute": false}
	remote.CmdPowerOff:  "ssap://system/turnOff",
	remote.CmdLaunchApp: "ssap://system/launcher/launch",
}

var extraCommands = []remote.Command{remote.CmdLaunchApp}

var commandOrder = []remote.Command{
	remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute, remote.CmdUnmute,
	remote.CmdPowerOff, remote.CmdLaunchApp,
}

// SupportedCommands returns exactly the commands Send honours, so Caps can
// never advertise a command Send rejects.
func SupportedCommands() []remote.Command {
	out := make([]remote.Command, 0, len(commandOrder))
	for _, cmd := range commandOrder {
		if _, ok := commandURI[cmd]; ok {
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

// Transport is one SSAP WebSocket connection. Close must unblock any blocked
// ReadMessage so session shutdown can join its read loop deterministically.
type Transport interface {
	ReadMessage(ctx context.Context) ([]byte, error)
	WriteMessage(ctx context.Context, data []byte) error
	Close() error
}

// Target describes the endpoint to dial.
type Target struct {
	Host   string
	Port   int
	Secure bool
}

// Dialer opens one SSAP transport. DefaultDialer uses internal/websocket.
type Dialer interface {
	Dial(ctx context.Context, target Target) (Transport, error)
}

// DefaultDialer dials ws://host:3000 or wss://host:3001 (or the explicit
// port). TLSConfig, when nil, verifies the certificate with the system roots;
// opting out requires the caller to pass an explicit config.
type DefaultDialer struct {
	TLSConfig *tls.Config
	Path      string
}

func (d DefaultDialer) Dial(ctx context.Context, target Target) (Transport, error) {
	host := strings.TrimSpace(target.Host)
	if host == "" {
		return nil, fmt.Errorf("lg-ssap: host vacío")
	}
	port := target.Port
	if port == 0 {
		if target.Secure {
			port = DefaultWSSPort
		} else {
			port = DefaultWSPort
		}
	}
	scheme := "ws"
	if target.Secure || port == DefaultWSSPort {
		scheme = "wss"
	}
	path := d.Path
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	rawURL := scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + path
	return websocket.Dial(ctx, rawURL, websocket.DialOptions{TLSConfig: d.TLSConfig})
}

// Event is an unsolicited SSAP message not correlated with a pending request.
type Event struct {
	Type    string
	ID      string
	URI     string
	Payload json.RawMessage
}

// EventHandler receives unsolicited events from the session read loop. It
// runs on the read goroutine and must not block; the adapter keeps request
// correlation independent of event handling.
type EventHandler func(Event)

// Options configures Connector. Zero values use the production defaults.
type Options struct {
	// Dialer defaults to DefaultDialer; inject for tests/transports.
	Dialer Dialer
	// TLSConfig is used by the default Dialer only when Dialer is nil.
	TLSConfig *tls.Config
	// Credentials is required for both Pair and Connect: pairing writes the
	// client-key, Connect reads it. Nil means no secure store is wired;
	// both operations fail explicitly with ErrAuthRequired rather than
	// storing or inventing material.
	Credentials remote.CredentialProvider
	// Secure forces wss even on a non-3001 port.
	Secure bool
	// EventHandler receives unsolicited events (optional).
	EventHandler EventHandler
	// ConnectTimeout bounds registration during Connect (default 10s).
	ConnectTimeout time.Duration
	// PairTimeout bounds waiting for on-screen approval during Pair (default 60s).
	PairTimeout time.Duration
	// RequestTimeout bounds one request/response round trip (default 5s).
	RequestTimeout time.Duration
	// Path is the WebSocket path used by the default dialer (default "/").
	Path string
}

const (
	defaultConnectTimeout = 10 * time.Second
	defaultPairTimeout    = 60 * time.Second
	defaultRequestTimeout = 5 * time.Second
)

// Connector implements remote.Connector and remote.Pairer for LG webOS.
type Connector struct {
	dialer         Dialer
	creds          remote.CredentialProvider
	secure         bool
	eventHandler   EventHandler
	connectTimeout time.Duration
	pairTimeout    time.Duration
	requestTimeout time.Duration
}

// NewConnector builds the LG webOS SSAP connector.
func NewConnector(opts Options) *Connector {
	dialer := opts.Dialer
	if dialer == nil {
		dialer = DefaultDialer{TLSConfig: opts.TLSConfig, Path: opts.Path}
	}
	return &Connector{
		dialer:         dialer,
		creds:          opts.Credentials,
		secure:         opts.Secure,
		eventHandler:   opts.EventHandler,
		connectTimeout: orDefault(opts.ConnectTimeout, defaultConnectTimeout),
		pairTimeout:    orDefault(opts.PairTimeout, defaultPairTimeout),
		requestTimeout: orDefault(opts.RequestTimeout, defaultRequestTimeout),
	}
}

func orDefault(v, def time.Duration) time.Duration {
	if v <= 0 {
		return def
	}
	return v
}

func authErr(detail string) error {
	err := remote.ErrAuthRequired
	if detail != "" {
		err = fmt.Errorf("%w: %s", remote.ErrAuthRequired, detail)
	}
	return &remote.KindError{Kind: "auth", Protocol: protocol, Err: err}
}

func invalidErr(detail string) error {
	return &remote.KindError{Kind: "invalid", Protocol: protocol,
		Err: fmt.Errorf("%w: %s", remote.ErrInvalid, detail)}
}

func unreachableErr(err error) error {
	if err == nil {
		err = remote.ErrUnreachable
	} else {
		err = fmt.Errorf("%w: %v", remote.ErrUnreachable, err)
	}
	return &remote.KindError{Kind: "unreachable", Protocol: protocol, Err: err}
}

// ssapMessage is the SSAP JSON envelope. Payload is kept raw so request,
// response and event payloads are preserved without inventing fields.
type ssapMessage struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	URI     string          `json:"uri,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   string          `json:"error,omitempty"`
}

type registerPayload struct {
	ForcePairing bool           `json:"forcePairing"`
	PairingType  string         `json:"pairingType"`
	Manifest     map[string]any `json:"manifest"`
	ClientKey    string         `json:"client-key,omitempty"`
}

type registeredPayload struct {
	ClientKey   string `json:"client-key"`
	PairingType string `json:"pairingType"`
}

const registerID = "register_0"

// errRegistrationRejected marks an explicit SSAP rejection of the stored
// client-key so Connect can invalidate stale material and ask for re-pairing.
var errRegistrationRejected = errors.New("registro SSAP rechazado")

func manifest() map[string]any {
	return map[string]any{
		"manifestVersion": 1,
		"appVersion":      "1.1",
		"vendorId":        "com.leonisauro.castui",
		"productId":       "castui",
		"localizedAppNames": map[string]string{
			"": "CastUI",
		},
		"permissions": []string{
			"CONTROL_POWER",
			"CONTROL_DISPLAY",
			"CONTROL_AUDIO",
			"CONTROL_INPUT_JOYSTICK",
			"CONTROL_INPUT_MEDIA_PLAYBACK",
			"CONTROL_INPUT_TV",
			"CONTROL_INPUT_TEXT",
			"CONTROL_MOUSE_AND_KEYBOARD",
			"READ_INSTALLED_APPS",
			"READ_INPUT_DEVICE_LIST",
		},
	}
}

func registerMessage(clientKey string) ([]byte, error) {
	payload, err := json.Marshal(registerPayload{
		ForcePairing: false,
		PairingType:  "PROMPT",
		Manifest:     manifest(),
		ClientKey:    clientKey,
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(ssapMessage{
		Type:    "register",
		ID:      registerID,
		Payload: payload,
	})
}

// awaitRegistration reads until the matching registered/response/error message
// arrives. Unrelated messages are ignored (pairing prompt is asynchronous on
// the TV; the approval itself is signaled by the eventual registered reply).
func awaitRegistration(ctx context.Context, tr Transport) (registeredPayload, error) {
	reg := registerID
	for {
		data, err := tr.ReadMessage(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return registeredPayload{}, err
			}
			return registeredPayload{}, err
		}
		var msg ssapMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			return registeredPayload{}, err
		}
		if msg.ID != reg {
			continue
		}
		switch strings.ToLower(msg.Type) {
		case "registered":
			var p registeredPayload
			if len(msg.Payload) > 0 {
				if err := json.Unmarshal(msg.Payload, &p); err != nil {
					return registeredPayload{}, err
				}
			}
			return p, nil
		case "response":
			var p registeredPayload
			if len(msg.Payload) > 0 {
				if err := json.Unmarshal(msg.Payload, &p); err != nil {
					return registeredPayload{}, err
				}
			}
			if p.ClientKey != "" {
				return p, nil
			}
			// Pairing prompt acknowledgement without a key: keep waiting for
			// the user to approve on the TV (bounded by ctx).
			continue
		case "error":
			// Do not echo remote text verbatim: it is untrusted and must
			// not be able to place material into CastUI errors/logs.
			return registeredPayload{}, errRegistrationRejected
		}
	}
}

// Pair performs the explicit registration/pairing step: it sends a register
// request without a stored client-key, waits for on-screen approval, extracts
// the client-key, and stores it in the configured CredentialProvider. It
// never opens a long-lived remote session. If no credential provider is
// wired it fails without connecting (never invents or discards a key).
func (c *Connector) Pair(ctx context.Context, deviceID string, host string, port int) error {
	if c.creds == nil {
		return authErr("no hay almacén de credenciales configurado; el emparejamiento no puede persistir client-key")
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.TrimSpace(deviceID) == "" {
		return invalidErr("deviceID y host son requeridos para emparejar")
	}
	target := c.target(host, port)
	pctx, cancel := context.WithTimeout(ctx, c.pairTimeout)
	defer cancel()
	tr, err := c.dialer.Dial(pctx, target)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return unreachableErr(err)
	}
	defer func() { _ = tr.Close() }()
	msg, err := registerMessage("")
	if err != nil {
		return invalidErr("no se pudo construir el mensaje de registro")
	}
	if err := tr.WriteMessage(pctx, msg); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return unreachableErr(err)
	}
	reg, err := awaitRegistration(pctx, tr)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return authErr("aprobación en pantalla no completada (tiempo agotado)")
		}
		if errors.Is(err, websocket.ErrClosed) {
			return authErr("la TV cerró el registro antes de aprobar")
		}
		if errors.Is(err, errRegistrationRejected) {
			return authErr("emparejamiento rechazado")
		}
		// Unknown protocol/parse failure is an authorization outcome, not a
		// store failure; keep the message free of any material.
		return authErr("emparejamiento rechazado")
	}
	if strings.TrimSpace(reg.ClientKey) == "" {
		return authErr("la TV no devolvió client-key")
	}
	if err := c.creds.Put(deviceID, protocol, reg.ClientKey); err != nil {
		return authErr("no se pudo guardar el client-key en el almacén configurado")
	}
	return nil
}

func (c *Connector) target(host string, port int) Target {
	if port == 0 {
		if c.secure {
			port = DefaultWSSPort
		} else {
			port = DefaultWSPort
		}
	}
	return Target{Host: host, Port: port, Secure: c.secure || port == DefaultWSSPort}
}

// Connect authenticates a new SSAP session with the client-key already
// stored for (deviceID, protocol). Missing/empty material or a rejected
// registration returns ErrAuthRequired; no prompt is triggered here.
func (c *Connector) Connect(ctx context.Context, deviceID string, host string, port int) (remote.Session, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, invalidErr("host vacío")
	}
	if c.creds == nil {
		return nil, authErr("no hay almacén de credenciales configurado")
	}
	key, present, err := c.creds.Get(deviceID, protocol)
	if err != nil {
		return nil, authErr("no se pudo leer el client-key del almacén configurado")
	}
	if !present || strings.TrimSpace(key) == "" {
		return nil, authErr("no hay client-key emparejado para este dispositivo")
	}
	target := c.target(host, port)
	cctx, cancel := context.WithTimeout(ctx, c.connectTimeout)
	defer cancel()
	tr, err := c.dialer.Dial(cctx, target)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, unreachableErr(err)
	}
	msg, err := registerMessage(key)
	if err != nil {
		_ = tr.Close()
		return nil, invalidErr("no se pudo construir el mensaje de registro")
	}
	if err := tr.WriteMessage(cctx, msg); err != nil {
		_ = tr.Close()
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, unreachableErr(err)
	}
	reg, err := awaitRegistration(cctx, tr)
	if err != nil {
		_ = tr.Close()
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		if errors.Is(err, errRegistrationRejected) {
			// Explicit rejection: stored material is stale/revoked. Delete
			// it (best effort) so the next open surfaces ErrAuthRequired
			// without retrying a known-bad key, and the user re-pairs.
			_ = c.creds.Delete(deviceID, protocol)
			return nil, authErr("client-key rechazado; vuelva a emparejar")
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, websocket.ErrClosed) {
			return nil, authErr("autenticación SSAP rechazada o sin respuesta")
		}
		var kerr *remote.KindError
		if errors.As(err, &kerr) {
			return nil, err
		}
		return nil, authErr("registro SSAP rechazado")
	}
	if k := strings.TrimSpace(reg.ClientKey); k != "" && k != key {
		// The TV answered with a different key than the stored one: the
		// stored material was not accepted. Connect never writes/rotates
		// credentials (that is Pair's job), so invalidate and require an
		// explicit re-pair instead of silently adopting a new key.
		_ = tr.Close()
		_ = c.creds.Delete(deviceID, protocol)
		return nil, authErr("client-key caducado o distinto; vuelva a emparejar")
	}
	s := &session{
		deviceID:     deviceID,
		tr:           tr,
		state:        remote.StateConnected,
		pending:      map[string]chan pendingResult{},
		done:         make(chan struct{}),
		eventHandler: c.eventHandler,
		timeout:      c.requestTimeout,
	}
	s.loopCtx, s.loopCancel = context.WithCancel(context.Background())
	go s.readLoop()
	return s, nil
}

type pendingResult struct {
	msg ssapMessage
	err error
}

type session struct {
	deviceID     string
	tr           Transport
	eventHandler EventHandler
	timeout      time.Duration

	mu        sync.Mutex
	state     remote.SessionState
	pendingMu sync.Mutex
	pending   map[string]chan pendingResult
	nextID    atomic.Uint64
	writeMu   sync.Mutex

	loopCtx    context.Context
	loopCancel context.CancelFunc
	done       chan struct{}
	closeOnce  sync.Once
}

func (s *session) DeviceID() string { return s.deviceID }
func (s *session) Protocol() string { return protocol }
func (s *session) State() remote.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Caps advertises exactly the SSAP commands in commandURI, plus AppLaunch for
// CmdLaunchApp. Pointer/navigation capabilities are intentionally absent.
func (s *session) Caps() remote.Caps {
	return remote.Caps{
		Volume:    true,
		Power:     true, // PowerOff in Commands (PowerOn needs WoL and is not claimed)
		AppLaunch: true,
		Commands:  SupportedCommands(),
	}
}

func isAppID(arg string) bool {
	if arg == "" || len(arg) > 128 || strings.TrimSpace(arg) != arg {
		return false
	}
	for _, r := range arg {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (s *session) Send(ctx context.Context, cmd remote.Command, arg string) error {
	uri, ok := commandURI[cmd]
	if !ok {
		return remote.Unsupported(protocol, cmd)
	}
	var payload map[string]any
	switch cmd {
	case remote.CmdLaunchApp:
		if !isAppID(arg) {
			return invalidErr(fmt.Sprintf("launch_app argument is not a valid app id: %q", arg))
		}
		payload = map[string]any{"id": arg}
	case remote.CmdMute, remote.CmdUnmute:
		payload = map[string]any{"mute": cmd == remote.CmdMute}
	}
	if !s.State().Usable() {
		return &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: remote.ErrNotConnected}
	}
	_, err := s.request(ctx, uri, payload)
	return err
}

// request sends one SSAP request and waits for the response with the same id.
// Cancellation removes the pending entry and returns ctx.Err(); it never
// leaves an orphaned correlation slot.
func (s *session) request(ctx context.Context, uri string, payload map[string]any) (ssapMessage, error) {
	if err := ctx.Err(); err != nil {
		return ssapMessage{}, err
	}
	rctx := ctx
	var cancel context.CancelFunc
	if s.timeout > 0 {
		if _, has := ctx.Deadline(); !has {
			rctx, cancel = context.WithTimeout(ctx, s.timeout)
			defer cancel()
		}
	}
	id := "req_" + strconv.FormatUint(s.nextID.Add(1), 10)
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return ssapMessage{}, invalidErr("no se pudo serializar el payload SSAP")
	}
	if payload == nil {
		rawPayload = []byte("{}")
	}
	data, err := json.Marshal(ssapMessage{
		Type:    "request",
		ID:      id,
		URI:     uri,
		Payload: rawPayload,
	})
	if err != nil {
		return ssapMessage{}, invalidErr("no se pudo serializar la petición SSAP")
	}
	ch := make(chan pendingResult, 1)
	s.pendingMu.Lock()
	if !s.State().Usable() {
		s.pendingMu.Unlock()
		return ssapMessage{}, &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: remote.ErrNotConnected}
	}
	s.pending[id] = ch
	s.pendingMu.Unlock()

	s.writeMu.Lock()
	err = s.tr.WriteMessage(rctx, data)
	s.writeMu.Unlock()
	if err != nil {
		s.removePending(id)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return ssapMessage{}, err
		}
		return ssapMessage{}, unreachableErr(err)
	}
	select {
	case res := <-ch:
		if res.err != nil {
			return ssapMessage{}, res.err
		}
		if strings.EqualFold(res.msg.Type, "error") {
			// The SSAP error text is untrusted remote input; never echo it
			// into errors/logs/UI. The request failed either way.
			return ssapMessage{}, &remote.KindError{Kind: "unreachable", Protocol: protocol,
				Err: fmt.Errorf("%w: la TV rechazó la petición SSAP", remote.ErrUnreachable)}
		}
		return res.msg, nil
	case <-rctx.Done():
		s.removePending(id)
		return ssapMessage{}, rctx.Err()
	}
}

func (s *session) removePending(id string) {
	s.pendingMu.Lock()
	delete(s.pending, id)
	s.pendingMu.Unlock()
}

func (s *session) readLoop() {
	defer close(s.done)
	for {
		data, err := s.tr.ReadMessage(s.loopCtx)
		if err != nil {
			s.failPending(err)
			s.mu.Lock()
			if s.state != remote.StateDisconnected {
				s.state = remote.StateError
			}
			s.mu.Unlock()
			return
		}
		var msg ssapMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue // malformed frame ignored; correlation remains healthy
		}
		if msg.ID != "" {
			s.pendingMu.Lock()
			ch, ok := s.pending[msg.ID]
			if ok {
				delete(s.pending, msg.ID)
			}
			s.pendingMu.Unlock()
			if ok {
				ch <- pendingResult{msg: msg}
				continue
			}
		}
		// Unsolicited message (event or late/subscription response): never
		// blocks dispatch. Responses to already-completed/cancelled request
		// IDs are dropped deliberately instead of being mistaken for events.
		if s.eventHandler != nil && !isResponseType(msg) {
			ev := Event{Type: msg.Type, ID: msg.ID, URI: msg.URI, Payload: msg.Payload}
			safeEvent(s.eventHandler, ev)
		}
	}
}

// safeEvent isolates the read loop from a panicking event handler: a bad
// consumer callback must not kill the session's response correlation. The
// handler contract still says it must not block; this only guards panics.
func safeEvent(h EventHandler, ev Event) {
	defer func() { _ = recover() }()
	h(ev)
}

func isResponseType(msg ssapMessage) bool {
	switch strings.ToLower(msg.Type) {
	case "response", "error", "registered":
		return true
	}
	return false
}

func (s *session) failPending(cause error) {
	if errors.Is(cause, websocket.ErrClosed) || errors.Is(cause, context.Canceled) {
		cause = &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: remote.ErrNotConnected}
	} else {
		cause = unreachableErr(cause)
	}
	s.pendingMu.Lock()
	m := s.pending
	s.pending = map[string]chan pendingResult{}
	s.pendingMu.Unlock()
	for _, ch := range m {
		select {
		case ch <- pendingResult{err: cause}:
		default:
		}
	}
}

// Apps implements remote.AppLister via the community-documented listApps
// request. Parsing is tolerant of extra fields; an app without an id is
// skipped, and title falls back to id for display only.
func (s *session) Apps(ctx context.Context) ([]remote.App, error) {
	if !s.State().Usable() {
		return nil, &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: remote.ErrNotConnected}
	}
	res, err := s.request(ctx, "ssap://com.webos.applicationManager/listApps", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Apps []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"apps"`
	}
	if len(res.Payload) > 0 {
		if err := json.Unmarshal(res.Payload, &payload); err != nil {
			return nil, unreachableErr(err)
		}
	}
	out := make([]remote.App, 0, len(payload.Apps))
	for _, a := range payload.Apps {
		if strings.TrimSpace(a.ID) == "" {
			continue
		}
		name := a.Title
		if name == "" {
			name = a.ID
		}
		out = append(out, remote.App{ID: a.ID, Name: name})
	}
	return out, nil
}

// Close releases only this remote session (cancels the read loop, closes the
// transport and waits for the read goroutine to exit). Idempotent.
func (s *session) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.state = remote.StateDisconnected
		s.mu.Unlock()
		if s.loopCancel != nil {
			s.loopCancel()
		}
		err = s.tr.Close()
		s.failPending(websocket.ErrClosed)
		<-s.done
	})
	return err
}

var (
	_ remote.Session   = (*session)(nil)
	_ remote.Connector = (*Connector)(nil)
	_ remote.Pairer    = (*Connector)(nil)
	_ remote.AppLister = (*session)(nil)
)
