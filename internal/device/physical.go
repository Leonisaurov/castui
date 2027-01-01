// Package device holds the manufacturer-independent physical-device model
// (see docs/architecture.md). A physical device is a real television or
// receiver; it exposes independent capabilities (Cast streaming, remote
// control, ...) over one or more protocols. Identity is stable and never
// derived from the display name; endpoints may change IP over time.
package device

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leonisauro/castui/internal/dlna"
)

type DeviceType string

const (
	TypeTelevision   DeviceType = "television"
	TypeReceiver     DeviceType = "receiver"
	TypeStreamingBox DeviceType = "streaming_box"
	TypeSpeaker      DeviceType = "speaker"
	TypeUnknown      DeviceType = "unknown"
)

// Endpoint is a network address for one protocol of a physical device.
// Host may change (DHCP); Port is the protocol's control port.
type Endpoint struct {
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
}

func (e Endpoint) Addr() string {
	if e.Port == 0 {
		return e.Host
	}
	return net.JoinHostPort(e.Host, strconv.Itoa(e.Port))
}

// CapabilityKind classifies what a protocol endpoint can do.
// IdentityKind classifies how a PhysicalDevice ID was derived. It is stored
// on the device (and derivable from an ID string) so provisional,
// endpoint-derived identities are never mistaken for persistent ones.
type IdentityKind string

const (
	// IdentityPersistent: ID derived from a manufacturer persistent
	// identifier (Cast device ID, Roku serial, ...).
	IdentityPersistent IdentityKind = "persistent"
	// IdentityEndpointDerived: ID derived from the endpoint host because
	// the protocol exposed no persistent identifier at observation time.
	// Explicitly provisional and kept distinguishable: it is never merged
	// into a persistent record on host evidence alone (two devices can
	// share or reuse an IP), and an IP change may orphan it. Only real
	// shared hardware evidence (see devicesvc) can reconcile it.
	IdentityEndpointDerived IdentityKind = "endpoint_derived"
)

// IsProvisionalID reports whether id is an endpoint-derived (provisional)
// identity, i.e. of the form "<protocol>:ep:<hash>".
func IsProvisionalID(id string) bool {
	return strings.Contains(id, ":ep:")
}

// IDKindOf derives the IdentityKind from an ID string alone.
func IDKindOf(id string) IdentityKind {
	if IsProvisionalID(id) {
		return IdentityEndpointDerived
	}
	return IdentityPersistent
}

// HardwareIDMetadataKey is the EndpointCapability/PhysicalDevice metadata
// key under which discovery may publish a protocol-independent hardware
// identifier (e.g. a MAC address) when the protocol actually provides one.
// It is the only evidence accepted for cross-protocol reconciliation:
// name, model, manufacturer and IP address are never identity evidence.
const HardwareIDMetadataKey = "hardware_id"

// SerialMetadataKey is the metadata key carrying a protocol persistent
// identifier on its capability, so adapters can verify an endpoint against
// the registered device.
const SerialMetadataKey = "persistent_id"

type CapabilityKind string

const (
	CapStreaming     CapabilityKind = "streaming"
	CapCastStreaming CapabilityKind = "cast_streaming"
	CapRemoteControl CapabilityKind = "remote_control"
	CapMediaPlayback CapabilityKind = "media_playback"
	CapDeviceInfo    CapabilityKind = "device_info"
)

// EndpointCapability is one protocol-facing capability of a physical device.
//
// ObservedAt is process-local endpoint-freshness evidence: when this
// endpoint was last observed (merge time). It is deliberately NOT part
// of the persisted/JSON shape of identity evidence — capabilities are
// rediscovered at runtime; persistence pins identity, not endpoints.
type EndpointCapability struct {
	Protocol   string            `json:"protocol"` // "cast", "roku-ecp", future: "androidtv-adb", "lg-ssap", "samsung-ws"
	Kind       CapabilityKind    `json:"kind"`
	Endpoint   Endpoint          `json:"endpoint"`
	Verified   bool              `json:"verified,omitempty"` // observed at runtime, not assumed
	Metadata   map[string]string `json:"metadata,omitempty"`
	ObservedAt time.Time         `json:"-"`
}

