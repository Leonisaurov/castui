// Package media serves the local media file over HTTP for the Cast receiver to
// pull. Direct play uses http.ServeContent for native byte-range seeking.
package media

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Stats is a snapshot of the server counters. SpeedBytesPerSec is a rough
// estimate between consecutive Stats calls (the TUI samples it every tick).
type Stats struct {
	BytesSent        int64
	Requests         int64
	Active           int64
	SpeedBytesPerSec float64
}

// mimeByExt is the supported media table. Extensions are matched lowercase.
var mimeByExt = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".webm": "video/webm",
	".mkv":  "video/x-matroska",
	".mov":  "video/quicktime",
	".ts":   "video/mp2t",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".flac": "audio/flac",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".m3u8": "application/vnd.apple.mpegurl",
}

// Server is the local HTTP media server bound to the LAN interface that can
// reach the Cast device.
type Server struct {
	ln   net.Listener
	srv  *http.Server
	ip   string
	port int

	mu     sync.RWMutex
	path   string
	mime   string
	ext    string
	token  int
	closed bool

	debugMu sync.RWMutex
	debugf  func(format string, args ...any)

	bytesSent atomic.Int64
	requests  atomic.Int64
	active    atomic.Int64

	speedMu   sync.Mutex
	lastBytes int64
	lastAt    time.Time
	speed     float64
}

// New binds a TCP port on the LAN interface that can reach deviceHost (host or
// host:port). The UDP dial to the Cast port picks the route; no packet is sent.
func New(deviceHost string) (*Server, error) {
	ip, err := localIPFor(deviceHost)
	if err != nil {
		return nil, fmt.Errorf("determine local IP: %w", err)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		return nil, fmt.Errorf("bind media server: %w", err)
	}
	s := &Server{
		ln:   ln,
		ip:   ip,
		port: ln.Addr().(*net.TCPAddr).Port,
	}
	s.srv = &http.Server{Handler: s.handler()}
	go func() {
		// Serve returns http.ErrServerClosed on Close(); any other
		// failure while the server was never closed is a real defect
		// worth logging (the listener is already bound, so New
		// cannot report it retroactively).
		if err := s.srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			s.logf("MEDIA serve failed: %v", err)
		}
	}()
	s.logf("MEDIA server listening on %s", s.URL())
	return s, nil
}

// URL is the server root, http://ip:port.
func (s *Server) URL() string {
	return fmt.Sprintf("http://%s", net.JoinHostPort(s.ip, fmt.Sprint(s.port)))
}

// SetFile exposes path at /media<ext>. It validates the file and returns the
// URL handed to the receiver plus its MIME type. The URL carries a
// cache-busting token so a reload always refetches.
func (s *Server) SetFile(path string) (url string, mime string, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", "", fmt.Errorf("media file: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return "", "", fmt.Errorf("media file %q is not a regular file", path)
	}
	if fi.Size() == 0 {
		return "", "", fmt.Errorf("media file %q is empty", path)
	}
	ext := strings.ToLower(filepath.Ext(path))
	mime, ok := mimeByExt[ext]
	if !ok {
		if ext == "" {
			return "", "", fmt.Errorf("media file %q has no extension (supported: %s)", path, supportedExts())
		}
		return "", "", fmt.Errorf("unsupported media extension %q (supported: %s)", ext, supportedExts())
	}

	s.mu.Lock()
	s.path, s.mime, s.ext = path, mime, ext
	s.token++
	token := s.token
	s.mu.Unlock()

	url = fmt.Sprintf("%s/media%s?t=%d", s.URL(), ext, token)
	s.logf("MEDIA set file=%s mime=%s size=%d url=%s", path, mime, fi.Size(), url)
	return url, mime, nil
}

// MIMEForPath returns the MIME type for a path (or URL path) by extension.
func MIMEForPath(path string) (string, bool) {
	m, ok := mimeByExt[strings.ToLower(filepath.Ext(path))]
	return m, ok
}

// SetDebug installs the debug logger (nil disables it).
func (s *Server) SetDebug(fn func(format string, args ...any)) {
	s.debugMu.Lock()
	s.debugf = fn
	s.debugMu.Unlock()
}

