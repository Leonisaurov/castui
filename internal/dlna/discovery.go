// Package dlna implements native UPnP AVTransport discovery and playback.
package dlna

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	Protocol                                   = "upnp-avtransport"
	MediaRendererDeviceType                    = "urn:schemas-upnp-org:device:MediaRenderer:1"
	AVTransportServiceType                     = "urn:schemas-upnp-org:service:AVTransport:1"
	ConnectionManagerServiceType               = "urn:schemas-upnp-org:service:ConnectionManager:1"
	MetadataLocation                           = "location"
	MetadataAVTransportServiceType             = "avtransport_service_type"
	MetadataAVTransportControlURL              = "avtransport_control_url"
	MetadataConnectionManagerServiceType       = "connection_manager_service_type"
	MetadataConnectionManagerControlURL        = "connection_manager_control_url"
	ssdpAddress                                = "239.255.255.250:1900"
	ssdpSearchTimeout                          = 2 * time.Second
	descriptionTimeout                         = 3 * time.Second
	descriptionBudget                          = 5 * time.Second
	maxDescriptionBytes                  int64 = 1 << 20
	maxSSDPResponses                           = 64
	maxDescriptionWorkers                      = 8
)

// Device is a discovered UPnP AV renderer. The UDN is the persistent identity;
// service control URLs are retained rather than inferred from the model or IP.
type Device struct {
	UDN                          string
	Name                         string
	Manufacturer                 string
	Model                        string
	Host                         string
	Port                         int
	Location                     string
	AVTransportServiceType       string
	AVTransportControlURL        string
	ConnectionManagerServiceType string
	ConnectionManagerControlURL  string
}

// SSDPResponse is the useful, validated subset of one M-SEARCH response.
type SSDPResponse struct {
	Location    string
	SourceHost  string
	ServiceType string
	USN         string
}

type deviceDescription struct {
	URLBase string `xml:"URLBase"`
	Device  struct {
		DeviceType   string `xml:"deviceType"`
		FriendlyName string `xml:"friendlyName"`
		Manufacturer string `xml:"manufacturer"`
		ModelName    string `xml:"modelName"`
		UDN          string `xml:"UDN"`
		Services     []struct {
			ServiceType string `xml:"serviceType"`
			ControlURL  string `xml:"controlURL"`
		} `xml:"serviceList>service"`
	} `xml:"device"`
}

type descriptionResult struct {
	device Device
	err    error
}

// Discover searches for MediaRenderer devices and loads their descriptions.
// The network search is bounded and is only invoked by an explicit discovery
// request from the application.
func Discover(ctx context.Context) ([]Device, error) {
	responses, err := searchSSDP(ctx)
	if err != nil {
		return nil, err
	}
	return DiscoverWithResponses(ctx, responses, nil)
}

// DiscoverWithCompleteness retains useful partial results while reporting
// whether discovery covered the full SSDP window and every advertised
// description. A partial list is never evidence that omitted devices vanished.
func DiscoverWithCompleteness(ctx context.Context) ([]Device, bool, error) {
	responses, searchComplete, err := searchSSDPWithCompleteness(ctx)
	if err != nil {
		return nil, false, err
	}
	devices, descriptionsComplete, err := DiscoverWithResponsesCompleteness(ctx, responses, nil)
	return devices, searchComplete && descriptionsComplete, err
}

// DiscoverAt performs a bounded MediaRenderer search against one explicit
// IPv4 host, then validates and loads only the descriptions returned by it.
func DiscoverAt(ctx context.Context, host string) ([]Device, error) {
	responses, err := SearchSSDPAt(ctx, host, MediaRendererDeviceType)
	if err != nil {
		return nil, err
	}
	return DiscoverWithResponses(ctx, responses, nil)
}

// SearchSSDP sends one bounded IPv4 M-SEARCH for a specific service type.
// It returns validated response headers without fetching their Location URLs.
func SearchSSDP(ctx context.Context, serviceType string) ([]SSDPResponse, error) {
	return searchSSDPTo(ctx, serviceType, ssdpAddress)
}

// SearchSSDPWithCompleteness reports whether the entire response window was
// observed. Reaching the response cap or a caller deadline leaves scope
// incomplete, even though useful responses remain available.
func SearchSSDPWithCompleteness(ctx context.Context, serviceType string) ([]SSDPResponse, bool, error) {
	return searchSSDPToCompleteness(ctx, serviceType, ssdpAddress)
}