// PhysicalDevice is the manufacturer-independent identity of one television
// or receiver. DisplayName is presentational only; selection and routing
// use ID (stable, derived from persistent identifiers when available).
//
// Identity confidence (conservative, see docs/architecture.md §2.1): IDKind
// is Persistent only when the ID was derived from a protocol-exposed
// persistent identifier. Provisional/endpoint-derived devices carry
// EndpointDerived and stay separate records: the device service never
// merges one into a persistent record on endpoint-host evidence alone.
// Cross-protocol observations only reconcile when they share a hardware
// identifier the protocols actually provided; IP address, name, model and
// manufacturer never merge devices.
type PhysicalDevice struct {
	ID           string               `json:"id"`
	DisplayName  string               `json:"display_name"`
	Manufacturer string               `json:"manufacturer,omitempty"`
	Model        string               `json:"model,omitempty"`
	Type         DeviceType           `json:"type"`
	Capabilities []EndpointCapability `json:"capabilities"`
	Metadata     map[string]string    `json:"metadata,omitempty"`
	LastSeen     time.Time            `json:"last_seen,omitempty"`
	// IdentityKind records how ID was derived (see IdentityKind). Empty is
	// derived from the ID string by IDKindOf.
	IdentityKind IdentityKind `json:"identity_kind,omitempty"`
	// HardwareID is a protocol-independent persistent identifier when matching
	// protocols actually expose the same value (e.g. MAC or UPnP UUID).
	HardwareID string `json:"hardware_id,omitempty"`
}

// Kind returns the identity confidence of p, deriving it from the ID string
// when IdentityKind was not explicitly recorded.
func (p PhysicalDevice) Kind() IdentityKind {
	if p.IdentityKind != "" {
		return p.IdentityKind
	}
	return IDKindOf(p.ID)
}

// Provisional reports whether p's identity is endpoint-derived (weak):
// such records are kept distinguishable and are only reconciled with a
// persistent record on real shared hardware evidence (see devicesvc).
func (p PhysicalDevice) Provisional() bool { return p.Kind() == IdentityEndpointDerived }

// Clone returns a deep copy (capability/metadata maps copied). This is
// the single cloning rule every registry/service snapshot uses, so no
// caller ever aliases another owner's slices or maps.
func (p PhysicalDevice) Clone() PhysicalDevice {
	cp := p
	if p.Capabilities != nil {
		cp.Capabilities = make([]EndpointCapability, len(p.Capabilities))
		for i, c := range p.Capabilities {
			cp.Capabilities[i] = cloneCapMeta(c)
		}
	}
	if p.Metadata != nil {
		cp.Metadata = cloneStringMap(p.Metadata)
	}
	return cp
}

func cloneStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneCapMeta(c EndpointCapability) EndpointCapability {
	c.Metadata = cloneStringMap(c.Metadata)
	return c
}

// PreferredName returns the user-facing label (never an identifier).
func (p PhysicalDevice) PreferredName() string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	if len(p.Capabilities) > 0 {
		return p.Capabilities[0].Endpoint.Host
	}
	return p.ID
}

func (p PhysicalDevice) String() string {
	s := p.PreferredName()
	if p.Model != "" {
		s += " (" + p.Model + ")"
	}
	return s
}

// HasCapability reports whether kind is exposed (optionally by protocol).
func (p PhysicalDevice) HasCapability(kind CapabilityKind, protocol string) bool {
	_, ok := p.Capability(kind, protocol)
	return ok
}

func (p PhysicalDevice) Capability(kind CapabilityKind, protocol string) (EndpointCapability, bool) {
	for _, c := range p.Capabilities {
		if c.Kind == kind && (protocol == "" || c.Protocol == protocol) {
			return c, true
		}
	}
	return EndpointCapability{}, false
}

