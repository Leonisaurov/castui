package androidtvremote

import (
	"bufio"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/remote/credential"
)

const testTVSubject = "atvremote/Living/Living/LivingRoom/AA:BB:CC:DD:EE:FF"

func newServerCert(t *testing.T, subject string) (tls.Certificate, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1000),
		Subject:               pkix.Name{CommonName: subject},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pemCert(der)
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	pair, err := tls.X509KeyPair(certPEM, pemKey(keyDER))
	if err != nil {
		t.Fatal(err)
	}
	return pair, key
}

func pemCert(der []byte) []byte {
	return []byte("-----BEGIN CERTIFICATE-----\n" + base64Wrap(der) + "\n-----END CERTIFICATE-----\n")
}
func pemKey(der []byte) []byte {
	return []byte("-----BEGIN PRIVATE KEY-----\n" + base64Wrap(der) + "\n-----END PRIVATE KEY-----\n")
}

func base64Wrap(b []byte) string {
	const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out strings.Builder
	for i := 0; i < len(b); i += 3 {
		var n uint32
		rem := len(b) - i
		n = uint32(b[i]) << 16
		if rem > 1 {
			n |= uint32(b[i+1]) << 8
		}
		if rem > 2 {
			n |= uint32(b[i+2])
		}
		out.WriteByte(chars[(n>>18)&63])
		out.WriteByte(chars[(n>>12)&63])
		if rem > 1 {
			out.WriteByte(chars[(n>>6)&63])
		} else {
			out.WriteByte('=')
		}
		if rem > 2 {
			out.WriteByte(chars[n&63])
		} else {
			out.WriteByte('=')
		}
		if (i/3+1)%64 == 0 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func serverTLSConfig(cert tls.Certificate) *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAnyClientCert,
		MinVersion:   tls.VersionTLS12,
	}
}

func keyNumbers(pub *rsa.PublicKey) (*big.Int, *big.Int) {
	return pub.N, big.NewInt(int64(pub.E))
}

type pairServer struct {
	t                *testing.T
	ln               net.Listener
	cert             tls.Certificate
	key              *rsa.PrivateKey
	codeCh           chan string
	badSecretAck     bool
	holdSecretAck    bool
	secretReceived   chan struct{}
	releaseSecretAck chan struct{}
	wg               sync.WaitGroup
}

func startPairServer(t *testing.T) *pairServer {
	return startPairServerWithOptions(t, false, false)
}

func startPairServerWithOptions(t *testing.T, holdSecretAck, badSecretAck bool) *pairServer {
	t.Helper()
	cert, key := newServerCert(t, testTVSubject)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ps := &pairServer{
		t: t, ln: ln, cert: cert, key: key, codeCh: make(chan string, 8),
		badSecretAck: badSecretAck, holdSecretAck: holdSecretAck,
		secretReceived: make(chan struct{}), releaseSecretAck: make(chan struct{}),
	}
	ps.wg.Add(1)
	go func() {
		defer ps.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			ps.wg.Add(1)
			go func() {
				defer ps.wg.Done()
				ps.serve(c)
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); ps.wg.Wait() })
	return ps
}

