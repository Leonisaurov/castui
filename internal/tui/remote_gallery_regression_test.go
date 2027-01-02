package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/termimage"
)

func TestInlineRemoteAppsPageFitsAfterResizeWithWorkspaceChrome(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 100, 40)
	m.tab().workspace.mode = workspaceRemote
	m.remoteAppMode, m.remoteAppLoaded = true, true
	m.remoteAppList = []remote.App{{ID: "12", Name: "Netflix"}, {ID: "13", Name: "Canal de prueba"}}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	wide := strings.Split(m.View().Content, "\n")
	if len(wide) > 40 {
		t.Fatalf("wide app page emitted %d rows", len(wide))
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 18})
	content := m.View().Content
	lines := strings.Split(content, "\n")
	t.Logf("40x18 workspace app page rows=%d last=%q", len(lines), stripANSI(lines[len(lines)-1]))
	if len(lines) > 18 {
		t.Fatalf("compact page overflowed: rows=%d content=%q", len(lines), lines)
	}
	if !strings.Contains(stripANSI(content), "Netflix") || !strings.Contains(stripANSI(content), "Esc mando") {
		t.Fatalf("compact page lost app or footer: %q", stripANSI(content))
	}
}

func TestRemoteAppPageIdentityAndLaunchUseRemoteTarget(t *testing.T) {
	m, _ := newTestModel(t)
	m.width, m.height = 60, 30
	alpha := device.PhysicalDevice{ID: "physical:stream-alpha", DisplayName: "Video Alpha", Type: device.TypeTelevision}
	m.tab().dev = device.Device{Name: "Video Alpha", PhysicalDevice: &alpha}
	svc, conn := newRemoteTargetTestService(t)
	conn.caps = remote.Caps{Commands: []remote.Command{remote.CmdUp, remote.CmdLaunchApp}, AppLaunch: true}
	betaID := "physical:target-beta"
	if _, err := svc.OpenRemote(context.Background(), betaID); err != nil {
		t.Fatal(err)
	}
	m.devicesSvc = svc
	m.remoteDeviceID = betaID
	m.remoteTransportProto = "test-remote"
	m.remoteOpen = true
	m.remoteAppMode, m.remoteAppLoaded = true, true
	m.remoteAppList = []remote.App{{ID: "12", Name: "Netflix"}}
	m.tab().workspace.mode = workspaceRemote

	view := stripANSI(m.View().Content)
	if strings.Contains(view, "Destino: Video Alpha") || !strings.Contains(view, "Destino: BetaTestReceiver") {
		t.Fatalf("app page named the streaming tab instead of remote target:\n%s", view)
	}
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("Enter did not produce a Beta launch command")
	}
	update(t, m, cmd())
	if len(conn.sessions) != 1 || conn.sessions[0].deviceID != betaID {
		t.Fatalf("remote launch session identity = %+v", conn.sessions)
	}
	if got := conn.sessions[0].sentList(); len(got) != 1 || got[0] != string(remote.CmdLaunchApp) || conn.sessions[0].args[0] != "12" {
		t.Fatalf("launch did not route app 12 to remote target Beta: commands=%v args=%v", got, conn.sessions[0].args)
	}
}