// RemoteEndpoint returns one remote-control capability, if any. Kept for
// single-transport callers; multi-transport code should use RemoteEndpoints.
func (p PhysicalDevice) RemoteEndpoint() (EndpointCapability, bool) {
	return p.Capability(CapRemoteControl, "")
}

// RemoteEndpoints returns every remote-control capability (one per
// transport/protocol), in stored order. Multiple transports can belong to
// one physical device.
func (p PhysicalDevice) RemoteEndpoints() []EndpointCapability {
	out := make([]EndpointCapability, 0, len(p.Capabilities))
	for _, c := range p.Capabilities {
		if c.Kind == CapRemoteControl {
			out = append(out, cloneCapMeta(c))
		}
	}
	return out
}

// RemoteEndpointFor returns the remote-control capability for one protocol.
func (p PhysicalDevice) RemoteEndpointFor(protocol string) (EndpointCapability, bool) {
	return p.Capability(CapRemoteControl, protocol)
}

// StreamingEndpoint returns one registered media-playback capability,
// including the historical Cast and Roku capability kinds.
func (p PhysicalDevice) StreamingEndpoint() (EndpointCapability, bool) {
	for _, kind := range []CapabilityKind{CapStreaming, CapCastStreaming, CapMediaPlayback} {
		if capability, ok := p.Capability(kind, ""); ok {
			return capability, true
		}
	}
	return EndpointCapability{}, false
}

// StreamingEndpoints returns every media-playback capability, one per
// transport. Protocol selection belongs to streaming.Service.
func (p PhysicalDevice) StreamingEndpoints() []EndpointCapability {
	var out []EndpointCapability
	for _, capability := range p.Capabilities {
		if capability.Kind == CapStreaming || capability.Kind == CapCastStreaming || capability.Kind == CapMediaPlayback {
			out = append(out, cloneCapMeta(capability))
		}
	}
	return out
}

// PrimaryEndpoint returns the canonical endpoint for this physical
// device: the streaming endpoint when present, else remote control,
// else media playback, else device info. It is the single rule for
// deriving a legacy Device's Host/Port/Kind, replacing the
// remote-first copy in physicalToLegacy/cloneDeviceForRemote (which
// could point a Roku tab at its ECP port and a Cast tab at an
// unrelated remote port). Returns false when no capability exists.
func (p PhysicalDevice) PrimaryEndpoint() (EndpointCapability, bool) {
	for _, kind := range []CapabilityKind{CapStreaming, CapCastStreaming, CapRemoteControl, CapMediaPlayback, CapDeviceInfo} {
		if c, ok := p.Capability(kind, ""); ok {
			return c, true
		}
	}
	return EndpointCapability{}, false
}

// KindForProtocol maps a capability protocol to the legacy Kind used by
// the picker/headless lists. Protocols with a legacy vocabulary map
// explicitly (cast, roku-ecp, androidtv-adb remote-only); any future
// protocol keeps the zero Kind ("") rather than being mislabelled, and
// displays via ProtocolLabel().
func KindForProtocol(protocol string) Kind {
	switch protocol {
	case dlna.Protocol:
		return KindDLNA
	case "roku-ecp":
		return KindRoku
	case "cast":
		return KindCast
	case "androidtv-adb", "androidtv-remote-v2":
		return KindAndroidTV
	}
	return ""
}

