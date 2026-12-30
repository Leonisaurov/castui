package androidtvremote

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"

	"github.com/leonisauro/castui/internal/remote"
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
	ClientName  string
	RemotePort  int
	PairPort    int
	Timeout     time.Duration
}

// Connector implements remote.Connector, remote.VerifyEndpoint,
// remote.InputPairer and remote.PairSessionStarter over Remote Protocol v2.
type Connector struct {
	creds      remote.CredentialProvider
	clientName string
	remotePort int
	pairPort   int
	timeout    time.Duration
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
	return &Connector{creds: opts.Credentials, clientName: clientName, remotePort: remotePort, pairPort: pairPort, timeout: timeout}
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

func (c *Connector) ensureCertificate(deviceID string) (*clientCertificate, error) {
	cc, present, err := c.credentialMaterial(deviceID)
	if err != nil {
		return nil, err
	}
	if present {
		return cc, nil
	}
	if c.creds == nil {
		return nil, kindError("auth", "almacén de credenciales no configurado", nil)
	}
	cc, err = generateClientCertificate(c.clientName)
	if err != nil {
		return nil, kindError("invalid", err.Error(), nil)
	}
	if err := c.creds.Put(deviceID, ProtocolName, cc.material()); err != nil {
		return nil, kindError("auth", "escritura de credenciales falló", nil)
	}
	return cc, nil
}

func tlsClientConfig(cc *clientCertificate) *tls.Config {
	cfg := &tls.Config{
		InsecureSkipVerify: true, // TV presents a self-signed certificate; identity is checked via pairing hash
		Certificates:       []tls.Certificate{cc.tls},
		MinVersion:         tls.VersionTLS12,
	}
	if cc == nil {
		cfg.Certificates = nil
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
	cc, err := c.ensureCertificate(req.DeviceID)
	if err != nil {
		return nil, nil, err
	}
	tconn, err := dialTLS(ctx, host, c.pairPort, cc, c.timeout)
	if err != nil {
		return nil, nil, err
	}
	ps := &pairSession{conn: c, tlsConn: tconn, br: bufio.NewReader(tconn), cert: cc, deviceID: req.DeviceID}
	if err := ps.handshake(ctx); err != nil {
		_ = tconn.Close()
		return nil, nil, err
	}
	fields := c.PairFields()
	out := make([]remote.PairField, len(fields))
	copy(out, fields)
	return ps, out, nil
}

type pairSession struct {
	conn     *Connector
	tlsConn  *tls.Conn
	br       *bufio.Reader
	cert     *clientCertificate
	deviceID string
	closed   bool
}

func (p *pairSession) readPolo(ctx context.Context) (poloMessage, error) {
	if err := p.setReadDeadline(ctx); err != nil {
		return poloMessage{}, err
	}
	frame, err := readFrame(p.br, p.br)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return poloMessage{}, err
		}
		return poloMessage{}, kindError("unreachable", "conexión de emparejamiento cerrada", nil)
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

func (p *pairSession) sendPolo(m poloMessage) error {
	if err := p.tlsConn.SetWriteDeadline(time.Now().Add(p.conn.timeout)); err != nil {
		return kindError("unreachable", "escritura TLS falló", nil)
	}
	if err := writeFrame(p.tlsConn, m.encode()); err != nil {
		return kindError("unreachable", "envío de emparejamiento falló", nil)
	}
	return nil
}

func (p *pairSession) handshake(ctx context.Context) error {
	if err := p.sendPolo(poloMessage{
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
	if err := p.sendPolo(poloMessage{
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
	if err := p.sendPolo(poloMessage{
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
func (p *pairSession) Finish(ctx context.Context, input map[string]string) error {
	defer p.Close()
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
	if err := p.sendPolo(poloMessage{hasSecret: true, secret: hash[:]}); err != nil {
		return err
	}
	ack, err := p.readPolo(ctx)
	if err != nil {
		return err
	}
	if !ack.hasSecretAck {
		return kindError("auth", "emparejamiento no confirmado", nil)
	}
	return nil
}

func (p *pairSession) Close() error {
	if p.closed {
		return nil
	}
	p.closed = true
	return p.tlsConn.Close()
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
	cc, present, err := c.credentialMaterial(deviceID)
	if err != nil {
		return nil, err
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
