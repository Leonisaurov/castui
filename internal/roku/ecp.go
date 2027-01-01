// Package roku talks to Roku devices over ECP (External Control Protocol):
// discovery over SSDP, device queries, keypresses and playback through the
// Media Assistant channel.
package roku

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ECPPort is Roku's external control port.
const ECPPort = 8060

// Well-known channel ids.
const (
	MediaAssistantAppID = "782875" // open source Media Assistant
	RokuMediaPlayerID   = "2213"
	LegacyPlayOnRokuID  = "15985"
)

// maxBody bounds every ECP response (the real XML is a few KiB).
const maxBody = 1 << 20
const maxAppIconBytes = 512 << 10

// Client is a minimal ECP HTTP client for one Roku.
type Client struct {
	Host string
	Port int
	HTTP *http.Client
	// BaseURL overrides the http://host:port base (tests with httptest).
	BaseURL string
}

// NewClient builds a client for host:port (8060 when port is 0) with a 3s
// per-request timeout. Per-call contexts can shorten it.
func NewClient(host string, port int) *Client {
	if port == 0 {
		port = ECPPort
	}
	return &Client{
		Host: host,
		Port: port,
		HTTP: &http.Client{Timeout: 3 * time.Second},
	}
}

// Addr is host:port.
func (c *Client) Addr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return "http://" + c.Addr()
}

// DeviceInfo is the slice of /query/device-info we use.
type DeviceInfo struct {
	Name            string
	Model           string
	ModelNumber     string
	Serial          string
	PowerMode       string
	ECPMode         string
	HasPlayOnRoku   bool
	SupportsAirPlay bool
}

// App is one entry of /query/apps.
type App struct {
	ID   string
	Name string
}

// MediaPlayer is /query/media-player. PositionKnown distinguishes an explicit
// zero millisecond report from an absent or malformed position element.
type MediaPlayer struct {
	PositionKnown bool
	State         string
	Error         bool
	PluginID      string
	PluginName    string
	Position      time.Duration
	Duration      time.Duration
}

// GetDeviceInfo reads /query/device-info.
func (c *Client) GetDeviceInfo(ctx context.Context) (DeviceInfo, error) {
	body, err := c.get(ctx, "/query/device-info")
	if err != nil {
		return DeviceInfo{}, err
	}
	return parseDeviceInfo(body)
}

// Apps reads /query/apps.
func (c *Client) Apps(ctx context.Context) ([]App, error) {
	body, err := c.get(ctx, "/query/apps")
	if err != nil {
		return nil, err
	}
	return parseApps(body)
}

// AppIcon reads the official ECP /query/icon/<APP_ID> resource on this
// client's fixed origin. Redirects are rejected and the response is bounded
// and decoded before it can reach the terminal renderer.
func (c *Client) AppIcon(ctx context.Context, appID string) ([]byte, error) {
	if appID == "" || len(appID) > 12 {
		return nil, fmt.Errorf("roku: invalid app id")
	}
	for _, r := range appID {
		if r < '0' || r > '9' {
			return nil, fmt.Errorf("roku: invalid app id")
		}
	}
	path := "/query/icon/" + url.PathEscape(appID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+path, nil)
	if err != nil {
		return nil, safeECPError{err}
	}
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	logf("ECP GET %s", debugECPPath(path))
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Roku no responde: %w", safeECPError{err})
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ECP GET %s: HTTP %d", debugECPPath(path), resp.StatusCode)
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || (mediaType != "image/png" && mediaType != "image/jpeg" && mediaType != "image/gif") {
		return nil, fmt.Errorf("ECP icon has unsupported image type")
	}
	if resp.ContentLength > maxAppIconBytes {
		return nil, fmt.Errorf("ECP icon exceeds size limit")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAppIconBytes+1))
	if err != nil {
		return nil, safeECPError{err}
	}
	if len(body) == 0 || len(body) > maxAppIconBytes {
		return nil, fmt.Errorf("ECP icon exceeds size limit or is empty")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 512 || cfg.Height > 512 || cfg.Width*cfg.Height > 262144 {
		return nil, fmt.Errorf("ECP icon has invalid image dimensions")
	}
	return body, nil
}

// ActiveApp reads /query/active-app.
func (c *Client) ActiveApp(ctx context.Context) (App, error) {
	body, err := c.get(ctx, "/query/active-app")
	if err != nil {
		return App{}, err
	}
	return parseActiveApp(body)
}

// GetMediaPlayer reads /query/media-player.
func (c *Client) GetMediaPlayer(ctx context.Context) (MediaPlayer, error) {
	body, err := c.get(ctx, "/query/media-player")
	if err != nil {
		return MediaPlayer{}, err
	}
	return parseMediaPlayer(body)
}