func TestRemoteAppLauncherGridUsesStableIDsAndCompactList(t *testing.T) {
	m, sess := newInlineRemoteModel(t, 100, 40)
	m.cfgAppearance.ImageBackend = "none"
	sess.extra = append(sess.extra, remote.CmdLaunchApp)
	m.remoteOpen = true
	m.tab().workspace.mode = workspaceRemote
	m.remoteAppMode, m.remoteAppLoaded = true, true
	m.remoteAppList = []remote.App{
		{ID: "a1", Name: "Canal"}, {ID: "b2", Name: "Canal"},
		{ID: "c3", Name: "Noticias"}, {ID: "d4", Name: "Deportes"},
		{ID: "e5", Name: "Cine"}, {ID: "f6", Name: "Música"}, {ID: "g7", Name: "Sin icono"},
	}
	view := stripANSI(m.View().Content)
	layout := m.layout()
	if layout == nil {
		t.Fatalf("wide launcher has no geometry: %s", view)
	}
	if !strings.Contains(view, "Noticias") || len(layout.appHits) != len(m.remoteAppList) {
		t.Fatalf("wide launcher did not show fixture grid/hits: hits=%d view=%s", len(layout.appHits), view)
	}
	if layout.appHits[0].x0 == layout.appHits[1].x0 {
		t.Fatalf("wide apps did not occupy distinct grid columns: %+v", layout.appHits[:2])
	}
	m.cfgAppearance.RemoteAppsView = "list"
	_ = m.View().Content
	if hits := m.layout().appHits; len(hits) < 2 || hits[0].x0 != hits[1].x0 {
		t.Fatalf("configured list did not stack app hits: %+v", hits)
	}
	m.cfgAppearance.RemoteAppsView = "grid"
	_ = m.View().Content
	// Move spatially, then ensure same-name entries still launch by exact ID.
	update(t, m, key("right"))
	if m.remoteAppIdx != 1 {
		t.Fatalf("right arrow selected index %d, want second same-name app", m.remoteAppIdx)
	}
	_ = m.View().Content
	hit := m.layout().appHits[1]
	_, cmd := m.handleRemoteMouse(tuiMouseMsg{X: hit.x0, Y: hit.y0, Action: tuiMousePress, Button: tuiMouseLeft})
	if cmd == nil {
		t.Fatal("primary click did not launch selected app")
	}
	update(t, m, cmd())
	if got := sess.calls; len(got) != 1 || got[0] != string(remote.CmdLaunchApp) || len(sess.args) != 1 || sess.args[0] != "b2" {
		t.Fatalf("duplicate-name app routed by label/incorrectly: commands=%v args=%v", got, sess.args)
	}

	compact, _ := newInlineRemoteModel(t, 100, 40)
	compact.cfgAppearance.ImageBackend = "none"
	compact.remoteOpen = true
	compact.remoteAppMode, compact.remoteAppLoaded = true, true
	compact.remoteAppList = append([]remote.App(nil), m.remoteAppList...)
	compact.remoteAppIdx = 4
	_, _ = compact.Update(tea.WindowSizeMsg{Width: 40, Height: 18})
	compactView := stripANSI(compact.View().Content)
	if !strings.Contains(compactView, "Cine") || compact.layout() == nil || len(compact.layout().appHits) == 0 {
		t.Fatalf("compact launcher lost selected list entry/hit after resize: %s", compactView)
	}
	if compact.remoteAppIdx != 4 {
		t.Fatalf("resize changed selected app: %d", compact.remoteAppIdx)
	}
}

func TestRemoteAppsVisibilityMatchesRenderedHitRowsAndDisabledImages(t *testing.T) {
	for _, size := range [][2]int{{40, 18}, {60, 21}, {60, 24}, {60, 30}, {100, 24}, {100, 40}, {120, 45}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, sess := newInlineRemoteModel(t, size[0], size[1])
			m.tab().workspace.mode = workspaceRemote
			m.remoteAppMode, m.remoteAppLoaded = true, true
			m.remoteAppList = make([]remote.App, 30)
			for i := range m.remoteAppList {
				m.remoteAppList[i] = remote.App{ID: fmt.Sprint(i + 1), Name: fmt.Sprintf("Canal %02d", i+1)}
			}
			_ = m.View().Content
			visible := m.remoteVisibleAppIndices()
			layout := m.layout()
			if layout == nil {
				t.Fatal("missing layout")
			}
			if len(visible) != len(layout.appHits) {
				t.Fatalf("scheduled visible rows=%v, rendered app hits=%v", visible, layout.appHits)
			}
			m.cfgAppearance.ImageBackend = "none"
			if cmds := m.remoteVisibleAppIconCmds(); len(cmds) != 0 {
				t.Fatalf("disabled icon backend scheduled %d GETs", len(cmds))
			}
			if len(sess.iconCalls) != 0 {
				t.Fatalf("disabled icon backend fetched icons: %v", sess.iconCalls)
			}
		})
	}
}

