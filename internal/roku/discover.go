package roku

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Device is one Roku found on the LAN.
type Device struct {
	Name          string
	Host          string
	Port          int
	Model         string
	ID            string
	HasPlayOnRoku bool
	PowerMode     string
	Apps          []App
	AppsKnown     bool
	Hint          string
}

// Addr is host:port (8060 by default).
func (d Device) Addr() string {
	port := d.Port
	if port == 0 {
		port = ECPPort
	}
	return net.JoinHostPort(d.Host, fmt.Sprint(port))
}

// HasApp reports whether the app id is in the list.
func HasApp(apps []App, id string) bool {
	for _, a := range apps {
		if a.ID == id {
			return true
		}
	}
	return false
}

// HintForApps is the permanent instruction shown when Media Assistant is
// missing ("" when it is installed).
func HintForApps(apps []App) string {
	if HasApp(apps, MediaAssistantAppID) {
		return ""
	}
	return `instala Media Assistant (canal 782875) y activa "Control by mobile apps → Network access"`
}

// ComputeHint summarizes what the user may need to do on this device.
func (d Device) ComputeHint() string {
	var parts []string
	if d.PowerMode != "" && !strings.EqualFold(d.PowerMode, "PowerOn") {
		parts = append(parts, "en standby ("+d.PowerMode+")")
	}
	switch {
	case !d.AppsKnown:
		parts = append(parts, "no se pudieron consultar las apps")
	case !HasApp(d.Apps, MediaAssistantAppID):
		parts = append(parts, "instala Media Assistant (canal 782875)")
	}
	return strings.Join(parts, " · ")
}

// Identify queries one Roku at host:8060 and builds a Device.
func Identify(ctx context.Context, host string) (Device, error) {
	return identifyClient(ctx, NewClient(host, ECPPort))
}

func identifyClient(ctx context.Context, c *Client) (Device, error) {
	info, err := c.GetDeviceInfo(ctx)
	if err != nil {
		return Device{}, err
	}
	apps, appsErr := c.Apps(ctx)
	d := Device{
		Name:          info.Name,
		Host:          c.Host,
		Port:          c.Port,
		Model:         modelLabel(info),
		ID:            info.Serial,
		HasPlayOnRoku: info.HasPlayOnRoku,
		PowerMode:     info.PowerMode,
		Apps:          apps,
		AppsKnown:     appsErr == nil,
	}
	if d.Name == "" {
		d.Name = c.Host
	}
	d.Hint = d.ComputeHint()
	return d, nil
}

func modelLabel(info DeviceInfo) string {
	model := strings.TrimSpace(info.Model)
	num := strings.TrimSpace(info.ModelNumber)
	switch {
	case model == "":
		return num
	case num == "" || strings.Contains(model, num):
		return model
	default:
		return model + " (" + num + ")"
	}
}

// Discover finds Rokus on the LAN: SSDP M-SEARCH (roku:ecp) plus a unicast ECP
// sweep fallback of the local /24s. Rokus can stop answering SSDP after a
// while (e.g. sitting idle on the home screen), so the sweep keeps
// --list-devices, the picker and -d <name> working without multicast. Both run
// in parallel; the sweep is bounded so discovery still fits inside the Cast
// mDNS browse budget.
func Discover(ctx context.Context) ([]Device, error) {
	return discoverWith(ctx, ssdpSearch, sweepECPDefault, Identify)
}

// DiscoverWithCompleteness is Discover's lifecycle-safe variant. It preserves
// partial observations but reports false whenever any discovery mechanism,
// bounded sweep, or announced candidate could not be fully checked.
func DiscoverWithCompleteness(ctx context.Context) ([]Device, bool, error) {
	return discoverWithCompleteness(ctx, ssdpSearch, sweepECPDefaultClassified, Identify)
}

type sweepResult struct {
	hosts    []string
	err      error
	complete bool
}

func discoverWithCompleteness(ctx context.Context,
	ssdpFn func(context.Context, time.Duration) ([]string, error),
	sweepFn func(context.Context) ([]string, bool, error),
	identifyFn func(context.Context, string) (Device, error),
) ([]Device, bool, error) {
	type ssdpResult struct {
		hosts []string
		err   error
	}
	ssdpCh := make(chan ssdpResult, 1)
	sweepCh := make(chan sweepResult, 1)
	go func() { h, err := ssdpFn(ctx, 3*time.Second); ssdpCh <- ssdpResult{h, err} }()
	go func() { h, complete, err := sweepFn(ctx); sweepCh <- sweepResult{h, err, complete} }()
	sd, sw := <-ssdpCh, <-sweepCh
	hosts := mergeHosts(sd.hosts, sw.hosts)
	devices := make([]Device, 0, len(hosts))
	complete := sd.err == nil && sw.err == nil && sw.complete && ctx.Err() == nil
	for _, host := range hosts {
		if ctx.Err() != nil {
			complete = false
			break
		}
		ictx, cancel := context.WithTimeout(ctx, 2*time.Second)
		d, err := identifyFn(ictx, host)
		cancel()
		if err != nil {
			complete = false
			logf("discovery host %s: identify failed: %v", host, err)
			continue
		}
		if !d.AppsKnown {
			complete = false
		}
		devices = append(devices, d)
	}
	sort.Slice(devices, func(i, j int) bool { return strings.ToLower(devices[i].Name) < strings.ToLower(devices[j].Name) })
	if len(devices) == 0 && sd.err != nil && sw.err != nil {
		return nil, false, sd.err
	}
	return devices, complete, nil
}