// Launch POSTs /launch/<appID>?<query>.
func (c *Client) Launch(ctx context.Context, appID string, query url.Values) error {
	return c.post(ctx, "/launch/"+url.PathEscape(appID)+querySuffix(query))
}

// Input POSTs /input/<appID>?<query> (the app must already be active).
func (c *Client) Input(ctx context.Context, appID string, query url.Values) error {
	return c.post(ctx, "/input/"+url.PathEscape(appID)+querySuffix(query))
}

// Keypress POSTs /keypress/<key>.
func (c *Client) Keypress(ctx context.Context, key string) error {
	if key == "" {
		return fmt.Errorf("roku: empty keypress")
	}
	return c.post(ctx, "/keypress/"+url.PathEscape(key))
}

// KeypressLiteral POSTs /keypress/Lit_<chars> for each character in text:
// Roku's documented on-screen-keyboard text entry (letters, digits and
// the printable characters ECP defines as lit keys). The argument is
// URL-escaped as a whole key segment, so characters that are not valid
// literal keys (controls, path separators that survive escaping as
// literal data) are the receiver's concern — the server answers HTTP
// errors which surface to the caller. The context is checked between
// characters so a cancelled/closed session stops mid-string instead of
// typing into a device the user already abandoned.
//
// This is the raw ECP primitive; the allowlist decision (which text is
// acceptable) lives in the adapter, and the universal contract is
// remote.CmdText. Empty text is a no-op success: nothing was sent.
func (c *Client) KeypressLiteral(ctx context.Context, text string) error {
	for _, r := range text {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if err := c.Keypress(ctx, "Lit_"+string(r)); err != nil {
			return err
		}
	}
	return nil
}

func querySuffix(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// ECP request paths can carry media bearer URLs, private titles, and literal
// text typed on the television. Log only known route and control names.
func debugECPPath(path string) string {
	path, _, _ = strings.Cut(path, "?")
	switch path {
	case "/query/device-info", "/query/apps", "/query/active-app", "/query/media-player",
		"/keypress/Home", "/keypress/Back", "/keypress/Play", "/keypress/Fwd", "/keypress/Rev",
		"/keypress/Up", "/keypress/Down", "/keypress/Left", "/keypress/Right", "/keypress/Select",
		"/keypress/VolumeUp", "/keypress/VolumeDown", "/keypress/VolumeMute",
		"/keypress/Power", "/keypress/PowerOn", "/keypress/PowerOff", "/keypress/Info":
		return path
	}
	switch {
	case strings.HasPrefix(path, "/keypress/Lit_"):
		return "/keypress/<literal>"
	case strings.HasPrefix(path, "/keypress/"):
		return "/keypress/<other>"
	case strings.HasPrefix(path, "/input/"):
		return "/input/<app>"
	case strings.HasPrefix(path, "/launch/"):
		return "/launch/<app>"
	case strings.HasPrefix(path, "/query/icon/"):
		return "/query/icon/<app>"
	default:
		return "/<other>"
	}
}

// Keep errors.Is/As available to the caller while avoiding the raw net/url
// error's embedded request URL (and redirect errors that may contain URLs).
type safeECPError struct{ cause error }

func (e safeECPError) Unwrap() error { return e.cause }
func (e safeECPError) Error() string {
	if errors.Is(e.cause, context.Canceled) {
		return context.Canceled.Error()
	}
	if errors.Is(e.cause, context.DeadlineExceeded) {
		return context.DeadlineExceeded.Error()
	}
	var netErr net.Error
	if errors.As(e.cause, &netErr) && netErr.Timeout() {
		return "tiempo de espera agotado"
	}
	return "fallo de transporte HTTP"
}

func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+path, nil)
	if err != nil {
		return nil, safeECPError{err}
	}
	logf("ECP GET %s", debugECPPath(path))
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Roku no responde en %s: %w", c.Addr(), safeECPError{err})
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ECP GET %s: HTTP %d", debugECPPath(path), resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("ECP GET %s: %w", debugECPPath(path), safeECPError{err})
	}
	logf("ECP GET %s -> %d bytes", debugECPPath(path), len(body))
	return body, nil
}

type ecpPostStatus struct {
	path   string
	status int
}

func (e ecpPostStatus) Error() string { return fmt.Sprintf("ECP POST %s: HTTP %d", e.path, e.status) }

func (c *Client) post(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+path, nil)
	if err != nil {
		return safeECPError{err}
	}
	logf("ECP POST %s", debugECPPath(path))
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("Roku no responde en %s: %w", c.Addr(), safeECPError{err})
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ecpPostStatus{debugECPPath(path), resp.StatusCode}
	}
	return nil
}

