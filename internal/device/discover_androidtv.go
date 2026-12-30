package device

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/grandcat/zeroconf"
)

// AndroidTVDiscoveryName is the provenance name for the Android TV ADB
// mDNS discovery mechanism (not identity evidence).
const AndroidTVDiscoveryName = "androidtv-adb-mdns"

// androidTVMDNSService is the Android 11+ wireless-debugging *connection*
// service. The separate _adb-tls-pairing._tcp service is deliberately not
// browsed: it advertises the temporary pairing port, never the connection
// endpoint (pairing input belongs to the adapter's PairFields).
const androidTVMDNSService = "_adb-tls-connect._tcp"

// browseAndroidTVMDNS is a test seam around zeroconf's mDNS browse. The
// production implementation mirrors cast.Discover: entries is closed by
// zeroconf when ctx ends.
var browseAndroidTVMDNS = func(ctx context.Context, entries chan *zeroconf.ServiceEntry) error {
	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return err
	}
	return resolver.Browse(ctx, androidTVMDNSService, "local.", entries)
}

// AndroidTVDiscovery is the DiscoverySource that browses Android TV
// wireless-debugging endpoints advertised on the LAN. It produces
// unverified, endpoint-derived (provisional) observations: the mDNS record
// carries a service instance name and address/port only, so the instance
// string is display text and never identity evidence. Registration and
// runtime verification belong to devicesvc/connector (never this source).
type AndroidTVDiscovery struct {
	// Timeout bounds a browse without a caller deadline (default 5s).
	Timeout time.Duration
}

func (AndroidTVDiscovery) Name() string { return AndroidTVDiscoveryName }

func (d AndroidTVDiscovery) Discover(ctx context.Context) ([]PhysicalDevice, error) {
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
	if err := browseAndroidTVMDNS(bctx, entries); err != nil {
		return nil, err
	}
	var out []PhysicalDevice
	seen := map[string]bool{}
	for e := range entries {
		p, ok := androidTVDeviceFromEntry(e)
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

func androidTVDeviceFromEntry(e *zeroconf.ServiceEntry) (PhysicalDevice, bool) {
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
	// Deliberately ignore e.Text: no TXT identity field is established
	// for _adb-tls-connect._tcp in the project evidence base, so the
	// instance name stays display-only and the ID stays provisional.
	return FromAndroidTVDevice(name, host, "", "", e.Port), true
}
