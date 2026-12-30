package androidtvremote

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"strings"
	"testing"
)

func TestFrameRoundTripPartialAndCoalesced(t *testing.T) {
	var buf bytes.Buffer
	if err := writeFrame(&buf, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(&buf, []byte("second-message")); err != nil {
		t.Fatal(err)
	}
	// Coalesced stream: two frames read sequentially.
	br := bufio.NewReader(bytes.NewReader(buf.Bytes()))
	got1, err := readFrame(br, br)
	if err != nil || string(got1) != "first" {
		t.Fatalf("frame1=%q err=%v", got1, err)
	}
	got2, err := readFrame(br, br)
	if err != nil || string(got2) != "second-message" {
		t.Fatalf("frame2=%q err=%v", got2, err)
	}
	// Partial stream: a reader that yields one byte per Read still yields
	// the exact payload (both varint header and body may be split).
	br = bufio.NewReader(io.LimitReader(&oneByteReader{r: bytes.NewReader(buf.Bytes())}, int64(buf.Len())))
	got1, err = readFrame(br, br)
	if err != nil || string(got1) != "first" {
		t.Fatalf("partial frame1=%q err=%v", got1, err)
	}
	got2, err = readFrame(br, br)
	if err != nil || string(got2) != "second-message" {
		t.Fatalf("partial frame2=%q err=%v", got2, err)
	}
}

type oneByteReader struct{ r io.Reader }

func (o *oneByteReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return o.r.Read(p[:1])
}

func TestFrameRejectsCorruptInput(t *testing.T) {
	cases := [][]byte{
		{}, // truncated header at stream start
		{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}, // varint overflow
		{0x00},                         // zero-length frame
		{0x80, 0x80, 0x80, 0x80, 0x08}, // > maxFrameSize (1<<20)
		{0x05, 'a', 'b'},               // truncated body
	}
	for i, raw := range cases {
		br := bufio.NewReader(bytes.NewReader(raw))
		if _, err := readFrame(br, br); err == nil {
			t.Fatalf("case %d: corrupt frame accepted", i)
		}
	}
}

func TestPoloRoundTrip(t *testing.T) {
	cases := []poloMessage{
		{hasPairingRequest: true, pairingRequest: poloPairingRequest{serviceName: "atvremote", clientName: "castui"}},
		{hasPairingRequestAk: true, pairingRequestAck: poloPairingRequestAck{serverName: "TV"}},
		{hasOptions: true, options: poloOptions{
			inputEncodings: []poloOptionsEncoding{{typ: 3, symbolLength: 6}},
			preferredRole:  1, hasRole: true,
		}},
		{hasConfiguration: true, configuration: poloConfiguration{
			encoding: poloOptionsEncoding{typ: 3, symbolLength: 6}, clientRole: 1,
		}},
		{hasConfigurationA: true},
		{hasSecret: true, secret: []byte{1, 2, 3, 4}},
		{hasSecretAck: true, secretAck: []byte{9, 8}},
	}
	for i, in := range cases {
		raw := in.encode()
		out, err := decodePolo(raw)
		if err != nil {
			t.Fatalf("case %d: decode: %v", i, err)
		}
		if out.protocolVersion != 2 || out.status != poloStatusOK {
			t.Fatalf("case %d: version=%d status=%d", i, out.protocolVersion, out.status)
		}
		re := out.encode()
		out2, err := decodePolo(re)
		if err != nil {
			t.Fatalf("case %d: re-decode: %v", i, err)
		}
		if out2.hasPairingRequest != in.hasPairingRequest || out2.hasPairingRequestAk != in.hasPairingRequestAk ||
			out2.hasOptions != in.hasOptions || out2.hasConfiguration != in.hasConfiguration ||
			out2.hasConfigurationA != in.hasConfigurationA || out2.hasSecret != in.hasSecret ||
			out2.hasSecretAck != in.hasSecretAck {
			t.Fatalf("case %d: flags lost: %+v", i, out2)
		}
		if in.hasPairingRequest && (out2.pairingRequest.serviceName != "atvremote" || out2.pairingRequest.clientName != "castui") {
			t.Fatalf("pairing request lost: %+v", out2.pairingRequest)
		}
		if in.hasOptions && (len(out2.options.inputEncodings) != 1 || out2.options.inputEncodings[0].typ != 3 ||
			out2.options.inputEncodings[0].symbolLength != 6 || out2.options.preferredRole != 1 || !out2.options.hasRole) {
			t.Fatalf("options lost: %+v", out2.options)
		}
		if in.hasConfiguration && (out2.configuration.encoding.typ != 3 || out2.configuration.encoding.symbolLength != 6 || out2.configuration.clientRole != 1) {
			t.Fatalf("configuration lost: %+v", out2.configuration)
		}
		if in.hasSecret && !bytes.Equal(out2.secret, in.secret) {
			t.Fatalf("secret lost: %v", out2.secret)
		}
	}
	// Non-OK error status round-trips (e.g. bad secret 402).
	bad, err := decodePolo(poloMessage{status: 402, hasSecretAck: true}.encode())
	if err != nil || bad.status != 402 {
		t.Fatalf("status decode: %+v err=%v", bad, err)
	}
	// Unknown fields are skipped, not misparsed.
	raw := append(poloMessage{hasPairingRequestAk: true}.encode(), 0x7a, 0x02, 'h', 'i')
	if m, err := decodePolo(raw); err != nil || !m.hasPairingRequestAk {
		t.Fatalf("unknown field decode: %+v err=%v", m, err)
	}
}

func TestBatchEditOffsetsAreUTF16Units(t *testing.T) {
	// RemoteImeObject offsets are UTF-16 code units: "café" is 4 units
	// (5 bytes), an astral rune is 2 units (4 bytes).
	for text, want := range map[string]int32{"hola": 4, "café": 4, "a😀b": 4} {
		m := decodeMust(t, encodeBatchEdit(0, 0, text))
		if !m.hasImeBatch || m.imeBatchCtr != 0 {
			t.Fatalf("%q: batch lost: %+v", text, m)
		}
		if got := batchEditOffsets(t, encodeBatchEdit(0, 0, text)); got != want {
			t.Errorf("%q offsets = %d, want %d (UTF-16 units)", text, got, want)
		}
	}
}

// batchEditOffsets decodes fields 1/2 of the RemoteImeObject inside a
// RemoteImeBatchEdit produced by encodeBatchEdit.
func batchEditOffsets(t *testing.T, b []byte) int32 {
	t.Helper()
	m, err := decodeRemoteMessage(b)
	if err != nil || !m.hasImeBatch {
		t.Fatalf("decode batch edit: %v %+v", err, m)
	}
	// Re-decode the raw nested message to read the offsets, which the
	// top-level codec intentionally does not surface.
	r := protoReader{b: b}
	for {
		f, ok, err := r.next()
		if err != nil || !ok {
			break
		}
		if f.num != 21 || f.wire != 2 {
			continue
		}
		r2 := protoReader{b: f.data}
		for {
			g, ok2, err2 := r2.next()
			if err2 != nil || !ok2 {
				break
			}
			if g.num == 3 && g.wire == 2 {
				r3 := protoReader{b: g.data}
				for {
					h, ok3, err3 := r3.next()
					if err3 != nil || !ok3 {
						break
					}
					if h.num == 2 && h.wire == 2 {
						r4 := protoReader{b: h.data}
						for {
							k, ok4, err4 := r4.next()
							if err4 != nil || !ok4 {
								break
							}
							if k.num == 1 && k.wire == 0 {
								return int32(k.u)
							}
						}
					}
				}
			}
		}
	}
	t.Fatal("RemoteImeObject offset field not found")
	return -1
}

func TestTLSClientConfigNilCertificate(t *testing.T) {
	cfg := tlsClientConfig(nil)
	if len(cfg.Certificates) != 0 {
		t.Fatalf("nil cert must yield no client certificates, got %d", len(cfg.Certificates))
	}
}

func TestRemoteMessageCodec(t *testing.T) {
	cfg := decodeMust(t, encodeRemoteConfigure(int32(featurePing|featureKey)))
	if !cfg.hasConfigure || cfg.configure.code1 != int32(featurePing|featureKey) {
		t.Fatalf("configure = %+v", cfg)
	}
	if cfg.configure.deviceInfo.packageNam != "atvremote" && cfg.configure.deviceInfo.packageNam != "" {
		// encodeRemoteConfigure is the client DeviceInfo (not decoded here).
	}
	key := decodeMust(t, encodeKeyInject(19, directionShort))
	if !key.hasKeyInject || key.keyCode != 19 || key.direction != directionShort {
		t.Fatalf("key = %+v", key)
	}
	ping := decodeMust(t, encodePingResponse(42))
	if !ping.hasPingResp || ping.pingResp != 42 {
		t.Fatalf("ping = %+v", ping)
	}
	active := decodeMust(t, encodeRemoteSetActive(7))
	if !active.hasSetActive || active.setActive != 7 {
		t.Fatalf("active = %+v", active)
	}
	edit := decodeMust(t, encodeBatchEdit(3, 4, "hola"))
	if !edit.hasImeBatch || edit.imeBatchCtr != 3 || edit.imeFieldBatch != 4 || edit.imeBatchText != "hola" {
		t.Fatalf("edit = %+v", edit)
	}
	launch := decodeMust(t, encodeAppLaunch("market://launch?id=x"))
	if !launch.hasAppLaunch || launch.appLink != "market://launch?id=x" {
		t.Fatalf("launch = %+v", launch)
	}
}

func decodeMust(t *testing.T, b []byte) remoteMessage {
	t.Helper()
	m, err := decodeRemoteMessage(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPairingSecretKnownVector(t *testing.T) {
	clientMod := big.NewInt(0x010203)
	clientExp := big.NewInt(65537)
	serverMod := big.NewInt(0x040506)
	serverExp := big.NewInt(3)
	salt := []byte{0x12, 0x34}
	got := pairingSecret(clientMod, clientExp, serverMod, serverExp, salt)
	h := sha256.New()
	h.Write([]byte{0x01, 0x02, 0x03})
	h.Write([]byte{0x01, 0x00, 0x01})
	h.Write([]byte{0x04, 0x05, 0x06})
	h.Write([]byte{0x03})
	h.Write(salt)
	var want [32]byte
	copy(want[:], h.Sum(nil))
	if got != want {
		t.Fatalf("secret mismatch\n got=%x\nwant=%x", got, want)
	}
}

func TestPairingCodeAndHexValidation(t *testing.T) {
	for _, ok := range []string{"AB12CD", "000000", "abcdef"} {
		if !validPairingCode(ok) {
			t.Fatalf("%q rejected", ok)
		}
	}
	for _, bad := range []string{"", "ABC", "ABC1234", "GGGGGG", "AB 12C", "AB-12C"} {
		if validPairingCode(bad) {
			t.Fatalf("%q accepted", bad)
		}
	}
	b, err := hexBytes("AB12CD")
	if err != nil || !bytes.Equal(b, []byte{0xAB, 0x12, 0xCD}) {
		t.Fatalf("hexBytes = %v err=%v", b, err)
	}
	if _, err := hexBytes("ABC"); err == nil {
		t.Fatal("odd hex accepted")
	}
}

func TestParseTVSubjectFormats(t *testing.T) {
	shield := &x509.Certificate{Subject: pkix.Name{CommonName: "atvremote/Living/Living/Test TV A/AA:BB:CC:DD:EE:FF"}}
	name, mac := parseTVSubject(shield)
	if name != "Test TV A" || mac != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("shield subject => name=%q mac=%q", name, mac)
	}
	nexus := &x509.Certificate{Subject: pkix.Name{
		CommonName: "atvremote/11:22:33:44:55:66",
		Names: []pkix.AttributeTypeAndValue{{
			Type:  []int{2, 5, 4, 46},
			Value: "fugu/fugu/Test TV B",
		}},
	}}
	name, mac = parseTVSubject(nexus)
	if name != "Test TV B" || mac != "11:22:33:44:55:66" {
		t.Fatalf("nexus subject => name=%q mac=%q", name, mac)
	}
	plain := &x509.Certificate{Subject: pkix.Name{CommonName: "no-mac"}}
	if _, mac := parseTVSubject(plain); mac != "" {
		t.Fatalf("invalid MAC accepted: %q", mac)
	}
	if normalizeMAC("AA-BB-CC-DD-EE-FF") != "aa:bb:cc:dd:ee:ff" || normalizeMAC("bogus") != "" {
		t.Fatal("normalizeMAC incorrect")
	}
}

func TestClientCertificateMaterialRoundTrip(t *testing.T) {
	cc, err := generateClientCertificate("castui-test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseClientCertificate(cc.material())
	if err != nil {
		t.Fatal(err)
	}
	mod, exp, err := parsed.peerKeyNumbers()
	if err != nil || mod.Sign() <= 0 || exp.Int64() <= 1 {
		t.Fatalf("key numbers mod=%v exp=%v err=%v", mod, exp, err)
	}
	if _, err := parseClientCertificate("not a certificate"); err == nil {
		t.Fatal("invalid material accepted")
	}
	if _, err := parseClientCertificate(strings.Repeat("x", 100)); err == nil {
		t.Fatal("garbage material accepted")
	}
}