func discoverWith(ctx context.Context,
	ssdpFn func(context.Context, time.Duration) ([]string, error),
	sweepFn func(context.Context) ([]string, error),
	identifyFn func(context.Context, string) (Device, error),
) ([]Device, error) {
	type ssdpRes struct {
		hosts []string
		err   error
	}
	ssdpCh := make(chan ssdpRes, 1)
	go func() {
		h, err := ssdpFn(ctx, 3*time.Second)
		ssdpCh <- ssdpRes{h, err}
	}()
	sweepCh := make(chan []string, 1)
	var sweepErr error
	go func() {
		h, err := sweepFn(ctx)
		sweepErr = err
		sweepCh <- h
	}()

	ssdpOut := <-ssdpCh
	sweepOut := <-sweepCh
	if ssdpOut.err != nil {
		logf("SSDP search failed (continuing with ECP sweep): %v", ssdpOut.err)
	}
	if sweepErr != nil {
		logf("ECP sweep unavailable: %v", sweepErr)
	}

	hosts := mergeHosts(ssdpOut.hosts, sweepOut)
	devices := make([]Device, 0, len(hosts))
	for _, host := range hosts {
		ictx, cancel := context.WithTimeout(ctx, 2*time.Second)
		d, err := identifyFn(ictx, host)
		cancel()
		if err != nil {
			logf("discovery host %s: identify failed: %v", host, err)
			continue
		}
		devices = append(devices, d)
	}
	sort.Slice(devices, func(i, j int) bool {
		return strings.ToLower(devices[i].Name) < strings.ToLower(devices[j].Name)
	})
	if len(devices) == 0 && ssdpOut.err != nil && sweepErr != nil {
		return nil, ssdpOut.err
	}
	return devices, nil
}

// mergeHosts dedupes candidate hosts keeping the SSDP answers first.
func mergeHosts(ssdp, sweep []string) []string {
	seen := make(map[string]bool, len(ssdp)+len(sweep))
	out := make([]string, 0, len(ssdp)+len(sweep))
	for _, list := range [][]string{ssdp, sweep} {
		for _, h := range list {
			if h == "" || seen[h] {
				continue
			}
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// sweepECPDefault sweeps the local /24s over ECP. Bounded to 2 seconds; hosts
// that answer HTTP 200 with Roku device-info are returned.
func sweepECPDefault(ctx context.Context) ([]string, error) {
	hosts, _, err := sweepECPDefaultClassified(ctx)
	return hosts, err
}

func sweepECPDefaultClassified(ctx context.Context) ([]string, bool, error) {
	interfaces, interfacesComplete := localIPv4IfacesWithCompleteness()
	hosts := sweepHosts(interfaces)
	if len(hosts) == 0 {
		return nil, false, errors.New("no IPv4 interfaces to sweep")
	}
	sctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	found, complete := sweepECPWithCompleteness(sctx, hosts, probeECP)
	return found, complete && interfacesComplete && ctx.Err() == nil, nil
}

// sweepECP queries every candidate host concurrently (bounded worker pool) and
// returns those whose probe accepted it. It never blocks past ctx.
func sweepECP(ctx context.Context, hosts []string, probe func(context.Context, string) bool) []string {
	found, _ := sweepECPWithCompleteness(ctx, hosts, probe)
	return found
}

func sweepECPWithCompleteness(ctx context.Context, hosts []string, probe func(context.Context, string) bool) ([]string, bool) {
	const workers = 64
	seen := make(map[string]bool, len(hosts))
	uniq := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if h != "" && !seen[h] {
			seen[h] = true
			uniq = append(uniq, h)
		}
	}
	jobs := make(chan string)
	var mu sync.Mutex
	var found []string
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for h := range jobs {
				if ctx.Err() != nil {
					return
				}
				if probe(ctx, h) {
					mu.Lock()
					found = append(found, h)
					mu.Unlock()
				}
			}
		}()
	}
	feedDone := make(chan bool, 1)
	go func() {
		defer close(jobs)
		allFed := true
		for _, h := range uniq {
			select {
			case jobs <- h:
			case <-ctx.Done():
				allFed = false
				feedDone <- allFed
				return
			}
		}
		feedDone <- allFed
	}()
	allFed := <-feedDone
	wg.Wait()
	sort.Strings(found)
	return found, allFed && ctx.Err() == nil
}

