package media

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	mediaURL, mime, err := s.SetFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if mime != "video/mp4" {
		t.Errorf("mime = %q", mime)
	}
	parsed, err := url.Parse(mediaURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/media.mp4" || len(parsed.Query().Get("t")) < 32 {
		t.Errorf("URL lacks a fresh opaque media token: %q", mediaURL)
	}
	if !strings.HasPrefix(mediaURL, s.URL()+"/media.mp4") {
		t.Errorf("url %q does not start with server URL %q", mediaURL, s.URL())
	}
	url2, _, err := s.SetFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if url2 == mediaURL {
		t.Errorf("media token did not change: %q", url2)
	}
}

func TestSetFileReplacesCapabilityToken(t *testing.T) {
	s, path := newTestServer(t)
	previous := setTestFile(t, s, path)
	current := setTestFile(t, s, path)
	if rec := serve(t, s, http.MethodGet, previous, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("stale token status = %d, want 404", rec.Code)
	}
	if rec := serve(t, s, http.MethodGet, current, nil); rec.Code != http.StatusOK {
		t.Fatalf("current token status = %d, want 200", rec.Code)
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

func setTestFile(t *testing.T, s *Server, path string) string {
	t.Helper()
	mediaURL, _, err := s.SetFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(mediaURL)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.RequestURI()
}

func TestCapabilityPinsSelectedFileAcrossPathReplacement(t *testing.T) {
	for _, replace := range []string{"rename-and-replace", "symlink-retarget"} {
		t.Run(replace, func(t *testing.T) {
			s, path := newTestServer(t)
			mediaURL := setTestFile(t, s, path)
			original := testData()
			other := filepath.Join(t.TempDir(), "other.mp4")
			marker := bytes.Repeat([]byte("replacement"), 3)
			if err := os.WriteFile(other, marker, 0o644); err != nil {
				t.Fatal(err)
			}
			if replace == "rename-and-replace" {
				if err := os.Rename(path, path+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, marker, 0o644); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, path); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			get := serve(t, s, http.MethodGet, mediaURL, nil)
			if get.Code != http.StatusOK || !bytes.Equal(get.Body.Bytes(), original) {
				t.Fatalf("GET after %s = status %d, %d bytes; selected bytes were not preserved", replace, get.Code, get.Body.Len())
			}
			head := serve(t, s, http.MethodHead, mediaURL, nil)
			if head.Code != http.StatusOK || head.Header().Get("Content-Length") != "1000" || head.Body.Len() != 0 {
				t.Fatalf("HEAD after replacement status=%d length=%q body=%d", head.Code, head.Header().Get("Content-Length"), head.Body.Len())
			}
		})
	}
}

func TestPinnedFileConcurrentRangesAreIndependent(t *testing.T) {
	s, path := newTestServer(t)
	mediaURL := setTestFile(t, s, path)
	ranges := [][2]int{{0, 99}, {100, 299}, {700, 999}, {350, 499}}
	type result struct {
		index int
		body  []byte
		code  int
	}
	results := make(chan result, len(ranges))
	for i, bounds := range ranges {
		go func(i, start, end int) {
			rec := serve(t, s, http.MethodGet, mediaURL, map[string]string{"Range": fmt.Sprintf("bytes=%d-%d", start, end)})
			results <- result{index: i, body: append([]byte(nil), rec.Body.Bytes()...), code: rec.Code}
		}(i, bounds[0], bounds[1])
	}
	data := testData()
	for range ranges {
		got := <-results
		bounds := ranges[got.index]
		if got.code != http.StatusPartialContent || !bytes.Equal(got.body, data[bounds[0]:bounds[1]+1]) {
			t.Errorf("range %d-%d status=%d bytes=%d mismatch", bounds[0], bounds[1], got.code, len(got.body))
		}
	}
}

func TestReloadRetiresOldDescriptorAfterRequestFinishes(t *testing.T) {
	s, path := newTestServer(t)
	oldURL := setTestFile(t, s, path)
	oldFile := s.file
	oldFD := oldFile.f
	started, resume := make(chan struct{}), make(chan struct{})
	w := &blockingWriter{header: make(http.Header), started: started, resume: resume}
	done := make(chan struct{})
	go func() {
		s.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, oldURL, nil))
		close(done)
	}()
	<-started
	newPath := filepath.Join(t.TempDir(), "next.mp4")
	if err := os.WriteFile(newPath, []byte("next media"), 0o644); err != nil {
		t.Fatal(err)
	}
	newURL := setTestFile(t, s, newPath)
	if _, err := oldFD.Stat(); err != nil {
		t.Fatalf("old descriptor closed while request held a lease: %v", err)
	}
	close(resume)
	<-done
	if _, err := oldFD.Stat(); err == nil {
		t.Fatal("retired descriptor was not closed after its final request")
	}
	if rec := serve(t, s, http.MethodGet, oldURL, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("old token status=%d, want 404", rec.Code)
	}
	if rec := serve(t, s, http.MethodGet, newURL, nil); rec.Code != http.StatusOK || rec.Body.String() != "next media" {
		t.Fatalf("new selection status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestCloseWaitsForLeasedRequestThenClosesDescriptor(t *testing.T) {
	s, path := newTestServer(t)
	mediaURL := setTestFile(t, s, path)
	selected := s.file
	started, resume := make(chan struct{}), make(chan struct{})
	w := &blockingWriter{header: make(http.Header), started: started, resume: resume}
	done := make(chan struct{})
	go func() {
		s.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, mediaURL, nil))
		close(done)
	}()
	<-started
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := selected.f.Stat(); err != nil {
		t.Fatalf("descriptor closed during active request: %v", err)
	}
	close(resume)
	<-done
	if selected.f != nil {
		t.Fatal("selected descriptor reference was retained after Close and request completion")
	}
}

