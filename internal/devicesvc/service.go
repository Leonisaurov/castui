// Package devicesvc is the composition-level device service: it owns
// physical devices, their remote sessions and (existing) streaming
// sessions, and routes commands strictly by capability kind.
//
// Independence invariant (docs/architecture.md):
//   - A remote command is routed only to a remote.Session. It can never
//     fall through to a Cast/streaming session, even when both belong to
//     the same physical device.
//   - A streaming session is created/destroyed independently; closing it
//     never closes a remote session, and vice versa.
//   - Multiple physical devices coexist; there is no global "the TV".
//
// Cast streaming stays in internal/cast + internal/tui's Session; this
// service does not reimplement it. It only guarantees the two lifecycles
// are separate and keyed by stable physical-device identity.
//
// Connector selection is protocol-keyed: New takes a map from remote
// endpoint protocol (e.g. "roku-ecp") to the connector that opens sessions
// for it. A missing protocol is an explicit ErrUnsupported, never a guess
// at another adapter.
package devicesvc

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

// RemoteConnector opens a remote session for one capability endpoint.
type RemoteConnector func(ctx context.Context, deviceID string, ep device.Endpoint) (remote.Session, error)

// CredentialProviderForDevice is invoked when a device record is removed or
// explicitly forgotten (Remove / ForgetDevice / ExpireOlderThan) so
// per-device pairing material never outlives the identity it belongs to.
// Optional (nil = no-op). It must
// be safe to call without holding the service lock, must never log material,
// and should return a generic error if credentials may remain.
type CredentialProviderForDevice func(deviceID string) error

// connectorFunc adapts a plain RemoteConnector func to remote.Connector
// so any connector can be registered as an object (and, when the object
// also implements remote.Pairer, pairing is reachable via PairRemote).
type connectorFunc struct {
	fn RemoteConnector
}

func (c connectorFunc) Connect(ctx context.Context, deviceID string, host string, port int) (remote.Session, error) {
	if c.fn == nil {
		return nil, remote.Unsupported("", remote.CmdUp)
	}
	return c.fn(ctx, deviceID, device.Endpoint{Host: host, Port: port})
}

type remoteKey struct {
	deviceID string
	protocol string
}

type removalState uint8

const (
	removalInProgress removalState = iota + 1
	removalNeedsRetry
)

type pairingOperation struct {
	service    *Service
	id         uint64
	deviceID   string
	protocol   string
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	mu         sync.Mutex
	session    remote.PairSession
	starting   bool
	finish     bool
	closing    bool
	finished   bool
	closeOnce  sync.Once
	closeErr   error
	finishOnce sync.Once
}

func (op *pairingOperation) callContext(ctx context.Context) (context.Context, context.CancelFunc, func() bool) {
	callCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(op.ctx, cancel)
	if op.ctx.Err() != nil {
		cancel()
	}
	return callCtx, cancel, stop
}

func (op *pairingOperation) attachSession(session remote.PairSession) error {
	op.mu.Lock()
	op.starting = false
	if op.closing || op.finished {
		op.mu.Unlock()
		closeErr := session.Close()
		op.finishOperation()
		if closeErr != nil {
			return errors.Join(context.Canceled, closeErr)
		}
		return context.Canceled
	}
	op.session = session
	op.mu.Unlock()
	return nil
}

func (op *pairingOperation) closeSession() error {
	op.mu.Lock()
	session := op.session
	op.mu.Unlock()
	if session == nil {
		return nil
	}
	op.closeOnce.Do(func() { op.closeErr = session.Close() })
	return op.closeErr
}

func (op *pairingOperation) finishOperation() {
	op.finishOnce.Do(func() {
		op.mu.Lock()
		op.finished = true
		op.mu.Unlock()
		op.service.unregisterPairingOperation(op)
		close(op.done)
	})
}

func (op *pairingOperation) cancelAndWait() error {
	op.mu.Lock()
	if op.finished {
		op.mu.Unlock()
		<-op.done
		return op.closeErr
	}
	op.closing = true
	active := op.starting || op.finish
	op.mu.Unlock()
	op.cancel()
	if active {
		<-op.done
		return op.closeErr
	}
	closeErr := op.closeSession()
	op.finishOperation()
	<-op.done
	return closeErr
}

type trackedPairSession struct{ op *pairingOperation }

func (p *trackedPairSession) Finish(ctx context.Context, input map[string]string) error {
	op := p.op
	op.mu.Lock()
	if op.closing || op.finished || op.starting || op.finish {
		op.mu.Unlock()
		return remote.ErrNotConnected
	}
	op.finish = true
	session := op.session
	op.mu.Unlock()
	if session == nil {
		op.mu.Lock()
		op.finish = false
		op.mu.Unlock()
		op.finishOperation()
		return remote.ErrNotConnected
	}
	callCtx, cancel, stop := op.callContext(ctx)
	err := session.Finish(callCtx, input)
	stop()
	cancel()
	if closeErr := op.closeSession(); closeErr != nil {
		if err == nil {
			err = closeErr
		} else {
			err = errors.Join(err, closeErr)
		}
	}
	op.cancel()
	op.mu.Lock()
	op.finish = false
	op.mu.Unlock()
	op.finishOperation()
	return err
}

func (p *trackedPairSession) Close() error { return p.op.cancelAndWait() }

// Service is the process-wide (injected, not global-variable) registry of
// physical devices and their autonomous remote sessions. One physical
// device may have several independent remote sessions (one per transport
// protocol); selected records which transport the default API targets.
type Service struct {
	mu                        sync.Mutex
	debugf                    func(format string, args ...any)  // optional; internal close failures are logged here, never discarded
	devices                   map[string]*device.PhysicalDevice // by stable ID
	remotes                   map[remoteKey]remote.Session      // by (stable ID, protocol), remote-only
	remoteEp                  map[remoteKey]device.Endpoint     // endpoint each open remote session targets
	selected                  map[string]string                 // deviceID -> selected protocol for default API
	connectors                map[string]remote.Connector       // by remote endpoint protocol
	creds                     CredentialProviderForDevice       // optional; nil = no credential store wired
	cleanupJournal            CredentialCleanupJournal
	cleanupJournalReady       bool
	cleanupJournalUnavailable bool
	pairingOps                map[uint64]*pairingOperation // active sync and interactive pair operations
	nextPairing               uint64
	removing                  map[string]removalState
	closed                    bool
	lastCloseErr              error
}

// New returns a Service using conn for remote sessions, keyed by endpoint
// protocol ("roku-ecp", future: "androidtv-adb", ...). An empty/nil map
// means remote control is unavailable; streaming still works. Additional
// connectors can be registered later with RegisterConnector.
func New(connectors map[string]RemoteConnector) *Service {
	cp := make(map[string]remote.Connector, len(connectors))
	for k, v := range connectors {
		if v != nil {
			cp[k] = connectorFunc{fn: v}
		}
	}
	return &Service{
		devices:    map[string]*device.PhysicalDevice{},
		remotes:    map[remoteKey]remote.Session{},
		remoteEp:   map[remoteKey]device.Endpoint{},
		selected:   map[string]string{},
		connectors: cp,
		pairingOps: map[uint64]*pairingOperation{},
		removing:   map[string]removalState{},
	}
}

func (s *Service) beginPairingOperation(ctx context.Context, deviceID, protocol string) (*pairingOperation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, remote.ErrNotConnected
	}
	if s.removing[deviceID] != 0 {
		return nil, fmt.Errorf("%w: dispositivo en proceso de eliminación", remote.ErrInvalid)
	}
	if _, ok := s.devices[deviceID]; !ok {
		return nil, fmt.Errorf("%w: dispositivo no registrado", remote.ErrInvalid)
	}
	if s.pairingOps == nil {
		s.pairingOps = make(map[uint64]*pairingOperation)
	}
	s.nextPairing++
	opCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	op := &pairingOperation{
		service: s, id: s.nextPairing, deviceID: deviceID, protocol: protocol,
		ctx: opCtx, cancel: cancel, done: make(chan struct{}), starting: true,
	}
	s.pairingOps[op.id] = op
	return op, nil
}

func (s *Service) unregisterPairingOperation(op *pairingOperation) {
	s.mu.Lock()
	if s.pairingOps[op.id] == op {
		delete(s.pairingOps, op.id)
	}
	s.mu.Unlock()
}

func (s *Service) pairingOperationsLocked(deviceID string) []*pairingOperation {
	var operations []*pairingOperation
	for _, op := range s.pairingOps {
		if deviceID == "" || op.deviceID == deviceID {
			operations = append(operations, op)
		}
	}
	sort.Slice(operations, func(i, j int) bool { return operations[i].id < operations[j].id })
	return operations
}

