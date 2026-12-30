package credential

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"os"
	"reflect"
	"strings"
	"testing"
)

type testSigner struct {
	public *rsa.PublicKey
	signs  int
}

func (s *testSigner) Public() crypto.PublicKey { return s.public }

func (s *testSigner) Sign(_ io.Reader, _ []byte, _ crypto.SignerOpts) ([]byte, error) {
	s.signs++
	return nil, errors.New("test signer does not export signing material")
}

func testIdentity(t *testing.T) ClientIdentity {
	t.Helper()
	data, err := os.ReadFile("testdata/test-client-cert.pem")
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("test certificate fixture is invalid")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	public, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok {
		t.Fatal("test certificate fixture must use RSA")
	}
	return ClientIdentity{
		SignerID:         "fixture:remote-v2:test-device",
		CertificateChain: [][]byte{block.Bytes},
		Signer:           &testSigner{public: public},
		SignatureSchemes: []tls.SignatureScheme{tls.PSSWithSHA256, tls.PKCS1WithSHA256},
	}
}

func TestClientIdentityBuildsSeparatedTLSCertificate(t *testing.T) {
	identity := testIdentity(t)
	cert, err := identity.TLSCertificate()
	if err != nil {
		t.Fatal(err)
	}
	if cert.PrivateKey != identity.Signer || cert.Leaf == nil || len(cert.Certificate) != 1 {
		t.Fatalf("TLS certificate did not preserve the signer/chain: %+v", cert)
	}
	if !reflect.DeepEqual(cert.SupportedSignatureAlgorithms, identity.SignatureSchemes) {
		t.Fatalf("TLS signature schemes = %v", cert.SupportedSignatureAlgorithms)
	}
	identity.CertificateChain[0][0] ^= 0xff
	if cert.Certificate[0][0] == identity.CertificateChain[0][0] {
		t.Fatal("TLS certificate aliases mutable provider certificate bytes")
	}
	if signer := identity.Signer.(*testSigner); signer.signs != 0 {
		t.Fatalf("validation unexpectedly invoked signer: %d calls", signer.signs)
	}
}

func TestClientIdentityRejectsMismatchedAndUnsupportedMaterial(t *testing.T) {
	identity := testIdentity(t)
	fixtureKey := identity.Signer.(*testSigner).public
	mismatchedKey := *fixtureKey
	mismatchedKey.E = fixtureKey.E + 2
	identity.Signer = &testSigner{public: &mismatchedKey}
	if _, err := identity.TLSCertificate(); !errors.Is(err, ErrIdentityInvalid) {
		t.Fatalf("mismatched signer err = %v", err)
	}

	identity = testIdentity(t)
	identity.SignatureSchemes = []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}
	if _, err := identity.TLSCertificate(); !errors.Is(err, ErrIdentityInvalid) {
		t.Fatalf("unsupported signer scheme err = %v", err)
	}

	identity = testIdentity(t)
	identity.SignerID = " "
	if _, err := identity.TLSCertificate(); !errors.Is(err, ErrIdentityInvalid) {
		t.Fatalf("empty signer identity err = %v", err)
	}
}

func TestClientIdentityFiltersTLS12AndTLS13Schemes(t *testing.T) {
	identity := testIdentity(t)
	cert, err := identity.TLSCertificate()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name    string
		version uint16
		scheme  tls.SignatureScheme
		want    bool
	}{
		{name: "TLS12 RSA PKCS1", version: tls.VersionTLS12, scheme: tls.PKCS1WithSHA256, want: true},
		{name: "TLS13 RSA PSS", version: tls.VersionTLS13, scheme: tls.PSSWithSHA256, want: true},
		{name: "TLS13 rejects PKCS1", version: tls.VersionTLS13, scheme: tls.PKCS1WithSHA256, want: false},
		{name: "no common scheme", version: tls.VersionTLS12, scheme: tls.ECDSAWithP256AndSHA256, want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := &tls.CertificateRequestInfo{
				Version:          tt.version,
				SignatureSchemes: []tls.SignatureScheme{tt.scheme},
			}
			got := req.SupportsCertificate(&cert) == nil
			if got != tt.want {
				t.Fatalf("SupportsCertificate = %v, want %v", got, tt.want)
			}
		})
	}
}

type testIdentityProvider struct {
	identity    ClientIdentity
	present     bool
	beginCalled bool
	deleteCalls int
	beginErr    error
	loadErr     error
	deleteErr   error
	pending     *testPendingIdentity
}

func (p *testIdentityProvider) Load(context.Context, string, string) (ClientIdentity, bool, error) {
	return p.identity, p.present, p.loadErr
}

func (p *testIdentityProvider) BeginPairing(context.Context, string, string) (PendingClientIdentity, error) {
	p.beginCalled = true
	p.pending = &testPendingIdentity{identity: p.identity}
	if p.beginErr != nil {
		return p.pending, p.beginErr
	}
	return p.pending, nil
}

