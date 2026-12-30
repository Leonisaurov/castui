package device

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/grandcat/zeroconf"
)

// AndroidTVRemoteDiscoveryName is the provenance name for Android TV
// Remote Protocol v2 mDNS discovery.
const AndroidTVRemoteDiscoveryName = "androidtv-remote-v2-mdns"

// androidTVRemoteMDNSService is the Android TV Remote Service v2 service
// advertised by compatible Android TV / Google TV devices (port 6466).
const androidTVRemoteMDNSService = "_androidtvremote2._tcp"

// browseAndroidTVRemoteMDNS is a test seam around zeroconf browsing.
var browseAndroidTVRemoteMDNS = func(ctx context.Context, entries chan *zeroconf.ServiceEntry) error {
	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return err
	}
	return resolver.Browse(ctx, androidTVRemoteMDNSService, "local.", entries)
}

// AndroidTVRemoteDiscovery discovers Android TV Remote Protocol v2 devices
// over mDNS. The advertised endpoint is not trusted for control: Verified
// stays false until the remote connector confirms the device's TLS
// certificate identity. The TXT "bt" MAC, when present, is recorded as
// advertised hardware evidence so the same TV observed through multiple
// transports can reconcile without claiming authentication.
type AndroidTVRemoteDiscovery struct {
	Timeout time.Duration
}

func (AndroidTVRemoteDiscovery) Name() string { return AndroidTVRemoteDiscoveryName }

func (d AndroidTVRemoteDiscovery) Discover(ctx context.Context) ([]PhysicalDevice, error) {
	bctx := ctx
	if _, ok := ctx.Deadline(); !ok {
		timeout := d.Timeout
		if timeout <= 0 {
			timeout = 5 * time.Second
		}
		var cancel context.CancelFunc
		bctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	entries := make(chan *zeroconf.ServiceEntry, 16)
	if err := browseAndroidTVRemoteMDNS(bctx, entries); err != nil {
		return nil, err
	}
	var out []PhysicalDevice
	seen := map[string]bool{}
	for e := range entries {
		p, ok := androidTVRemoteDeviceFromEntry(e)
		if !ok || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].PreferredName()), strings.ToLower(out[j].PreferredName())
		if a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func androidTVRemoteDeviceFromEntry(e *zeroconf.ServiceEntry) (PhysicalDevice, bool) {
	if e == nil || e.Port <= 0 || e.Port > 65535 {
		return PhysicalDevice{}, false
	}
	host := ""
	if len(e.AddrIPv4) > 0 {
		host = e.AddrIPv4[0].String()
	} else if len(e.AddrIPv6) > 0 {
		host = e.AddrIPv6[0].String()
	}
	if host == "" {
		return PhysicalDevice{}, false
	}
	name := strings.TrimSpace(e.Instance)
	if name == "" {
		name = host
	}
	mac := ""
	for _, kv := range e.Text {
		if strings.HasPrefix(kv, "bt=") {
			mac = strings.TrimPrefix(kv, "bt=")
			break
		}
	}
	return FromAndroidTVRemoteDevice(name, host, "", mac, e.Port), true
}