func (s *Service) finishRemoval(deviceID string, cleanupFailed bool) {
	s.mu.Lock()
	if cleanupFailed {
		s.removing[deviceID] = removalNeedsRetry
	} else {
		delete(s.removing, deviceID)
	}
	s.mu.Unlock()
}

// cloneDevice deep-copies via the model's single Clone rule.
func cloneDevice(d device.PhysicalDevice) device.PhysicalDevice { return d.Clone() }

// hardwareIDOf returns the protocol-independent hardware identifier
// published in metadata, if any (see device.HardwareIDMetadataKey).
func hardwareIDOf(d device.PhysicalDevice) string {
	if d.HardwareID != "" {
		return d.HardwareID
	}
	if d.Metadata != nil {
		return d.Metadata[device.HardwareIDMetadataKey]
	}
	for _, c := range d.Capabilities {
		if c.Metadata != nil && c.Metadata[device.HardwareIDMetadataKey] != "" {
			return c.Metadata[device.HardwareIDMetadataKey]
		}
	}
	return ""
}

// Register upserts a physical device observation. It never opens sessions;
// if a re-registration changes the endpoint an open remote session targets,
// that session is closed (it must not keep talking to a stale endpoint).
//
// Reconciliation (conservative, see docs/architecture.md §2.1): an
// observation merges into an EXISTING record only when identity evidence
// matches — same ID, or a shared hardware identifier
// (HardwareIDMetadataKey) actually provided by the protocol. Name, model,
// manufacturer and IP/endpoint host never merge records, and there is no
// provisional→persistent promotion: a provisional (endpoint-derived)
// record is never merged into a persistent record on host evidence alone,
// because two physical devices can share or reuse an IP address. A
// provisional record therefore stays a separate, distinguishable record
// until a protocol supplies real shared hardware evidence; the persistent
// ID is authoritative and wins when both exist. Cross-protocol records
// without shared hardware evidence stay separate devices (documented
// limitation — see docs/architecture.md for the production producers that
// currently do and do not supply hardware_id), never guessed together.
//
// On a successful merge the returned value is a copy; callers must not
// retain pointers into service state.
func (s *Service) Register(dev device.PhysicalDevice) (*device.PhysicalDevice, error) {
	if err := dev.Validate(); err != nil {
		return nil, err
	}
	obs := cloneDevice(dev)
	if obs.IdentityKind == "" {
		obs.IdentityKind = device.IDKindOf(obs.ID)
	}

	s.mu.Lock()
	if s.cleanupJournalUnavailable || (s.cleanupJournal != nil && !s.cleanupJournalReady) || s.removing[obs.ID] != 0 {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: dispositivo en proceso de eliminación", remote.ErrInvalid)
	}
	if s.devices == nil {
		s.devices = map[string]*device.PhysicalDevice{}
	}
	if s.remotes == nil {
		s.remotes = map[remoteKey]remote.Session{}
	}

	// Same-ID merge. Capture the post-merge remote endpoint as an
	// immutable snapshot while still holding mu; nothing mutable escapes.
	if cur, ok := s.devices[obs.ID]; ok {
		s.mergeInto(cur, obs)
		cp := cloneDevice(*cur)
		ep, hasEp := remoteEndpointSnapshot(cur)
		s.mu.Unlock()
		s.evictStaleRemote(obs.ID, ep, hasEp)
		return &cp, nil
	}

	// Cross-protocol reconciliation by shared hardware identifier only:
	// real cross-protocol evidence, never host/name/model. When a
	// persistent observation reconciles with a provisional record this
	// way, the persistent ID becomes the record key (persistent
	// identifiers are authoritative) and any session open under the old
	// provisional ID is closed below — a session is never moved across
	// an identity change, because its immutable DeviceID would no
	// longer match the new key.
	if hw := hardwareIDOf(obs); hw != "" {
		// Deterministic candidate order: map iteration order must never
		// decide which record a hardware-ID observation merges into.
		candidates := make([]string, 0, len(s.devices))
		for id := range s.devices {
			candidates = append(candidates, id)
		}
		sort.Strings(candidates)
		for _, id := range candidates {
			cur := s.devices[id]
			if cur != nil && hardwareIDOf(*cur) == hw && s.removing[id] != 0 {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: identidad coincidente en proceso de eliminación", remote.ErrInvalid)
			}
		}
		for _, id := range candidates {
			cur := s.devices[id]
			if hardwareIDOf(*cur) == hw {
				if cur.Provisional() && obs.Kind() == device.IdentityPersistent && id != obs.ID {
					merged := cloneDevice(*cur)
					merged.ID = obs.ID
					merged.IdentityKind = device.IdentityPersistent
					s.mergeInto(&merged, obs)
					delete(s.devices, id)
					s.devices[obs.ID] = &merged
					cp := cloneDevice(merged)
					ep, hasEp := remoteEndpointSnapshot(&merged)
					s.mu.Unlock()
					if err := s.CloseRemote(id); err != nil {
						s.logf("REMOTE identity-change close dev=%s: %v", id, err)
					} // never move a session across identities
					s.evictStaleRemote(obs.ID, ep, hasEp)
					return &cp, nil
				}
				s.mergeInto(cur, obs)
				cp := cloneDevice(*cur)
				ep, hasEp := remoteEndpointSnapshot(cur)
				s.mu.Unlock()
				s.evictStaleRemote(id, ep, hasEp)
				return &cp, nil
			}
		}
	}

	if obs.LastSeen.IsZero() {
		obs.LastSeen = time.Now()
	}
	s.devices[obs.ID] = &obs
	cp := cloneDevice(obs)
	s.mu.Unlock()
	return &cp, nil
}

// RegisterObservation registers one discovery observation through the
// same conservative reconciliation as Register, additionally stamping
// source provenance and observation time onto the stored record:
//   - Source is recorded in device metadata ("discovery_source") as the
//     last mechanism that observed it (provenance, never identity);
//   - ObservedAt (when present) becomes each capability's endpoint
//     freshness, so per-endpoint expiry reflects when a source actually
//     saw that endpoint, not when some other source re-registered;
//   - LastSeen uses the observation time when provided.
//
// Duplicate observations (same device, same or different sources) merge
// deterministically via Register's rules; concurrent registrations are
// serialized by the service lock.
func (s *Service) RegisterObservation(obs device.Observation) (*device.PhysicalDevice, error) {
	// Clone first: stamping ObservedAt/Source below mutates slices and
	// maps that belong to the caller (CollectSources result slots,
	// discovery adapters); the service must never alias caller state.
	dev := obs.Device.Clone()
	if obs.ObservedAt.IsZero() && len(dev.Capabilities) > 0 {
		// Keep producers' own ObservedAt where set; otherwise the
		// registry merge stamps freshness at merge time.
	} else if !obs.ObservedAt.IsZero() {
		for i := range dev.Capabilities {
			dev.Capabilities[i].ObservedAt = obs.ObservedAt
		}
		dev.LastSeen = obs.ObservedAt
	}
	if obs.Source != "" {
		if dev.Metadata == nil {
			dev.Metadata = map[string]string{}
		} else {
			m := make(map[string]string, len(dev.Metadata)+1)
			for k, v := range dev.Metadata {
				m[k] = v
			}
			dev.Metadata = m
		}
		dev.Metadata["discovery_source"] = obs.Source
	}
	return s.Register(dev)
}

// cloneCap copies one capability's metadata map (the model's Clone
// handles whole devices; MergeObserved callers need per-cap copies).
func cloneCap(c device.EndpointCapability) device.EndpointCapability {
	if c.Metadata != nil {
		m := make(map[string]string, len(c.Metadata))
		for k, v := range c.Metadata {
			m[k] = v
		}
		c.Metadata = m
	}
	return c
}

// mergeInto folds obs into cur (mu held): identity fields prefer the
// observation, capabilities merge via MergeObserved (monotonic within
// an endpoint, re-verifying on endpoint change), metadata unions
// (observation keys overwrite; absence never deletes evidence such as
// hardware_id), persistent identity kind wins.
func (s *Service) mergeInto(cur *device.PhysicalDevice, obs device.PhysicalDevice) {
	for k, v := range obs.Metadata {
		if cur.Metadata == nil {
			cur.Metadata = map[string]string{}
		}
		cur.Metadata[k] = v
	}
	for _, c := range obs.Capabilities {
		cur.MergeObserved(cloneCap(c))
	}
	if obs.DisplayName != "" {
		cur.DisplayName = obs.DisplayName
	}
	if obs.Model != "" {
		cur.Model = obs.Model
	}
	if obs.Manufacturer != "" {
		cur.Manufacturer = obs.Manufacturer
	}
	if obs.Type != "" && obs.Type != device.TypeUnknown {
		cur.Type = obs.Type
	}
	if obs.HardwareID != "" {
		cur.HardwareID = obs.HardwareID
	}
	if obs.Kind() == device.IdentityPersistent {
		cur.IdentityKind = device.IdentityPersistent
	}
	if !obs.LastSeen.IsZero() {
		cur.LastSeen = obs.LastSeen
	}
}

