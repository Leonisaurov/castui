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

// ProtocolLabel is the display label for the endpoint's protocol,
// derived from the physical capability actually exposed (never from
// the legacy Kind guess): a Roku endpoint reports its ECP protocol, a
// Cast endpoint "cast", and anything else its own protocol string.
// Display only; routing never uses labels.
func (d Device) ProtocolLabel() string {
	p := d.Physical()
	if c, ok := p.RemoteEndpoint(); ok && c.Protocol != "" {
		return c.Protocol
	}
	if c, ok := p.StreamingEndpoint(); ok && c.Protocol != "" {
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

// legacySource adapts a protocol's legacy discovery function to the
// universal DiscoverySource contract: it produces PhysicalDevice
// observations (identity evidence intact) and retains the legacy rows
// (including protocol-specific display hints, carried in metadata) for
// the legacy-shaped Discover result. It performs discovery exactly once.
type legacySource struct {
	name string
	fn   func(ctx context.Context) ([]Device, error)
}

func (s legacySource) Name() string { return s.name }

func (s legacySource) Discover(ctx context.Context) ([]PhysicalDevice, error) {
	devs, err := s.fn(ctx)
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
		legacySource{name: "roku-ssdp+sweep", fn: func(ctx context.Context) ([]Device, error) {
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
		AndroidTVDiscovery{},
		AndroidTVRemoteDiscovery{},
		dlnaDiscoverySource{},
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
// the CollectSources fan-in) and returns every device in the legacy
// shape. Individual failures are tolerated while at least one source
// answered; a total failure reports each source's error. Duplicate
// observations of the same physical device merge through the same
// conversion the registry uses, so the legacy list and devicesvc agree.
func Discover(ctx context.Context) ([]Device, error) {
	results := CollectSources(ctx, discoverySources())

	var out []Device
	seen := map[string]int{} // physical ID -> index in out (first wins for shape)
	var errs []string
	for _, res := range results {
		if res.Err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", res.Source, res.Err))
			continue
		}
		for _, obs := range res.Observations {
			p := obs.Device
			if idx, dup := seen[p.ID]; dup {
				// Same physical device seen again (e.g. same TV via two
				// mechanisms): merge capabilities into the first row so
				// the list never shows one TV twice under two protocols
				// unless identity evidence is genuinely separate.
				merged := out[idx].Physical()
				for _, c := range p.Capabilities {
					merged.MergeObserved(c)
				}
				source := out[idx].Source
				if source == "" {
					source = res.Source
				}
				out[idx] = physicalToLegacy(merged, source)
				continue
			}
			seen[p.ID] = len(out)
			out = append(out, physicalToLegacy(p, res.Source))
		}
	}
	// Deterministic presentation order: protocol label, then name.
	// (Previously Cast kinds sorted first by the legacy Kind, which
	// silently reordered any future protocol.)
	sort.Slice(out, func(i, j int) bool {
		if a, b := out[i].ProtocolLabel(), out[j].ProtocolLabel(); a != b {
			return a < b
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	if len(out) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("descubrir dispositivos: %s", strings.Join(errs, "; "))
	}
	return out, nil
}

// Resolve accepts a name, IP or host:port. For literal addresses it probes
// Roku ECP, then matches a bounded DLNA discovery result before falling back
// to Cast; names match the unified discovery results.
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
			for _, discovered := range dlnaDevices {
				if !strings.EqualFold(discovered.Host, host) || hasPort && discovered.Port != port {
					continue
				}
				return FromDLNA(discovered), nil
			}
		}
		cd, cerr := cast.Resolve(ctx, target)
		if cerr == nil {
			return FromCast(cd), nil
		}
		if dlnaErr != nil {
			return Device{}, fmt.Errorf("no se pudo resolver %q: Roku: %v; DLNA: %v; Cast: %w", target, err, dlnaErr, cerr)
		}
		return Device{}, fmt.Errorf("no se pudo resolver %q: Roku: %v; Cast: %w", target, err, cerr)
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