// localIPv4Ifaces returns the IPv4 addresses of up, non-loopback interfaces.
func localIPv4Ifaces() []net.IP {
	ips, _ := localIPv4IfacesWithCompleteness()
	return ips
}

func localIPv4IfacesWithCompleteness() ([]net.IP, bool) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, false
	}
	var ips []net.IP
	complete := true
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			complete = false
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip4 := ip.To4(); ip4 != nil && !ip4.IsLoopback() && !ip4.IsUnspecified() {
				ips = append(ips, ip4)
			}
		}
	}
	return ips, complete
}

// sweepHosts expands the /24 of every local IPv4 into candidate host
// addresses (.1-.254), excluding each own address and deduping across
// interfaces.
func sweepHosts(localIPs []net.IP) []string {
	seen := make(map[string]bool)
	var hosts []string
	for _, ip := range localIPs {
		ip4 := ip.To4()
		if ip4 == nil || ip4.IsLoopback() {
			continue
		}
		for _, h := range hostsInSlash24(ip4) {
			if seen[h] {
				continue
			}
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// hostsInSlash24 returns a.b.c.1 .. a.b.c.254 (without the given local IP).
func hostsInSlash24(ip net.IP) []string {
	ip4 := ip.To4()
	if ip4 == nil {
		return nil
	}
	prefix := fmt.Sprintf("%d.%d.%d.", ip4[0], ip4[1], ip4[2])
	own := ip4.String()
	hosts := make([]string, 0, 254)
	for i := 1; i <= 254; i++ {
		h := prefix + strconv.Itoa(i)
		if h == own {
			continue
		}
		hosts = append(hosts, h)
	}
	return hosts
}

// probeECP is the per-host ECP probe used by the sweep (injectable in tests).
var probeECP = probeECPDefaults

var sweepClient = &http.Client{
	Timeout: 300 * time.Millisecond,
	Transport: &http.Transport{
		DisableKeepAlives:  true,
		DisableCompression: true,
	},
}

// probeECPDefaults returns true only when host:8060 answers HTTP 200 with a
// device-info document carrying some Roku identity (a random XML/HTML page
// does not count). Body is capped at 64 KiB.
func probeECPDefaults(ctx context.Context, host string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"http://"+net.JoinHostPort(host, strconv.Itoa(ECPPort))+"/query/device-info", nil)
	if err != nil {
		return false
	}
	resp, err := sweepClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return false
	}
	info, err := parseDeviceInfo(body)
	if err != nil {
		return false
	}
	return info.Name != "" || info.Model != "" || info.Serial != ""
}

// DiscoverSSDP performs only the SSDP M-SEARCH and identifies every answering
// host (kept for callers that want multicast only). The search is bounded to
// 3 seconds.
func DiscoverSSDP(ctx context.Context) ([]Device, error) {
	hosts, err := ssdpSearch(ctx, 3*time.Second)
	if err != nil {
		return nil, err
	}
	var devices []Device
	for _, host := range hosts {
		ictx, cancel := context.WithTimeout(ctx, 2*time.Second)
		d, err := Identify(ictx, host)
		cancel()
		if err != nil {
			logf("SSDP host %s: identify failed: %v", host, err)
			continue
		}
		devices = append(devices, d)
	}
	sort.Slice(devices, func(i, j int) bool {
		return strings.ToLower(devices[i].Name) < strings.ToLower(devices[j].Name)
	})
	return devices, nil
}

// ssdpSearch sends one M-SEARCH (ST: roku:ecp) and collects unique hosts from
// the responses until the timeout or ctx ends. It needs no privileges.
func ssdpSearch(ctx context.Context, timeout time.Duration) ([]string, error) {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, fmt.Errorf("SSDP socket: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	search := "M-SEARCH * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: 3\r\n" +
		"ST: roku:ecp\r\n\r\n"
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	if _, err := conn.WriteToUDP([]byte(search), dst); err != nil {
		return nil, fmt.Errorf("SSDP send: %w", err)
	}
	logf("SSDP M-SEARCH ST=roku:ecp")

	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)

	seen := make(map[string]bool)
	var hosts []string
	buf := make([]byte, 8192)
	for {
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				break
			}
			if ctx.Err() != nil {
				break
			}
			return hosts, fmt.Errorf("SSDP read: %w", err)
		}
		resp := string(buf[:n])
		host := ssdpHost(resp, addr.IP)
		if host != "" && !seen[host] {
			seen[host] = true
			hosts = append(hosts, host)
			logf("SSDP response from %s", host)
		}
	}
	return hosts, nil
}

// ssdpHost extracts the host from an SSDP response's LOCATION header, falling
// back to the UDP source address.
func ssdpHost(resp string, remote net.IP) string {
	for _, line := range strings.Split(resp, "\r\n") {
		if !strings.HasPrefix(strings.ToLower(line), "location:") {
			continue
		}
		if u, err := url.Parse(strings.TrimSpace(line[len("location:"):])); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	if remote != nil {
		return remote.String()
	}
	return ""
}