func (s *Server) logf(format string, args ...any) {
	s.debugMu.RLock()
	fn := s.debugf
	s.debugMu.RUnlock()
	if fn != nil {
		fn(format, args...)
	}
}

// Stats returns the counters and an approximate recent throughput.
func (s *Server) Stats() Stats {
	b := s.bytesSent.Load()
	now := time.Now()
	s.speedMu.Lock()
	if !s.lastAt.IsZero() {
		if dt := now.Sub(s.lastAt).Seconds(); dt > 0 {
			s.speed = float64(b-s.lastBytes) / dt
		}
	}
	s.lastBytes, s.lastAt = b, now
	speed := s.speed
	s.speedMu.Unlock()
	return Stats{
		BytesSent:        b,
		Requests:         s.requests.Load(),
		Active:           s.active.Load(),
		SpeedBytesPerSec: speed,
	}
}

// Close stops the server and its listener immediately (no graceful drain:
// the receiver may hold a keep-alive connection open indefinitely).
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	s.logf("MEDIA server closing")
	return s.srv.Close()
}

// handler is the HTTP surface, exposed for tests.
func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handle)
	return mux
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	// CORS on every response: the Cast receiver fetches cross-origin, and a
	// preflight must succeed even before the path is validated.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept-Encoding, Range")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	s.mu.RLock()
	path, mime, ext := s.path, s.mime, s.ext
	s.mu.RUnlock()

	// Only the one configured path is served. The request path is compared,
	// never opened: path traversal is impossible by design.
	if path == "" || r.URL.Path != "/media"+ext {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "cannot open media", http.StatusInternalServerError)
		s.logf("MEDIA open failed path=%s err=%v", path, err)
		return
	}
	defer f.Close()

	if mime != "" {
		w.Header().Set("Content-Type", mime)
	}
	sw := &statsWriter{ResponseWriter: w, s: s}
	s.requests.Add(1)
	s.active.Add(1)
	defer s.active.Add(-1)
	http.ServeContent(sw, r, filepath.Base(path), time.Time{}, f)

	s.logf("HTTP %s %s status=%d bytes=%d range=%q content-range=%q accept-ranges=%q",
		r.Method, r.URL.RequestURI(), sw.statusCode(), sw.n,
		r.Header.Get("Range"), w.Header().Get("Content-Range"), w.Header().Get("Accept-Ranges"))
}

// statsWriter counts bytes and the status for the log/stats while preserving
// the underlying writer's sendfile fast path.
type statsWriter struct {
	http.ResponseWriter
	s      *Server
	status int
	n      int64
}

func (w *statsWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statsWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.n += int64(n)
	w.s.bytesSent.Add(int64(n))
	return n, err
}

// ReadFrom keeps sendfile working: when the underlying writer supports
// io.ReaderFrom, the file is handed to it directly (with a counting reader
// around the source), instead of degrading to a userspace copy.
func (w *statsWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	cr := &countingReader{r: r, w: w}
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(cr)
	}
	return io.Copy(writerOnly{w.ResponseWriter}, cr)
}

func (w *statsWriter) statusCode() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

type countingReader struct {
	r io.Reader
	w *statsWriter
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.w.n += int64(n)
		c.w.s.bytesSent.Add(int64(n))
	}
	return n, err
}

// writerOnly hides any extra interfaces of the wrapped writer so io.Copy does
// not recurse back into statsWriter.
type writerOnly struct{ io.Writer }

// localIPFor returns the local IP that routes to deviceHost (host or host:port)
// using a UDP dial to the Cast port (8009): no packet is sent, the kernel just
// picks the interface.
func localIPFor(deviceHost string) (string, error) {
	host := deviceHost
	if h, _, err := net.SplitHostPort(deviceHost); err == nil {
		host = h
	}
	conn, err := net.DialTimeout("udp", net.JoinHostPort(host, "8009"), 2*time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

func supportedExts() string {
	exts := make([]string, 0, len(mimeByExt))
	for ext := range mimeByExt {
		exts = append(exts, ext)
	}
	sort.Strings(exts)
	return strings.Join(exts, " ")
}
