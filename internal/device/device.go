// Package device is the unified device model: Cast receivers and Rokus share
// one type, discovery and resolution.
package device

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/dlna"
	"github.com/leonisauro/castui/internal/roku"
)

// Kind identifies the device protocol.
type Kind string

const (
	KindCast            Kind = "cast"
	KindRoku            Kind = "roku"
	KindDLNA            Kind = "dlna"
	KindAndroidTV       Kind = "androidtv-adb"
	KindAndroidTVRemote Kind = "androidtv-remote-v2"
)

// CastPort, RokuPort and AndroidTVPort are the default control ports.
const (
	CastPort            = 8009
	RokuPort            = 8060
	AndroidTVPort       = 5555
	AndroidTVRemotePort = 6466
	AndroidTVPairPort   = 6467
)

// Device is one discovered (or addressed) receiver.
type Device struct {
	Kind           Kind
	Name           string
	Host           string
	Port           int
	Model          string
	ID             string
	Hint           string
	Source         string // discovery mechanism provenance (not identity); optional
	PhysicalDevice *PhysicalDevice
}

// IsRoku reports whether this is a Roku.
func (d Device) IsRoku() bool { return d.Kind == KindRoku }

// --- universal model bridge (docs/architecture.md §3) ---------------------
// The legacy Kind-based Device above remains for Cast/Roku discovery
// compatibility. New code should use PhysicalDevice; these helpers derive
// it from a legacy Device so old call sites (picker, tabs) can migrate
// incrementally without touching discovery.

// Physical returns the manufacturer-independent device for this endpoint.
func (d Device) Physical() PhysicalDevice {
	if d.PhysicalDevice != nil {
		return d.PhysicalDevice.Clone()
	}
	switch d.Kind {
	case KindRoku:
		return FromRokuDevice(d.Name, d.Host, d.Model, d.ID, d.Port)
	case KindDLNA:
		return FromDLNADevice(d.Name, "", d.Model, d.ID, d.Host, d.Port, "", "", "", "", "")
	case KindAndroidTV:
		return FromAndroidTVDevice(d.Name, d.Host, d.Model, d.ID, d.Port)
	case KindAndroidTVRemote:
		return FromAndroidTVRemoteDevice(d.Name, d.Host, d.Model, d.ID, d.Port)
	case KindCast, "":
		return FromCastDevice(d.Name, d.Host, d.Model, d.ID, d.Port)
	default:
		return PhysicalDevice{ID: d.ID, DisplayName: d.Name, Model: d.Model, Type: TypeUnknown}
	}
}

// PhysicalID is the stable identity of this endpoint: Device.Physical().ID.
// Routing always keys by this; there is no per-capability ID variant
// (the old RemoteDeviceID/StreamingDeviceID pair duplicated it with a
// manufacturer guess and were removed).
func (d Device) PhysicalID() string { return d.Physical().ID }

// ProtocolLabel is the streaming protocol label, falling back to remote
// control when no streaming endpoint exists. Routing never uses labels.
func (d Device) ProtocolLabel() string {
	p := d.Physical()
	if c, ok := p.StreamingEndpoint(); ok && c.Protocol != "" {
		return c.Protocol
	}
	if c, ok := p.RemoteEndpoint(); ok && c.Protocol != "" {
		return c.Protocol
	}
	if d.IsRoku() {
		return "roku-ecp"
	}
	if d.Kind == KindCast || d.Kind == "" {
		return "cast"
	}
	return string(d.Kind)
}

// Addr is host:port with the default port of the device kind.
func (d Device) Addr() string {
	port := d.Port
	if port == 0 {
		switch d.Kind {
		case KindRoku:
			port = RokuPort
		case KindAndroidTV:
			port = AndroidTVPort
		case KindAndroidTVRemote:
			port = AndroidTVRemotePort
		case KindDLNA:
			port = 80
		case KindCast, "":
			port = CastPort
		default:
			port = 80
		}
	}
	return net.JoinHostPort(d.Host, strconv.Itoa(port))
}

