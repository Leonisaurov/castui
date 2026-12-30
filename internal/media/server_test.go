package media

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testData is deterministic content so range slices can be compared exactly.
func testData() []byte {
	data := make([]byte, 1000)
	for i := range data {
		data[i] = byte(i % 251)
	}
	return data
}

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(path, testData(), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := New("127.0.0.1")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func TestSetFileURLAndMIME(t *testing.T) {
	s, path := newTestServer(t)
	url, mime, err := s.SetFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if mime != "video/mp4" {
		t.Errorf("mime = %q", mime)
	}
	if !strings.Contains(url, "/media.mp4?t=1") {
		t.Errorf("url = %q", url)
	}
	if !strings.HasPrefix(url, s.URL()+"/media.mp4") {
		t.Errorf("url %q does not start with server URL %q", url, s.URL())
	}
	url2, _, err := s.SetFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if url2 == url {
		t.Errorf("cache-busting token did not change: %q", url2)
	}
}

func TestSetFileRejects(t *testing.T) {
	s, _ := newTestServer(t)
	dir := t.TempDir()

	empty := filepath.Join(dir, "empty.mp4")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	text := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(text, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	noExt := filepath.Join(dir, "file")
	if err := os.WriteFile(noExt, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		path    string
		wantSub string
	}{
		{"missing", filepath.Join(dir, "nope.mp4"), "media file"},
		{"empty", empty, "empty"},
		{"directory", sub, "not a regular file"},
		{"unsupported", text, "unsupported"},
		{"no extension", filepath.Join(dir, "file"), "no extension"}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := s.SetFile(tc.path)
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantSub)
			}
		})
	}
}

func serve(t *testing.T, s *Server, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	return rec
}

func TestRangeRequests(t *testing.T) {
	s, path := newTestServer(t)
	if _, _, err := s.SetFile(path); err != nil {
		t.Fatal(err)
	}
	data := testData()
	cases := []struct {
		name   string
		rangeH string
		code   int
		length int
		cr     string
		body   []byte
	}{
		{"first 100", "bytes=0-99", http.StatusPartialContent, 100, "bytes 0-99/1000", data[:100]},
		{"suffix 50", "bytes=-50", http.StatusPartialContent, 50, "bytes 950-999/1000", data[950:]},
		{"open ended", "bytes=100-", http.StatusPartialContent, 900, "bytes 100-999/1000", data[100:]},
		{"unsatisfiable", "bytes=999999999-", http.StatusRequestedRangeNotSatisfiable, 0, "bytes */1000", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(t, s, http.MethodGet, "/media.mp4?t=1", map[string]string{"Range": tc.rangeH})
			res := rec.Result()
			defer res.Body.Close()
			if res.StatusCode != tc.code {
				t.Fatalf("status = %d, want %d (body %q)", res.StatusCode, tc.code, rec.Body.String())
			}
			if got := res.Header.Get("Content-Range"); got != tc.cr {
				t.Errorf("Content-Range = %q, want %q", got, tc.cr)
			}
			if tc.code == http.StatusPartialContent {
				if got := res.Header.Get("Accept-Ranges"); got != "bytes" {
					t.Errorf("Accept-Ranges = %q, want bytes", got)
				}
				body, _ := io.ReadAll(res.Body)
				if len(body) != tc.length {
					t.Errorf("body length = %d, want %d", len(body), tc.length)
				}
				if !bytes.Equal(body, tc.body) {
					t.Error("body bytes differ from the requested range")
				}
			}
		})
	}
}

func TestHeadAndFullGet(t *testing.T) {
	s, path := newTestServer(t)
	if _, _, err := s.SetFile(path); err != nil {
		t.Fatal(err)
	}

	head := serve(t, s, http.MethodHead, "/media.mp4?t=1", nil)
	if head.Code != http.StatusOK {
		t.Fatalf("HEAD status = %d", head.Code)
	}
	if got := head.Header().Get("Content-Length"); got != "1000" {
		t.Errorf("HEAD Content-Length = %q", got)
	}
	if got := head.Header().Get("Accept-Ranges"); got != "bytes" {
		t.Errorf("HEAD Accept-Ranges = %q", got)
	}
	if head.Body.Len() != 0 {
		t.Errorf("HEAD returned %d body bytes", head.Body.Len())
	}

	get := serve(t, s, http.MethodGet, "/media.mp4?t=1", nil)
	if get.Code != http.StatusOK || get.Body.Len() != 1000 {
		t.Fatalf("GET status=%d len=%d", get.Code, get.Body.Len())
	}
	if !bytes.Equal(get.Body.Bytes(), testData()) {
		t.Error("GET body differs")
	}
}

