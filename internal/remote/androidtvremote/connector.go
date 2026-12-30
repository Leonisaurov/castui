package androidtvremote

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/remote/credential"
)

// ProtocolName is the endpoint-protocol key for Android TV Remote
// Protocol v2 (conventional, non-ADB remote control).
const ProtocolName = "androidtv-remote-v2"

const (
	// DefaultRemotePort is the TLS remote-control service port.
	DefaultRemotePort = 6466
	// DefaultPairPort is the TLS pairing service port.
	DefaultPairPort = 6467

	pairServiceName = "atvremote"
)

const (
	pairFieldCode = "code"
)

// Options configures the Remote Protocol v2 connector.
type Options struct {
	// Credentials stores the client certificate material that identifies
	// this installation to the TV. Required for Connect and pairing; a nil
	// provider is an explicit error, never an ephemeral fallback.
	Credentials remote.CredentialProvider
	// ClientIdentities optionally supplies staged crypto.Signer identities.
	// When set, it takes precedence over Credentials for this protocol.
	ClientIdentities credential.ClientIdentityProvider
	// PairingAuthorizer must approve the explicit user pairing action before a
	// ClientIdentities provider creates a pending signer.
	PairingAuthorizer credential.PairingAuthorizer
	ClientName        string
	RemotePort        int
	PairPort          int
	Timeout           time.Duration
}

// Connector implements remote.Connector, remote.VerifyEndpoint,
// remote.InputPairer and remote.PairSessionStarter over Remote Protocol v2.
type Connector struct {
	creds             remote.CredentialProvider
	identities        credential.ClientIdentityProvider
	pairingAuthorizer credential.PairingAuthorizer
	clientName        string
	remotePort        int
	pairPort          int
	timeout           time.Duration
}

// NewConnector builds the Android TV Remote Protocol v2 connector.
func NewConnector(opts Options) *Connector {
	clientName := strings.TrimSpace(opts.ClientName)
	if clientName == "" {
		clientName = "castui"
	}
	remotePort := opts.RemotePort
	if remotePort == 0 {
		remotePort = DefaultRemotePort
	}
	pairPort := opts.PairPort
	if pairPort == 0 {
		pairPort = DefaultPairPort
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Connector{
		creds:             opts.Credentials,
		identities:        opts.ClientIdentities,
		pairingAuthorizer: opts.PairingAuthorizer,
		clientName:        clientName,
		remotePort:        remotePort,
		pairPort:          pairPort,
		timeout:           timeout,
	}
}

func kindError(kind, msg string, cause error) error {
	var sentinel error
	switch kind {
	case "auth":
		sentinel = remote.ErrAuthRequired
	case "not_connected":
		sentinel = remote.ErrNotConnected
	case "invalid":
		sentinel = remote.ErrInvalid
	case "unsupported":
		sentinel = remote.ErrUnsupported
	default:
		sentinel = remote.ErrUnreachable
	}
	if cause != nil {
		return &remote.KindError{Kind: kind, Protocol: ProtocolName, Err: fmt.Errorf("%w: %v", sentinel, cause)}
	}
	return &remote.KindError{Kind: kind, Protocol: ProtocolName, Err: sentinel}
}

func authRequired(cause error) error { return kindError("auth", "", cause) }

func (c *Connector) normalizeHostPort(host string, port, def int) (string, int, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", 0, kindError("invalid", "host vacío", nil)
	}
	if port < 0 || port > 65535 {
		return "", 0, kindError("invalid", "puerto inválido", nil)
	}
	if port == 0 {
		port = def
	}
	return host, port, nil
}

func (c *Connector) credentialMaterial(deviceID string) (*clientCertificate, bool, error) {
	if c.creds == nil {
		return nil, false, kindError("auth", "almacén de credenciales no configurado", nil)
	}
	if strings.TrimSpace(deviceID) == "" {
		return nil, false, kindError("invalid", "device ID vacío", nil)
	}
	material, present, err := c.creds.Get(deviceID, ProtocolName)
	if err != nil {
		return nil, false, kindError("auth", "lectura de credenciales falló", nil)
	}
	if !present {
		return nil, false, nil
	}
	cc, err := parseClientCertificate(material)
	if err != nil {
		// Corrupt material is invalidated so the next step is a new pair.
		_ = c.creds.Delete(deviceID, ProtocolName)
		return nil, true, authRequired(err)
	}
	return cc, true, nil
}