// String is the one-line label used by pickers and error messages.
func (d Device) String() string {
	s := d.Name
	if s == "" {
		s = d.Host
	}
	if d.Model != "" {
		s += " (" + d.Model + ")"
	}
	if d.Host != "" {
		s += " " + d.Addr()
	}
	return s
}

// FromCast converts a Cast discovery result.
func FromCast(d cast.Device) Device {
	return Device{Kind: KindCast, Name: d.Name, Host: d.Host, Port: d.Port, Model: d.Model, ID: d.ID}
}

// FromRoku converts a Roku discovery result.
func FromRoku(d roku.Device) Device {
	return Device{Kind: KindRoku, Name: d.Name, Host: d.Host, Port: d.Port, Model: d.Model, ID: d.ID, Hint: d.Hint}
}

// FromDLNA converts a validated UPnP MediaRenderer observation and preserves
// its protocol descriptors for session creation after the legacy list pass.
func FromDLNA(d dlna.Device) Device {
	physical := FromDLNADevice(d.Name, d.Manufacturer, d.Model, d.UDN, d.Host, d.Port,
		d.Location, d.AVTransportServiceType, d.AVTransportControlURL,
		d.ConnectionManagerServiceType, d.ConnectionManagerControlURL)
	return Device{
		Kind: KindDLNA, Name: d.Name, Host: d.Host, Port: d.Port, Model: d.Model, ID: d.UDN,
		PhysicalDevice: &physical,
	}
}

// identifyRoku is a seam for tests (the real one talks ECP).
var identifyRoku = roku.Identify
var discoverDLNA = dlna.Discover
var discoverDLNAAt = func(ctx context.Context, host string) ([]dlna.Device, error) {
	return dlna.DiscoverAt(ctx, host)
}

// legacySource adapts a protocol's legacy discovery function to the
// universal DiscoverySource contract: it produces PhysicalDevice
// observations (identity evidence intact) and retains the legacy rows
// (including protocol-specific display hints, carried in metadata) for
// the legacy-shaped Discover result. It performs discovery exactly once.
type legacySource struct {
	name       string
	fn         func(ctx context.Context) ([]Device, error)
	coverageFn func(ctx context.Context) ([]Device, bool, error)
}

// coverageAdapter preserves a legacy source's output while making an
// unexpired, successful browse explicit to the lifecycle fan-in. Sources with
// nested mechanisms (Roku and DLNA) provide their own classified method.
type coverageAdapter struct{ DiscoverySource }

func (s coverageAdapter) DiscoverWithCoverage(ctx context.Context) ([]PhysicalDevice, bool, error) {
	devices, err := s.DiscoverySource.Discover(ctx)
	return devices, err == nil && ctx.Err() == nil, err
}

func (s legacySource) Name() string { return s.name }

func (s legacySource) Discover(ctx context.Context) ([]PhysicalDevice, error) {
	var devs []Device
	var err error
	if s.fn != nil {
		devs, err = s.fn(ctx)
	} else if s.coverageFn != nil {
		devs, _, err = s.coverageFn(ctx)
	}
	if err != nil {
		return nil, err
	}
	out := make([]PhysicalDevice, 0, len(devs))
	for _, d := range devs {
		p := d.Physical()
		if d.Hint != "" {
			// The hint lives in device metadata here, but it is a
			// *session* property at runtime (whether Media Assistant is
			// installed right now; see roku.Session.Hint). Discovery
			// publishes the hint observed at scan time; the TUI displays
			// the live session hint once connected
			// (bindSessionCapabilities). The metadata copy must never
			// outrank the live one.
			if p.Metadata == nil {
				p.Metadata = map[string]string{}
			}
			p.Metadata[HintMetadataKey] = d.Hint
		}
		out = append(out, p)
	}
	return out, nil
}