// remoteEndpointSnapshot captures cur's remote endpoint capability as an
// immutable value. Must be called with mu held; the result is safe to use
// after unlocking — no mutable service state escapes.
func remoteEndpointSnapshot(cur *device.PhysicalDevice) (device.EndpointCapability, bool) {
	if cur == nil {
		return device.EndpointCapability{}, false
	}
	ep, ok := cur.RemoteEndpoint()
	if !ok {
		return device.EndpointCapability{}, false
	}
	return cloneCap(ep), true
}

// evictStaleRemote closes an open remote session whose target endpoint no
// longer matches the endpoint snapshot captured under mu at merge time.
// It takes values only: no pointer into service state, so a concurrent
// registration/endpoint update cannot change the cleanup decision midway.
func (s *Service) evictStaleRemote(deviceID string, ep device.EndpointCapability, hasEp bool) {
	s.mu.Lock()
	dev, hasDev := s.devices[deviceID]
	var toClose []remoteKey
	var sessions []remote.Session
	if hasDev {
		for key := range s.remotes {
			if key.deviceID != deviceID {
				continue
			}
			curEp, ok := dev.RemoteEndpointFor(key.protocol)
			stale := !ok || curEp.Endpoint != s.remoteEp[key] ||
				(!hasEp && key.protocol == ep.Protocol)
			if hasEp && key.protocol == ep.Protocol && curEp.Endpoint != ep.Endpoint {
				stale = true
			}
			if stale {
				toClose = append(toClose, key)
			}
		}
		for _, key := range toClose {
			sessions = append(sessions, s.remotes[key])
			delete(s.remotes, key)
			delete(s.remoteEp, key)
			if s.selected[deviceID] == key.protocol {
				delete(s.selected, deviceID)
			}
		}
	}
	s.mu.Unlock()
	for _, sess := range sessions {
		s.closeSession(sess, "stale endpoint eviction")
	}
}

// RegisterConnector adds (or replaces) the connector object for one
// endpoint protocol. It is the explicit extension point for manufacturer
// adapters: the composition root registers each protocol once; reopening
// an already open session is unaffected (existing sessions keep their
// session object). Registering an empty protocol or a nil connector is
// rejected rather than silently ignored. A connector that also
// implements remote.Pairer becomes reachable via PairRemote under the
// same protocol key; a plain RemoteConnector func can be adapted with
// ConnectorFuncFor, or registered via New's map (no pairing then).
func (s *Service) RegisterConnector(protocol string, conn remote.Connector) error {
	if protocol == "" {
		return fmt.Errorf("%w: protocolo vacío", remote.ErrInvalid)
	}
	if conn == nil {
		return fmt.Errorf("%w: conector nulo para %s", remote.ErrInvalid, protocol)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connectors == nil {
		s.connectors = map[string]remote.Connector{}
	}
	s.connectors[protocol] = conn
	return nil
}

// ConnectorFuncFor adapts a plain RemoteConnector func to a
// remote.Connector object for RegisterConnector.
func ConnectorFuncFor(fn RemoteConnector) remote.Connector {
	return connectorFunc{fn: fn}
}

// SetDebugf installs the service logger (optional). Internal close
// failures (session eviction, stale-session replacement, duplicate-open
// races) are reported here instead of being discarded.
func (s *Service) SetDebugf(fn func(format string, args ...any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.debugf = fn
}

func (s *Service) logf(format string, args ...any) {
	s.mu.Lock()
	fn := s.debugf
	s.mu.Unlock()
	if fn != nil {
		fn(format, args...)
	}
}

// closeSession closes a session the service decided to discard and logs
// any failure (the close decision itself never fails the caller).
func (s *Service) closeSession(sess remote.Session, why string) {
	if sess == nil {
		return
	}
	if err := sess.Close(); err != nil {
		s.logf("REMOTE close (%s) session=%s: %v", why, sess.DeviceID(), err)
	}
}

// SetCredentialCleanup installs the credential-provider cleanup hook
// invoked on device removal (nil clears it). The hook receives only the
// device ID — never material — and runs outside the service lock. A failure
// is reported through the optional service logger without error details.
func (s *Service) SetCredentialCleanup(fn CredentialProviderForDevice) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.creds = fn
}

// SetCredentialCleanupJournal installs the durable device-scoped retry store.
// It must be configured before devices are registered and recovery is run.
func (s *Service) SetCredentialCleanupJournal(journal CredentialCleanupJournal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupJournal = journal
	s.cleanupJournalReady = journal == nil
	s.cleanupJournalUnavailable = false
}

// RecoverCredentialCleanup retries committed cleanup markers. Call it after
// installing the cleanup hook and before registering discovered devices.
func (s *Service) RecoverCredentialCleanup() error {
	s.mu.Lock()
	journal := s.cleanupJournal
	s.mu.Unlock()
	if journal == nil {
		s.mu.Lock()
		s.cleanupJournalReady = true
		s.cleanupJournalUnavailable = false
		s.mu.Unlock()
		return nil
	}
	pending, err := journal.Pending()
	if err != nil {
		s.mu.Lock()
		s.cleanupJournalReady = false
		s.cleanupJournalUnavailable = true
		s.mu.Unlock()
		s.logf("REMOTE credential cleanup journal unavailable; device registration blocked")
		return ErrCredentialCleanupJournal
	}
	s.mu.Lock()
	s.cleanupJournalReady = true
	s.cleanupJournalUnavailable = false
	for _, deviceID := range pending {
		if s.removing[deviceID] == 0 {
			s.removing[deviceID] = removalNeedsRetry
		}
	}
	if len(pending) == 0 {
		s.mu.Unlock()
		return nil
	}
	if s.creds == nil {
		s.mu.Unlock()
		s.logf("REMOTE credential cleanup backend unavailable; credentials may remain")
		return ErrCredentialCleanupPending
	}
	s.mu.Unlock()

	failed := false
	for _, deviceID := range pending {
		s.mu.Lock()
		if s.removing[deviceID] != removalNeedsRetry {
			s.mu.Unlock()
			continue
		}
		s.removing[deviceID] = removalInProgress
		s.mu.Unlock()
		cleanupFailed := s.runCredentialCleanup(deviceID, true)
		s.finishRemoval(deviceID, cleanupFailed)
		failed = failed || cleanupFailed
	}
	if failed {
		return ErrCredentialCleanupPending
	}
	return nil
}

func (s *Service) runCredentialCleanup(deviceID string, retry bool) bool {
	s.mu.Lock()
	hook, journal := s.creds, s.cleanupJournal
	s.mu.Unlock()
	if hook == nil {
		if retry {
			s.logf("REMOTE credential cleanup backend unavailable for dev=%q; credentials may remain", deviceID)
		}
		return retry
	}
	if !s.markCredentialCleanupPending(deviceID, hook, journal) {
		return true
	}
	if hook(deviceID) != nil {
		s.logf("REMOTE credential cleanup failed for dev=%q; credentials may remain", deviceID)
		return true
	}
	if journal != nil && journal.Complete(deviceID) != nil {
		s.logf("REMOTE credential cleanup journal completion failed for dev=%q; credentials may remain", deviceID)
		return true
	}
	return false
}

func (s *Service) markCredentialCleanupPending(deviceID string, hook CredentialProviderForDevice, journal CredentialCleanupJournal) bool {
	if hook == nil || journal == nil {
		return true
	}
	if journal.MarkPending(deviceID) != nil {
		s.logf("REMOTE credential cleanup journal write failed for dev=%q; credentials may remain", deviceID)
		return false
	}
	return true
}

// protocolRank defines the deterministic automatic transport preference.
// Conventional native remote control outranks advanced/debug transports.
func protocolRank(protocol string) int {
	switch protocol {
	case "androidtv-remote-v2":
		return 0
	case "roku-ecp":
		return 10
	case "androidtv-adb":
		return 20
	case "lg-ssap":
		return 30
	default:
		return 50
	}
}

// selectRemoteProtocol implements deterministic automatic transport
// selection: verified endpoints with a registered connector win, then
// protocolRank, then protocol name. It never guesses at a missing adapter.
func (s *Service) selectRemoteProtocol(dev *device.PhysicalDevice) string {
	if dev == nil {
		return ""
	}
	type cand struct {
		protocol string
		verified bool
		rank     int
	}
	var cands []cand
	for _, ep := range dev.RemoteEndpoints() {
		if s.connectors[ep.Protocol] == nil {
			continue
		}
		cands = append(cands, cand{protocol: ep.Protocol, verified: ep.Verified, rank: protocolRank(ep.Protocol)})
	}
	if len(cands) == 0 {
		return ""
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].verified != cands[j].verified {
			return cands[i].verified
		}
		if cands[i].rank != cands[j].rank {
			return cands[i].rank < cands[j].rank
		}
		return cands[i].protocol < cands[j].protocol
	})
	return cands[0].protocol
}