func TestCORSOnOptionsGetAndHead(t *testing.T) {
	s, path := newTestServer(t)
	if _, _, err := s.SetFile(path); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodOptions, http.MethodGet, http.MethodHead} {
		rec := serve(t, s, method, "/media.mp4?t=1", nil)
		h := rec.Header()
		if got := h.Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("%s: Allow-Origin = %q", method, got)
		}
		if got := h.Get("Access-Control-Allow-Methods"); got != "GET, HEAD, OPTIONS" {
			t.Errorf("%s: Allow-Methods = %q", method, got)
		}
		if got := h.Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Range") || !strings.Contains(got, "Accept-Encoding") {
			t.Errorf("%s: Allow-Headers = %q", method, got)
		}
		if method == http.MethodOptions && rec.Code != http.StatusOK {
			t.Errorf("OPTIONS status = %d", rec.Code)
		}
	}
}

func TestNotFound(t *testing.T) {
	s, path := newTestServer(t)
	if _, _, err := s.SetFile(path); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/", "/nope", "/media", "/media.mkv?t=1", "/media.mp4/extra"} {
		rec := serve(t, s, http.MethodGet, target, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
	}
}

func TestPathTraversalNeverServed(t *testing.T) {
	s, path := newTestServer(t)
	if _, _, err := s.SetFile(path); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The handler compares the request path with the configured one; it never
	// opens anything from the request.
	req := httptest.NewRequest(http.MethodGet, "/media.mp4/../../secret.txt", nil)
	rec := httptest.NewRecorder()
	s.handle(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "top secret") {
		t.Fatal("served a file outside the configured path")
	}
}

func TestMethodNotAllowed(t *testing.T) {
	s, path := newTestServer(t)
	if _, _, err := s.SetFile(path); err != nil {
		t.Fatal(err)
	}
	rec := serve(t, s, http.MethodPost, "/media.mp4?t=1", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestStatsCountBytesAndRequests(t *testing.T) {
	s, path := newTestServer(t)
	if _, _, err := s.SetFile(path); err != nil {
		t.Fatal(err)
	}
	serve(t, s, http.MethodGet, "/media.mp4?t=1", map[string]string{"Range": "bytes=0-99"})
	serve(t, s, http.MethodGet, "/media.mp4?t=1", map[string]string{"Range": "bytes=100-199"})
	st := s.Stats()
	if st.Requests != 2 {
		t.Errorf("Requests = %d, want 2", st.Requests)
	}
	if st.BytesSent != 200 {
		t.Errorf("BytesSent = %d, want 200", st.BytesSent)
	}
	if st.Active != 0 {
		t.Errorf("Active = %d, want 0", st.Active)
	}
}

// fakeReaderFrom records that the sendfile fast path was preserved.
type fakeReaderFrom struct {
	*httptest.ResponseRecorder
	called bool
}

func (f *fakeReaderFrom) ReadFrom(r io.Reader) (int64, error) {
	f.called = true
	return io.Copy(io.Discard, r)
}

func TestStatsWriterReadFromPassthrough(t *testing.T) {
	s := &Server{}
	fr := &fakeReaderFrom{ResponseRecorder: httptest.NewRecorder()}
	sw := &statsWriter{ResponseWriter: fr, s: s}
	n, err := sw.ReadFrom(strings.NewReader("hello world"))
	if err != nil {
		t.Fatal(err)
	}
	if !fr.called {
		t.Fatal("underlying io.ReaderFrom was not used")
	}
	if n != 11 || sw.n != 11 || s.bytesSent.Load() != 11 {
		t.Fatalf("n=%d sw.n=%d bytesSent=%d, want 11", n, sw.n, s.bytesSent.Load())
	}
}

func TestStatsWriterReadFromFallback(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	sw := &statsWriter{ResponseWriter: rec, s: s}
	n, err := sw.ReadFrom(strings.NewReader("abc"))
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 || rec.Body.String() != "abc" {
		t.Fatalf("n=%d body=%q", n, rec.Body.String())
	}
	if s.bytesSent.Load() != 3 {
		t.Fatalf("bytesSent = %d, want 3", s.bytesSent.Load())
	}
}

func TestDebugLogRequestLine(t *testing.T) {
	s, path := newTestServer(t)
	if _, _, err := s.SetFile(path); err != nil {
		t.Fatal(err)
	}
	var lines []string
	s.SetDebug(func(format string, args ...any) {
		lines = append(lines, strings.TrimSpace(fmt.Sprintf(format, args...)))
	})
	serve(t, s, http.MethodGet, "/media.mp4?t=1", map[string]string{"Range": "bytes=0-99"})
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"status=206", "range=\"bytes=0-99\"", "accept-ranges=\"bytes\"", "content-range=\"bytes 0-99/1000\""} {
		if !strings.Contains(joined, want) {
			t.Errorf("debug log missing %q in:\n%s", want, joined)
		}
	}
}
