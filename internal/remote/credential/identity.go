package credential

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"strings"
)

var (
	ErrIdentityInvalid        = errors.New("credential: identidad TLS inválida")
	ErrPairingConsentRequired = errors.New("credential: se requiere consentimiento de emparejamiento")
	ErrPairingConsentDenied   = errors.New("credential: consentimiento de emparejamiento denegado")
)

// ClientIdentity keeps the public certificate chain separate from the
// private signer. SignerID is an opaque backend identity, not key material.
// A provider must never serialize Signer as a PEM private key; secure
// backends may resolve it to a non-exportable crypto.Signer handle.
type ClientIdentity struct {
	SignerID         string
	CertificateChain [][]byte
	Signer           crypto.Signer
	SignatureSchemes []tls.SignatureScheme
}

// TLSCertificate validates and adapts an identity for a Go TLS client.
// Android TV Remote v2 pairing requires an RSA public key for its pairing
// proof, independently of the TLS signature schemes supported by the signer.
func (i ClientIdentity) TLSCertificate() (tls.Certificate, error) {
	if strings.TrimSpace(i.SignerID) == "" || i.Signer == nil || len(i.CertificateChain) == 0 || len(i.CertificateChain) > 8 || len(i.SignatureSchemes) == 0 {
		return tls.Certificate{}, ErrIdentityInvalid
	}

	signerKey, ok := i.Signer.Public().(*rsa.PublicKey)
	if !ok || signerKey.N == nil || signerKey.N.BitLen() < 2048 || signerKey.E < 3 || signerKey.E%2 == 0 {
		return tls.Certificate{}, ErrIdentityInvalid
	}

	chain := make([][]byte, len(i.CertificateChain))
	var leaf *x509.Certificate
	var chainBytes int
	for index, der := range i.CertificateChain {
		chainBytes += len(der)
		if len(der) == 0 || len(der) > 1<<20 || chainBytes > 4<<20 {
			return tls.Certificate{}, ErrIdentityInvalid
		}
		copyDER := append([]byte(nil), der...)
		cert, err := x509.ParseCertificate(copyDER)
		if err != nil {
			return tls.Certificate{}, ErrIdentityInvalid
		}
		chain[index] = copyDER
		if index == 0 {
			leaf = cert
		}
	}
	leafKey, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok || leafKey.N.Cmp(signerKey.N) != 0 || leafKey.E != signerKey.E {
		return tls.Certificate{}, ErrIdentityInvalid
	}

	schemes := make([]tls.SignatureScheme, 0, len(i.SignatureSchemes))
	seen := make(map[tls.SignatureScheme]struct{}, len(i.SignatureSchemes))
	for _, scheme := range i.SignatureSchemes {
		if !rsaSignatureScheme(scheme) {
			return tls.Certificate{}, ErrIdentityInvalid
		}
		if _, ok := seen[scheme]; ok {
			return tls.Certificate{}, ErrIdentityInvalid
		}
		seen[scheme] = struct{}{}
		schemes = append(schemes, scheme)
	}

	return tls.Certificate{
		Certificate:                  chain,
		PrivateKey:                   i.Signer,
		SupportedSignatureAlgorithms: schemes,
		Leaf:                         leaf,
	}, nil
}

func rsaSignatureScheme(scheme tls.SignatureScheme) bool {
	switch scheme {
	case tls.PKCS1WithSHA256, tls.PKCS1WithSHA384, tls.PKCS1WithSHA512,
		tls.PSSWithSHA256, tls.PSSWithSHA384, tls.PSSWithSHA512:
		return true
	default:
		return false
	}
}

// PairingAuthorizer represents explicit user consent at the pairing boundary.
// It must only approve after the user deliberately starts pairing for the
// identified device and protocol.
type PairingAuthorizer interface {
	AuthorizePairing(ctx context.Context, deviceID, protocol string) error
}

// PendingClientIdentity is excluded from normal loads until Commit succeeds.
// Abort must remove the pending signer and its separately stored certificate
// chain. Implementations should make Commit and Abort idempotent.
type PendingClientIdentity interface {
	Identity() ClientIdentity
	Commit(ctx context.Context) error
	Abort(ctx context.Context) error
}

// ClientIdentityProvider stores certificate chains separately from signer
// private keys. Implementations must keep pending identities out of Load and
// remove committed and pending signer aliases and certificate metadata on
// deletion. Local deletion does not imply that the TV revoked its own trust
// record.
type ClientIdentityProvider interface {
	Load(ctx context.Context, deviceID, protocol string) (ClientIdentity, bool, error)
	BeginPairing(ctx context.Context, deviceID, protocol string) (PendingClientIdentity, error)
	Delete(ctx context.Context, deviceID, protocol string) error
	DeleteAllForDevice(ctx context.Context, deviceID string) error
}

// BeginClientPairing checks consent before asking a provider to create a
// pending signer. Provider errors are sanitized because platform APIs may
// include account or credential details.
func BeginClientPairing(ctx context.Context, provider ClientIdentityProvider, authorizer PairingAuthorizer, deviceID, protocol string) (PendingClientIdentity, error) {
	if provider == nil {
		return nil, ErrBackendUnavailable
	}
	k, err := checkKey(deviceID, protocol)
	if err != nil {
		return nil, err
	}
	if authorizer == nil {
		return nil, ErrPairingConsentRequired
	}
	if err := authorizer.AuthorizePairing(ctx, k.deviceID, k.protocol); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrPairingConsentDenied
	}
	pending, err := provider.BeginPairing(ctx, k.deviceID, k.protocol)
	if err != nil || pending == nil || ctx.Err() != nil {
		if pending != nil && pending.Abort(context.WithoutCancel(ctx)) != nil {
			return nil, ErrBackendFailed
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrBackendFailed
	}
	if _, err := pending.Identity().TLSCertificate(); err != nil {
		if pending.Abort(context.WithoutCancel(ctx)) != nil {
			return nil, ErrBackendFailed
		}
		return nil, ErrIdentityInvalid
	}
	return pending, nil
}

// LoadClientIdentity returns only committed identities and invalidates corrupt
// records. No private key is exported or converted to PEM.
func LoadClientIdentity(ctx context.Context, provider ClientIdentityProvider, deviceID, protocol string) (ClientIdentity, bool, error) {
	if provider == nil {
		return ClientIdentity{}, false, ErrBackendUnavailable
	}
	k, err := checkKey(deviceID, protocol)
	if err != nil {
		return ClientIdentity{}, false, err
	}
	identity, present, err := provider.Load(ctx, k.deviceID, k.protocol)
	if err != nil {
		if ctx.Err() != nil {
			return ClientIdentity{}, false, ctx.Err()
		}
		return ClientIdentity{}, false, ErrBackendFailed
	}
	if !present {
		return ClientIdentity{}, false, nil
	}
	if _, err := identity.TLSCertificate(); err != nil {
		if provider.Delete(context.WithoutCancel(ctx), k.deviceID, k.protocol) != nil {
			return ClientIdentity{}, false, ErrBackendFailed
		}
		return ClientIdentity{}, false, ErrIdentityInvalid
	}
	return identity, true, nil
}