func (s legacySource) DiscoverWithCoverage(ctx context.Context) ([]PhysicalDevice, bool, error) {
	var devs []Device
	var complete bool
	var err error
	if s.coverageFn != nil {
		devs, complete, err = s.coverageFn(ctx)
	} else if s.fn != nil {
		devs, err = s.fn(ctx)
		complete = err == nil && ctx.Err() == nil
	}
	if err != nil {
		return nil, false, err
	}
	physical, err := (legacySource{name: s.name, fn: func(context.Context) ([]Device, error) { return devs, nil }}).Discover(ctx)
	return physical, complete && ctx.Err() == nil, err
}

// HintMetadataKey carries a legacy protocol display hint (e.g. the Roku
// "install Media Assistant" instruction) on a PhysicalDevice. Display
// metadata only: never identity evidence, never routed on.
const HintMetadataKey = "hint"

// discoverySources is the fan-in set for Discover, in deterministic
// order. Adding a future mechanism is adding one entry here (plus its
// legacy adapter if it must appear in the legacy list) — no core rewrite.
func discoverySources() []DiscoverySource {
	return []DiscoverySource{
		legacySource{name: "cast-mdns", fn: func(ctx context.Context) ([]Device, error) {
			raw, err := cast.Discover(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]Device, 0, len(raw))
			for _, d := range raw {
				out = append(out, FromCast(d))
			}
			return out, nil
		}},
		legacySource{name: "roku-ssdp+sweep", coverageFn: func(ctx context.Context) ([]Device, bool, error) {
			raw, complete, err := roku.DiscoverWithCompleteness(ctx)
			if err != nil {
				return nil, false, err
			}
			out := make([]Device, 0, len(raw))
			for _, d := range raw {
				out = append(out, FromRoku(d))
			}
			return out, complete, nil
		}, fn: func(ctx context.Context) ([]Device, error) {
			raw, err := roku.Discover(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]Device, 0, len(raw))
			for _, d := range raw {
				out = append(out, FromRoku(d))
			}
			return out, nil
		}},
		coverageAdapter{DiscoverySource: AndroidTVDiscovery{}},
		coverageAdapter{DiscoverySource: AndroidTVRemoteDiscovery{}},
		dlnaDiscoverySource{},
		LGSSAPDiscovery{},
	}
}

// physicalToLegacy converts a fan-in observation back to the legacy
// Device shape for the picker/headless lists, restoring display hints
// from metadata. Routing never uses this; identity is Physical().ID.
func physicalToLegacy(p PhysicalDevice, source string) Device {
	d := Device{Name: p.DisplayName, Model: p.Model, Hint: p.Metadata[HintMetadataKey], Source: source}
	physical := p.Clone()
	d.PhysicalDevice = &physical
	if c, ok := p.PrimaryEndpoint(); ok {
		d.Kind = KindForProtocol(c.Protocol)
		d.Host = c.Endpoint.Host
		d.Port = c.Endpoint.Port
		if id, ok2 := c.Metadata[SerialMetadataKey]; ok2 {
			d.ID = id
		}
	}
	return d
}