func (c *Connector) pairingCertificate(deviceID string) (*clientCertificate, bool, error) {
	cc, present, err := c.credentialMaterial(deviceID)
	if err != nil {
		return nil, false, err
	}
	if present {
		return cc, false, nil
	}
	if c.creds == nil {
		return nil, false, kindError("auth", "almacén de credenciales no configurado", nil)
	}
	cc, err = generateClientCertificate(c.clientName)
	if err != nil {
		return nil, false, kindError("invalid", err.Error(), nil)
	}
	return cc, true, nil
}

func tlsClientConfig(cc *clientCertificate) *tls.Config {
	cfg := &tls.Config{
		InsecureSkipVerify: true, // TV presents a self-signed certificate; identity is checked via pairing hash
		MinVersion:         tls.VersionTLS12,
	}
	if cc != nil {
		cfg.Certificates = []tls.Certificate{cc.tls}
	}
	return cfg
}

func dialTLS(ctx context.Context, host string, port int, cc *clientCertificate, timeout time.Duration) (*tls.Conn, error) {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	dialer := &net.Dialer{Timeout: timeout}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, kindError("unreachable", err.Error(), nil)
	}
	tconn := tls.Client(raw, tlsClientConfig(cc))
	hctx := ctx
	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok {
		hctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if err := tconn.HandshakeContext(hctx); err != nil {
		_ = raw.Close()
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, authRequired(errors.New("handshake TLS rechazado"))
	}
	return tconn, nil
}

// VerifyEndpoint connects to the TV's pairing port with an ephemeral client
// certificate (no credential is stored) and reads its server certificate to
// extract the persistent MAC identity. It opens no remote session and sends
// no pairing messages.
func (c *Connector) VerifyEndpoint(ctx context.Context, host string, port int) (string, error) {
	host, _, err := c.normalizeHostPort(host, port, c.remotePort)
	if err != nil {
		return "", err
	}
	ephemeral, err := generateClientCertificate(c.clientName)
	if err != nil {
		return "", kindError("unreachable", "certificado efímero", nil)
	}
	tconn, err := dialTLS(ctx, host, c.pairPort, ephemeral, c.timeout)
	if err != nil {
		return "", err
	}
	_, _, name, mac, serr := serverCertificateNumbers(tconn.ConnectionState())
	_ = tconn.Close()
	if serr != nil {
		return "", kindError("unreachable", serr.Error(), nil)
	}
	_ = name
	if mac == "" {
		return "", nil
	}
	return mac, nil
}

// PairFields declares the interactive pairing input.
func (c *Connector) PairFields() []remote.PairField {
	return []remote.PairField{{
		ID:       pairFieldCode,
		Label:    "Código de emparejamiento de la TV (6 hex)",
		Secret:   true,
		Required: true,
	}}
}

// PairWithInput runs the complete pairing flow (start request, then submit
// code). Interactive UIs should prefer PairSessionStarter so the TV displays
// the code before the user is asked for it.
func (c *Connector) PairWithInput(ctx context.Context, req remote.PairRequest) error {
	ps, _, err := c.StartPair(ctx, req)
	if err != nil {
		return err
	}
	return ps.Finish(ctx, req.Input)
}