// MergeObserved folds a newly observed capability into the device (endpoint
// refresh, e.g. a new IP) without changing identity. Same protocol+kind
// replaces the endpoint but keeps identity fields.
//
// Verification semantics (conservative, monotonic within an endpoint):
// an endpoint *change* always re-verifies — the new observation's
// Verified replaces the old, so stale trust never survives a move. But a
// re-observation of the *same* endpoint (same host and port) that merely
// failed to re-identify this time (e.g. a rescan sweep that reached the
// device without reading its serial) must not downgrade a previously
// verified capability: verification is evidence about that endpoint, and
// a weaker observation of the same endpoint is not counter-evidence.
// Metadata likewise never deletes keys: absence in a weak observation is
// not evidence of removal.
func (p *PhysicalDevice) MergeObserved(c EndpointCapability) {
	now := time.Now()
	for i := range p.Capabilities {
		if p.Capabilities[i].Protocol == c.Protocol && p.Capabilities[i].Kind == c.Kind {
			sameEndpoint := p.Capabilities[i].Endpoint == c.Endpoint
			p.Capabilities[i].Endpoint = c.Endpoint
			if sameEndpoint {
				p.Capabilities[i].Verified = p.Capabilities[i].Verified || c.Verified
			} else {
				p.Capabilities[i].Verified = c.Verified
			}
			if len(c.Metadata) > 0 {
				if p.Capabilities[i].Metadata == nil {
					p.Capabilities[i].Metadata = map[string]string{}
				}
				for k, v := range c.Metadata {
					p.Capabilities[i].Metadata[k] = v
				}
			}
			p.Capabilities[i].ObservedAt = now
			p.LastSeen = now
			return
		}
	}
	if c.ObservedAt.IsZero() {
		c.ObservedAt = now
	}
	p.Capabilities = append(p.Capabilities, c)
	p.LastSeen = now
}

// PersistentID derives the persistent-namespace ID for one protocol's
// persistent identifier (serial, Cast device ID). The protocol segment is
// part of the persistent namespace: "roku-ecp:<hash(serial)>" and
// "cast:<hash(id)>" are different namespaces even for the same TV, which
// is why cross-protocol reconciliation needs shared hardware evidence
// (see HardwareIDMetadataKey) rather than ID equality.
func PersistentID(protocol, persistentID string) string {
	prefix := protocol + ":"
	sum := sha256.Sum256([]byte(prefix + persistentID))
	return prefix + hex.EncodeToString(sum[:])[:16]
}

// RokuSerialMatches reports
// whether serial is the persistent identifier behind deviceID in the
// "roku-ecp" namespace. Endpoint-derived (provisional) IDs have no serial
// to check against and report false; callers must not treat that as proof
// of a different device.
func RokuSerialMatches(deviceID, serial string) bool {
	if serial == "" || IsProvisionalID(deviceID) {
		return false
	}
	return PersistentID("roku-ecp", serial) == deviceID
}

// StableID derives a stable identity from a persistent manufacturer/protocol
// identifier (serial, UDN...). It never uses the display name. When no
// persistent identifier exists, callers pass the endpoint host and the ID
// marks itself as endpoint-derived — explicitly provisional (see
// IdentityEndpointDerived); IP changes then create a new record, and the
// record is never merged with another on host evidence alone (known
// limitation, see docs/architecture.md).
func StableID(protocol, persistentID, host string) string {
	raw := persistentID
	prefix := protocol + ":"
	if raw == "" {
		raw = "host:" + strings.TrimSpace(host)
		prefix = protocol + ":ep:"
	}
	sum := sha256.Sum256([]byte(prefix + raw))
	return prefix + hex.EncodeToString(sum[:])[:16]
}

// NOTE: there is deliberately no Registry type here. devicesvc.Service
// is the single owner of physical-device records (production routing,
// sessions, reconciliation, expiry). The former plain Registry had no
// production or test callers and duplicated that ownership with weaker
// guarantees; it was removed rather than kept as a second store.

// FromCastDevice builds a physical device from a Cast discovery result.
// persistentID is the Cast device ID when the receiver exposed one.
// Verified is set only when discovery actually identified the receiver:
// mDNS discovery (persistent ID present) counts as runtime identification;
// a bare resolve by IP does not, and stays unverified until a real
// handshake confirms it.
func FromCastDevice(name, host, model, persistentID string, port int) PhysicalDevice {
	if port == 0 {
		port = CastPort
	}
	verified := persistentID != ""
	capMeta := map[string]string{}
	if persistentID != "" {
		capMeta[SerialMetadataKey] = persistentID
	}
	return PhysicalDevice{
		ID:           StableID("cast", persistentID, host),
		IdentityKind: IDKindOf(StableID("cast", persistentID, host)),
		DisplayName:  name,
		Model:        model,
		Type:         TypeTelevision,
		Capabilities: []EndpointCapability{{
			Protocol: "cast", Kind: CapCastStreaming,
			Endpoint: Endpoint{Host: host, Port: port}, Verified: verified,
			Metadata: capMeta,
		}},
	}
}