// Discover browses every registered discovery source in parallel (via
// the CollectSourcesProgress fan-in) and returns every device in the legacy
// shape. Individual failures are tolerated while at least one source
// answered; a total failure reports each source's error. Duplicate
// observations of the same physical device merge through the same
// conversion the registry uses, so the legacy list and devicesvc agree.
func Discover(ctx context.Context) ([]Device, error) {
	var out []Device
	err := DiscoverProgress(ctx, func(batch []Device) {
		out = MergeDiscoveredDevices(out, batch)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DiscoverProgress runs the normal discovery sources concurrently and calls
// publish once for each source that returns devices. Results are source-local
// batches, not cumulative snapshots; callers can update endpoint ownership
// without refreshing timestamps for sources that have not completed again.
func DiscoverProgress(ctx context.Context, publish func([]Device)) error {
	_, err := DiscoverProgressWithCompleteness(ctx, publish)
	return err
}

// DiscoverProgressWithCompleteness reports whether every discovery source
// completed successfully, separately from its compatibility error result.
// Partial observations remain useful to callers such as the CLI, so a
// partial scan can return (false, nil) when at least one source found devices.
func DiscoverProgressWithCompleteness(ctx context.Context, publish func([]Device)) (bool, error) {
	return DiscoverSourcesProgressWithCompleteness(ctx, discoverySources(), publish)
}

// DiscoverSourcesProgressWithCompleteness is the injectable-source variant
// used by deterministic tests and composition roots that need a trustworthy
// scan-completeness signal for freshness decisions.
func DiscoverSourcesProgressWithCompleteness(ctx context.Context, sources []DiscoverySource, publish func([]Device)) (bool, error) {
	var merged []Device
	var errs []string
	allComplete := true
	completed := 0
	CollectSourcesProgress(ctx, sources, func(result SourceResult) {
		completed++
		if result.Err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", result.Source, result.Err))
			allComplete = false
		}
		if !result.Complete {
			allComplete = false
		}
		batch := make([]Device, 0, len(result.Observations))
		for _, obs := range result.Observations {
			batch = append(batch, physicalToLegacy(obs.Device, obs.Source))
		}
		if len(batch) == 0 {
			return
		}
		merged = MergeDiscoveredDevices(merged, batch)
		if publish != nil {
			publish(batch)
		}
	})
	complete := len(sources) > 0 && completed == len(sources) && ctx.Err() == nil && len(errs) == 0 && allComplete
	if ctx.Err() != nil {
		if len(merged) == 0 {
			return false, ctx.Err()
		}
		return false, nil
	}
	if len(merged) == 0 && len(errs) > 0 {
		return complete, fmt.Errorf("descubrir dispositivos: %s", strings.Join(errs, "; "))
	}
	return complete, nil
}

// MergeDiscoveredDevices combines discovery batches only when their physical
// IDs or advertised hardware IDs provide shared identity evidence. A display
// name or endpoint host alone is deliberately insufficient.
func MergeDiscoveredDevices(existing, incoming []Device) []Device {
	var out []Device
	seen := make(map[string]int)
	for _, d := range existing {
		out = appendDiscoveredObservation(out, seen, Observation{Source: d.Source, Device: d.Physical()})
	}
	for _, d := range incoming {
		out = appendDiscoveredObservation(out, seen, Observation{Source: d.Source, Device: d.Physical()})
	}
	sortDiscoveredDevices(out)
	return out
}

func sortDiscoveredDevices(devices []Device) {
	// Deterministic presentation order: protocol label, then name.
	// (Previously Cast kinds sorted first by the legacy Kind, which
	// silently reordered any future protocol.)
	sort.Slice(devices, func(i, j int) bool {
		if a, b := devices[i].ProtocolLabel(), devices[j].ProtocolLabel(); a != b {
			return a < b
		}
		return strings.ToLower(devices[i].Name) < strings.ToLower(devices[j].Name)
	})
}

func appendDiscoveredObservation(out []Device, seen map[string]int, obs Observation) []Device {
	p := obs.Device
	idx, duplicate := seen["id:"+p.ID]
	if !duplicate && p.HardwareID != "" {
		idx, duplicate = seen["hardware:"+p.HardwareID]
	}
	if duplicate {
		merged := out[idx].Physical()
		if merged.HardwareID == "" {
			merged.HardwareID = p.HardwareID
		}
		for _, capability := range p.Capabilities {
			merged.MergeObserved(capability)
		}
		source := out[idx].Source
		if source == "" {
			source = obs.Source
		}
		out[idx] = physicalToLegacy(merged, source)
		seen["id:"+p.ID] = idx
		if merged.HardwareID != "" {
			seen["hardware:"+merged.HardwareID] = idx
		}
		return out
	}

	idx = len(out)
	seen["id:"+p.ID] = idx
	if p.HardwareID != "" {
		seen["hardware:"+p.HardwareID] = idx
	}
	return append(out, physicalToLegacy(p, obs.Source))
}

// Resolve accepts a name, IP or host:port. For literal addresses it verifies
// Roku ECP, then checks multicast and single-host DLNA discovery before
// falling back to Cast; names match the unified discovery results.
func Resolve(ctx context.Context, target string) (Device, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return Device{}, fmt.Errorf("empty device target")
	}
	host, port, hasPort := splitTarget(target)

	if net.ParseIP(host) != nil || hasPort {
		// An explicit Cast port means Cast; don't waste a Roku probe.
		if hasPort && port == CastPort {
			d, err := cast.Resolve(ctx, target)
			if err != nil {
				return Device{}, err
			}
			return FromCast(d), nil
		}
		rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		rd, err := identifyRoku(rctx, host)
		cancel()
		if err == nil {
			return FromRoku(rd), nil
		}
		if hasPort && port == RokuPort {
			return Device{}, fmt.Errorf("Roku no responde en %s:%d: %w", host, RokuPort, err)
		}
		dlnaCtx, dlnaCancel := context.WithTimeout(ctx, 2*time.Second)
		dlnaDevices, dlnaErr := discoverDLNA(dlnaCtx)
		dlnaCancel()
		if dlnaErr == nil {
			if resolved, ok := matchingDLNA(dlnaDevices, host, port, hasPort); ok {
				return FromDLNA(resolved), nil
			}
		}
		var targeted []dlna.Device
		var targetErr error
		if net.ParseIP(host) != nil {
			targetCtx, targetCancel := context.WithTimeout(ctx, 6*time.Second)
			targeted, targetErr = discoverDLNAAt(targetCtx, host)
			targetCancel()
		}
		if resolved, ok := matchingDLNA(targeted, host, port, hasPort); ok {
			return FromDLNA(resolved), nil
		}
		if dlnaErr != nil && targetErr != nil {
			dlnaErr = fmt.Errorf("multicast: %v; targeted: %w", dlnaErr, targetErr)
		} else if targetErr != nil {
			dlnaErr = targetErr
		} else if dlnaErr == nil {
			dlnaErr = fmt.Errorf("no MediaRenderer matched %s", host)
		}
		cd, cerr := cast.Resolve(ctx, target)
		if cerr == nil {
			return FromCast(cd), nil
		}
		return Device{}, fmt.Errorf("no se pudo resolver %q: Roku: %v; DLNA: %v; Cast: %w", target, err, dlnaErr, cerr)
	}

	devices, err := Discover(ctx)
	if err != nil {
		return Device{}, err
	}
	d, ok, err := matchDevice(devices, target)
	if err != nil {
		return Device{}, err
	}
	if !ok {
		return Device{}, fmt.Errorf("no hay dispositivo que coincida con %q", target)
	}
	return d, nil
}

func matchingDLNA(devices []dlna.Device, host string, port int, hasPort bool) (dlna.Device, bool) {
	for _, discovered := range devices {
		if !strings.EqualFold(discovered.Host, host) || hasPort && discovered.Port != port {
			continue
		}
		return discovered, true
	}
	return dlna.Device{}, false
}

func splitTarget(target string) (host string, port int, hasPort bool) {
	if h, p, err := net.SplitHostPort(target); err == nil {
		n, _ := strconv.Atoi(p)
		return h, n, true
	}
	return target, 0, false
}

// matchDevice implements the name rules: exact (case-insensitive) wins, then a
// unique prefix. Ambiguous prefixes are an error rather than a guess.
func matchDevice(devices []Device, target string) (Device, bool, error) {
	t := strings.ToLower(target)
	for _, d := range devices {
		if strings.ToLower(d.Name) == t {
			return d, true, nil
		}
	}
	var matches []Device
	for _, d := range devices {
		if strings.HasPrefix(strings.ToLower(d.Name), t) {
			matches = append(matches, d)
		}
	}
	switch len(matches) {
	case 0:
		return Device{}, false, nil
	case 1:
		return matches[0], true, nil
	default:
		names := make([]string, len(matches))
		for i, d := range matches {
			names[i] = d.Name
		}
		return Device{}, false, fmt.Errorf("%q es ambiguo: coincide con %s", target, strings.Join(names, ", "))
	}
}