type blockingWriter struct {
	header  http.Header
	started chan struct{}
	resume  chan struct{}
	status  int
	once    sync.Once
}

func (w *blockingWriter) Header() http.Header  { return w.header }
func (w *blockingWriter) WriteHeader(code int) { w.status = code }
func (w *blockingWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.resume
	return len(p), nil
}

func TestRangeRequests(t *testing.T) {
	s, path := newTestServer(t)
	mediaURL := setTestFile(t, s, path)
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
			rec := serve(t, s, http.MethodGet, mediaURL, map[string]string{"Range": tc.rangeH})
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

func TestDLNAHeadersPreserveByteRanges(t *testing.T) {
	s, path := newTestServer(t)
	mediaURL := setTestFile(t, s, path)
	s.SetDLNAContentFeatures(true)
	rec := serve(t, s, http.MethodGet, mediaURL, map[string]string{"Range": "bytes=0-9"})
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("range status = %d, want 206", rec.Code)
	}
	if got := rec.Header().Get("transferMode.dlna.org"); got != "Streaming" {
		t.Errorf("transferMode.dlna.org = %q", got)
	}
	if got := rec.Header().Get("contentFeatures.dlna.org"); got != "DLNA.ORG_OP=01;DLNA.ORG_CI=0" {
		t.Errorf("contentFeatures.dlna.org = %q", got)
	}
	if got := rec.Header().Get("Accept-Ranges"); got != "bytes" {
		t.Errorf("Accept-Ranges = %q", got)
	}
	if got := rec.Header().Get("Content-Range"); got != "bytes 0-9/1000" {
		t.Errorf("Content-Range = %q", got)
	}
}

func TestHeadAndFullGet(t *testing.T) {
	s, path := newTestServer(t)
	mediaURL := setTestFile(t, s, path)

	head := serve(t, s, http.MethodHead, mediaURL, nil)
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

	get := serve(t, s, http.MethodGet, mediaURL, nil)
	if get.Code != http.StatusOK || get.Body.Len() != 1000 {
		t.Fatalf("GET status=%d len=%d", get.Code, get.Body.Len())
	}
	if !bytes.Equal(get.Body.Bytes(), testData()) {
		t.Error("GET body differs")
	}
}

