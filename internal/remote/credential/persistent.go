package credential

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/leonisauro/castui/internal/remote"
)

// Persistent credential-provider boundary.
//
// The platform backend is selected by OS build tags: desktop Linux uses the
// freedesktop.org Secret Service (`secret_service_linux.go`), Android/Termux
// and unsupported platforms fail closed (`platform_android.go` and
// `platform_other.go`). Any backend that implements OS-protected secret
// storage can be injected, and then LG/other adapters persist pairing
// material without changing adapter code.
//
// A plaintext file is deliberately not an implementation of Backend, and
// Persistent has no fallback to Memory or to disk: if the backend is absent
// or fails, operations fail honestly (ErrBackendUnavailable /
// ErrBackendFailed).
// Backend errors are never echoed because a platform keyring error could
// include account or secret-bearing detail; only generic sentinels escape.
//
// Secrets themselves are never written by this package to logs, state.json,
// errors or device metadata: they travel only between adapter, Persistent
// and the injected Backend.

// ServiceName is the service/namespace passed to Backend implementations.
const ServiceName = "castui-credentials"

var (
	// ErrBackendUnavailable means no secure backend was configured.
	ErrBackendUnavailable = errors.New("credential: backend de almacenamiento seguro no disponible")
	// ErrBackendFailed means the configured backend failed an operation.
	// The underlying cause is intentionally not wrapped to avoid leaking
	// secrets or account details through platform error strings.
	ErrBackendFailed = errors.New("credential: falló la operación del backend de credenciales")
)

// Backend is the narrow platform secure-storage boundary. Implementations
// MUST store secrets in OS-protected storage (Secret Service/KWallet, macOS
// Keychain, Windows Credential Manager, or an explicitly accepted encrypted
// store) and MUST NOT be a plaintext file. Get/Delete of an absent entry
// return present=false / nil error (Delete absent is a no-op). List returns
// the account names stored under service; account names are opaque strings
// produced by Persistent.
type Backend interface {
	Get(service, account string) (secret string, present bool, err error)
	Put(service, account, secret string) error
	Delete(service, account string) error
	List(service string) (accounts []string, err error)
}

// Persistent adapts a secure Backend to remote.CredentialProvider. All
// backend calls are serialized so concurrent pairing/cleanup cannot race
// within one process. It never falls back to an insecure store.
type Persistent struct {
	mu      sync.Mutex
	backend Backend
	service string
}

// NewPersistent builds a persistent provider over backend. A nil backend is
// an explicit ErrBackendUnavailable, never a silent fallback.
func NewPersistent(backend Backend) (*Persistent, error) {
	if backend == nil {
		return nil, ErrBackendUnavailable
	}
	return &Persistent{backend: backend, service: ServiceName}, nil
}

// encodeAccount maps (deviceID, protocol) to a reversible opaque account
// name safe for keyring backends. Length-prefixing avoids delimiter
// ambiguity for IDs containing any punctuation.
func encodeAccount(deviceID, protocol string) string {
	buf := make([]byte, 4+len(deviceID)+len(protocol))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(deviceID)))
	copy(buf[4:], deviceID)
	copy(buf[4+len(deviceID):], protocol)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func decodeAccount(account string) (deviceID, protocol string, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(account)
	if err != nil || len(raw) < 4 {
		return "", "", false
	}
	n := int(binary.BigEndian.Uint32(raw[:4]))
	if n <= 0 || n > len(raw)-4 {
		return "", "", false
	}
	deviceID = string(raw[4 : 4+n])
	protocol = string(raw[4+n:])
	if strings.TrimSpace(deviceID) == "" || strings.TrimSpace(protocol) == "" {
		return "", "", false
	}
	return deviceID, protocol, true
}

func (p *Persistent) Get(deviceID, protocol string) (string, bool, error) {
	k, err := checkKey(deviceID, protocol)
	if err != nil {
		return "", false, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok, err := p.backend.Get(p.service, encodeAccount(k.deviceID, k.protocol))
	if err != nil {
		return "", false, fmt.Errorf("%w: lectura", ErrBackendFailed)
	}
	return v, ok, nil
}

func (p *Persistent) Put(deviceID, protocol, material string) error {
	k, err := checkKey(deviceID, protocol)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.backend.Put(p.service, encodeAccount(k.deviceID, k.protocol), material); err != nil {
		return fmt.Errorf("%w: escritura", ErrBackendFailed)
	}
	return nil
}

func (p *Persistent) Delete(deviceID, protocol string) error {
	k, err := checkKey(deviceID, protocol)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.backend.Delete(p.service, encodeAccount(k.deviceID, k.protocol)); err != nil {
		return fmt.Errorf("%w: borrado", ErrBackendFailed)
	}
	return nil
}

func (p *Persistent) DeleteAllForDevice(deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return fmt.Errorf("%w: device vacío", ErrInvalidKey)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	accounts, err := p.backend.List(p.service)
	if err != nil {
		return fmt.Errorf("%w: listado", ErrBackendFailed)
	}
	failed := false
	for _, account := range accounts {
		dev, _, ok := decodeAccount(account)
		if !ok || dev != deviceID {
			continue
		}
		if err := p.backend.Delete(p.service, account); err != nil {
			failed = true
		}
	}
	if failed {
		return fmt.Errorf("%w: borrado", ErrBackendFailed)
	}
	return nil
}

var _ remote.CredentialProvider = (*Persistent)(nil)