// Sanitize makes receiver-provided strings safe to store and paint: valid
// UTF-8 (the real device sends broken bytes in some fields) and no control
// characters.
func Sanitize(s string) string {
	s = strings.ToValidUTF8(s, "?")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// sanitizeXML repairs invalid UTF-8 and strips illegal control characters
// before xml.Unmarshal: the real device sends broken bytes in
// user-device-location, which would otherwise make the whole document fail to
// parse. Tab/newline/CR are legal XML whitespace and survive.
func sanitizeXML(body []byte) []byte {
	s := strings.ToValidUTF8(string(body), "?")
	return []byte(strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// XML shapes (only the fields we need).

type deviceInfoXML struct {
	FriendlyName    string `xml:"friendly-device-name"`
	ModelName       string `xml:"model-name"`
	ModelNumber     string `xml:"model-number"`
	SerialNumber    string `xml:"serial-number"`
	PowerMode       string `xml:"power-mode"`
	ECPMode         string `xml:"ecp-setting-mode"`
	HasPlayOnRoku   string `xml:"has-play-on-roku"`
	SupportsAirPlay string `xml:"supports-airplay"`
}

func parseDeviceInfo(body []byte) (DeviceInfo, error) {
	var raw deviceInfoXML
	if err := xml.Unmarshal(sanitizeXML(body), &raw); err != nil {
		return DeviceInfo{}, fmt.Errorf("ECP device-info XML: %w", err)
	}
	return DeviceInfo{
		Name:            Sanitize(raw.FriendlyName),
		Model:           Sanitize(raw.ModelName),
		ModelNumber:     Sanitize(raw.ModelNumber),
		Serial:          Sanitize(raw.SerialNumber),
		PowerMode:       Sanitize(raw.PowerMode),
		ECPMode:         Sanitize(raw.ECPMode),
		HasPlayOnRoku:   strings.EqualFold(strings.TrimSpace(raw.HasPlayOnRoku), "true"),
		SupportsAirPlay: strings.EqualFold(strings.TrimSpace(raw.SupportsAirPlay), "true"),
	}, nil
}

type appXML struct {
	ID   string `xml:"id,attr"`
	Type string `xml:"type,attr"`
	Name string `xml:",chardata"`
}

type appsXML struct {
	Apps []appXML `xml:"app"`
}

func parseApps(body []byte) ([]App, error) {
	var raw appsXML
	if err := xml.Unmarshal(sanitizeXML(body), &raw); err != nil {
		return nil, fmt.Errorf("ECP apps XML: %w", err)
	}
	apps := make([]App, 0, len(raw.Apps))
	for _, a := range raw.Apps {
		apps = append(apps, App{ID: Sanitize(strings.TrimSpace(a.ID)), Name: Sanitize(strings.TrimSpace(a.Name))})
	}
	return apps, nil
}

type activeAppXML struct {
	App appXML `xml:"app"`
}

func parseActiveApp(body []byte) (App, error) {
	var raw activeAppXML
	if err := xml.Unmarshal(sanitizeXML(body), &raw); err != nil {
		return App{}, fmt.Errorf("ECP active-app XML: %w", err)
	}
	return App{ID: Sanitize(strings.TrimSpace(raw.App.ID)), Name: Sanitize(strings.TrimSpace(raw.App.Name))}, nil
}

type mediaPlayerXML struct {
	State    string `xml:"state,attr"`
	Error    string `xml:"error,attr"`
	Position string `xml:"position"`
	Duration string `xml:"duration"`
	Plugin   struct {
		ID   string `xml:"id,attr"`
		Name string `xml:"name,attr"`
	} `xml:"plugin"`
}

func parseMediaPlayer(body []byte) (MediaPlayer, error) {
	var raw mediaPlayerXML
	if err := xml.Unmarshal(sanitizeXML(body), &raw); err != nil {
		return MediaPlayer{}, fmt.Errorf("ECP media-player XML: %w", err)
	}
	pos, known := millis(raw.Position)
	return MediaPlayer{PositionKnown: known,
		State:      Sanitize(strings.ToLower(strings.TrimSpace(raw.State))),
		Error:      strings.EqualFold(strings.TrimSpace(raw.Error), "true"),
		PluginID:   Sanitize(strings.TrimSpace(raw.Plugin.ID)),
		PluginName: Sanitize(strings.TrimSpace(raw.Plugin.Name)),
		Position:   pos,
		Duration:   parseMillis(raw.Duration),
	}, nil
}

// parseMillis reads Roku's millisecond fields ("45009 ms" or "45009"). A
// missing or malformed value is 0, never an error: the position is optional.
func parseMillis(s string) time.Duration { d, _ := millis(s); return d }

func millis(s string) (time.Duration, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "ms")), 10, 64)
	if err != nil || n < 0 || n > int64((1<<63-1)/time.Millisecond) {
		return 0, false
	}
	return time.Duration(n) * time.Millisecond, true
}