// VerifyRemote performs an explicit, non-session endpoint verification for
// the device's preferred remote transport. Use VerifyRemoteTransport to
// verify a specific transport explicitly.
func (s *Service) VerifyRemote(ctx context.Context, deviceID string) (*device.PhysicalDevice, error) {
	s.mu.Lock()
	dev, ok := s.devices[deviceID]
	protocol := ""
	if ok {
		protocol = s.selected[deviceID]
		if protocol == "" {
			protocol = s.selectRemoteProtocol(dev)
		}
		if _, has := dev.RemoteEndpointFor(protocol); !has {
			if first, has2 := dev.RemoteEndpoint(); has2 {
				protocol = first.Protocol
			}
		}
	}
	s.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("devicesvc: dispositivo %q no registrado", deviceID)
	}
	return s.VerifyRemoteTransport(ctx, deviceID, protocol)
}

// VerifyRemoteTransport verifies one specific transport endpoint. It marks
// only that protocol+kind+endpoint capability verified and records a
// protocol persistent ID when returned. ErrAuthRequired still identifies
// the endpoint as the protocol's device so pairing can proceed.
func (s *Service) VerifyRemoteTransport(ctx context.Context, deviceID string, protocol string) (*device.PhysicalDevice, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, &remote.KindError{Kind: "not_connected", Protocol: protocol,
			Err: fmt.Errorf("%w: service cerrado", remote.ErrNotConnected)}
	}
	dev, ok := s.devices[deviceID]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("devicesvc: dispositivo %q no registrado", deviceID)
	}
	snapshot := cloneDevice(*dev)
	var ep device.EndpointCapability
	var hasCap bool
	if protocol != "" {
		ep, hasCap = snapshot.RemoteEndpointFor(protocol)
	} else {
		ep, hasCap = snapshot.RemoteEndpoint()
		protocol = ep.Protocol
	}
	if !hasCap {
		s.mu.Unlock()
		return nil, remote.Unsupported(protocol, remote.CmdUp)
	}
	if ep.Verified {
		s.mu.Unlock()
		return &snapshot, nil
	}
	conn := s.connectors[ep.Protocol]
	s.mu.Unlock()

	verifier, ok := conn.(remote.EndpointVerifier)
	if !ok || conn == nil {
		return nil, remote.Unverified(ep.Protocol)
	}
	persistentID, verr := verifier.VerifyEndpoint(ctx, ep.Endpoint.Host, ep.Endpoint.Port)
	if verr != nil && !errors.Is(verr, remote.ErrAuthRequired) {
		return nil, verr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	persistentID = strings.TrimSpace(persistentID)
	if verr == nil && persistentID != "" && strings.HasPrefix(deviceID, ep.Protocol+":") && !device.IsProvisionalID(deviceID) {
		if device.StableID(ep.Protocol, persistentID, ep.Endpoint.Host) != deviceID {
			return nil, &remote.KindError{Kind: "invalid", Protocol: ep.Protocol,
				Err: fmt.Errorf("%w: el endpoint responde con una identidad persistente distinta", remote.ErrInvalid)}
		}
	}
	now := time.Now()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, &remote.KindError{Kind: "not_connected", Protocol: ep.Protocol,
			Err: fmt.Errorf("%w: service cerrado", remote.ErrNotConnected)}
	}
	cur, ok := s.devices[deviceID]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("devicesvc: dispositivo %q no registrado", deviceID)
	}
	curEp, hasNow := cur.RemoteEndpointFor(ep.Protocol)
	if !hasNow || curEp.Protocol != ep.Protocol || curEp.Endpoint != ep.Endpoint {
		s.mu.Unlock()
		return nil, &remote.KindError{Kind: "invalid", Protocol: ep.Protocol,
			Err: fmt.Errorf("%w: el endpoint cambió durante la verificación", remote.ErrInvalid)}
	}
	marked := false
	for i := range cur.Capabilities {
		c := &cur.Capabilities[i]
		if c.Protocol != ep.Protocol || c.Kind != ep.Kind || c.Endpoint != ep.Endpoint {
			continue
		}
		c.Verified = true
		c.ObservedAt = now
		if persistentID != "" {
			if c.Metadata == nil {
				c.Metadata = map[string]string{}
			}
			c.Metadata[device.SerialMetadataKey] = persistentID
		}
		marked = true
		break
	}
	if !marked {
		s.mu.Unlock()
		return nil, remote.Unverified(ep.Protocol)
	}
	cur.LastSeen = now
	cp := cloneDevice(*cur)
	s.mu.Unlock()
	if verr != nil {
		return nil, verr
	}
	return &cp, nil
}

// pairTarget snapshots the pairing endpoint + connector for the selected
// (or explicitly requested) remote transport, outside the service lock.
func (s *Service) pairTarget(deviceID string, protocol string) (device.EndpointCapability, remote.Connector, error) {
	s.mu.Lock()
	dev, ok := s.devices[deviceID]
	var snapshot device.PhysicalDevice
	if ok {
		snapshot = cloneDevice(*dev)
		if protocol == "" {
			protocol = s.selected[deviceID]
		}
		if protocol == "" {
			protocol = s.selectRemoteProtocol(&snapshot)
		}
		if protocol == "" {
			if first, has := snapshot.RemoteEndpoint(); has {
				protocol = first.Protocol
			}
		}
	}
	var conn remote.Connector
	var capEp device.EndpointCapability
	var hasCap bool
	if ok {
		capEp, hasCap = snapshot.RemoteEndpointFor(protocol)
		if hasCap {
			conn = s.connectors[capEp.Protocol]
		}
	}
	s.mu.Unlock()
	if !ok {
		return device.EndpointCapability{}, nil, fmt.Errorf("devicesvc: dispositivo %q no registrado", deviceID)
	}
	if !hasCap {
		return device.EndpointCapability{}, nil, remote.Unsupported(protocol, remote.CmdUp)
	}
	if !capEp.Verified {
		return device.EndpointCapability{}, nil, remote.Unverified(capEp.Protocol)
	}
	if conn == nil {
		return device.EndpointCapability{}, nil, remote.Unsupported(capEp.Protocol, remote.CmdUp)
	}
	return capEp, conn, nil
}

// PairFields returns the adapter-specific pairing inputs for the selected
// remote transport. A protocol that pairs without extra input returns an
// empty slice; a protocol with no pairing capability returns ErrUnsupported.
func (s *Service) PairFields(deviceID string) ([]remote.PairField, error) {
	return s.PairFieldsFor(deviceID, "")
}

// PairFieldsFor returns pairing inputs for an explicit transport protocol.
func (s *Service) PairFieldsFor(deviceID string, protocol string) ([]remote.PairField, error) {
	capEp, conn, err := s.pairTarget(deviceID, protocol)
	if err != nil {
		return nil, err
	}
	if ip, ok := conn.(remote.InputPairer); ok {
		fields := ip.PairFields()
		out := make([]remote.PairField, len(fields))
		copy(out, fields)
		return out, nil
	}
	if _, ok := conn.(remote.Pairer); ok {
		return nil, nil
	}
	return nil, remote.Unsupported(capEp.Protocol, remote.CmdUp)
}

// StartPairSession begins an interactive pairing handshake for a connector
// implementing remote.PairSessionStarter (protocols whose code appears only
// after the request is sent). The returned session must be Finish'ed or
// Close'd by the caller. Connectors without this extension return
// ErrUnsupported and callers use the PairFields/PairRemoteWithInput flow.
func (s *Service) StartPairSession(ctx context.Context, deviceID string) (remote.PairSession, []remote.PairField, error) {
	return s.StartPairSessionFor(ctx, deviceID, "")
}

// StartPairSessionFor begins interactive pairing on an explicit transport.
func (s *Service) StartPairSessionFor(ctx context.Context, deviceID string, protocol string) (remote.PairSession, []remote.PairField, error) {
	return s.StartPairSessionAt(ctx, deviceID, protocol, device.Endpoint{})
}