// SearchSSDPAt performs one bounded unicast IPv4 SSDP search against a single
// explicitly selected target. It never searches an address range or multicast
// group, and callers must still validate each response before fetching it.
func SearchSSDPAt(ctx context.Context, host, serviceType string) ([]SSDPResponse, error) {
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil || ip.To4() == nil {
		return nil, fmt.Errorf("invalid targeted SSDP IPv4 host %q", host)
	}
	return searchSSDPTo(ctx, serviceType, net.JoinHostPort(ip.To4().String(), "1900"))
}

func searchSSDPTo(ctx context.Context, serviceType, destinationHost string) ([]SSDPResponse, error) {
	responses, _, err := searchSSDPToCompleteness(ctx, serviceType, destinationHost)
	return responses, err
}

func searchSSDPToCompleteness(ctx context.Context, serviceType, destinationHost string) ([]SSDPResponse, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	serviceType = strings.TrimSpace(serviceType)
	message, err := ssdpSearchMessageTo(serviceType, destinationHost)
	if err != nil {
		return nil, false, err
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		return nil, false, fmt.Errorf("listen for SSDP: %w", err)
	}
	defer conn.Close()
	deadline := time.Now().Add(ssdpSearchTimeout)
	fullWindow := true
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
		fullWindow = false
	}
	_ = conn.SetDeadline(deadline)
	destination, err := net.ResolveUDPAddr("udp4", destinationHost)
	if err != nil {
		return nil, false, fmt.Errorf("resolve SSDP destination: %w", err)
	}
	if _, err := conn.WriteToUDP([]byte(message), destination); err != nil {
		return nil, false, fmt.Errorf("send SSDP M-SEARCH: %w", err)
	}
	var responses []SSDPResponse
	buffer := make([]byte, 8192)
	for {
		if err := ctx.Err(); err != nil {
			return responses, false, err
		}
		n, source, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				return responses, fullWindow && ctx.Err() == nil, nil
			}
			return responses, false, fmt.Errorf("read SSDP response: %w", err)
		}
		response, ok := parseSSDPResponse(buffer[:n], source.IP.String())
		if !ok || (response.ServiceType != "" && !strings.EqualFold(response.ServiceType, serviceType)) {
			continue
		}
		responses = append(responses, response)
		if len(responses) >= maxSSDPResponses {
			return responses, false, nil
		}
	}
}

// DiscoverWithResponses resolves descriptions from supplied SSDP responses.
// It is exported for isolated tests and callers that provide their own search.
func DiscoverWithResponses(ctx context.Context, responses []SSDPResponse, client *http.Client) ([]Device, error) {
	devices, _, err := DiscoverWithResponsesCompleteness(ctx, responses, client)
	return devices, err
}

// DiscoverWithResponsesCompleteness is the classified form of
// DiscoverWithResponses. Any failed or omitted description means coverage is
// incomplete even if other advertised renderers resolved successfully.
func DiscoverWithResponsesCompleteness(ctx context.Context, responses []SSDPResponse, client *http.Client) ([]Device, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, descriptionBudget)
	defer cancel()
	if client == nil {
		client = &http.Client{}
	}
	clientCopy := *client
	if clientCopy.Timeout <= 0 {
		clientCopy.Timeout = descriptionTimeout
	}
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	truncated := len(responses) > maxSSDPResponses
	if truncated {
		responses = responses[:maxSSDPResponses]
	}
	results := make([]descriptionResult, len(responses))
	semaphore := make(chan struct{}, maxDescriptionWorkers)
	var workers sync.WaitGroup
	for i, response := range responses {
		workers.Add(1)
		go func(i int, response SSDPResponse) {
			defer workers.Done()
			select {
			case semaphore <- struct{}{}:
			case <-ctx.Done():
				results[i].err = ctx.Err()
				return
			}
			defer func() { <-semaphore }()
			results[i] = fetchDescription(ctx, response, &clientCopy)
		}(i, response)
	}
	workers.Wait()

	seen := make(map[string]bool)
	devices := make([]Device, 0, len(results))
	var failures []string
	for _, result := range results {
		if result.err != nil {
			failures = append(failures, result.err.Error())
			continue
		}
		dev := result.device
		if dev.UDN == "" {
			continue
		}
		if seen[dev.UDN] {
			continue
		}
		seen[dev.UDN] = true
		devices = append(devices, dev)
	}
	if truncated && len(devices) == 0 {
		failures = append(failures, fmt.Sprintf("SSDP response limit exceeded (%d)", maxSSDPResponses))
	}
	if len(devices) == 0 && len(failures) > 0 {
		return nil, false, fmt.Errorf("UPnP discovery: %s", strings.Join(failures, "; "))
	}
	return devices, len(failures) == 0 && !truncated && ctx.Err() == nil, nil
}