// FromAndroidTVDevice builds a physical device from an Android TV ADB
// observation. The protocol exposes only remote control here (Cast
// streaming, when present, is a separate observation/protocol). The ADB
// serial is used as the persistent identifier when known; mDNS discovery
// supplies no serial or identity TXT field, so those observations are
// explicitly provisional (endpoint-derived). Verified is false for this
// constructor: mDNS advertises a service endpoint, not an identified
// device; runtime verification is a separate explicit step
// (remote.EndpointVerifier via devicesvc.VerifyRemote/OpenRemote).
func FromAndroidTVDevice(name, host, model, serial string, port int) PhysicalDevice {
	if port == 0 {
		port = AndroidTVPort
	}
	capMeta := map[string]string{}
	if serial != "" {
		capMeta[SerialMetadataKey] = serial
	}
	id := StableID("androidtv-adb", serial, host)
	return PhysicalDevice{
		ID:           id,
		IdentityKind: IDKindOf(id),
		DisplayName:  name,
		Model:        model,
		Type:         TypeTelevision,
		Capabilities: []EndpointCapability{{
			Protocol: "androidtv-adb", Kind: CapRemoteControl,
			Endpoint: Endpoint{Host: host, Port: port}, Verified: false,
			Metadata: capMeta,
		}},
	}
}

// FromAndroidTVRemoteDevice builds a physical device from an Android TV
// Remote Protocol v2 mDNS observation. advertisedMAC is the TXT "bt" value
// when present: it is hardware evidence advertised by the device, used for
// stable identity and cross-transport reconciliation, but never implies
// authentication (Verified stays false until a TLS certificate handshake
// confirms it). Without a MAC the identity is endpoint-derived/provisional.
func FromAndroidTVRemoteDevice(name, host, model, advertisedMAC string, port int) PhysicalDevice {
	if port == 0 {
		port = AndroidTVRemotePort
	}
	mac := normalizeHardwareMAC(advertisedMAC)
	id := StableID("androidtv-remote-v2", mac, host)
	capMeta := map[string]string{}
	if mac != "" {
		capMeta[SerialMetadataKey] = mac
		capMeta[HardwareIDMetadataKey] = mac
	}
	pd := PhysicalDevice{
		ID:           id,
		IdentityKind: IDKindOf(id),
		DisplayName:  name,
		Model:        model,
		Type:         TypeTelevision,
		Capabilities: []EndpointCapability{{
			Protocol: "androidtv-remote-v2", Kind: CapRemoteControl,
			Endpoint: Endpoint{Host: host, Port: port}, Verified: false,
			Metadata: capMeta,
		}},
	}
	if mac != "" {
		pd.HardwareID = mac
	}
	return pd
}

// normalizeHardwareMAC returns a lowercase colon-separated MAC when raw
// parses as 12 hex digits (with ':' '-' or '.' separators), else "".
func normalizeHardwareMAC(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.NewReplacer(":", "", "-", "", ".", "").Replace(s)
	if len(s) != 12 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return ""
		}
	}
	return s[0:2] + ":" + s[2:4] + ":" + s[4:6] + ":" + s[6:8] + ":" + s[8:10] + ":" + s[10:12]
}

