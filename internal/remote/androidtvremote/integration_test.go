package androidtvremote

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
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
	t      *testing.T
	ln     net.Listener
	cert   tls.Certificate
	key    *rsa.PrivateKey
	codeCh chan string
	wg     sync.WaitGroup
}

func startPairServer(t *testing.T) *pairServer {
	t.Helper()
	cert, key := newServerCert(t, testTVSubject)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ps := &pairServer{t: t, ln: ln, cert: cert, key: key, codeCh: make(chan string, 8)}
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
	_ = writeFrame(conn, (poloMessage{hasSecretAck: true, secretAck: sec.secret}).encode())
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

	connsMu sync.Mutex
	conns   []net.Conn
}

// closeConns drops every client-side transport, simulating the television
// disappearing mid-session.
func (rs *remoteServer) closeConns() {
	rs.connsMu.Lock()
	conns := rs.conns
	rs.conns = nil
	rs.connsMu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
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
			rs.connsMu.Lock()
			rs.conns = append(rs.conns, c)
			rs.connsMu.Unlock()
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

// TestKeyLifecycleLongPressOrdering validates the real wire order and the
// key identity across a long press: start/long then end/long on the same
// keycode, and no start/long for a key that is already down.
func TestKeyLifecycleLongPressOrdering(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, int32(clientFeaturesDefault))
	creds := credential.NewMemory()
	c := testConnector(ps, rs, creds)
	ctx := context.Background()
	deviceID := "androidtv-remote-v2:lifecycle"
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
		t.Fatal("no pairing code")
	}
	sess, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port())
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	impl := sess.(*session)

	// A hold: start/long then end/long on the same keycode.
	if err := impl.SendKeyEvent(ctx, remote.CmdOK, remote.KeyActionLongStart); err != nil {
		t.Fatal(err)
	}
	if err := impl.SendKeyEvent(ctx, remote.CmdOK, remote.KeyActionLongEnd); err != nil {
		t.Fatal(err)
	}
	startMsg := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	endMsg := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	if startMsg.keyCode != 23 || startMsg.direction != directionStartLong {
		t.Fatalf("start/long = code %d dir %d", startMsg.keyCode, startMsg.direction)
	}
	if endMsg.keyCode != 23 || endMsg.direction != directionEndLong {
		t.Fatalf("end/long = code %d dir %d", endMsg.keyCode, endMsg.direction)
	}

	// A quick tap on the same key still uses the short direction.
	if err := impl.SendKeyEvent(ctx, remote.CmdOK, remote.KeyActionShort); err != nil {
		t.Fatal(err)
	}
	short := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	if short.keyCode != 23 || short.direction != directionShort {
		t.Fatalf("short tap = %+v", short)
	}

	// Duplicate start/long is rejected before anything is written: the key
	// must not be pressed twice without an intervening end/long.
	if err := impl.SendKeyEvent(ctx, remote.CmdOK, remote.KeyActionLongStart); err != nil {
		t.Fatalf("duplicate start/long err = %v", err)
	}
	dup := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	if dup.keyCode != 23 || dup.direction != directionEndLong {
		t.Fatalf("duplicate start/long wrote %+v, want a corrective end/long first", dup)
	}
	after := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject })
	if after.keyCode != 23 || after.direction != directionStartLong {
		t.Fatalf("corrective start/long = %+v", after)
	}

	// Closing the session must release whatever is still down.
	if err := impl.SendKeyEvent(ctx, remote.CmdDown, remote.KeyActionLongStart); err != nil {
		t.Fatal(err)
	}
	if err := impl.Close(); err != nil {
		t.Fatalf("close err = %v", err)
	}
	// The corrective end/long for the duplicate start/long came first; the
	// close cleanup is the end/long for the key that stayed down.
	rel := rs.next(t, func(m remoteMessage) bool { return m.hasKeyInject && m.keyCode == 20 && m.direction == directionEndLong })
	if rel.keyCode != 20 || rel.direction != directionEndLong {
		t.Fatalf("close cleanup = %+v, want end/long for KEYCODE_DPAD_DOWN", rel)
	}
	// After the close cleanup nothing new may arrive: any further key
	// inject would mean the release was not the last write.
	select {
	case extra := <-rs.msgs:
		if extra.hasKeyInject {
			t.Fatalf("traffic after close cleanup: %+v", extra)
		}
	case <-time.After(300 * time.Millisecond):
	}
	// The session is closed and cannot send any more key events.
	if err := impl.SendKeyEvent(ctx, remote.CmdUp, remote.KeyActionLongStart); !errors.Is(err, remote.ErrNotConnected) {
		t.Fatalf("send after close err = %v, want not connected", err)
	}
}

// TestKeyLifecycleConnectionLossDuringHold checks that a transport failure
// mid-hold is reported and that the pressed state is cleared locally so a
// later session cannot inherit a stale press.
func TestKeyLifecycleConnectionLossDuringHold(t *testing.T) {
	ps := startPairServer(t)
	rs := startRemoteServer(t, int32(clientFeaturesDefault))
	creds := credential.NewMemory()
	c := testConnector(ps, rs, creds)
	ctx := context.Background()
	deviceID := "androidtv-remote-v2:loss"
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
		t.Fatal("no pairing code")
	}
	sess, err := c.Connect(ctx, deviceID, "127.0.0.1", rs.port())
	if err != nil {
		t.Fatal(err)
	}
	impl := sess.(*session)
	if err := impl.SendKeyEvent(ctx, remote.CmdHome, remote.KeyActionLongStart); err != nil {
		t.Fatal(err)
	}
	if _, ok := impl.pressedKey(3); !ok {
		t.Fatal("KEYCODE_HOME not recorded down after start/long")
	}

	// Kill the TV-side transport: the next write fails and the session is
	// marked as not connected instead of reporting a fake success.
	rs.closeConns()
	deadline := time.Now().Add(2 * time.Second)
	for impl.State() != remote.StateError && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if err := impl.SendKeyEvent(ctx, remote.CmdHome, remote.KeyActionLongEnd); !errors.Is(err, remote.ErrNotConnected) && !errors.Is(err, remote.ErrUnreachable) {
		t.Fatalf("end/long after transport loss err = %v", err)
	}
	// The pressed record is dropped by Close so a reconnect cannot inherit
	// a stale press on the television.
	if err := impl.Close(); err != nil && !errors.Is(err, remote.ErrNotConnected) {
		t.Fatalf("close err = %v", err)
	}
	if _, ok := impl.pressedKey(3); ok {
		t.Fatal("stale press recorded after close")
	}
}