// StartPair opens the TLS pairing connection and completes the
// initialization/configuration phases, causing the TV to display its
// six-character hexadecimal pairing code.
func (c *Connector) StartPair(ctx context.Context, req remote.PairRequest) (remote.PairSession, []remote.PairField, error) {
	host, _, err := c.normalizeHostPort(req.Host, req.Port, c.remotePort)
	if err != nil {
		return nil, nil, err
	}
	var cc *clientCertificate
	var pending credential.PendingClientIdentity
	var persistCredential bool
	if c.identities != nil {
		pending, err = credential.BeginClientPairing(ctx, c.identities, c.pairingAuthorizer, req.DeviceID, ProtocolName)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, nil, err
			}
			if errors.Is(err, credential.ErrInvalidKey) {
				return nil, nil, kindError("invalid", "device ID inválido", nil)
			}
			return nil, nil, authRequired(errors.New("identidad segura no disponible"))
		}
		tlsCert, certErr := pending.Identity().TLSCertificate()
		if certErr != nil {
			if pending.Abort(context.WithoutCancel(ctx)) != nil {
				return nil, nil, authRequired(errors.New("no se pudo borrar la identidad pendiente"))
			}
			return nil, nil, authRequired(errors.New("identidad segura inválida"))
		}
		cc = &clientCertificate{tls: tlsCert}
	} else {
		cc, persistCredential, err = c.pairingCertificate(req.DeviceID)
		if err != nil {
			return nil, nil, err
		}
	}
	tconn, err := dialTLS(ctx, host, c.pairPort, cc, c.timeout)
	if err != nil {
		if pending != nil {
			if pending.Abort(context.WithoutCancel(ctx)) != nil {
				return nil, nil, authRequired(errors.New("no se pudo borrar la identidad pendiente"))
			}
		}
		return nil, nil, err
	}
	ps := &pairSession{
		conn:              c,
		tlsConn:           tconn,
		br:                bufio.NewReader(tconn),
		cert:              cc,
		deviceID:          req.DeviceID,
		pendingIdentity:   pending,
		persistCredential: persistCredential,
	}
	if err := ps.handshake(ctx); err != nil {
		if closeErr := ps.Close(); closeErr != nil {
			return nil, nil, errors.Join(err, closeErr)
		}
		return nil, nil, err
	}
	fields := c.PairFields()
	out := make([]remote.PairField, len(fields))
	copy(out, fields)
	return ps, out, nil
}

type pairSession struct {
	conn              *Connector
	tlsConn           *tls.Conn
	br                *bufio.Reader
	cert              *clientCertificate
	deviceID          string
	lifecycleMu       sync.Mutex
	closeMu           sync.Mutex
	pendingIdentity   credential.PendingClientIdentity
	persistCredential bool
	identityCommitted bool
	closeDone         bool
	closeConnOnce     sync.Once
	closeConnErr      error
	closed            bool
}

func (p *pairSession) readPolo(ctx context.Context) (poloMessage, error) {
	if err := ctx.Err(); err != nil {
		return poloMessage{}, err
	}
	if err := p.setReadDeadline(ctx); err != nil {
		return poloMessage{}, err
	}
	frame, err := readFrame(p.br, p.br)
	if err != nil {
		if ctx.Err() != nil {
			return poloMessage{}, ctx.Err()
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return poloMessage{}, err
		}
		return poloMessage{}, kindError("unreachable", "conexión de emparejamiento cerrada", nil)
	}
	if err := ctx.Err(); err != nil {
		return poloMessage{}, err
	}
	m, err := decodePolo(frame)
	if err != nil {
		return poloMessage{}, kindError("unreachable", "mensaje de emparejamiento inválido", nil)
	}
	if m.status != 0 && m.status != poloStatusOK {
		if m.status == 402 {
			return poloMessage{}, authRequired(errors.New("código de emparejamiento rechazado"))
		}
		return poloMessage{}, authRequired(errors.New("estado de emparejamiento rechazado"))
	}
	return m, nil
}