func TestRemoteGalleryLargeTilesScrollFallbackAndFocusMarker(t *testing.T) {
	for _, size := range [][2]int{{100, 40}, {120, 45}, {60, 24}, {40, 18}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, sess := newInlineRemoteModel(t, size[0], size[1])
			m.tab().workspace.mode = workspaceRemote
			m.remoteAppMode, m.remoteAppLoaded = true, true
			m.cfgAppearance.ImageBackend = "unicode"
			m.remoteAppList = []remote.App{
				{ID: "12", Name: "Canal"}, {ID: "13", Name: "Canal"},
				{ID: "14", Name: "Noticias"}, {ID: "15", Name: "Deportes"},
				{ID: "16", Name: "Películas"}, {ID: "17", Name: "Música"},
				{ID: "18", Name: "Sin icono"},
			}
			for id := 19; id <= 31; id++ {
				m.remoteAppList = append(m.remoteAppList, remote.App{ID: fmt.Sprint(id), Name: fmt.Sprintf("Colección %02d", id-18)})
			}
			sess.iconErrID = "18"
			m.remoteAppIdx = len(m.remoteAppList) - 1
			view := stripANSI(m.View().Content)
			chrome := m.workspaceChromeLineCount(m.tab())
			compact := size[0] < 92 || size[1] <= 20
			plan := m.remoteAppsGridGeometry(max(20, size[0]-6), remoteAppsPageContentHeight(size[0], size[1], chrome, compact, len(m.remoteAppHeaderLines(size[0]))), len(m.remoteAppList))
			if size[0] >= 100 && (!plan.grid || plan.iconHeight < 8) {
				t.Fatalf("wide grid did not allocate a large poster area: %+v", plan)
			}
			if len(m.layout().appHits) != plan.endIndex-plan.startIndex {
				t.Fatalf("render/hit/scroll geometry diverged: hits=%d plan=%+v", len(m.layout().appHits), plan)
			}
			if !strings.Contains(view, "▶ ") || !strings.Contains(view, fmt.Sprintf("%d de %d", plan.endIndex, len(m.remoteAppList))) {
				t.Fatalf("focus marker or scroll/count label missing: plan=%+v\n%s", plan, view)
			}
			if strings.Count(view, "APLICACIONES") != 1 || strings.Count(view, "20 apps ·") != 1 {
				t.Fatalf("launcher repeated its header or app count:\n%s", view)
			}
			if size[0] == 40 && plan.grid {
				t.Fatalf("40x18 should use the compact list: %+v", plan)
			}
		})
	}

	m, sess := newInlineRemoteModel(t, 100, 40)
	m.tab().workspace.mode = workspaceRemote
	m.remoteAppMode, m.remoteAppLoaded = true, true
	m.cfgAppearance.ImageBackend = "unicode"
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true, Source: "synthetic fixture"}
	m.cfgDeviceAppearance = map[string]config.DeviceAppearance{m.remoteDeviceID: {ImageBackend: "unicode"}}
	m.remoteAppList = []remote.App{{ID: "18", Name: "Sin icono"}}
	sess.iconErrID = "18"
	sess.extra = append(sess.extra, remote.CmdLaunchApp)
	cmds := m.remoteVisibleAppIconCmds()
	if len(cmds) != 1 {
		t.Fatalf("visible 404 app scheduled %d icon commands: endpoint=%q backend=%q visible=%v jobs=%v", len(cmds), m.remoteAppEndpoint(), m.remoteAppBackend(), m.remoteVisibleAppIndices(), m.remoteAppIconJobs)
	}
	for _, cmd := range cmds {
		result := cmd()
		msg, ok := result.(remoteAppIconMsg)
		if !ok {
			t.Fatalf("icon command returned %T", result)
		}
		update(t, m, msg)
	}
	key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), "18", m.remoteGen)
	if entry := m.remoteAppIcons[key]; !entry.failed || len(entry.data) != 0 {
		t.Fatalf("named missing-icon app did not record the actual 404 fallback: %+v calls=%v", entry, sess.iconCalls)
	}
	if len(sess.iconCalls) != 1 || sess.iconCalls[0] != "18" {
		t.Fatalf("unexpected icon request set for single visible 404 app: %v endpoint=%q provider=%q backend=%q visible=%v service=%t", sess.iconCalls, m.remoteAppEndpoint(), m.remoteProvider(), m.remoteAppBackend(), m.remoteVisibleAppIndices(), m.devicesSvc != nil)
	}
}

