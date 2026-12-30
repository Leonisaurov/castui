package cast

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/grandcat/zeroconf"
)

// Device is one Cast receiver found on the LAN (or addressed directly).
type Device struct {
	Name  string `json:"name"`
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Model string `json:"model,omitempty"`
	ID    string `json:"id,omitempty"`
}

// Addr is host:port, defaulting to the Cast port.
func (d Device) Addr() string {
	port := d.Port
	if port == 0 {
		port = 8009
	}
	return net.JoinHostPort(d.Host, fmt.Sprint(port))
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

// Discover browses _googlecast._tcp via mDNS and returns every answering
// device. The browse is bounded to 5 seconds when ctx has no deadline of its
// own (a short browse misses slow responders); zeroconf closes the entry
// channel when the browse context ends.
func Discover(ctx context.Context) ([]Device, error) {
	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return nil, err
	}

	bctx := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		bctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}

	entries := make(chan *zeroconf.ServiceEntry, 16)
	if err := resolver.Browse(bctx, "_googlecast._tcp", "local.", entries); err != nil {
		return nil, err
	}

	var devices []Device
	seen := make(map[string]bool)
	for e := range entries { // zeroconf closes the channel when bctx ends
		d, ok := deviceFromEntry(e)
		if !ok || seen[d.Addr()] {
			continue
		}
		seen[d.Addr()] = true
		devices = append(devices, d)
	}
	sort.Slice(devices, func(i, j int) bool {
		return strings.ToLower(devices[i].Name) < strings.ToLower(devices[j].Name)
	})
	return devices, nil
}

// deviceFromEntry builds a device from one mDNS answer. TXT records carry the
// useful identity: fn= is the user-visible name, id= a stable UUID, md= the
// model.
func deviceFromEntry(e *zeroconf.ServiceEntry) (Device, bool) {
	if e == nil || len(e.AddrIPv4) == 0 {
		return Device{}, false
	}
	d := Device{
		Name: strings.TrimSpace(e.Instance),
		Host: e.AddrIPv4[0].String(),
		Port: e.Port,
	}
	if d.Port == 0 {
		d.Port = 8009
	}
	for _, txt := range e.Text {
		k, v, ok := strings.Cut(txt, "=")
		if !ok {
			continue
		}
		switch k {
		case "fn":
			if v != "" {
				d.Name = v
			}
		case "id":
			d.ID = v
		case "md":
			d.Model = v
		}
	}
	if d.Name == "" {
		d.Name = d.Host
	}
	return d, true
}

// Resolve turns a user target into a Device. It accepts an IP, host:port or a
// name matched against mDNS results (exact case-insensitive first, then
// prefix). An IP target never touches mDNS.
func Resolve(ctx context.Context, target string) (Device, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return Device{}, fmt.Errorf("empty device target")
	}
	if ip := net.ParseIP(target); ip != nil {
		return Device{Name: target, Host: target, Port: 8009}, nil
	}
	if host, port, err := net.SplitHostPort(target); err == nil {
		if ip := net.ParseIP(host); ip != nil {
			return Device{Name: target, Host: host, Port: atoiPort(port)}, nil
		}
		// A literal host:port is taken at face value too: no mDNS needed.
		return Device{Name: target, Host: host, Port: atoiPort(port)}, nil
	}

	devices, err := Discover(ctx)
	if err != nil {
		return Device{}, fmt.Errorf("discover devices: %w", err)
	}
	d, ok, err := matchDevice(devices, target)
	if err != nil {
		return Device{}, err
	}
	if !ok {
		return Device{}, fmt.Errorf("no Cast device matches %q", target)
	}
	return d, nil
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
		return Device{}, false, fmt.Errorf("%q is ambiguous: matches %s", target, strings.Join(names, ", "))
	}
}

func atoiPort(s string) int {
	var p int
	fmt.Sscanf(s, "%d", &p)
	if p == 0 {
		return 8009
	}
	return p
}