func (p *pairSession) setReadDeadline(ctx context.Context) error {
	deadline := time.Now().Add(p.conn.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	return p.tlsConn.SetDeadline(deadline)
}

func (p *pairSession) sendPolo(ctx context.Context, m poloMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline := time.Now().Add(p.conn.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := p.tlsConn.SetWriteDeadline(deadline); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return kindError("unreachable", "escritura TLS falló", nil)
	}
	if err := writeFrame(p.tlsConn, m.encode()); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return kindError("unreachable", "envío de emparejamiento falló", nil)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

func (p *pairSession) closeTLSConn() error {
	p.closeConnOnce.Do(func() {
		if p.tlsConn != nil {
			p.closeConnErr = p.tlsConn.Close()
		}
	})
	return p.closeConnErr
}

func (p *pairSession) interruptOnContext(ctx context.Context) func() bool {
	return context.AfterFunc(ctx, func() { _ = p.closeTLSConn() })
}

func (p *pairSession) handshake(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	stopInterrupt := p.interruptOnContext(ctx)
	defer stopInterrupt()
	if err := p.sendPolo(ctx, poloMessage{
		hasPairingRequest: true,
		pairingRequest:    poloPairingRequest{serviceName: pairServiceName, clientName: p.conn.clientName},
	}); err != nil {
		return err
	}
	// Wait for PairingRequestAck.
	ack, err := p.readPolo(ctx)
	if err != nil {
		return err
	}
	if !ack.hasPairingRequestAk {
		return kindError("unreachable", "respuesta de emparejamiento inesperada", nil)
	}
	// Send our Options: input role, hexadecimal 6-symbol encoding.
	if err := p.sendPolo(ctx, poloMessage{
		hasOptions: true,
		options: poloOptions{
			inputEncodings: []poloOptionsEncoding{{typ: 3, symbolLength: 6}},
			preferredRole:  1,
			hasRole:        true,
		},
	}); err != nil {
		return err
	}
	opts, err := p.readPolo(ctx)
	if err != nil {
		return err
	}
	if !opts.hasOptions {
		return kindError("unreachable", "respuesta de configuración inesperada", nil)
	}
	// Confirm Configuration: encoding hexadecimal 6, client input role.
	if err := p.sendPolo(ctx, poloMessage{
		hasConfiguration: true,
		configuration: poloConfiguration{
			encoding:   poloOptionsEncoding{typ: 3, symbolLength: 6},
			clientRole: 1,
		},
	}); err != nil {
		return err
	}
	conf, err := p.readPolo(ctx)
	if err != nil {
		return err
	}
	if !conf.hasConfigurationA {
		return kindError("unreachable", "confirmación de configuración inesperada", nil)
	}
	return nil
}

// Finish validates the pairing code, submits the SHA-256 pairing secret and
// waits for SecretAck. The connection is always closed afterwards.
func (p *pairSession) Finish(ctx context.Context, input map[string]string) (result error) {
	defer func() {
		if closeErr := p.Close(); closeErr != nil {
			if result == nil {
				result = closeErr
			} else {
				result = errors.Join(result, closeErr)
			}
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	p.lifecycleMu.Lock()
	closed := p.closed
	p.lifecycleMu.Unlock()
	if closed {
		return kindError("not_connected", "sesión de emparejamiento cerrada", nil)
	}
	stopInterrupt := p.interruptOnContext(ctx)
	defer stopInterrupt()
	for key := range input {
		if key != pairFieldCode {
			return kindError("invalid", fmt.Sprintf("campo de emparejamiento desconocido %q", key), nil)
		}
	}
	code := strings.ToUpper(strings.TrimSpace(input[pairFieldCode]))
	if !validPairingCode(code) {
		return kindError("invalid", "el código de emparejamiento debe tener 6 caracteres hexadecimales", nil)
	}
	codeBytes, err := hexBytes(code)
	if err != nil || len(codeBytes) != 3 {
		return kindError("invalid", "código de emparejamiento inválido", nil)
	}
	clientMod, clientExp, err := p.cert.peerKeyNumbers()
	if err != nil {
		return kindError("auth", "certificado cliente inválido", nil)
	}
	serverMod, serverExp, _, _, err := serverCertificateNumbers(p.tlsConn.ConnectionState())
	if err != nil {
		return kindError("auth", "certificado del dispositivo inválido", nil)
	}
	hash := pairingSecret(clientMod, clientExp, serverMod, serverExp, codeBytes[1:])
	if hash[0] != codeBytes[0] {
		return authRequired(errors.New("el código no corresponde a este emparejamiento"))
	}
	if err := p.sendPolo(ctx, poloMessage{hasSecret: true, secret: hash[:]}); err != nil {
		return err
	}
	ack, err := p.readPolo(ctx)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !ack.hasSecretAck || subtle.ConstantTimeCompare(ack.secretAck, hash[:]) != 1 {
		return kindError("auth", "emparejamiento no confirmado", nil)
	}
	p.lifecycleMu.Lock()
	defer p.lifecycleMu.Unlock()
	if p.closed {
		return kindError("not_connected", "sesión de emparejamiento cerrada", nil)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.pendingIdentity != nil {
		if err := p.pendingIdentity.Commit(ctx); err != nil {
			return authRequired(errors.New("no se pudo confirmar la identidad segura"))
		}
		p.identityCommitted = true
		p.pendingIdentity = nil
	} else if p.persistCredential {
		if p.conn.creds == nil || p.conn.creds.Put(p.deviceID, ProtocolName, p.cert.material()) != nil {
			return authRequired(errors.New("no se pudieron guardar las credenciales"))
		}
		p.persistCredential = false
	}
	return nil
}

func (p *pairSession) Close() error {
	p.closeMu.Lock()
	defer p.closeMu.Unlock()
	closeErr := p.closeTLSConn()
	p.lifecycleMu.Lock()
	if p.closeDone {
		p.lifecycleMu.Unlock()
		return closeErr
	}
	p.closed = true
	pending := p.pendingIdentity
	committed := p.identityCommitted
	p.lifecycleMu.Unlock()
	if pending != nil && !committed {
		if err := p.pendingIdentity.Abort(context.Background()); err != nil {
			return authRequired(errors.New("no se pudo borrar la identidad pendiente"))
		}
	}
	p.lifecycleMu.Lock()
	p.pendingIdentity = nil
	p.closeDone = true
	p.lifecycleMu.Unlock()
	return closeErr
}

// validPairingCode accepts exactly six hexadecimal characters, which is the
// code format the Remote Protocol v2 pairing service displays.
func validPairingCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'F') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func hexBytes(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, errors.New("odd hex length")
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(out); i++ {
		hi, err := hexVal(s[2*i])
		if err != nil {
			return nil, err
		}
		lo, err := hexVal(s[2*i+1])
		if err != nil {
			return nil, err
		}
		out[i] = hi<<4 | lo
	}
	return out, nil
}

func hexVal(c byte) (byte, error) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', nil
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, nil
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, nil
	}
	return 0, errors.New("invalid hex digit")
}

// pairingSecret computes SHA-256 over big-endian client/server RSA public
// numbers followed by the last two bytes of the pairing code.
func pairingSecret(clientMod, clientExp, serverMod, serverExp *big.Int, codeSalt []byte) [32]byte {
	h := sha256.New()
	h.Write(clientMod.Bytes())
	h.Write(clientExp.Bytes())
	h.Write(serverMod.Bytes())
	h.Write(serverExp.Bytes())
	h.Write(codeSalt)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// Connect opens the authenticated remote-control TLS session on the remote
// port, performs the RemoteConfigure/RemoteSetActive handshake and waits for
// RemoteStart before returning a usable session.
func (c *Connector) Connect(ctx context.Context, deviceID string, host string, port int) (remote.Session, error) {
	host, port, err := c.normalizeHostPort(host, port, c.remotePort)
	if err != nil {
		return nil, err
	}
	var cc *clientCertificate
	var present bool
	if c.identities != nil {
		identity, hasIdentity, identityErr := credential.LoadClientIdentity(ctx, c.identities, deviceID, ProtocolName)
		if identityErr != nil {
			if errors.Is(identityErr, credential.ErrInvalidKey) {
				return nil, kindError("invalid", "device ID inválido", nil)
			}
			return nil, authRequired(errors.New("identidad segura no disponible"))
		}
		present = hasIdentity
		if present {
			tlsCert, certErr := identity.TLSCertificate()
			if certErr != nil {
				return nil, authRequired(errors.New("identidad segura inválida"))
			}
			cc = &clientCertificate{tls: tlsCert}
		}
	} else {
		var err error
		cc, present, err = c.credentialMaterial(deviceID)
		if err != nil {
			return nil, err
		}
	}
	if !present {
		return nil, authRequired(errors.New("emparejamiento requerido"))
	}
	tconn, err := dialTLS(ctx, host, port, cc, c.timeout)
	if err != nil {
		if errors.Is(err, remote.ErrAuthRequired) {
			return nil, err
		}
		return nil, err
	}
	s := newSession(deviceID, tconn)
	go s.readLoop()
	select {
	case rerr := <-s.ready:
		if rerr != nil {
			_ = tconn.Close()
			return nil, rerr
		}
		return s, nil
	case <-ctx.Done():
		_ = tconn.Close()
		return nil, ctx.Err()
	case <-time.After(c.timeout):
		_ = tconn.Close()
		return nil, kindError("unreachable", "el dispositivo no completó la configuración remota", nil)
	}
}

var (
	_ remote.Connector          = (*Connector)(nil)
	_ remote.EndpointVerifier   = (*Connector)(nil)
	_ remote.InputPairer        = (*Connector)(nil)
	_ remote.PairSessionStarter = (*Connector)(nil)
)