// FromDLNADevice builds a physical device from a MediaRenderer observation.
// The UDN is the protocol-scoped persistent identity; the service URLs remain
// attached to the playback capability for the connector to use.
func FromDLNADevice(name, manufacturer, model, udn, host string, port int, location, avTransportServiceType, avTransportURL, connectionManagerServiceType, connectionManagerURL string) PhysicalDevice {
	if port == 0 {
		port = 80
	}
	udn = strings.TrimSpace(udn)
	id := StableID(dlna.Protocol, udn, host)
	metadata := map[string]string{
		SerialMetadataKey:                         udn,
		dlna.MetadataLocation:                     location,
		dlna.MetadataAVTransportServiceType:       avTransportServiceType,
		dlna.MetadataAVTransportControlURL:        avTransportURL,
		dlna.MetadataConnectionManagerServiceType: connectionManagerServiceType,
		dlna.MetadataConnectionManagerControlURL:  connectionManagerURL,
	}
	return PhysicalDevice{
		ID:           id,
		IdentityKind: IDKindOf(id),
		DisplayName:  name,
		Manufacturer: manufacturer,
		Model:        model,
		HardwareID:   upnpHardwareID(udn),
		Type:         TypeTelevision,
		Capabilities: []EndpointCapability{{
			Protocol: dlna.Protocol, Kind: CapStreaming,
			Endpoint: Endpoint{Host: host, Port: port}, Verified: false,
			Metadata: metadata,
		}},
	}
}

func upnpHardwareID(value string) string {
	value = strings.TrimSpace(value)
	if separator := strings.Index(value, "::"); separator >= 0 {
		value = value[:separator]
	}
	if len(value) < len("uuid:") || !strings.EqualFold(value[:len("uuid:")], "uuid:") {
		return ""
	}
	value = strings.TrimSpace(value[len("uuid:"):])
	if value == "" {
		return ""
	}
	return "upnp-uuid:" + strings.ToLower(value)
}

// FromRokuDevice builds a physical device from a Roku discovery result.
// The Roku serial is the persistent identifier; display name is not identity.
// ECP device-info was read during Identify, so the remote capability is
// verified when a serial was actually returned; media playback is likewise
// only claimed then (its runtime availability is still per-session).
func FromRokuDevice(name, host, model, serial string, port int) PhysicalDevice {
	if port == 0 {
		port = RokuPort
	}
	verified := serial != ""
	capMeta := map[string]string{}
	if serial != "" {
		capMeta[SerialMetadataKey] = serial
	}
	id := StableID("roku-ecp", serial, host)
	return PhysicalDevice{
		ID:           id,
		IdentityKind: IDKindOf(id),
		DisplayName:  name,
		Model:        model,
		Type:         TypeTelevision,
		Capabilities: []EndpointCapability{
			{Protocol: "roku-ecp", Kind: CapRemoteControl,
				Endpoint: Endpoint{Host: host, Port: port}, Verified: verified, Metadata: capMeta},
			{Protocol: "roku-ecp", Kind: CapMediaPlayback,
				Endpoint: Endpoint{Host: host, Port: port}, Verified: verified, Metadata: capMeta},
		},
	}
}

// Validate reports structural problems (empty ID, capability without host).
func (p PhysicalDevice) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return fmt.Errorf("device identity: ID vacío (el nombre visible nunca es un identificador)")
	}
	for _, c := range p.Capabilities {
		if c.Endpoint.Host == "" {
			return fmt.Errorf("device %s: capability %s/%s sin host", p.ID, c.Protocol, c.Kind)
		}
	}
	return nil
}

// DiscoverySource is implemented by protocol discovery in adapters.
// A source produces PhysicalDevice observations only: it never registers
// them, opens sessions, or decides identity/reconciliation — that is
// devicesvc's job (Register / RegisterObservation). Sources are run
// concurrently; partial failure is reported per source so one broken
// mechanism cannot invalidate the others (see CollectSources and
// CollectSourcesProgress).
type DiscoverySource interface {
	// Name identifies the mechanism (e.g. "cast-mdns", "roku-ssdp+sweep")
	// for provenance and error reporting. It is not identity evidence.
	Name() string
	Discover(ctx context.Context) ([]PhysicalDevice, error)
}