func TestCORSOnOptionsGetAndHead(t *testing.T) {
	s, path := newTestServer(t)
	mediaURL := setTestFile(t, s, path)
	for _, method := range []string{http.MethodOptions, http.MethodGet, http.MethodHead} {
		rec := serve(t, s, method, mediaURL, nil)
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
	mediaURL := setTestFile(t, s, path)
	parsed, err := url.Parse(mediaURL)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/", "/nope", "/media", "/media.mkv?t=1", "/media.mp4/extra", "/media.mp4?t=wrong", parsed.Path} {
		rec := serve(t, s, http.MethodGet, target, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
	}
}

func TestPathTraversalNeverServed(t *testing.T) {
	s, path := newTestServer(t)
	mediaURL := setTestFile(t, s, path)
	parsedURL, err := url.Parse(mediaURL)
	if err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The handler compares the request path with the configured one; it never
	// opens anything from the request.
	req := httptest.NewRequest(http.MethodGet, "/media.mp4/../../secret.txt?t="+parsedURL.Query().Get("t"), nil)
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
	mediaURL := setTestFile(t, s, path)
	rec := serve(t, s, http.MethodPost, mediaURL, nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestStatsCountBytesAndRequests(t *testing.T) {
	s, path := newTestServer(t)
	mediaURL := setTestFile(t, s, path)
	serve(t, s, http.MethodGet, mediaURL, map[string]string{"Range": "bytes=0-99"})
	serve(t, s, http.MethodGet, mediaURL, map[string]string{"Range": "bytes=100-199"})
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
	mediaURL := setTestFile(t, s, path)
	var lines []string
	s.SetDebug(func(format string, args ...any) {
		lines = append(lines, strings.TrimSpace(fmt.Sprintf(format, args...)))
	})
	serve(t, s, http.MethodGet, mediaURL, map[string]string{"Range": "bytes=0-99"})
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"status=206", "range=\"bytes=0-99\"", "accept-ranges=\"bytes\"", "content-range=\"bytes 0-99/1000\""} {
		if !strings.Contains(joined, want) {
			t.Errorf("debug log missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "t=") {
		t.Fatalf("debug log exposed the URL capability token: %s", joined)
	}
}

func TestPreparedCapabilitiesRemainIsolatedAndBounded(t *testing.T) {
	s, path := newTestServer(t)
	old, _, err := s.SetFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(name, contents string) string {
		p := filepath.Join(t.TempDir(), name+".mp4")
		if err := os.WriteFile(p, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		u, _, err := s.PrepareFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	a := mk("a", "first uncertain")
	s.FinishFile(a, false, true)
	b := mk("b", "next pending")
	check := func(u string, status int, body string) {
		t.Helper()
		p, err := url.Parse(u)
		if err != nil {
			t.Fatal(err)
		}
		rec := serve(t, s, http.MethodGet, p.RequestURI(), nil)
		if rec.Code != status || (body != "" && rec.Body.String() != body) {
			t.Fatalf("status=%d want=%d body_match=%v", rec.Code, status, rec.Body.String() == body)
		}
	}
	check(old, 200, string(testData()))
	check(a, 200, "first uncertain")
	check(b, 200, "next pending")
	// A late result for a previous capability cannot resolve the current one.
	s.FinishFile(a, true, false)
	check(b, 200, "next pending")
	check(old, 200, string(testData()))
	s.FinishFile(b, false, false)
	check(b, 404, "")
	check(a, 200, "first uncertain")
	check(old, 200, string(testData()))
	c := mk("c", "second uncertain")
	s.FinishFile(c, false, true)
	check(a, 404, "")
	check(c, 200, "second uncertain")
	check(old, 200, string(testData()))
	d := mk("d", "accepted")
	s.FinishFile(d, true, false)
	check(d, 200, "accepted")
	check(c, 404, "")
	check(old, 404, "")
	s.ClearFiles()
	check(d, 404, "")
}