func (ps *pairServer) serve(raw net.Conn) {
	defer raw.Close()
	conn := tls.Server(raw, serverTLSConfig(ps.cert))
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := conn.Handshake(); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	frame, err := readFrame(br, br)
	if err != nil {
		return // verification-only connection: client closed after handshake
	}
	first, err := decodePolo(frame)
	if err != nil || !first.hasPairingRequest || first.pairingRequest.serviceName != "atvremote" {
		return
	}
	if err := writeFrame(conn, (poloMessage{hasPairingRequestAk: true}).encode()); err != nil {
		return
	}
	frame, err = readFrame(br, br)
	if err != nil {
		return
	}
	opts, err := decodePolo(frame)
	if err != nil || !opts.hasOptions {
		return
	}
	if err := writeFrame(conn, (poloMessage{hasOptions: true, options: poloOptions{
		inputEncodings: []poloOptionsEncoding{{typ: 3, symbolLength: 6}},
		preferredRole:  2, hasRole: true,
	}}).encode()); err != nil {
		return
	}
	frame, err = readFrame(br, br)
	if err != nil {
		return
	}
	conf, err := decodePolo(frame)
	if err != nil || !conf.hasConfiguration || conf.configuration.clientRole != 1 ||
		conf.configuration.encoding.typ != 3 || conf.configuration.encoding.symbolLength != 6 {
		return
	}
	// Compute the TV pairing code from the same public key material.
	state := conn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return
	}
	clientPub, ok := state.PeerCertificates[0].PublicKey.(*rsa.PublicKey)
	if !ok {
		return
	}
	cMod, cExp := keyNumbers(clientPub)
	sMod, sExp := keyNumbers(&ps.key.PublicKey)
	salt := []byte{0x12, 0x34}
	secret := pairingSecret(cMod, cExp, sMod, sExp, salt)
	code := fmt.Sprintf("%02X%04X", secret[0], 0x1234)
	select {
	case ps.codeCh <- code:
	default:
	}
	if err := writeFrame(conn, (poloMessage{hasConfigurationA: true}).encode()); err != nil {
		return
	}
	frame, err = readFrame(br, br)
	if err != nil {
		return
	}
	sec, err := decodePolo(frame)
	if err != nil || !sec.hasSecret {
		return
	}
	if !bytesEqual(sec.secret, secret[:]) {
		_ = writeFrame(conn, (poloMessage{status: 402, hasSecretAck: true}).encode())
		return
	}
	if ps.holdSecretAck {
		close(ps.secretReceived)
		select {
		case <-ps.releaseSecretAck:
		case <-time.After(4 * time.Second):
			return
		}
	}
	secretAck := sec.secret
	if ps.badSecretAck {
		secretAck = append([]byte(nil), secretAck...)
		secretAck[0] ^= 0xff
	}
	_ = writeFrame(conn, (poloMessage{hasSecretAck: true, secretAck: secretAck}).encode())
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (ps *pairServer) port() int { return ps.ln.Addr().(*net.TCPAddr).Port }

type remoteServer struct {
	t       *testing.T
	ln      net.Listener
	cert    tls.Certificate
	key     *rsa.PrivateKey
	msgs    chan remoteMessage
	gotCfg  chan int32
	wg      sync.WaitGroup
	feature int32
}

func encodeServerConfigure(features int32) []byte {
	var info protoBuf
	info.stringField(1, "LivingRoom")
	info.stringField(2, "Google")
	var q protoBuf
	q.uint32Field(1, uint32(features))
	q.messageField(2, info)
	var m protoBuf
	m.messageField(1, q)
	return m.b
}

func encodeServerStart(started bool) []byte {
	var q protoBuf
	if started {
		q.uint32Field(1, 1)
	}
	var m protoBuf
	m.messageField(40, q)
	return m.b
}

func encodeServerPing(val1, val2 int32) []byte {
	var q protoBuf
	q.uint32Field(1, uint32(val1))
	q.uint32Field(2, uint32(val2))
	var m protoBuf
	m.messageField(8, q)
	return m.b
}

func encodeServerVolume(level, max uint32, muted bool) []byte {
	var q protoBuf
	q.uint32Field(6, max)
	q.uint32Field(7, level)
	if muted {
		q.uint32Field(8, 1)
	}
	var m protoBuf
	m.messageField(50, q)
	return m.b
}

func startRemoteServer(t *testing.T, features int32) *remoteServer {
	t.Helper()
	cert, key := newServerCert(t, testTVSubject)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rs := &remoteServer{
		t: t, ln: ln, cert: cert, key: key, feature: features,
		msgs: make(chan remoteMessage, 256), gotCfg: make(chan int32, 8),
	}
	rs.wg.Add(1)
	go func() {
		defer rs.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			rs.wg.Add(1)
			go func() {
				defer rs.wg.Done()
				rs.serve(c)
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); rs.wg.Wait() })
	return rs
}

