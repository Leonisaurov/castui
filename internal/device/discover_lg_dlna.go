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

const LGDLNADiscoveryName = "lg-targeted-dlna"

var searchLGDLNASSDP = func(ctx context.Context) ([]dlna.SSDPResponse, error) {
	return dlna.SearchSSDP(ctx, dlna.MediaRendererDeviceType)
}

// LGDLNADiscovery checks one owner-selected IPv4 target for a compatible
// UPnP MediaRenderer. SSDP responses from other hosts are discarded before
// their description URLs are fetched.
type LGDLNADiscovery struct {
	Host    string
	Timeout time.Duration
}

func (LGDLNADiscovery) Name() string { return LGDLNADiscoveryName }

func (d LGDLNADiscovery) Discover(ctx context.Context) ([]PhysicalDevice, error) {
	ip := net.ParseIP(strings.TrimSpace(d.Host))
	if ip == nil || ip.To4() == nil {
		return nil, fmt.Errorf("invalid targeted DLNA IPv4 host %q", d.Host)
	}
	targetHost := ip.To4().String()
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	responses, err := searchLGDLNASSDP(dctx)
	if err != nil {
		return nil, err
	}
	targetResponses := make([]dlna.SSDPResponse, 0, len(responses))
	for _, response := range responses {
		if !strings.EqualFold(response.ServiceType, dlna.MediaRendererDeviceType) {
			continue
		}
		sourceIP := net.ParseIP(strings.Trim(response.SourceHost, "[]"))
		if sourceIP == nil || sourceIP.To4() == nil || sourceIP.To4().String() != targetHost {
			continue
		}
		targetResponses = append(targetResponses, response)
	}
	if len(targetResponses) == 0 {
		return nil, nil
	}
	renderers, err := dlna.DiscoverWithResponses(dctx, targetResponses, nil)
	if err != nil {
		return nil, err
	}
	out := make([]PhysicalDevice, 0, len(renderers))
	for _, renderer := range renderers {
		if sourceIP := net.ParseIP(strings.Trim(renderer.Host, "[]")); sourceIP == nil ||
			sourceIP.To4() == nil || sourceIP.To4().String() != targetHost {
			continue
		}
		renderer.Host = targetHost
		out = append(out, FromDLNA(renderer).Physical())
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].PreferredName()) < strings.ToLower(out[j].PreferredName())
	})
	return out, nil
}