func TestRemoteGalleryLargeIconFrameStaysInsideTerminal(t *testing.T) {
	for width := 40; width <= 140; width += 10 {
		for _, height := range []int{18, 24, 40, 50} {
			for _, ascii := range []bool{false, true} {
				t.Run(fmt.Sprintf("%dx%d/ascii=%t", width, height, ascii), func(t *testing.T) {
					m, sess := newInlineRemoteModel(t, width, height)
					m.tab().workspace.mode = workspaceRemote
					m.remoteAppMode, m.remoteAppLoaded = true, true
					m.ascii = ascii
					m.cfgAppearance.ImageBackend = "unicode"
					m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true, Source: "synthetic fixture"}
					m.cfgDeviceAppearance = map[string]config.DeviceAppearance{m.remoteDeviceID: {ImageBackend: "unicode"}}
					m.remoteAppIcons = make(map[string]remoteAppIconEntry)
					artwork := [][]byte{galleryPNG(t, 20, 12), galleryPNG(t, 9, 31), galleryPNG(t, 63, 7)}
					for id := 12; id < 32; id++ {
						app := remote.App{ID: fmt.Sprint(id), Name: fmt.Sprintf("App %02d", id)}
						m.remoteAppList = append(m.remoteAppList, app)
						key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), app.ID, m.remoteGen)
						m.remoteAppIcons[key] = remoteAppIconEntry{data: artwork[(id-12)%len(artwork)], expires: time.Now().Add(time.Minute)}
					}
					m.remoteAppIdx = len(m.remoteAppList) - 1 // exercise the final scroll window and partial last row
					_, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
					content := m.View().Content
					plain := stripANSI(content)
					lines := strings.Split(plain, "\n")
					maxWidth := maxLineWidth(plain)
					if len(lines) > height || maxWidth > width {
						t.Fatalf("gallery exceeds terminal frame: rendered=%dx%d terminal=%dx%d", maxWidth, len(lines), width, height)
					}
					footer := "Esc mando"
					if ascii {
						footer = "Esc"
					}
					if !strings.Contains(plain, footer) {
						t.Fatalf("footer missing at %dx%d: %q", width, height, plain)
					}
					layout := m.layout()
					visible := m.remoteVisibleAppIndices()
					if layout == nil || len(layout.appHits) != len(visible) {
						t.Fatalf("visible scheduler/hits differ: layout=%+v visible=%v", layout, visible)
					}
					for i, hit := range layout.appHits {
						if hit.index != visible[i] || hit.id != m.remoteAppList[visible[i]].ID {
							t.Fatalf("hit %d does not map to visible ID: hit=%+v visible=%v", i, hit, visible)
						}
						if hit.x0 < 0 || hit.y0 < 0 || hit.x1 >= width || hit.y1 >= height || hit.x1 < hit.x0 || hit.y1 < hit.y0 {
							t.Fatalf("hit outside frame %dx%d: %+v", width, height, hit)
						}
						if !strings.Contains(plain, appLabel(m.remoteAppList[hit.index])) {
							t.Fatalf("visible hit label omitted from frame: %+v plain=%q", hit, plain)
						}
					}
					if len(sess.calls) != 0 {
						t.Fatalf("render/resize issued remote commands: %v", sess.calls)
					}
				})
			}
		}
	}
}

func maxLineWidth(content string) int {
	maxWidth := 0
	for _, line := range strings.Split(content, "\n") {
		maxWidth = max(maxWidth, lipgloss.Width(line))
	}
	return maxWidth
}

func galleryPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 19), G: uint8(y * 23), B: 140, A: 255})
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestLongRemoteTargetNameRemainsReadableAcrossLines(t *testing.T) {
	name := "Sala principal television familiar de pruebas"
	lines := wrapRemoteTargetName("Destino: "+name, 24)
	joined := strings.Join(lines, " ")
	if !strings.Contains(joined, name) {
		t.Fatalf("wrapped remote identity lost text: %q", lines)
	}
	noSpaces := "Destino: LivingRoomTelevisionVeryLongName"
	noSpaceLines := wrapRemoteTargetName(noSpaces, 12)
	for _, line := range noSpaceLines {
		if len([]rune(line)) > 16 || len(line) == 0 {
			t.Fatalf("unbroken remote identity overflowed or vanished: %q", line)
		}
	}
	if !strings.Contains(strings.Join(noSpaceLines, ""), "LivingRoomTelevisionVeryLongName") {
		t.Fatalf("unbroken remote identity was truncated: %q", noSpaceLines)
	}
}