func (rs *remoteServer) serve(raw net.Conn) {
	defer raw.Close()
	conn := tls.Server(raw, serverTLSConfig(rs.cert))
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := conn.Handshake(); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	if err := writeFrame(conn, encodeServerConfigure(rs.feature)); err != nil {
		return
	}
	frame, err := readFrame(br, br)
	if err != nil {
		return
	}
	cfg, err := decodeRemoteMessage(frame)
	if err != nil || !cfg.hasConfigure {
		return
	}
	select {
	case rs.gotCfg <- cfg.configure.code1:
	default:
	}
	if err := writeFrame(conn, encodeRemoteSetActive(0)); err != nil {
		return
	}
	frame, err = readFrame(br, br)
	if err != nil {
		return
	}
	active, err := decodeRemoteMessage(frame)
	if err != nil || !active.hasSetActive {
		return
	}
	select {
	case rs.msgs <- active:
	default:
	}
	if err := writeFrame(conn, encodeServerStart(true)); err != nil {
		return
	}
	// Volume state and a ping exercise the read loop while commands flow.
	_ = writeFrame(conn, encodeServerVolume(40, 100, false))
	_ = writeFrame(conn, encodeServerPing(7, 0))
	for {
		frame, err := readFrame(br, br)
		if err != nil {
			return
		}
		msg, err := decodeRemoteMessage(frame)
		if err != nil {
			return
		}
		select {
		case rs.msgs <- msg:
		default:
		}
	}
}

func (rs *remoteServer) port() int { return rs.ln.Addr().(*net.TCPAddr).Port }

func (rs *remoteServer) next(t *testing.T, match func(remoteMessage) bool) remoteMessage {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case m := <-rs.msgs:
			if match(m) {
				return m
			}
		case <-deadline:
			t.Fatal("timed out waiting for expected remote message")
			return remoteMessage{}
		}
	}
}

func testConnector(ps *pairServer, rs *remoteServer, creds remote.CredentialProvider) *Connector {
	return NewConnector(Options{
		Credentials: creds,
		ClientName:  "castui-test",
		RemotePort:  rs.port(),
		PairPort:    ps.port(),
		Timeout:     3 * time.Second,
	})
}

type stagedIdentityProvider struct {
	mu          sync.Mutex
	identity    credential.ClientIdentity
	committed   bool
	beginCalls  int
	commitCalls int
	abortCalls  int
	loadErr     error
}

func (p *stagedIdentityProvider) Load(context.Context, string, string) (credential.ClientIdentity, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.identity, p.committed, p.loadErr
}

func (p *stagedIdentityProvider) BeginPairing(context.Context, string, string) (credential.PendingClientIdentity, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.beginCalls++
	return &stagedIdentity{provider: p, identity: p.identity}, nil
}

func (p *stagedIdentityProvider) Delete(context.Context, string, string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.committed = false
	return nil
}

func (p *stagedIdentityProvider) DeleteAllForDevice(context.Context, string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.committed = false
	return nil
}

type stagedIdentity struct {
	provider *stagedIdentityProvider
	identity credential.ClientIdentity
}

func (p *stagedIdentity) Identity() credential.ClientIdentity { return p.identity }
func (p *stagedIdentity) Commit(context.Context) error {
	p.provider.mu.Lock()
	defer p.provider.mu.Unlock()
	p.provider.committed = true
	p.provider.commitCalls++
	return nil
}
func (p *stagedIdentity) Abort(context.Context) error {
	p.provider.mu.Lock()
	defer p.provider.mu.Unlock()
	p.provider.abortCalls++
	return nil
}

type allowPairing struct{}

func (allowPairing) AuthorizePairing(context.Context, string, string) error { return nil }

type cancelOnErrContext struct {
	context.Context
	mu       sync.Mutex
	done     chan struct{}
	cancelAt int
	errCalls int
	canceled bool
}

func (c *cancelOnErrContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *cancelOnErrContext) Done() <-chan struct{}       { return c.done }
func (c *cancelOnErrContext) Value(key any) any           { return c.Context.Value(key) }
func (c *cancelOnErrContext) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.errCalls++
	if c.errCalls >= c.cancelAt {
		if !c.canceled {
			c.canceled = true
			close(c.done)
		}
		return context.Canceled
	}
	return nil
}

type signerAdapter struct{ key *rsa.PrivateKey }

func (s signerAdapter) Public() crypto.PublicKey { return &s.key.PublicKey }
func (s signerAdapter) Sign(random io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	return s.key.Sign(random, digest, opts)
}