// StartPairSessionAt pins the verified endpoint captured at user consent when supplied.
func (s *Service) StartPairSessionAt(ctx context.Context, deviceID, protocol string, expected device.Endpoint) (remote.PairSession, []remote.PairField, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	capEp, conn, err := s.pairTarget(deviceID, protocol)
	if err != nil {
		return nil, nil, err
	}
	if expected != (device.Endpoint{}) && capEp.Endpoint != expected {
		return nil, nil, remote.ErrInvalid
	}

	starter, ok := conn.(remote.PairSessionStarter)
	if !ok {
		return nil, nil, remote.Unsupported(capEp.Protocol, remote.CmdUp)
	}
	op, err := s.beginPairingOperation(ctx, deviceID, capEp.Protocol)
	if err != nil {
		return nil, nil, err
	}
	callCtx, cancel, stop := op.callContext(ctx)
	ps, fields, err := starter.StartPair(callCtx, remote.PairRequest{
		DeviceID: deviceID,
		Host:     capEp.Endpoint.Host,
		Port:     capEp.Endpoint.Port,
	})
	callErr := callCtx.Err()
	stop()
	cancel()
	if err != nil {
		if ps != nil {
			if closeErr := ps.Close(); closeErr != nil {
				s.logf("REMOTE pairing start cleanup failed for dev=%q protocol=%q", deviceID, capEp.Protocol)
			}
		}
		op.finishOperation()
		return nil, nil, err
	}
	if callErr != nil {
		var closeErr error
		if ps != nil {
			closeErr = ps.Close()
		}
		op.finishOperation()
		if closeErr != nil {
			return nil, nil, errors.Join(callErr, closeErr)
		}
		return nil, nil, callErr
	}
	if ps == nil {
		op.finishOperation()
		return nil, nil, remote.Unsupported(capEp.Protocol, remote.CmdUp)
	}
	if err := op.attachSession(ps); err != nil {
		return nil, nil, err
	}
	out := make([]remote.PairField, len(fields))
	copy(out, fields)
	return &trackedPairSession{op: op}, out, nil
}

func (s *Service) runPairingOperation(ctx context.Context, deviceID, protocol string, fn func(context.Context) error) error {
	op, err := s.beginPairingOperation(ctx, deviceID, protocol)
	if err != nil {
		return err
	}
	callCtx, cancel, stop := op.callContext(ctx)
	err = fn(callCtx)
	stop()
	cancel()
	op.cancel()
	op.finishOperation()
	return err
}

// PairRemote runs the protocol's pairing step for one registered device.
func (s *Service) PairRemote(ctx context.Context, deviceID string) error {
	return s.PairRemoteWithInput(ctx, deviceID, nil)
}

// PairRemoteWithInput runs pairing with values keyed by PairField.ID.
func (s *Service) PairRemoteWithInput(ctx context.Context, deviceID string, input map[string]string) error {
	return s.PairRemoteWithInputFor(ctx, deviceID, "", input)
}

// PairRemoteWithInputFor runs pairing for an explicit transport protocol.
func (s *Service) PairRemoteWithInputFor(ctx context.Context, deviceID string, protocol string, input map[string]string) error {
	return s.PairRemoteWithInputAt(ctx, deviceID, protocol, device.Endpoint{}, input)
}

// PairRemoteWithInputAt pins the verified endpoint captured at user consent when supplied.
func (s *Service) PairRemoteWithInputAt(ctx context.Context, deviceID, protocol string, expected device.Endpoint, input map[string]string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	capEp, conn, err := s.pairTarget(deviceID, protocol)
	if err != nil {
		return err
	}
	if expected != (device.Endpoint{}) && capEp.Endpoint != expected {
		return remote.ErrInvalid
	}

	if ip, ok := conn.(remote.InputPairer); ok {
		values := make(map[string]string, len(input))
		for k, v := range input {
			values[k] = v
		}
		if err := s.runPairingOperation(ctx, deviceID, capEp.Protocol, func(pairCtx context.Context) error {
			return ip.PairWithInput(pairCtx, remote.PairRequest{
				DeviceID: deviceID,
				Host:     capEp.Endpoint.Host,
				Port:     capEp.Endpoint.Port,
				Input:    values,
			})
		}); err != nil {
			return err
		}
		s.evictRemoteIfUnusable(deviceID)
		return nil
	}
	pairer, ok := conn.(remote.Pairer)
	if !ok {
		return remote.Unsupported(capEp.Protocol, remote.CmdUp)
	}
	if len(input) > 0 {
		return fmt.Errorf("%w: el protocolo %s no acepta entradas de emparejamiento",
			remote.ErrInvalid, capEp.Protocol)
	}
	if err := s.runPairingOperation(ctx, deviceID, capEp.Protocol, func(pairCtx context.Context) error {
		return pairer.Pair(pairCtx, deviceID, capEp.Endpoint.Host, capEp.Endpoint.Port)
	}); err != nil {
		return err
	}
	s.evictRemoteIfUnusable(deviceID)
	return nil
}

// evictRemoteIfUnusable drops errored/disconnected sessions after pairing or
// credential rotation, never touching a live usable session.
func (s *Service) evictRemoteIfUnusable(deviceID string) {
	s.mu.Lock()
	var dead []remoteKey
	var sessions []remote.Session
	for key, sess := range s.remotes {
		if key.deviceID != deviceID {
			continue
		}
		if sess == nil || !sess.State().Usable() {
			dead = append(dead, key)
			if sess != nil {
				sessions = append(sessions, sess)
			}
		}
	}
	for _, key := range dead {
		delete(s.remotes, key)
		delete(s.remoteEp, key)
		if s.selected[deviceID] == key.protocol {
			delete(s.selected, deviceID)
		}
	}
	s.mu.Unlock()
	for _, sess := range sessions {
		s.closeSession(sess, "unusable session after pairing")
	}
}

// ExpireEndpointsOlderThan drops capabilities (endpoints) not observed
// since cutoff — per protocol+kind — while keeping the physical device
// record. Capabilities used by active remote sessions or supplied active
// streaming snapshots are retained; expiry never interrupts user work.
func (s *Service) ExpireEndpointsOlderThan(cutoff time.Time, activeStreaming ...device.PhysicalDevice) int {
	s.mu.Lock()
	dropped := 0
	pinned := make(map[string]map[string]map[device.Endpoint]bool)
	pin := func(deviceID, protocol string, endpoint device.Endpoint) {
		if pinned[deviceID] == nil {
			pinned[deviceID] = make(map[string]map[device.Endpoint]bool)
		}
		if pinned[deviceID][protocol] == nil {
			pinned[deviceID][protocol] = make(map[device.Endpoint]bool)
		}
		pinned[deviceID][protocol][endpoint] = true
	}
	for key, sess := range s.remotes {
		if sess == nil {
			continue
		}
		endpoint, ok := s.remoteEp[key]
		if ok {
			pin(key.deviceID, key.protocol, endpoint)
		} else {
			// An active session with no endpoint binding is ambiguous. Keep all
			// capabilities for its protocol rather than risk interrupting it.
			pin(key.deviceID, key.protocol, device.Endpoint{})
		}
	}
	for _, op := range s.pairingOps {
		if op == nil {
			continue
		}
		// Pairing operations bind protocol and physical identity before the
		// adapter call. Preserve that protocol's discovered capabilities until
		// the operation exits; no credential or routing state is changed here.
		pin(op.deviceID, op.protocol, device.Endpoint{})
	}
	for _, physical := range activeStreaming {
		for _, capability := range physical.Capabilities {
			if capability.Kind == device.CapStreaming || capability.Kind == device.CapCastStreaming || capability.Kind == device.CapMediaPlayback {
				pin(physical.ID, capability.Protocol, capability.Endpoint)
			}
		}
	}
	for id, d := range s.devices {
		kept := make([]device.EndpointCapability, 0, len(d.Capabilities))
		for _, c := range d.Capabilities {
			byEndpoint := pinned[id][c.Protocol]
			isPinned := byEndpoint[c.Endpoint] || byEndpoint[device.Endpoint{}]
			if c.ObservedAt.IsZero() || !c.ObservedAt.Before(cutoff) || isPinned {
				kept = append(kept, c)
				continue
			}
			dropped++
		}
		d.Capabilities = kept
	}
	s.mu.Unlock()
	return dropped
}

// Device returns a copy of the physical device by stable ID.
func (s *Service) Device(id string) (*device.PhysicalDevice, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[id]
	if !ok {
		return nil, false
	}
	cp := cloneDevice(*d)
	return &cp, true
}

// RemoteTransport describes one transport of a logical device for UI
// transport selection and an advanced capabilities view.
type RemoteTransport struct {
	Protocol   string
	Endpoint   device.Endpoint
	Verified   bool
	Openable   bool   // A connector exists and can open or verify this endpoint.
	OpenReason string // Why the endpoint cannot be opened, when applicable.
	Selected   bool
	Connected  bool
	State      remote.SessionState
	Caps       remote.Caps
}

