// Package credential holds CastUI's credential-provider infrastructure.
//
// It deliberately does NOT ship a persistent plaintext file store: a 0600
// file is not secure credential storage. PlatformBackend uses the
// freedesktop.org Secret Service on desktop Linux (secret_service_linux.go).
// Android/Termux and other platforms fail closed with ErrBackendUnavailable;
// no plaintext file or implicit memory fallback is provided. See
// docs/ADAPTERS.md §1 and docs/BLOCKERS.md §2.
//
// What ships here is the independent, protocol-agnostic boundary that
// pairing-capable adapters use:
//   - keys are (physical device ID, endpoint protocol), never display names;
//   - material never appears in state.json, device metadata, or logs;
//   - pairing writes/rotates material, connection authentication only reads
//     it, and live remote sessions never own the provider;
//   - device removal deletes every protocol's material for that identity.
//
// Memory is an ephemeral provider: it satisfies remote.CredentialProvider
// for one process lifetime (so LG pairing can be exercised within a run and
// tests can inject material) without pretending persistence is secure.
// Persistent (persistent.go) provides the injectable secure-backend boundary
// for platform keyring/Keychain/Credential Manager implementations; it has
// no plaintext fallback and requires an explicit Backend.
package credential

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/leonisauro/castui/internal/remote"
)

// ErrStoreUnavailable means no credential provider was configured for a
// pairing-capable adapter. It is distinct from "no credential stored yet"
// (which is Get returning present=false, err=nil).
var ErrStoreUnavailable = errors.New("credential: no hay almacén de credenciales configurado")

// ErrInvalidKey means an empty device ID or protocol was used as a key.
var ErrInvalidKey = errors.New("credential: clave de credencial inválida")

// key is the identity of one credential entry. Identity is the stable
// physical device ID (not a host or display name); material is per protocol
// because one TV can expose independent protocols with independent pairing.
type key struct {
	deviceID string
	protocol string
}

// Memory is a concurrency-safe, ephemeral CredentialProvider. It stores
// material in process memory only; nothing is written to disk. It is
// intentionally explicit about being non-persistent rather than a silent
// insecure file substitute.
type Memory struct {
	mu      sync.RWMutex
	entries map[key]string
}

// NewMemory returns an empty ephemeral credential provider.
func NewMemory() *Memory {
	return &Memory{entries: map[key]string{}}
}

func checkKey(deviceID, protocol string) (key, error) {
	deviceID = strings.TrimSpace(deviceID)
	protocol = strings.TrimSpace(protocol)
	if deviceID == "" || protocol == "" {
		return key{}, fmt.Errorf("%w: device=%q protocol=%q", ErrInvalidKey, deviceID, protocol)
	}
	return key{deviceID: deviceID, protocol: protocol}, nil
}

// Get returns the material stored for (deviceID, protocol). ("" , false, nil)
// means absent; ("", true, nil) is a stored empty value (callers decide
// whether that is corrupt material; LG rejects an empty client-key).
func (m *Memory) Get(deviceID, protocol string) (string, bool, error) {
	k, err := checkKey(deviceID, protocol)
	if err != nil {
		return "", false, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.entries[k]
	return v, ok, nil
}

// Put stores material, replacing any previous value. Material is never
// validated for content here: adapters own protocol validation, and the
// provider must not echo secrets in errors.
func (m *Memory) Put(deviceID, protocol, material string) error {
	k, err := checkKey(deviceID, protocol)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = map[key]string{}
	}
	m.entries[k] = material
	return nil
}

// Delete removes one entry. Deleting an absent entry is a no-op.
func (m *Memory) Delete(deviceID, protocol string) error {
	k, err := checkKey(deviceID, protocol)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, k)
	return nil
}

// DeleteAllForDevice removes every protocol's material for deviceID. Used by
// devicesvc on device removal/expiry so credentials never outlive identity.
func (m *Memory) DeleteAllForDevice(deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return fmt.Errorf("%w: device vacío", ErrInvalidKey)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.entries {
		if k.deviceID == deviceID {
			delete(m.entries, k)
		}
	}
	return nil
}

// CleanupHook adapts providers to devicesvc's per-device cleanup hook. A nil
// provider set yields a nil hook (no credential store wired). The hook only
// receives the device ID and returns a generic error if any backend deletion
// fails; provider error details are never exposed.
func CleanupHook(p remote.CredentialProvider, identities ...ClientIdentityProvider) func(string) error {
	hasIdentityProvider := false
	for _, identityProvider := range identities {
		if identityProvider != nil {
			hasIdentityProvider = true
			break
		}
	}
	if p == nil && !hasIdentityProvider {
		return nil
	}
	return func(deviceID string) error {
		failed := false
		if p != nil {
			if p.DeleteAllForDevice(deviceID) != nil {
				failed = true
			}
		}
		for _, identityProvider := range identities {
			if identityProvider != nil && identityProvider.DeleteAllForDevice(context.Background(), deviceID) != nil {
				failed = true
			}
		}
		if failed {
			return ErrBackendFailed
		}
		return nil
	}
}

var _ remote.CredentialProvider = (*Memory)(nil)