// DiscoveryCoverageSource is an optional richer source contract. Discover
// remains the compatibility API for useful partial results; this method says
// whether the source actually covered its advertised search scope. Sources
// that cannot establish coverage must return false even when observations
// were found.
type DiscoveryCoverageSource interface {
	DiscoverWithCoverage(ctx context.Context) ([]PhysicalDevice, bool, error)
}

// Observation is one source's timestamped view of one physical device:
// the provenance envelope for fan-in registration. ObservedAt is when
// the source saw the device (zero = registration time); Source records
// which mechanism produced it. Endpoint provenance matters for lifecycle:
// a later scan from a source that did *not* observe a device is not
// evidence of disappearance for endpoints owned by other sources.
type Observation struct {
	Source     string
	Device     PhysicalDevice
	ObservedAt time.Time
}

// SourceResult is one source's outcome in a fan-in run. Useful partial
// observations may coexist with Err and Complete=false; the fan-in preserves
// them for listings while lifecycle code treats coverage conservatively.
type SourceResult struct {
	Source       string
	Observations []Observation
	Err          error
	Complete     bool
}

// CollectSources runs every source concurrently and returns one result
// per source (in input order). Cancellation of ctx propagates to all
// sources. Sources must not panic; a panic is a programming error, not a
// runtime condition to paper over. CollectSources owns no registration:
// callers feed Observations to a registrar (devicesvc.RegisterObservation)
// so reconciliation stays centralized. Each goroutine writes only its own
// result slot, so no shared mutable state needs a lock here.
func CollectSources(ctx context.Context, sources []DiscoverySource) []SourceResult {
	results := make([]SourceResult, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		if src == nil {
			results[i] = SourceResult{Source: "", Err: fmt.Errorf("fuente de descubrimiento nula")}
			continue
		}
		wg.Add(1)
		go func(slot int, s DiscoverySource) {
			defer wg.Done()
			results[slot] = discoverSourceResult(ctx, s)
		}(i, src)
	}
	wg.Wait()
	return results
}

// CollectSourcesProgress runs the same bounded source set as CollectSources,
// but reports each source as soon as it finishes instead of waiting for the
// slowest protocol. At most one goroutine per registered source is started.
func CollectSourcesProgress(ctx context.Context, sources []DiscoverySource, onResult func(SourceResult)) {
	if len(sources) == 0 {
		return
	}
	results := make(chan SourceResult, len(sources))
	for _, src := range sources {
		go func(s DiscoverySource) {
			results <- discoverSourceResult(ctx, s)
		}(src)
	}
	for range sources {
		select {
		case result := <-results:
			if onResult != nil {
				onResult(result)
			}
		case <-ctx.Done():
			return
		}
	}
}

func discoverSourceResult(ctx context.Context, src DiscoverySource) SourceResult {
	if src == nil {
		return SourceResult{Err: fmt.Errorf("fuente de descubrimiento nula")}
	}
	name := src.Name()
	var devs []PhysicalDevice
	var complete bool
	var err error
	if classified, ok := src.(DiscoveryCoverageSource); ok {
		devs, complete, err = classified.DiscoverWithCoverage(ctx)
	} else {
		devs, err = src.Discover(ctx)
		// An unclassified source is useful for listings but cannot certify
		// absence for endpoint lifecycle decisions.
	}
	res := SourceResult{Source: name, Err: err, Complete: complete && err == nil && ctx.Err() == nil}
	now := time.Now()
	for _, d := range devs {
		obs := Observation{Source: name, Device: d, ObservedAt: now}
		// Stamp per-capability freshness so endpoint expiry
		// (devicesvc.ExpireEndpointsOlderThan) is meaningful
		// even before the first merge.
		for j := range obs.Device.Capabilities {
			if obs.Device.Capabilities[j].ObservedAt.IsZero() {
				obs.Device.Capabilities[j].ObservedAt = now
			}
		}
		res.Observations = append(res.Observations, obs)
	}
	return res
}