// RemoteTransports lists the device's remote transports with live session
// state, deterministically ordered by rank then protocol.
func (s *Service) RemoteTransports(deviceID string) ([]RemoteTransport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dev, ok := s.devices[deviceID]
	if !ok {
		return nil, fmt.Errorf("devicesvc: dispositivo %q no registrado", deviceID)
	}
	eps := dev.RemoteEndpoints()
	out := make([]RemoteTransport, 0, len(eps))
	for _, ep := range eps {
		rt := RemoteTransport{
			Protocol: ep.Protocol,
			Endpoint: ep.Endpoint,
			Verified: ep.Verified,
			Selected: s.selected[deviceID] == ep.Protocol,
		}
		connector := s.connectors[ep.Protocol]
		switch {
		case connector == nil:
			rt.OpenReason = "adaptador no disponible"
		case ep.Verified:
			rt.Openable = true
		default:
			if _, ok := connector.(remote.EndpointVerifier); ok {
				rt.Openable = true
			} else {
				rt.OpenReason = "endpoint sin verificar"
			}
		}
		if sess, ok2 := s.remotes[remoteKey{deviceID: deviceID, protocol: ep.Protocol}]; ok2 && sess != nil {
			rt.Connected = sess.State().Usable()
			rt.State = sess.State()
			rt.Caps = sess.Caps()
		}
		out = append(out, rt)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := protocolRank(out[i].Protocol), protocolRank(out[j].Protocol)
		if ri != rj {
			return ri < rj
		}
		return out[i].Protocol < out[j].Protocol
	})
	return out, nil
}

// OpenRemote opens (or returns) the preferred remote session for a device.
// It is independent of any streaming session.
func (s *Service) OpenRemote(ctx context.Context, deviceID string) (remote.Session, error) {
	protocol, err := s.PreferredRemoteProtocol(deviceID)
	if err != nil {
		return nil, err
	}
	return s.openRemoteProtocol(ctx, deviceID, protocol, 0)
}

// PreferredRemoteProtocol resolves an automatic choice without opening it.
// A caller can pin this result for connect, commands, pairing and disconnect.
func (s *Service) PreferredRemoteProtocol(deviceID string) (string, error) {
	s.mu.Lock()
	dev, ok := s.devices[deviceID]
	if !ok {
		s.mu.Unlock()
		return "", fmt.Errorf("devicesvc: dispositivo %q no registrado", deviceID)
	}
	protocol := s.selected[deviceID]
	if protocol == "" {
		protocol = s.selectRemoteProtocol(dev)
		if protocol == "" {
			if ep, has := dev.RemoteEndpoint(); has {
				protocol = ep.Protocol
			}
		}
	}
	s.mu.Unlock()
	if protocol == "" {
		return "", remote.Unsupported("", remote.CmdUp)
	}
	return protocol, nil
}

// OpenRemoteTransport opens (or returns) the remote session for one
// explicit transport protocol. Sessions for other transports of the same
// device are untouched.
func (s *Service) OpenRemoteTransport(ctx context.Context, deviceID string, protocol string) (remote.Session, error) {
	if protocol == "" {
		return s.OpenRemote(ctx, deviceID)
	}
	return s.openRemoteProtocol(ctx, deviceID, protocol, 0)
}

const maxOpenRemoteAttempts = 3

func (s *Service) openRemoteProtocol(ctx context.Context, deviceID string, protocol string, attempt int) (remote.Session, error) {
	key := remoteKey{deviceID: deviceID, protocol: protocol}
	s.mu.Lock()
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if s.closed {
		s.mu.Unlock()
		return nil, &remote.KindError{Kind: "not_connected", Protocol: protocol, Err: fmt.Errorf("%w: service cerrado", remote.ErrNotConnected)}
	}
	dev, ok := s.devices[deviceID]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("devicesvc: dispositivo %q no registrado", deviceID)
	}
	snapshot := cloneDevice(*dev)
	capEp, hasCap := snapshot.RemoteEndpointFor(protocol)
	if !hasCap {
		// The device lost this remote capability/endpoint.
		sess := s.remotes[key]
		delete(s.remotes, key)
		delete(s.remoteEp, key)
		if s.selected[deviceID] == protocol {
			delete(s.selected, deviceID)
		}
		s.mu.Unlock()
		s.closeSession(sess, "remote capability gone")
		return nil, remote.Unsupported(protocol, remote.CmdUp)
	}
	if sess, open := s.remotes[key]; open && sess != nil {
		target := s.remoteEp[key]
		if sess.Protocol() != capEp.Protocol || target != capEp.Endpoint {
			delete(s.remotes, key)
			delete(s.remoteEp, key)
			s.mu.Unlock()
			s.closeSession(sess, "endpoint changed before open")
			if attempt >= maxOpenRemoteAttempts {
				return nil, &remote.KindError{Kind: "invalid", Protocol: capEp.Protocol,
					Err: fmt.Errorf("%w: el endpoint remoto cambia continuamente", remote.ErrInvalid)}
			}
			return s.openRemoteProtocol(ctx, deviceID, protocol, attempt+1)
		}
		if !sess.State().Usable() {
			delete(s.remotes, key)
			delete(s.remoteEp, key)
			s.selected[deviceID] = protocol
			s.mu.Unlock()
			s.closeSession(sess, "unusable session before reopen")
			if attempt >= maxOpenRemoteAttempts {
				return nil, &remote.KindError{Kind: "not_connected", Protocol: capEp.Protocol,
					Err: remote.ErrNotConnected}
			}
			return s.openRemoteProtocol(ctx, deviceID, protocol, attempt+1)
		}
		s.selected[deviceID] = protocol
		s.mu.Unlock()
		return sess, nil
	}
	s.mu.Unlock()

	if !capEp.Verified {
		if _, err := s.VerifyRemoteTransport(ctx, deviceID, protocol); err != nil {
			return nil, err
		}
		if attempt >= maxOpenRemoteAttempts {
			return nil, &remote.KindError{Kind: "invalid", Protocol: capEp.Protocol,
				Err: fmt.Errorf("%w: la verificación del endpoint no se estabiliza", remote.ErrInvalid)}
		}
		return s.openRemoteProtocol(ctx, deviceID, protocol, attempt+1)
	}
	s.mu.Lock()
	conn, ok := s.connectors[capEp.Protocol]
	s.mu.Unlock()
	if !ok || conn == nil {
		return nil, remote.Unsupported(capEp.Protocol, remote.CmdUp)
	}
	sess, err := conn.Connect(ctx, deviceID, capEp.Endpoint.Host, capEp.Endpoint.Port)
	if err != nil {
		s.closeSession(sess, "failed connect")
		return nil, err
	}
	if sess == nil {
		return nil, remote.Unsupported(capEp.Protocol, remote.CmdUp)
	}
	if sess.Protocol() != protocol || !sess.State().Usable() {
		s.closeSession(sess, "invalid protocol or state")
		return nil, remote.ErrInvalid
	}
	if sess.DeviceID() != deviceID {
		s.closeSession(sess, "session device mismatch")
		return nil, &remote.KindError{Kind: "invalid", Protocol: capEp.Protocol,
			Err: fmt.Errorf("%w: la sesión responde como %s", remote.ErrInvalid, sess.DeviceID())}
	}

	s.mu.Lock()
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		s.closeSession(sess, "cancelled connect")
		return nil, err
	}
	if s.closed {
		s.mu.Unlock()
		s.closeSession(sess, "service closed while connecting")
		return nil, &remote.KindError{Kind: "not_connected", Protocol: capEp.Protocol, Err: fmt.Errorf("%w: service cerrado", remote.ErrNotConnected)}
	}
	if s.remotes == nil {
		s.remotes = map[remoteKey]remote.Session{}
	}
	if s.remoteEp == nil {
		s.remoteEp = map[remoteKey]device.Endpoint{}
	}
	changed := true
	if cur, ok2 := s.devices[deviceID]; ok2 {
		if nowEp, ok3 := cur.RemoteEndpointFor(protocol); ok3 {
			changed = !nowEp.Verified || nowEp.Endpoint != capEp.Endpoint || nowEp.Protocol != capEp.Protocol
		}
	}
	if changed {
		s.mu.Unlock()
		s.closeSession(sess, "endpoint changed while connecting")
		if attempt >= maxOpenRemoteAttempts {
			return nil, &remote.KindError{Kind: "invalid", Protocol: capEp.Protocol,
				Err: fmt.Errorf("%w: el endpoint remoto cambia continuamente", remote.ErrInvalid)}
		}
		return s.openRemoteProtocol(ctx, deviceID, protocol, attempt+1)
	}
	if cur, dup := s.remotes[key]; dup && cur != nil {
		s.mu.Unlock()
		s.closeSession(sess, "duplicate open race: kept the first session")
		return cur, nil
	}
	s.remotes[key] = sess
	s.remoteEp[key] = capEp.Endpoint
	s.selected[deviceID] = protocol
	s.mu.Unlock()
	return sess, nil
}