func TestRemoteIconFailuresBackOffAndStaleCompletionKeepsNewJob(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 100, 40)
	m.remoteAppMode, m.remoteAppLoaded = true, true
	m.remoteAppList = []remote.App{{ID: "12", Name: "Netflix"}}
	m.cfgAppearance.ImageBackend = "unicode"
	if m.remoteAppIconJobs == nil {
		m.remoteAppIconJobs = make(map[string]bool)
	}
	key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), "12", m.remoteGen)
	oldJob := remoteAppIconJobKey(key, m.remoteAppGen-1)
	currentJob := remoteAppIconJobKey(key, m.remoteAppGen)
	m.remoteAppIconJobs[oldJob] = true
	m.remoteAppIconJobs[currentJob] = true
	update(t, m, remoteAppIconMsg{deviceID: m.remoteDeviceID, protocol: m.remoteProvider(), endpoint: m.remoteAppEndpoint(), appID: "12", appGen: m.remoteAppGen - 1, remoteGen: m.remoteGen, err: errors.New("fixture 404")})
	if !m.remoteAppIconJobs[currentJob] {
		t.Fatal("stale completion deleted the current-generation icon request")
	}
	delete(m.remoteAppIconJobs, currentJob)
	update(t, m, remoteAppIconMsg{deviceID: m.remoteDeviceID, protocol: m.remoteProvider(), endpoint: m.remoteAppEndpoint(), appID: "12", appGen: m.remoteAppGen, remoteGen: m.remoteGen, err: errors.New("fixture 404")})
	entry := m.remoteAppIcons[key]
	if !entry.failed || time.Until(entry.expires) <= 0 {
		t.Fatalf("missing icon was not negatively cached: %+v", entry)
	}
	if cmds := m.remoteVisibleAppIconCmds(); len(cmds) != 0 {
		t.Fatalf("negative-cache backoff reissued %d requests", len(cmds))
	}
}

func TestRemoteGalleryUsesSafeTextFallbackForKittyAndSixel(t *testing.T) {
	for _, configured := range []termimage.Backend{termimage.BackendKitty, termimage.BackendSixel} {
		t.Run(string(configured), func(t *testing.T) {
			m, _ := newInlineRemoteModel(t, 100, 40)
			m.tab().workspace.mode = workspaceRemote
			m.remoteAppMode, m.remoteAppLoaded = true, true
			m.remoteAppList = []remote.App{
				{ID: "12", Name: "Películas"},
				{ID: "13", Name: "Canal"},
				{ID: "14", Name: "Música"},
			}
			m.remoteAppIdx = 1
			m.cfgAppearance.ImageBackend = string(configured)
			m.graphicsCaps = termimage.Caps{Backend: configured, TrueColor: true, Interactive: true, Source: "fixture"}
			data := artworkPNG(t) // identical bytes in different app rows exercise image-ID sharing
			m.remoteAppIcons = make(map[string]remoteAppIconEntry)
			for _, app := range m.remoteAppList {
				key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), app.ID, m.remoteGen)
				m.remoteAppIcons[key] = remoteAppIconEntry{data: data, expires: time.Now().Add(time.Minute)}
			}

			for _, size := range [][2]int{{100, 40}, {40, 18}, {60, 21}} {
				_, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				view := m.View().Content
				if strings.Contains(view, "\x1b_Ga=T") || strings.Contains(view, "\x1bPq") || strings.Contains(view, "a=d,d=I") {
					t.Fatalf("gallery emitted untracked Kitty/SIXEL graphics at %dx%d: %q", size[0], size[1], view)
				}
				plain := stripANSI(view)
				if !strings.Contains(plain, "iconos texto") || !strings.Contains(plain, "Películas") || !strings.Contains(plain, "Canal") {
					t.Fatalf("gallery did not explain safe icon fallback at %dx%d:\n%s", size[0], size[1], plain)
				}
				m.remoteAppIdx = (m.remoteAppIdx + 1) % len(m.remoteAppList)
			}

			// Hiding the gallery never emits cleanup for a placement it did not
			// create; the F1 video path still honors the same configured backend.
			m.remoteAppMode = false
			if view := m.View().Content; strings.Contains(view, "\x1b_Ga=T") || strings.Contains(view, "\x1bPq") {
				t.Fatalf("leaving gallery emitted image protocol bytes: %q", view)
			}
			tb := m.tab()
			tb.mediaURL = "http://fixture.invalid/video.mp4"
			tb.artwork = data
			f1 := m.artworkTile(tb, kindVideo, 2, 1)
			want := "\x1b_Ga=T"
			if configured == termimage.BackendSixel {
				want = "\x1bPq"
			}
			if !strings.Contains(f1, want) {
				t.Fatalf("F1 stopped honoring configured %s backend: %q", configured, f1)
			}
			cleanup := m.GraphicsCleanup()
			if configured == termimage.BackendKitty && !strings.Contains(cleanup, "a=d,d=I") {
				t.Fatalf("F1 Kitty artwork lost its own targeted cleanup: %q", cleanup)
			}
		})
	}
}