func TestSignerIdentityPairingCommitsOnlyAfterSecretAck(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, int32(clientFeaturesDefault))
	clientCert, clientKey := newServerCert(t, "castui-signer-fixture")
	provider := &stagedIdentityProvider{identity: credential.ClientIdentity{
		SignerID:         "fixture:androidtvremote:test-device",
		CertificateChain: clientCert.Certificate,
		Signer:           signerAdapter{key: clientKey},
		SignatureSchemes: []tls.SignatureScheme{tls.PSSWithSHA256, tls.PKCS1WithSHA256},
	}}
	c := NewConnector(Options{
		ClientIdentities:  provider,
		PairingAuthorizer: allowPairing{},
		ClientName:        "castui-test",
		RemotePort:        rs.port(),
		PairPort:          ps.port(),
		Timeout:           3 * time.Second,
	})
	ctx := context.Background()
	deviceID := "androidtv-remote-v2:signer-test"

	if _, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port()); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("connect before pairing err = %v", err)
	}
	if provider.beginCalls != 0 {
		t.Fatalf("Connect initiated pairing: begin calls = %d", provider.beginCalls)
	}

	psess, _, err := c.StartPair(ctx, remote.PairRequest{DeviceID: deviceID, Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	var code string
	select {
	case code = <-ps.codeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no pairing code from mock TV")
	}
	wrong := "000000"
	if strings.HasPrefix(code, "00") {
		wrong = "010000"
	}
	if err := psess.Finish(ctx, map[string]string{pairFieldCode: wrong}); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("wrong signer pairing code err = %v", err)
	}
	if provider.committed || provider.abortCalls != 1 {
		t.Fatalf("rejected pairing lifecycle: committed=%v aborts=%d", provider.committed, provider.abortCalls)
	}

	psess, _, err = c.StartPair(ctx, remote.PairRequest{DeviceID: deviceID, Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case code = <-ps.codeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no pairing code from mock TV")
	}
	if err := psess.Finish(ctx, map[string]string{pairFieldCode: code}); err != nil {
		t.Fatal(err)
	}
	if !provider.committed || provider.commitCalls != 1 {
		t.Fatalf("accepted pairing was not committed: committed=%v commits=%d", provider.committed, provider.commitCalls)
	}

	sess, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port())
	if err != nil {
		t.Fatalf("connect with committed signer identity: %v", err)
	}
	_ = sess.Close()
}