// RemoteSession returns the selected open remote session, if any. It never
// creates a streaming session and never falls back to one.
//
// Selection order: the explicitly selected protocol when it has a usable
// session; otherwise the best usable session by the same deterministic
// preference used for automatic opening (verified endpoint, then
// protocolRank, then protocol name) — never map iteration order, and never
// a session in a non-usable state. A dead selected transport therefore
// falls back to a healthy sibling transport instead of masking it, which
// keeps one transport's failure from breaking the device's remote control.
func (s *Service) RemoteSession(deviceID string) (remote.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dev := s.devices[deviceID]
	usable := func(sess remote.Session) bool {
		return sess != nil && sess.DeviceID() == deviceID && sess.State().Usable()
	}
	if protocol := s.selected[deviceID]; protocol != "" {
		if sess, ok := s.remotes[remoteKey{deviceID: deviceID, protocol: protocol}]; ok && usable(sess) {
			return sess, true
		}
	}
	// Deterministic fallback over usable sessions only.
	stillOpen := make(map[string]remote.Session)
	for key, sess := range s.remotes {
		if key.deviceID == deviceID && usable(sess) {
			stillOpen[key.protocol] = sess
		}
	}
	if len(stillOpen) == 0 {
		return nil, false
	}
	if dev != nil {
		if protocol := s.selectRemoteProtocol(dev); protocol != "" {
			if sess, ok := stillOpen[protocol]; ok {
				return sess, true
			}
		}
	}
	protocols := make([]string, 0, len(stillOpen))
	for p := range stillOpen {
		protocols = append(protocols, p)
	}
	sort.Slice(protocols, func(i, j int) bool {
		ri, rj := protocolRank(protocols[i]), protocolRank(protocols[j])
		if ri != rj {
			return ri < rj
		}
		return protocols[i] < protocols[j]
	})
	return stillOpen[protocols[0]], true
}

// RemoteSessionFor returns the open session for one transport protocol.
func (s *Service) RemoteSessionFor(deviceID string, protocol string) (remote.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.remotes[remoteKey{deviceID: deviceID, protocol: protocol}]
	return sess, ok
}

// SendRemote routes one command only to the device's selected remote session.
func (s *Service) SendRemote(ctx context.Context, deviceID string, cmd remote.Command, arg string) error {
	sess, ok := s.RemoteSession(deviceID)
	return s.sendOnSession(ctx, deviceID, cmd, arg, sess, ok)
}

// SendRemoteTransport routes one command only to an explicit transport
// session of the device.
func (s *Service) SendRemoteTransport(ctx context.Context, deviceID string, protocol string, cmd remote.Command, arg string) error {
	sess, ok := s.RemoteSessionFor(deviceID, protocol)
	return s.sendOnSession(ctx, deviceID, cmd, arg, sess, ok)
}

func (s *Service) sendOnSession(ctx context.Context, deviceID string, cmd remote.Command, arg string, sess remote.Session, ok bool) error {
	if !ok || sess == nil {
		return &remote.KindError{Kind: "not_connected", Protocol: "", Err: fmt.Errorf("%w: sin sesión remota para %s", remote.ErrNotConnected, deviceID)}
	}
	if sess.DeviceID() != deviceID {
		return &remote.KindError{Kind: "invalid", Protocol: sess.Protocol(),
			Err: fmt.Errorf("%w: enrutado incorrecto (sesión %s para %s)", remote.ErrInvalid, sess.DeviceID(), deviceID)}
	}
	if !sess.State().Usable() {
		return &remote.KindError{Kind: "not_connected", Protocol: sess.Protocol(),
			Err: fmt.Errorf("%w: sesión %s en estado %s", remote.ErrNotConnected, deviceID, sess.State())}
	}
	if !sess.Caps().Supported(cmd) {
		return remote.Unsupported(sess.Protocol(), cmd)
	}
	return sess.Send(ctx, cmd, arg)
}

// RemoteApps enumerates launchable apps for one device through its live
// remote session.
func (s *Service) RemoteApps(ctx context.Context, deviceID string) ([]remote.App, error) {
	return s.RemoteAppsFor(ctx, deviceID, "")
}

// RemoteAppsFor keeps enumeration on the transport chosen by the user.
func (s *Service) RemoteAppsFor(ctx context.Context, deviceID, protocol string) ([]remote.App, error) {
	var sess remote.Session
	var ok bool
	if protocol == "" {
		sess, ok = s.RemoteSession(deviceID)
	} else {
		sess, ok = s.RemoteSessionFor(deviceID, protocol)
	}
	if !ok || sess == nil {
		return nil, &remote.KindError{Kind: "not_connected", Protocol: "", Err: fmt.Errorf("%w: sin sesión remota para %s", remote.ErrNotConnected, deviceID)}
	}
	if sess.DeviceID() != deviceID {
		return nil, &remote.KindError{Kind: "invalid", Protocol: sess.Protocol(),
			Err: fmt.Errorf("%w: enrutado incorrecto (sesión %s para %s)", remote.ErrInvalid, sess.DeviceID(), deviceID)}
	}
	if !sess.State().Usable() {
		return nil, &remote.KindError{Kind: "not_connected", Protocol: sess.Protocol(),
			Err: fmt.Errorf("%w: sesión %s en estado %s", remote.ErrNotConnected, deviceID, sess.State())}
	}
	if !sess.Caps().Supported(remote.CmdLaunchApp) {
		return nil, remote.Unsupported(sess.Protocol(), remote.CmdLaunchApp)
	}
	lister, ok := sess.(remote.AppLister)
	if !ok {
		return nil, remote.Unsupported(sess.Protocol(), remote.CmdLaunchApp)
	}
	apps, err := lister.Apps(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]remote.App, len(apps))
	copy(out, apps)
	return out, nil
}

