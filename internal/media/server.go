// Package media serves capability-scoped local media over HTTP for playback receivers.
// Direct play uses http.ServeContent for native byte-range seeking.
package media

import (
	"crypto/rand"
	"encoding/hex"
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

// Server is a bounded HTTP media server bound to the LAN interface that can
// reach the selected playback endpoint.
type Server struct {
	ln   net.Listener
	srv  *http.Server
	ip   string
	port int

	mu        sync.Mutex
	file      *selectedFile // last positively accepted load
	prepared  *selectedFile // in-flight candidate
	uncertain *selectedFile // most recent ambiguous load
	dlna      bool
	closed    bool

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

// selectedFile pins the inode chosen by SetFile. Each request gets an
// independent SectionReader over this descriptor, so concurrent ranges never
// share a seek offset and a later path replacement cannot change the bytes.
type selectedFile struct {
	f                *os.File
	path             string
	size             int64
	modTime          time.Time
	mime, ext, token string
	refs             int
	retired          bool
}

// New binds a TCP port on the LAN interface that can reach deviceHost.
func New(deviceHost string) (*Server, error) {
	return NewForPeer(deviceHost)
}

// NewForPeer selects the LAN interface routed to a playback endpoint (host or
// host:port), independent of the receiving protocol.
func NewForPeer(deviceHost string) (*Server, error) {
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
	s.srv = &http.Server{
		Handler:           s.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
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
// URL handed to the receiver plus its MIME type. The opaque token grants
// access to the single currently configured media file and rotates on reload.
func (s *Server) SetFile(path string) (url string, mime string, err error) {
	return s.selectFile(path, false)
}

// PrepareFile exposes the candidate under its own capability before the
// receiver acknowledges LOAD. Existing accepted and ambiguous capabilities
// remain readable; a GET before acknowledgment is normal receiver behavior.
func (s *Server) PrepareFile(path string) (url string, mime string, err error) {
	return s.selectFile(path, true)
}
func (s *Server) selectFile(path string, prepare bool) (url string, mime string, err error) {
	// Reject special files before opening; opening an unconnected FIFO with a
	// plain os.Open can block forever. The descriptor checks below remain the
	// authority because the path can change after this preliminary stat.
	before, err := os.Stat(path)
	if err != nil {
		return "", "", fmt.Errorf("media file unavailable")
	}
	if !before.Mode().IsRegular() {
		return "", "", fmt.Errorf("media file is not a regular file")
	}
	if before.Size() == 0 {
		return "", "", fmt.Errorf("media file is empty")
	}
	f, err := openMediaCandidate(path)
	if err != nil {
		return "", "", fmt.Errorf("media file unavailable")
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return "", "", fmt.Errorf("media file unavailable")
	}
	if !fi.Mode().IsRegular() || !os.SameFile(before, fi) {
		_ = f.Close()
		return "", "", fmt.Errorf("media file changed or is not a regular file")
	}
	if fi.Size() == 0 {
		_ = f.Close()
		return "", "", fmt.Errorf("media file is empty")
	}
	ext := strings.ToLower(filepath.Ext(path))
	mime, ok := mimeByExt[ext]
	if !ok {
		if ext == "" {
			_ = f.Close()
			return "", "", fmt.Errorf("media file has no extension (supported: %s)", supportedExts())
		}
		_ = f.Close()
		return "", "", fmt.Errorf("unsupported media extension %q (supported: %s)", ext, supportedExts())
	}

	var tokenBytes [16]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		_ = f.Close()
		return "", "", fmt.Errorf("create media URL token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes[:])
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = f.Close()
		return "", "", fmt.Errorf("media server is closed")
	}
	selected := &selectedFile{f: f, path: path, size: fi.Size(), modTime: fi.ModTime(), mime: mime, ext: ext, token: token}
	if prepare {
		s.retireLocked(s.prepared)
		s.prepared = selected
	} else {
		s.clearLocked()
		s.file = selected
	}
	s.mu.Unlock()
	url = s.fileURL(selected)
	s.logf("MEDIA file configured mime=%s size=%d", mime, fi.Size())
	return url, mime, nil
}

func (s *Server) fileURL(f *selectedFile) string {
	return fmt.Sprintf("%s/media%s?t=%s", s.URL(), f.ext, f.token)
}
func (s *Server) retireLocked(f *selectedFile) {
	if f != nil {
		f.retired = true
		s.closeSelectedIfUnusedLocked(f)
	}
}
func (s *Server) clearLocked() {
	s.retireLocked(s.file)
	s.retireLocked(s.prepared)
	s.retireLocked(s.uncertain)
	s.file, s.prepared, s.uncertain = nil, nil, nil
}

// FinishFile resolves only the precise prepared capability, once. A positive
// acknowledgment retires older tokens; a definite rejection revokes only the
// candidate. Ambiguity keeps both old and possibly accepted media, bounded to
// the last confirmed and most recent uncertain selection. An explicit newer
// attempt may supersede an older uncertain one; never retain an unbounded set.
func (s *Server) FinishFile(url string, accepted, uncertain bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.prepared
	if f == nil || s.fileURL(f) != url {
		return
	}
	s.prepared = nil
	switch {
	case accepted:
		s.retireLocked(s.file)
		s.retireLocked(s.uncertain)
		s.file, s.uncertain = f, nil
	case uncertain:
		s.retireLocked(s.uncertain)
		s.uncertain = f
	default:
		s.retireLocked(f)
	}
}

// ClearFiles revokes all media capabilities when a non-local load or owned
// Stop has been acknowledged. Readers already holding a descriptor lease
// are allowed to finish safely.
func (s *Server) ClearFiles() { s.mu.Lock(); defer s.mu.Unlock(); s.clearLocked() }

// SetDLNAContentFeatures enables the response headers used by UPnP AV
// renderers. Range serving remains delegated to http.ServeContent.
func (s *Server) SetDLNAContentFeatures(enabled bool) {
	s.mu.Lock()
	s.dlna = enabled
	s.mu.Unlock()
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
	s.clearLocked()
	s.mu.Unlock()
	s.logf("MEDIA server closing")
	return s.srv.Close()
}

func (s *Server) closeSelectedIfUnusedLocked(f *selectedFile) {
	if f != nil && f.retired && f.refs == 0 && f.f != nil {
		_ = f.f.Close()
		f.f = nil
	}
}

func (s *Server) releaseSelected(f *selectedFile) {
	s.mu.Lock()
	f.refs--
	s.closeSelectedIfUnusedLocked(f)
	s.mu.Unlock()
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

	s.mu.Lock()
	var selected *selectedFile
	dlna := s.dlna
	// Every capability matches its own path and immutable descriptor.
	token := r.URL.Query().Get("t")
	if !s.closed && token != "" {
		for _, candidate := range []*selectedFile{s.file, s.prepared, s.uncertain} {
			if candidate != nil && candidate.token == token && r.URL.Path == "/media"+candidate.ext {
				selected = candidate
				break
			}
		}
	}
	if selected == nil {
		s.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	mime := selected.mime
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		s.mu.Unlock()
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	selected.refs++
	s.mu.Unlock()
	defer s.releaseSelected(selected)

	if mime != "" {
		w.Header().Set("Content-Type", mime)
	}
	if dlna {
		w.Header().Set("transferMode.dlna.org", "Streaming")
		w.Header().Set("contentFeatures.dlna.org", "DLNA.ORG_OP=01;DLNA.ORG_CI=0")
	}
	sw := &statsWriter{ResponseWriter: w, s: s}
	s.requests.Add(1)
	s.active.Add(1)
	defer s.active.Add(-1)
	reader := io.NewSectionReader(selected.f, 0, selected.size)
	http.ServeContent(sw, r, filepath.Base(selected.path), selected.modTime, reader)

	s.logf("HTTP %s %s status=%d bytes=%d range=%q content-range=%q accept-ranges=%q",
		r.Method, r.URL.Path, sw.statusCode(), sw.n,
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

// localIPFor returns the local IP that routes to deviceHost. The UDP dial sends
// no packet; it only asks the kernel to select the interface for this peer.
func localIPFor(deviceHost string) (string, error) {
	host := deviceHost
	port := "8009"
	if h, p, err := net.SplitHostPort(deviceHost); err == nil {
		host = h
		port = p
	}
	conn, err := net.DialTimeout("udp", net.JoinHostPort(host, port), 2*time.Second)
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