func TestSignerIdentityPairingRejectsMismatchedSecretAck(t *testing.T) {
	ps := startPairServerWithOptions(t, false, true)
	clientCert, clientKey := newServerCert(t, "castui-bad-ack-fixture")
	provider := &stagedIdentityProvider{identity: credential.ClientIdentity{
		SignerID:         "fixture:androidtvremote:bad-ack-device",
		CertificateChain: clientCert.Certificate,
		Signer:           signerAdapter{key: clientKey},
		SignatureSchemes: []tls.SignatureScheme{tls.PSSWithSHA256, tls.PKCS1WithSHA256},
	}}
	c := NewConnector(Options{
		ClientIdentities:  provider,
		PairingAuthorizer: allowPairing{},
		ClientName:        "castui-test",
		PairPort:          ps.port(),
		Timeout:           3 * time.Second,
	})
	psess, _, err := c.StartPair(context.Background(), remote.PairRequest{DeviceID: "bad-ack-device", Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	var code string
	select {
	case code = <-ps.codeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no pairing code from mock TV")
	}
	err = psess.Finish(context.Background(), map[string]string{pairFieldCode: code})
	if !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("mismatched SecretAck err = %v, want ErrAuthRequired", err)
	}
	if provider.committed || provider.abortCalls != 1 {
		t.Fatalf("mismatched SecretAck identity lifecycle: committed=%v aborts=%d", provider.committed, provider.abortCalls)
	}
}

func TestSignerIdentityPairingCancellationAbortsPromptly(t *testing.T) {
	ps := startPairServerWithOptions(t, true, false)
	defer close(ps.releaseSecretAck)
	clientCert, clientKey := newServerCert(t, "castui-cancel-fixture")
	provider := &stagedIdentityProvider{identity: credential.ClientIdentity{
		SignerID:         "fixture:androidtvremote:cancel-device",
		CertificateChain: clientCert.Certificate,
		Signer:           signerAdapter{key: clientKey},
		SignatureSchemes: []tls.SignatureScheme{tls.PSSWithSHA256, tls.PKCS1WithSHA256},
	}}
	c := NewConnector(Options{
		ClientIdentities:  provider,
		PairingAuthorizer: allowPairing{},
		ClientName:        "castui-test",
		PairPort:          ps.port(),
		Timeout:           3 * time.Second,
	})
	psess, _, err := c.StartPair(context.Background(), remote.PairRequest{DeviceID: "cancel-device", Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	var code string
	select {
	case code = <-ps.codeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no pairing code from mock TV")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- psess.Finish(ctx, map[string]string{pairFieldCode: code}) }()
	select {
	case <-ps.secretReceived:
	case <-time.After(2 * time.Second):
		t.Fatal("mock TV did not receive pairing secret")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled Finish err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Finish did not return promptly after cancellation")
	}
	if provider.committed || provider.abortCalls != 1 {
		t.Fatalf("cancelled pairing lifecycle: committed=%v aborts=%d", provider.committed, provider.abortCalls)
	}
}

func TestSignerIdentityPairingCancellationAfterSecretAckDoesNotCommit(t *testing.T) {
	ps := startPairServer(t)
	clientCert, clientKey := newServerCert(t, "castui-post-ack-cancel-fixture")
	provider := &stagedIdentityProvider{identity: credential.ClientIdentity{
		SignerID:         "fixture:androidtvremote:post-ack-cancel-device",
		CertificateChain: clientCert.Certificate,
		Signer:           signerAdapter{key: clientKey},
		SignatureSchemes: []tls.SignatureScheme{tls.PSSWithSHA256, tls.PKCS1WithSHA256},
	}}
	c := NewConnector(Options{
		ClientIdentities:  provider,
		PairingAuthorizer: allowPairing{},
		ClientName:        "castui-test",
		PairPort:          ps.port(),
		Timeout:           3 * time.Second,
	})
	psess, _, err := c.StartPair(context.Background(), remote.PairRequest{DeviceID: "post-ack-cancel", Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	var code string
	select {
	case code = <-ps.codeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no pairing code from mock TV")
	}
	ctx := &cancelOnErrContext{
		Context: context.Background(), done: make(chan struct{}), cancelAt: 5,
	}
	err = psess.Finish(ctx, map[string]string{pairFieldCode: code})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("post-ack cancelled Finish err = %v, want context.Canceled", err)
	}
	if provider.committed || provider.commitCalls != 0 || provider.abortCalls != 1 {
		t.Fatalf("post-ack cancellation lifecycle: committed=%v commits=%d aborts=%d", provider.committed, provider.commitCalls, provider.abortCalls)
	}
}

func TestUnavailableSignerProviderDoesNotFallbackToLegacyPEM(t *testing.T) {
	rs := startRemoteServer(t, int32(clientFeaturesDefault))
	clientCert, clientKey := newServerCert(t, "castui-fallback-fixture")
	keyDER, err := x509.MarshalPKCS8PrivateKey(clientKey)
	if err != nil {
		t.Fatal(err)
	}
	creds := credential.NewMemory()
	legacyMaterial := string(append(pemCert(clientCert.Certificate[0]), pemKey(keyDER)...))
	if err := creds.Put("dev", ProtocolName, legacyMaterial); err != nil {
		t.Fatal(err)
	}
	provider := &stagedIdentityProvider{loadErr: errors.New("private backend detail")}
	c := NewConnector(Options{
		Credentials:      creds,
		ClientIdentities: provider,
		RemotePort:       rs.port(),
		Timeout:          3 * time.Second,
	})
	if _, err := c.Connect(context.Background(), "dev", "127.0.0.1", rs.port()); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("unavailable signer provider connect err = %v", err)
	}
	if provider.beginCalls != 0 {
		t.Fatalf("Connect initiated pairing: begin calls = %d", provider.beginCalls)
	}
	select {
	case <-rs.gotCfg:
		t.Fatal("connector fell back to the legacy PEM credential")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestVerifyEndpointExtractsMACAndStoresNothing(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, 0)
	creds := credential.NewMemory()
	c := testConnector(ps, rs, creds)
	mac, err := c.VerifyEndpoint(context.Background(), "127.0.0.1", rs.port())
	if err != nil {
		t.Fatal(err)
	}
	if mac != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("mac = %q", mac)
	}
	if _, present, _ := creds.Get("dev", ProtocolName); present {
		t.Fatal("verification must not store credential material")
	}
	select {
	case code := <-ps.codeCh:
		t.Fatalf("verification unexpectedly ran pairing handshake (code %q)", code)
	default:
	}
}

func TestPairingThenRemoteSessionInputAndReconnect(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, int32(clientFeaturesDefault))
	creds := credential.NewMemory()
	c := testConnector(ps, rs, creds)
	ctx := context.Background()
	deviceID := "androidtv-remote-v2:test"

	if _, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port()); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("connect before pairing err = %v, want ErrAuthRequired", err)
	}

	// Wrong code is rejected by the TV and fails closed.
	psess, fields, err := c.StartPair(ctx, remote.PairRequest{DeviceID: deviceID, Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 1 || fields[0].ID != pairFieldCode || !fields[0].Secret {
		t.Fatalf("fields = %+v", fields)
	}
	var code string
	select {
	case code = <-ps.codeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no pairing code from mock TV")
	}
	wrong := "000000"
	if strings.HasPrefix(code, "00") {
		wrong = "010000"
	}
	if err := psess.Finish(ctx, map[string]string{pairFieldCode: wrong}); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("wrong code err = %v", err)
	}
	_ = psess.Close()
	if _, present, err := creds.Get(deviceID, ProtocolName); err != nil || present {
		t.Fatalf("rejected pairing left credentials: present=%v err=%v", present, err)
	}

	// Correct code via PairWithInput (start + finish).
	psess2, _, err := c.StartPair(ctx, remote.PairRequest{DeviceID: deviceID, Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case code = <-ps.codeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no pairing code from mock TV")
	}
	if err := psess2.Finish(ctx, map[string]string{pairFieldCode: code}); err != nil {
		t.Fatal(err)
	}
	material, present, err := creds.Get(deviceID, ProtocolName)
	if err != nil || !present || material == "" {
		t.Fatalf("credential not stored: present=%v err=%v", present, err)
	}

	sess, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port())
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if sess.DeviceID() != deviceID || sess.Protocol() != ProtocolName || sess.State() != remote.StateConnected {
		t.Fatalf("session identity/state: id=%q proto=%q state=%s", sess.DeviceID(), sess.Protocol(), sess.State())
	}
	if got := <-rs.gotCfg; got&int32(featureKey) == 0 || got&int32(featureIME) == 0 || got&int32(featureAppLink) == 0 {
		t.Fatalf("client negotiate features = %v", got)
	}
	caps := sess.Caps()
	for _, cmd := range []remote.Command{remote.CmdUp, remote.CmdOK, remote.CmdVolUp, remote.CmdMute, remote.CmdText, remote.CmdLaunchApp, remote.CmdDigit, remote.CmdPower} {
		if !caps.Supported(cmd) {
			t.Fatalf("caps missing %s: %+v", cmd, caps)
		}
	}
	if caps.Supported(remote.CmdTextBackspace) || caps.Supported(remote.CmdTextSubmit) {
		t.Fatalf("Android IME batch negotiation must not imply direct text keys: %+v", caps.Commands)
	}
	impl := sess.(*session)
	model, vendor := impl.DeviceInfo()
	if model != "LivingRoom" || vendor != "Google" {
		t.Fatalf("device info = %q/%q", model, vendor)
	}
	// Volume update arrives asynchronously from the mock TV.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if lvl, max, muted, ok := impl.Volume(); ok {
			if lvl != 40 || max != 100 || muted {
				t.Fatalf("volume = %d/%d muted=%v", lvl, max, muted)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("volume update not received")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Key SHORT.
	if err := sess.Send(ctx, remote.CmdUp, ""); err != nil {
		t.Fatal(err)
	}
	key := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	if key.keyCode != 19 || key.direction != directionShort {
		t.Fatalf("up key = %d/%d", key.keyCode, key.direction)
	}
	// Long-press semantics are explicit START_LONG/END_LONG.
	if err := impl.SendKeyEvent(ctx, remote.CmdDown, remote.KeyActionLongStart); err != nil {
		t.Fatal(err)
	}
	if err := impl.SendKeyEvent(ctx, remote.CmdDown, remote.KeyActionLongEnd); err != nil {
		t.Fatal(err)
	}
	startLong := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	endLong := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	if startLong.keyCode != 20 || startLong.direction != directionStartLong ||
		endLong.keyCode != 20 || endLong.direction != directionEndLong {
		t.Fatalf("long key = %+v / %+v", startLong, endLong)
	}
	// Digit.
	if err := sess.Send(ctx, remote.CmdDigit, "5"); err != nil {
		t.Fatal(err)
	}
	dig := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	if dig.keyCode != 12 || dig.direction != directionShort {
		t.Fatalf("digit 5 = %d/%d", dig.keyCode, dig.direction)
	}
	// Text via IME batch edit.
	if err := sess.Send(ctx, remote.CmdText, "hola"); err != nil {
		t.Fatal(err)
	}
	edit := rs.next(t, func(m remoteMessage) bool { return m.hasImeBatch })
	if edit.imeBatchText != "hola" {
		t.Fatalf("batch edit = %+v", edit)
	}
	if err := sess.Send(ctx, remote.CmdText, "bad\n"); !errors.Is(err, remote.ErrInvalid) {
		t.Fatalf("control char text err = %v", err)
	}
	// App launch: bare id gets the reference prefix, URI stays intact.
	if err := sess.Send(ctx, remote.CmdLaunchApp, "com.example.app"); err != nil {
		t.Fatal(err)
	}
	launch := rs.next(t, func(m remoteMessage) bool { return m.hasAppLaunch })
	if launch.appLink != "market://launch?id=com.example.app" {
		t.Fatalf("app link = %q", launch.appLink)
	}
	if err := sess.Send(ctx, remote.CmdLaunchApp, "https://example.com/x"); err != nil {
		t.Fatal(err)
	}
	launch = rs.next(t, func(m remoteMessage) bool { return m.hasAppLaunch })
	if launch.appLink != "https://example.com/x" {
		t.Fatalf("uri app link = %q", launch.appLink)
	}

	// Concurrent sends: every frame must decode as a well-formed key inject.
	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- sess.Send(ctx, remote.CmdRight, "")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := 0
	for got < n {
		m := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
		if m.keyCode != 22 || m.direction != directionShort {
			t.Fatalf("concurrent key = %+v", m)
		}
		got++
	}

	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("second Close err = %v", err)
	}
	if err := sess.Send(ctx, remote.CmdUp, ""); !errors.Is(err, remote.ErrNotConnected) {
		t.Fatalf("send after close err = %v", err)
	}

	// Reconnect with existing credential material (no re-pair).
	sess2, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port())
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if err := sess2.Send(ctx, remote.CmdHome, ""); err != nil {
		t.Fatal(err)
	}
	home := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	if home.keyCode != 3 {
		t.Fatalf("home key = %d", home.keyCode)
	}
	_ = sess2.Close()
}

func TestRemoteFeatureNegotiationExplicitUnsupported(t *testing.T) {
	ps := startPairServer(t)
	// TV supports only KEY|PING, so IME/app-link/volume capabilities must
	// be explicitly absent, not assumed.
	rs := startRemoteServer(t, int32(featurePing|featureKey))
	creds := credential.NewMemory()
	c := testConnector(ps, rs, creds)
	ctx := context.Background()
	deviceID := "androidtv-remote-v2:limited"

	psess, _, err := c.StartPair(ctx, remote.PairRequest{DeviceID: deviceID, Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	var code string
	select {
	case code = <-ps.codeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no pairing code")
	}
	if err := psess.Finish(ctx, map[string]string{pairFieldCode: code}); err != nil {
		t.Fatal(err)
	}
	sess, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port())
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	impl := sess.(*session)
	if lvl := <-rs.gotCfg; lvl != int32(featurePing|featureKey) {
		t.Fatalf("negotiated = %v, want only supported subset", lvl)
	}
	caps := sess.Caps()
	if !caps.Navigation {
		t.Fatalf("KEY should allow navigation: %+v", caps)
	}
	if caps.TextInput || caps.AppLaunch {
		t.Fatalf("unsupported features advertised: %+v", caps)
	}
	status := impl.CapabilityStatus(remote.CmdText)
	if status.State != remote.CapabilityUnsupported || status.Transport != ProtocolName {
		t.Fatalf("status = %+v", status)
	}
	if err := sess.Send(ctx, remote.CmdText, "hola"); !errors.Is(err, remote.ErrUnsupported) {
		t.Fatalf("text err = %v", err)
	}
	if err := sess.Send(ctx, remote.CmdLaunchApp, "com.x"); !errors.Is(err, remote.ErrUnsupported) {
		t.Fatalf("launch err = %v", err)
	}
}

func TestPairingUnavailableCredentialStoreFailsClosed(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, 0)
	c := testConnector(ps, rs, nil)
	_, _, err := c.StartPair(context.Background(), remote.PairRequest{DeviceID: "dev", Host: "127.0.0.1"})
	if !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("nil credential store err = %v, want ErrAuthRequired", err)
	}
	if _, err := c.Connect(context.Background(), "dev", "127.0.0.1", rs.port()); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("connect without creds err = %v", err)
	}
	select {
	case code := <-ps.codeCh:
		t.Fatalf("pairing started without credential store (code %q)", code)
	default:
	}
}

