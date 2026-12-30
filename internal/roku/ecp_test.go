package roku

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSanitize(t *testing.T) {
	in := "Rec" + string([]byte{0xff}) + "mara\x01\x00!"
	got := Sanitize(in)
	if !utf8.ValidString(got) {
		t.Fatalf("Sanitize returned invalid UTF-8: %q", got)
	}
	if strings.ContainsAny(got, "\x01\x00") {
		t.Fatalf("control characters survived: %q", got)
	}
	if !strings.HasPrefix(got, "Rec") {
		t.Fatalf("text lost: %q", got)
	}
}

func TestParseDeviceInfoRepairsInvalidUTF8(t *testing.T) {
	name := "Tv \xff cuarto\x01"
	info, err := parseDeviceInfo([]byte(fixtureDeviceInfo(name, "Example Roku TV", "MODEL-TEST-1", "S1", "PowerOn", true)))
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(info.Name) || strings.ContainsRune(info.Name, '\x01') {
		t.Fatalf("name = %q", info.Name)
	}
	if info.Name != "Tv ? cuarto" {
		t.Fatalf("name = %q", info.Name)
	}
	if info.Model != "Example Roku TV" || info.ModelNumber != "MODEL-TEST-1" || info.Serial != "S1" || info.PowerMode != "PowerOn" {
		t.Fatalf("info = %+v", info)
	}
	if !info.HasPlayOnRoku {
		t.Fatal("has-play-on-roku not parsed")
	}
}

func TestParseAppsAndActiveApp(t *testing.T) {
	apps, err := parseApps([]byte(fixtureApps("12", "Netflix &amp; co", "782875", "Media Assistant")))
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 2 || apps[0].ID != "12" || apps[0].Name != "Netflix & co" {
		t.Fatalf("apps = %+v", apps)
	}
	active, err := parseActiveApp([]byte(fixtureActiveApp("782875", "Media Assistant")))
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != "782875" || active.Name != "Media Assistant" {
		t.Fatalf("active = %+v", active)
	}
}

func TestParseMediaPlayer(t *testing.T) {
	mp, err := parseMediaPlayer([]byte(fixtureMediaPlayer("play", false, 45009*time.Millisecond, 5263847*time.Millisecond)))
	if err != nil {
		t.Fatal(err)
	}
	if mp.State != "play" || mp.Error {
		t.Fatalf("mp = %+v", mp)
	}
	if mp.Position != 45009*time.Millisecond {
		t.Fatalf("position = %v", mp.Position)
	}
	if mp.Duration != 5263847*time.Millisecond {
		t.Fatalf("duration = %v", mp.Duration)
	}
	if mp.PluginID != "782875" || mp.PluginName != "Media Assistant" {
		t.Fatalf("plugin = %+v", mp)
	}

	mp, err = parseMediaPlayer([]byte(fixtureMediaPlayer("close", true, 0, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if !mp.Error || mp.Position != 0 || mp.Duration != 0 {
		t.Fatalf("mp = %+v", mp)
	}
}

func TestParseMillis(t *testing.T) {
	cases := map[string]time.Duration{
		"45009 ms": 45009 * time.Millisecond,
		"45009":    45009 * time.Millisecond,
		" 1000 ms": time.Second,
		"":         0,
		"abc":      0,
		"-5":       0,
	}
	for in, want := range cases {
		if got := parseMillis(in); got != want {
			t.Errorf("parseMillis(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestParseInvalidXML(t *testing.T) {
	if _, err := parseDeviceInfo([]byte("<device-info>")); err == nil {
		t.Fatal("want an error")
	}
	if _, err := parseApps([]byte("not xml")); err == nil {
		t.Fatal("want an error")
	}
	if _, err := parseMediaPlayer([]byte("<player")); err == nil {
		t.Fatal("want an error")
	}
}

func TestClientEndpointsAndPosts(t *testing.T) {
	f := newFakeECP()
	c := fakeClient(t, f)
	ctx := context.Background()

	info, err := c.GetDeviceInfo(ctx)
	if err != nil || info.Name != "RokuTestReceiver" {
		t.Fatalf("info = %+v err = %v", info, err)
	}
	if apps, err := c.Apps(ctx); err != nil || len(apps) != 2 {
		t.Fatalf("apps = %+v err = %v", apps, err)
	}
	if active, err := c.ActiveApp(ctx); err != nil || active.Name != "Home" {
		t.Fatalf("active = %+v err = %v", active, err)
	}
	if mp, err := c.GetMediaPlayer(ctx); err != nil || mp.State != "close" {
		t.Fatalf("mp = %+v err = %v", mp, err)
	}

	q := url.Values{}
	q.Set("u", "http://x/m.mp4?a=1&b=2")
	q.Set("t", "v")
	if err := c.Launch(ctx, MediaAssistantAppID, q); err != nil {
		t.Fatal(err)
	}
	if err := c.Input(ctx, MediaAssistantAppID, q); err != nil {
		t.Fatal(err)
	}
	if err := c.Keypress(ctx, "Home"); err != nil {
		t.Fatal(err)
	}

	posts := f.postList()
	if len(posts) != 3 {
		t.Fatalf("posts = %v", posts)
	}
	if !strings.HasPrefix(posts[0], "/launch/782875?") || !strings.HasPrefix(posts[1], "/input/782875?") {
		t.Fatalf("posts = %v", posts)
	}
	if posts[2] != "/keypress/Home" {
		t.Fatalf("keypress post = %q", posts[2])
	}
	u, err := url.Parse("http://x" + posts[0])
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("u"); got != "http://x/m.mp4?a=1&b=2" {
		t.Fatalf("u roundtrip = %q", got)
	}
}

func TestKeypressLiteralTypesEachRune(t *testing.T) {
	f := newFakeECP()
	c := fakeClient(t, f)
	if err := c.KeypressLiteral(context.Background(), "a9 "); err != nil {
		t.Fatal(err)
	}
	posts := f.postList()
	want := []string{"/keypress/Lit_a", "/keypress/Lit_9", "/keypress/Lit_%20"}
	if len(posts) != len(want) {
		t.Fatalf("posts = %v, want %v", posts, want)
	}
	for i := range want {
		if posts[i] != want[i] {
			t.Errorf("post[%d] = %q, want %q", i, posts[i], want[i])
		}
	}
	// Empty text is a no-op success.
	if err := c.KeypressLiteral(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if len(f.postList()) != len(want) {
		t.Fatalf("empty literal posted: %v", f.postList())
	}
	// Cancelled context stops before typing.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.KeypressLiteral(ctx, "xyz"); err == nil {
		t.Fatal("cancelled context must fail")
	}
}

func TestClientHTTPError(t *testing.T) {
	f := newFakeECP()
	f.setMediaErr(true)
	c := fakeClient(t, f)
	if _, err := c.GetMediaPlayer(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("err = %v", err)
	}
}

func TestClientConnectionRefused(t *testing.T) {
	c := NewClient("127.0.0.1", 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := c.GetDeviceInfo(ctx)
	if err == nil || !strings.Contains(err.Error(), "Roku no responde en 127.0.0.1:1") {
		t.Fatalf("err = %v", err)
	}
}