func fetchDescription(ctx context.Context, response SSDPResponse, client *http.Client) descriptionResult {
	location, err := validatedLocation(response.Location, response.SourceHost)
	if err != nil {
		return descriptionResult{err: err}
	}
	requestCtx, cancel := context.WithTimeout(ctx, descriptionTimeout)
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, location.String(), nil)
	if err != nil {
		cancel()
		return descriptionResult{err: fmt.Errorf("description URL %q: %w", response.Location, err)}
	}
	resp, requestErr := client.Do(req)
	if requestErr != nil {
		cancel()
		return descriptionResult{err: fmt.Errorf("description %s: %w", location, requestErr)}
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		return descriptionResult{err: fmt.Errorf("description %s: HTTP %d", location, resp.StatusCode)}
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxDescriptionBytes+1))
	_ = resp.Body.Close()
	cancel()
	if readErr != nil {
		return descriptionResult{err: fmt.Errorf("description %s: %w", location, readErr)}
	}
	if int64(len(data)) > maxDescriptionBytes {
		return descriptionResult{err: fmt.Errorf("description %s exceeds %d bytes", location, maxDescriptionBytes)}
	}
	dev, parseErr := ParseDescription(location.String(), data)
	if parseErr != nil {
		return descriptionResult{err: fmt.Errorf("description %s: %w", location, parseErr)}
	}
	return descriptionResult{device: dev}
}

// ParseDescription validates a UPnP description and resolves its service URLs.
func ParseDescription(location string, data []byte) (Device, error) {
	if int64(len(data)) > maxDescriptionBytes {
		return Device{}, fmt.Errorf("description exceeds %d bytes", maxDescriptionBytes)
	}
	locationURL, err := validatedLocation(location, "")
	if err != nil {
		return Device{}, err
	}
	var description deviceDescription
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true
	if err := decoder.Decode(&description); err != nil {
		return Device{}, fmt.Errorf("decode UPnP description: %w", err)
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(description.Device.DeviceType)), "urn:schemas-upnp-org:device:mediarenderer:") {
		return Device{}, errors.New("UPnP description is not a MediaRenderer")
	}
	udn := strings.TrimSpace(description.Device.UDN)
	if udn == "" {
		return Device{}, errors.New("UPnP MediaRenderer has no UDN")
	}
	baseURL := locationURL
	if raw := strings.TrimSpace(description.URLBase); raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil {
			return Device{}, fmt.Errorf("invalid UPnP URLBase: %w", err)
		}
		baseURL = locationURL.ResolveReference(parsed)
		if err := validateResolvedURL(baseURL, locationURL); err != nil {
			return Device{}, fmt.Errorf("invalid UPnP URLBase: %w", err)
		}
	}
	var avTransport, connectionManager string
	var avTransportType, connectionManagerType string
	for _, service := range description.Device.Services {
		typ := strings.ToLower(strings.TrimSpace(service.ServiceType))
		switch {
		case strings.HasPrefix(typ, "urn:schemas-upnp-org:service:avtransport:"):
			if avTransport == "" {
				avTransport, err = resolveControlURL(baseURL, locationURL, service.ControlURL)
				avTransportType = strings.TrimSpace(service.ServiceType)
			}
		case strings.HasPrefix(typ, "urn:schemas-upnp-org:service:connectionmanager:"):
			if connectionManager == "" {
				connectionManager, err = resolveControlURL(baseURL, locationURL, service.ControlURL)
				connectionManagerType = strings.TrimSpace(service.ServiceType)
			}
		}
		if err != nil {
			return Device{}, err
		}
	}
	if avTransport == "" {
		return Device{}, errors.New("UPnP MediaRenderer has no AVTransport control URL")
	}
	if connectionManager == "" {
		return Device{}, errors.New("UPnP MediaRenderer has no ConnectionManager control URL")
	}
	if _, err := validateServiceType(avTransportType, "AVTransport", AVTransportServiceType); err != nil {
		return Device{}, err
	}
	if _, err := validateServiceType(connectionManagerType, "ConnectionManager", ConnectionManagerServiceType); err != nil {
		return Device{}, err
	}
	port, err := effectivePort(locationURL)
	if err != nil {
		return Device{}, err
	}
	name := strings.TrimSpace(description.Device.FriendlyName)
	if name == "" {
		name = udn
	}
	return Device{
		UDN:                          udn,
		Name:                         name,
		Manufacturer:                 strings.TrimSpace(description.Device.Manufacturer),
		Model:                        strings.TrimSpace(description.Device.ModelName),
		Host:                         locationURL.Hostname(),
		Port:                         port,
		Location:                     locationURL.String(),
		AVTransportServiceType:       avTransportType,
		AVTransportControlURL:        avTransport,
		ConnectionManagerServiceType: connectionManagerType,
		ConnectionManagerControlURL:  connectionManager,
	}, nil
}

