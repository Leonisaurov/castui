package device

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/leonisauro/castui/internal/dlna"
)

const (
	LGSSAPProtocol       = "lg-ssap"
	LGSSAPServiceType    = "urn:lge-com:service:webos-second-screen:1"
	LGSSAPDiscoveryName  = "lg-webos-ssap-ssdp"
	LGSSAPSecurePort     = 3001
	lgSSAPDefaultTimeout = 2 * time.Second
)

var searchLGSSAPSSDP = func(ctx context.Context) ([]dlna.SSDPResponse, error) {
	return dlna.SearchSSDP(ctx, LGSSAPServiceType)
}

// LGSSAPDiscovery locates webOS SSAP endpoints without probing other
// television protocols. Discovery is not authentication and never marks the
// remote capability verified.
type LGSSAPDiscovery struct {
	Timeout time.Duration
	Host    string
}

func (LGSSAPDiscovery) Name() string { return LGSSAPDiscoveryName }

func (d LGSSAPDiscovery) Discover(ctx context.Context) ([]PhysicalDevice, error) {
	targetHost := ""
	if strings.TrimSpace(d.Host) != "" {
		ip := net.ParseIP(strings.TrimSpace(d.Host))
		if ip == nil || ip.To4() == nil {
			return nil, fmt.Errorf("invalid LG SSAP IPv4 target %q", d.Host)
		}
		targetHost = ip.To4().String()
	}
	bctx := ctx
	if _, ok := ctx.Deadline(); !ok {
		timeout := d.Timeout
		if timeout <= 0 {
			timeout = lgSSAPDefaultTimeout
		}
		var cancel context.CancelFunc
		bctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	responses, err := searchLGSSAPSSDP(bctx)
	if err != nil {
		return nil, err
	}
	var out []PhysicalDevice
	seen := make(map[string]bool)
	responsesByID := make(map[string]dlna.SSDPResponse)
	for _, response := range responses {
		if !strings.EqualFold(response.ServiceType, LGSSAPServiceType) {
			continue
		}
		ip := net.ParseIP(strings.Trim(response.SourceHost, "[]"))
		if ip == nil || ip.To4() == nil {
			continue
		}
		if targetHost != "" && ip.To4().String() != targetHost {
			continue
		}
		physical := FromLGSSAPDevice(ip.String(), response.USN, LGSSAPSecurePort)
		if seen[physical.ID] {
			if responsesByID[physical.ID].Location == "" && response.Location != "" {
				responsesByID[physical.ID] = response
			}
			continue
		}
		seen[physical.ID] = true
		responsesByID[physical.ID] = response
		out = append(out, physical)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].PreferredName()) < strings.ToLower(out[j].PreferredName())
	})
	if len(out) == 1 {
		out[0] = enrichLGSSAPFromDLNA(bctx, out[0], responsesByID[out[0].ID])
	}
	return out, nil
}

func enrichLGSSAPFromDLNA(ctx context.Context, physical PhysicalDevice, response dlna.SSDPResponse) PhysicalDevice {
	if response.Location == "" || physical.HardwareID == "" {
		return physical
	}
	renderers, err := dlna.DiscoverWithResponses(ctx, []dlna.SSDPResponse{response}, nil)
	if err != nil {
		return physical
	}
	for _, renderer := range renderers {
		streaming := FromDLNADevice(renderer.Name, renderer.Manufacturer, renderer.Model,
			renderer.UDN, renderer.Host, renderer.Port, renderer.Location,
			renderer.AVTransportServiceType, renderer.AVTransportControlURL,
			renderer.ConnectionManagerServiceType, renderer.ConnectionManagerControlURL)
		if streaming.HardwareID != physical.HardwareID {
			continue
		}
		if renderer.Name != "" {
			physical.DisplayName = renderer.Name
		}
		if renderer.Manufacturer != "" {
			physical.Manufacturer = renderer.Manufacturer
		}
		physical.Model = renderer.Model
		for _, capability := range streaming.Capabilities {
			physical.MergeObserved(capability)
		}
		break
	}
	return physical
}

// FromLGSSAPDevice creates an unverified, remote-only observation. A matching
// UPnP UUID can later reconcile it with a DLNA renderer; host or name alone
// never links the two records.
func FromLGSSAPDevice(host, usn string, port int) PhysicalDevice {
	if port == 0 {
		port = LGSSAPSecurePort
	}
	hardwareID := upnpHardwareID(usn)
	id := StableID(LGSSAPProtocol, hardwareID, host)
	metadata := map[string]string{"ssdp_service_type": LGSSAPServiceType}
	if usn = strings.TrimSpace(usn); usn != "" {
		metadata["ssdp_usn"] = usn
	}
	return PhysicalDevice{
		ID:           id,
		IdentityKind: IDKindOf(id),
		DisplayName:  "LG webOS @ " + strings.TrimSpace(host),
		Manufacturer: "LG Electronics",
		HardwareID:   hardwareID,
		Type:         TypeTelevision,
		Metadata:     metadata,
		Capabilities: []EndpointCapability{{
			Protocol: LGSSAPProtocol,
			Kind:     CapRemoteControl,
			Endpoint: Endpoint{Host: strings.TrimSpace(host), Port: port},
			Verified: false,
		}},
	}
}