func (p *testIdentityProvider) Delete(context.Context, string, string) error {
	p.deleteCalls++
	p.present = false
	return nil
}

func (p *testIdentityProvider) DeleteAllForDevice(context.Context, string) error {
	if p.deleteErr != nil {
		return p.deleteErr
	}
	p.present = false
	return nil
}

type testPendingIdentity struct {
	identity   ClientIdentity
	commitCall int
	abortCall  int
}

func (p *testPendingIdentity) Identity() ClientIdentity { return p.identity }
func (p *testPendingIdentity) Commit(context.Context) error {
	p.commitCall++
	return nil
}
func (p *testPendingIdentity) Abort(context.Context) error {
	p.abortCall++
	return nil
}

type testPairingAuthorizer struct {
	err   error
	calls int
}

func (a *testPairingAuthorizer) AuthorizePairing(context.Context, string, string) error {
	a.calls++
	return a.err
}

func TestBeginClientPairingRequiresConsentBeforeBackend(t *testing.T) {
	provider := &testIdentityProvider{identity: testIdentity(t)}
	if _, err := BeginClientPairing(context.Background(), provider, nil, "dev", "remote-v2"); !errors.Is(err, ErrPairingConsentRequired) {
		t.Fatalf("nil consent err = %v", err)
	}
	if provider.beginCalled {
		t.Fatal("backend created a signer without explicit consent")
	}

	authorizer := &testPairingAuthorizer{err: errors.New("secret-bearing UI detail")}
	if _, err := BeginClientPairing(context.Background(), provider, authorizer, "dev", "remote-v2"); !errors.Is(err, ErrPairingConsentDenied) || strings.Contains(err.Error(), "secret-bearing") {
		t.Fatalf("denied consent err = %v", err)
	}
	if provider.beginCalled {
		t.Fatal("backend created a signer after consent was denied")
	}

	authorizer.err = nil
	pending, err := BeginClientPairing(context.Background(), provider, authorizer, "dev", "remote-v2")
	if err != nil {
		t.Fatal(err)
	}
	if !provider.beginCalled || authorizer.calls != 2 || pending != provider.pending {
		t.Fatalf("consent/backend order unexpected: calls=%d begin=%v", authorizer.calls, provider.beginCalled)
	}

	provider.beginErr = errors.New("sensitive backend detail")
	pending, err = BeginClientPairing(context.Background(), provider, authorizer, "dev", "remote-v2")
	if pending != nil || !errors.Is(err, ErrBackendFailed) || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("partial backend failure was not sanitized: pending=%v err=%v", pending, err)
	}
	if provider.pending.abortCall != 1 {
		t.Fatalf("partial backend identity not aborted: abort calls = %d", provider.pending.abortCall)
	}
}

func TestLoadClientIdentityDeletesCorruptRecordAndSanitizesBackendFailure(t *testing.T) {
	provider := &testIdentityProvider{
		present: true,
		identity: ClientIdentity{
			SignerID:         "test",
			CertificateChain: [][]byte{[]byte("not a certificate")},
			Signer:           &testSigner{public: &rsa.PublicKey{N: big.NewInt(19), E: 3}},
			SignatureSchemes: []tls.SignatureScheme{tls.PSSWithSHA256},
		},
	}
	if _, present, err := LoadClientIdentity(context.Background(), provider, "dev", "remote-v2"); !errors.Is(err, ErrIdentityInvalid) || present {
		t.Fatalf("corrupt identity = present %v, err %v", present, err)
	}
	if provider.deleteCalls != 1 || provider.present {
		t.Fatalf("corrupt identity not deleted: deletes=%d present=%v", provider.deleteCalls, provider.present)
	}

	provider.loadErr = errors.New("sensitive backend detail")
	if _, _, err := LoadClientIdentity(context.Background(), provider, "dev", "remote-v2"); !errors.Is(err, ErrBackendFailed) || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("backend error was not sanitized: %v", err)
	}
}

func TestCleanupHookDeletesSignerIdentities(t *testing.T) {
	provider := &testIdentityProvider{identity: testIdentity(t), present: true}
	hook := CleanupHook(nil, provider)
	if hook == nil {
		t.Fatal("signer identity provider must yield a cleanup hook")
	}
	if err := hook("dev"); err != nil {
		t.Fatal(err)
	}
	if provider.present {
		t.Fatal("device cleanup left a signer identity")
	}
}

func TestCleanupHookReportsDeletionFailureWithoutDetails(t *testing.T) {
	provider := &testIdentityProvider{present: true, deleteErr: errors.New("sensitive backend details")}
	hook := CleanupHook(nil, provider)
	err := hook("dev")
	if !errors.Is(err, ErrBackendFailed) || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("cleanup error = %v, want sanitized ErrBackendFailed", err)
	}
	if !provider.present {
		t.Fatal("test backend unexpectedly cleared identity after failed deletion")
	}
}