func TestPairingRejectsMalformedStoredCredential(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, 0)
	creds := credential.NewMemory()
	_ = creds.Put("dev", ProtocolName, "garbage-not-pem")
	c := testConnector(ps, rs, creds)
	if _, err := c.Connect(context.Background(), "dev", "127.0.0.1", rs.port()); !errors.Is(err, remote.ErrAuthRequired) {
		t.Fatalf("connect err = %v", err)
	}
	if _, present, _ := creds.Get("dev", ProtocolName); present {
		t.Fatal("malformed credential material was not invalidated")
	}
}

// TestFailClosesTransportAndCloseReturnsPromptly pins the lifecycle fix:
// fail() (broken write) closes the socket so the read goroutine exits
// instead of lingering until its read deadline, and Close() after a
// failure returns promptly instead of waiting on that goroutine.
func TestFailClosesTransportAndCloseReturnsPromptly(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, int32(clientFeaturesDefault))
	creds := credential.NewMemory()
	c := testConnector(ps, rs, creds)
	ctx := context.Background()
	deviceID := "androidtv-remote-v2:test"
	psess, _, err := c.StartPair(ctx, remote.PairRequest{DeviceID: deviceID, Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-ps.codeCh:
		if err := psess.Finish(ctx, map[string]string{pairFieldCode: code}); err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no code")
	}
	sess, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port())
	if err != nil {
		t.Fatal(err)
	}
	impl := sess.(*session)
	// Simulate a broken transport: fail() must wake the reader by closing
	// the socket, not leave it blocked until the 20s read deadline.
	impl.fail()
	if impl.State() != remote.StateError {
		t.Fatalf("state after fail = %s, want error", impl.State())
	}
	select {
	case <-impl.done:
	case <-time.After(3 * time.Second):
		t.Fatal("read loop did not exit promptly after fail()")
	}
	// Send refuses on the dead session (never a hung write).
	if err := sess.Send(ctx, remote.CmdUp, ""); !errors.Is(err, remote.ErrNotConnected) {
		t.Fatalf("send after fail err = %v, want ErrNotConnected", err)
	}
	// Close after failure is prompt and idempotent.
	start := time.Now()
	if err := sess.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Close err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Close blocked for %v after fail", elapsed)
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("second Close err = %v", err)
	}
}

func TestConnectRejectsUnreachable(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, 0)
	creds := credential.NewMemory()
	c := testConnector(ps, rs, creds)
	// Ensure material exists so failure is transport, not auth.
	psess, _, err := c.StartPair(context.Background(), remote.PairRequest{DeviceID: "dev", Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-ps.codeCh:
		if err := psess.Finish(context.Background(), map[string]string{pairFieldCode: code}); err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no code")
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if _, err := c.Connect(context.Background(), "dev", "127.0.0.1", port); err == nil {
		t.Fatal("connect to closed port unexpectedly succeeded")
	}
}