// RemoteAppIconFor retrieves artwork through the same live, capability-gated
// remote session that supplied the app list. appID is never interpreted as a
// URL by devicesvc.
func (s *Service) RemoteAppIconFor(ctx context.Context, deviceID, protocol, appID string) ([]byte, error) {
	if protocol == "" || appID == "" {
		return nil, remote.ErrInvalid
	}
	key := remoteKey{deviceID: deviceID, protocol: protocol}
	s.mu.Lock()
	sess, ok := s.remotes[key]
	dev, hasDevice := s.devices[deviceID]
	endpoint, hasSessionEndpoint := s.remoteEp[key]
	var deviceCopy *device.PhysicalDevice
	if hasDevice {
		copy := cloneDevice(*dev)
		deviceCopy = &copy
	}
	s.mu.Unlock()
	capability, hasCapability := device.EndpointCapability{}, false
	if deviceCopy != nil {
		capability, hasCapability = deviceCopy.RemoteEndpointFor(protocol)
	}
	if !ok || sess == nil || sess.DeviceID() != deviceID || !sess.State().Usable() || !sess.Caps().Supported(remote.CmdLaunchApp) ||
		!hasSessionEndpoint || !hasCapability || !capability.Verified || capability.Endpoint != endpoint {
		return nil, remote.ErrNotConnected
	}
	lister, ok := sess.(remote.AppIconLister)
	if !ok {
		return nil, remote.ErrUnsupported
	}
	data, err := lister.AppIcon(ctx, appID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	current, stillOpen := s.remotes[key]
	currentEndpoint, endpointStillOpen := s.remoteEp[key]
	currentDevice := s.devices[deviceID]
	currentCapability, capabilityStillPresent := device.EndpointCapability{}, false
	if currentDevice != nil {
		currentCapability, capabilityStillPresent = currentDevice.RemoteEndpointFor(protocol)
	}
	s.mu.Unlock()
	if !stillOpen || current != sess || !current.State().Usable() || !endpointStillOpen || currentEndpoint != endpoint ||
		!capabilityStillPresent || !currentCapability.Verified || currentCapability.Endpoint != endpoint {
		return nil, remote.ErrNotConnected
	}
	return data, nil
}

// CloseRemote closes every remote session of one device. Streaming
// sessions for the same device are unaffected.
func (s *Service) CloseRemote(deviceID string) error {
	s.mu.Lock()
	var keys []remoteKey
	for key := range s.remotes {
		if key.deviceID == deviceID {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].protocol < keys[j].protocol })
	var sessions []remote.Session
	for _, key := range keys {
		sessions = append(sessions, s.remotes[key])
		delete(s.remotes, key)
		delete(s.remoteEp, key)
	}
	delete(s.selected, deviceID)
	s.mu.Unlock()
	var firstErr error
	for _, sess := range sessions {
		if err := sess.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// CloseRemoteTransport closes only the session of one transport protocol.
func (s *Service) CloseRemoteTransport(deviceID string, protocol string) error {
	sess := s.DetachRemoteTransport(deviceID, protocol)
	if sess == nil {
		return nil
	}
	return sess.Close()
}

// DetachRemoteTransport removes only this transport. The caller owns Close,
// so a slow close can run asynchronously without touching a later reconnect.
func (s *Service) DetachRemoteTransport(deviceID, protocol string) remote.Session {
	key := remoteKey{deviceID: deviceID, protocol: protocol}
	s.mu.Lock()
	sess := s.remotes[key]
	delete(s.remotes, key)
	delete(s.remoteEp, key)
	if s.selected[deviceID] == protocol {
		delete(s.selected, deviceID)
	}
	s.mu.Unlock()
	return sess
}

// CloseAll closes every remote session across all devices/transports.
func (s *Service) CloseAll() error {
	s.mu.Lock()
	s.closed = true
	pairings := s.pairingOperationsLocked("")
	keys := make([]remoteKey, 0, len(s.remotes))
	for key := range s.remotes {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].deviceID != keys[j].deviceID {
			return keys[i].deviceID < keys[j].deviceID
		}
		return keys[i].protocol < keys[j].protocol
	})
	all := make([]remote.Session, 0, len(keys))
	for _, key := range keys {
		all = append(all, s.remotes[key])
	}
	s.remotes = map[remoteKey]remote.Session{}
	s.remoteEp = map[remoteKey]device.Endpoint{}
	s.selected = map[string]string{}
	s.mu.Unlock()
	var firstErr error
	for _, op := range pairings {
		if err := op.cancelAndWait(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for _, sess := range all {
		if err := sess.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	s.mu.Lock()
	s.lastCloseErr = firstErr
	s.mu.Unlock()
	return firstErr
}

// FirstRemoteDeviceID returns the ID of a registered device with a remote
// endpoint, deterministically ordered by display name then ID.
func (s *Service) FirstRemoteDeviceID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.devices))
	for id := range s.devices {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := s.devices[ids[i]], s.devices[ids[j]]
		an, bn := a.PreferredName(), b.PreferredName()
		if an != bn {
			return an < bn
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids {
		for _, capEp := range s.devices[id].RemoteEndpoints() {
			if capEp.Verified && s.connectors[capEp.Protocol] != nil {
				return id
			}
		}
	}
	for _, id := range ids {
		for _, capEp := range s.devices[id].RemoteEndpoints() {
			if !capEp.Verified && s.connectors[capEp.Protocol] != nil {
				if _, canVerify := s.connectors[capEp.Protocol].(remote.EndpointVerifier); canVerify {
					return id
				}
			}
		}
	}
	return ""
}

// List returns copies of all registered devices, ordered by display name
// then stable ID (deterministic).
func (s *Service) List() []*device.PhysicalDevice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*device.PhysicalDevice, 0, len(s.devices))
	for _, d := range s.devices {
		cp := cloneDevice(*d)
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].PreferredName(), out[j].PreferredName()
		if a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Remove deletes a registered device and closes all its remote sessions.
func (s *Service) Remove(deviceID string) bool {
	existed, _ := s.removeDevice(deviceID, false, false)
	return existed
}

// ForgetDevice performs an explicit user-requested credential cleanup even
// when the saved device is not currently present in discovery. If a secure
// provider is configured, its retry marker must be durable before the device
// can be forgotten from user configuration.
func (s *Service) ForgetDevice(deviceID string) error {
	_, err := s.removeDevice(deviceID, true, true)
	return err
}

func (s *Service) removeDevice(deviceID string, allowMissing, requireDurable bool) (bool, error) {
	s.mu.Lock()
	_, existed := s.devices[deviceID]
	previousState := s.removing[deviceID]
	retryCleanup := !existed && previousState == removalNeedsRetry
	if previousState == removalInProgress {
		s.mu.Unlock()
		if requireDurable {
			return false, ErrCredentialCleanupInProgress
		}
		return false, nil
	}
	if !existed && !retryCleanup && !allowMissing {
		s.mu.Unlock()
		return false, nil
	}
	if s.cleanupJournalUnavailable || (s.cleanupJournal != nil && !s.cleanupJournalReady) {
		s.mu.Unlock()
		if requireDurable {
			return false, ErrCredentialCleanupJournal
		}
		return false, nil
	}
	hook, journal := s.creds, s.cleanupJournal
	if requireDurable && hook != nil && journal == nil {
		s.mu.Unlock()
		return false, ErrCredentialCleanupJournal
	}
	s.removing[deviceID] = removalInProgress
	s.mu.Unlock()

	if !s.markCredentialCleanupPending(deviceID, hook, journal) {
		s.restoreRemovalState(deviceID, previousState)
		if requireDurable {
			return false, ErrCredentialCleanupJournal
		}
		return false, nil
	}

	var pairings []*pairingOperation
	if existed {
		s.mu.Lock()
		delete(s.devices, deviceID)
		pairings = s.pairingOperationsLocked(deviceID)
		s.mu.Unlock()
		for _, op := range pairings {
			if err := op.cancelAndWait(); err != nil {
				s.logf("REMOTE remove pairing close dev=%s: %v", deviceID, err)
			}
		}
		if err := s.CloseRemote(deviceID); err != nil {
			s.logf("REMOTE remove close dev=%s: %v", deviceID, err)
		}
	}
	cleanupFailed := s.runCredentialCleanup(deviceID, retryCleanup)
	s.finishRemoval(deviceID, cleanupFailed)
	if requireDurable && cleanupFailed {
		return existed, ErrCredentialCleanupPending
	}
	return existed, nil
}

func (s *Service) restoreRemovalState(deviceID string, state removalState) {
	s.mu.Lock()
	if state == 0 {
		delete(s.removing, deviceID)
	} else {
		s.removing[deviceID] = state
	}
	s.mu.Unlock()
}

// ExpireOlderThan removes devices not seen since cutoff and closes their
// remote sessions. Devices with any open remote session are never expired.
func (s *Service) ExpireOlderThan(cutoff time.Time) int {
	s.mu.Lock()
	journal := s.cleanupJournal
	if s.cleanupJournalUnavailable || (journal != nil && !s.cleanupJournalReady) {
		s.mu.Unlock()
		return 0
	}
	hook := s.creds
	open := map[string]bool{}
	for key := range s.remotes {
		open[key.deviceID] = true
	}
	var expired []string
	for id, d := range s.devices {
		if !d.LastSeen.IsZero() && !d.LastSeen.Before(cutoff) {
			continue
		}
		if open[id] {
			continue
		}
		if s.removing[id] != 0 {
			continue
		}
		expired = append(expired, id)
		s.removing[id] = removalInProgress
	}
	var retryIDs []string
	for id, state := range s.removing {
		if state == removalNeedsRetry {
			s.removing[id] = removalInProgress
			retryIDs = append(retryIDs, id)
		}
	}
	sort.Strings(expired)
	sort.Strings(retryIDs)
	s.mu.Unlock()

	var removed int
	for _, id := range expired {
		if !s.markCredentialCleanupPending(id, hook, journal) {
			s.finishRemoval(id, false)
			continue
		}
		s.mu.Lock()
		if s.removing[id] != removalInProgress {
			s.mu.Unlock()
			continue
		}
		if _, ok := s.devices[id]; !ok {
			s.mu.Unlock()
			s.finishRemoval(id, false)
			continue
		}
		delete(s.devices, id)
		pairings := s.pairingOperationsLocked(id)
		s.mu.Unlock()
		for _, op := range pairings {
			if err := op.cancelAndWait(); err != nil {
				s.logf("REMOTE expire pairing close dev=%s: %v", id, err)
			}
		}
		if err := s.CloseRemote(id); err != nil {
			s.logf("REMOTE expire close dev=%s: %v", id, err)
		}
		cleanupFailed := s.runCredentialCleanup(id, false)
		s.finishRemoval(id, cleanupFailed)
		removed++
	}
	for _, id := range retryIDs {
		cleanupFailed := s.runCredentialCleanup(id, true)
		s.finishRemoval(id, cleanupFailed)
	}
	return removed
}

// LastCloseErr returns the first error reported by CloseAll, if any.
func (s *Service) LastCloseErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastCloseErr
}