func resolveControlURL(baseURL, locationURL *url.URL, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("UPnP service has an empty control URL")
	}
	rel, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid UPnP control URL: %w", err)
	}
	resolved := baseURL.ResolveReference(rel)
	if err := validateResolvedURL(resolved, locationURL); err != nil {
		return "", fmt.Errorf("invalid UPnP control URL: %w", err)
	}
	return resolved.String(), nil
}

func validatedLocation(raw, sourceHost string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("invalid SSDP location %q", raw)
	}
	if sourceHost != "" {
		if host, _, err := net.SplitHostPort(sourceHost); err == nil {
			sourceHost = host
		}
		if !strings.EqualFold(strings.Trim(sourceHost, "[]"), strings.Trim(u.Hostname(), "[]")) {
			return nil, fmt.Errorf("SSDP location host %q does not match source host %q", u.Hostname(), sourceHost)
		}
	}
	return u, nil
}

func validateResolvedURL(resolved, location *url.URL) error {
	if resolved == nil || resolved.Hostname() == "" || resolved.User != nil ||
		(resolved.Scheme != "http" && resolved.Scheme != "https") {
		return errors.New("URL must be absolute HTTP(S) without user information")
	}
	if !strings.EqualFold(resolved.Hostname(), location.Hostname()) {
		return fmt.Errorf("URL host %q differs from description host %q", resolved.Hostname(), location.Hostname())
	}
	return nil
}

func effectivePort(u *url.URL) (int, error) {
	if raw := u.Port(); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return 0, fmt.Errorf("invalid UPnP port %q", raw)
		}
		return port, nil
	}
	if u.Scheme == "https" {
		return 443, nil
	}
	return 80, nil
}

func searchSSDP(ctx context.Context) ([]SSDPResponse, error) {
	return SearchSSDP(ctx, MediaRendererDeviceType)
}

func searchSSDPWithCompleteness(ctx context.Context) ([]SSDPResponse, bool, error) {
	return searchSSDPToCompleteness(ctx, MediaRendererDeviceType, ssdpAddress)
}

func ssdpSearchMessage(serviceType string) (string, error) {
	return ssdpSearchMessageTo(serviceType, ssdpAddress)
}

func ssdpSearchMessageTo(serviceType, host string) (string, error) {
	serviceType = strings.TrimSpace(serviceType)
	if serviceType == "" || strings.ContainsAny(serviceType, "\r\n") || strings.ContainsAny(host, "\r\n") {
		return "", errors.New("invalid SSDP search target")
	}
	message := "M-SEARCH * HTTP/1.1\r\n" +
		"HOST: " + host + "\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: 2\r\n" +
		"ST: " + serviceType + "\r\n\r\n"
	return message, nil
}

func parseSSDPResponse(data []byte, sourceHost string) (SSDPResponse, bool) {
	reader := bufio.NewScanner(bytes.NewReader(data))
	if !reader.Scan() || !strings.Contains(reader.Text(), " 200 ") {
		return SSDPResponse{}, false
	}
	var location, serviceType, usn string
	for reader.Scan() {
		line := reader.Text()
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "location":
			location = strings.TrimSpace(value)
		case "st":
			serviceType = strings.TrimSpace(value)
		case "usn":
			usn = strings.TrimSpace(value)
		}
	}
	if location == "" {
		return SSDPResponse{}, false
	}
	return SSDPResponse{Location: location, SourceHost: sourceHost, ServiceType: serviceType, USN: usn}, true
}
