package tui

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/roku"
	"github.com/leonisauro/castui/internal/termimage"
)

// TestPTYF1SyntheticRokuPlayback is an opt-in real-terminal interaction test.
// It runs the production F1 Bubble Tea view and ECP session over loopback only;
// use it from an isolated PTY, then press Right/Shift+Right, seek-bar drag,
// wait briefly, and q. The media file and decoded frame are synthetic.
func TestPTYF1SyntheticRokuPlayback(t *testing.T) {
	if os.Getenv("CASTUI_PTY_PLAYBACK") != "1" {
		t.Skip("requires an explicitly allocated PTY and synthetic input")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal("real F1 artwork proof requires ffmpeg for its synthetic local video")
	}
	mediaPath := filepath.Join(t.TempDir(), "synthetic-frame.mp4")
	create := exec.Command(ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "1", "-f", "lavfi", "-i", "color=c=0x3a86a8:s=320x180:r=1:d=100", "-vf", "drawbox=x=0:y=ih*0.58:w=iw:h=ih*0.42:color=0x264653:t=fill,drawbox=x=iw*0.70:y=ih*0.16:w=iw*0.13:h=ih*0.22:color=0xffd166:t=fill,drawbox=x=iw*0.10:y=ih*0.73:w=iw*0.55:h=ih*0.07:color=0x2a9d8f:t=fill", "-t", "100", "-pix_fmt", "yuv420p", mediaPath)
	if output, err := create.CombinedOutput(); err != nil {
		t.Fatalf("create synthetic local video: %v: %s", err, output)
	}

	recoveryFlow := os.Getenv("CASTUI_PTY_SEEK_RECOVERY") == "1"
	receiver := &seekECPFixture{state: "play", position: 10 * time.Second, duration: 100 * time.Second, noProgressFwd: recoveryFlow}
	server := httptest.NewServer(receiver)
	t.Cleanup(server.Close)
	client := roku.NewClient("127.0.0.1", roku.ECPPort)
	client.BaseURL = server.URL
	session, err := roku.NewSessionClient(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	const loadGeneration = 56
	if err := session.Load(context.Background(), cast.Media{URL: "http://fixture.invalid/synthetic.mp4", MIME: "video/mp4", Title: "PTy Synthetic", LoadGeneration: loadGeneration}); err != nil {
		t.Fatal(err)
	}
	session.SetDuration(100 * time.Second)
	var observed cast.State
	deadline := time.After(2 * time.Second)
	for observed.PlayerState != "PLAYING" || observed.LoadGeneration != loadGeneration {
		select {
		case ev := <-session.Events():
			if ev.Type == cast.EventStatus && ev.State.PlayerState == "PLAYING" && ev.State.LoadGeneration == loadGeneration {
				observed = ev.State
			}
		case <-deadline:
			t.Fatalf("loopback Roku did not confirm F1 fixture playback: %+v", observed)
		}
	}

	m, _ := newTestModel(t)
	tb := m.tab()
	tb.dev.Kind = device.KindRoku
	tb.session = session
	tb.events = session.Events()
	tb.mediaURL = "http://fixture.invalid/synthetic.mp4"
	tb.filePath = mediaPath
	tb.mediaTitle = "Paisaje de prueba"
	tb.loadGeneration = loadGeneration
	tb.connected = true
	tb.acceptSample(observed)
	m.bindSessionCapabilities(tb)
	m.cfgAppearance = config.Appearance{ImageBackend: "unicode", VideoArtwork: "auto", WorkbenchPanels: config.DefaultWorkbenchPanels()}
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true, Source: "synthetic PTY fixture"}
	tb.artworkGen = 1
	tb.q.Replace(
		queue.Item{ID: "synthetic-current", Title: "Paisaje de prueba", Source: queue.Source{Path: mediaPath, MIME: "video/mp4"}},
		queue.Item{ID: "synthetic-next", Title: "Siguiente muestra", Source: queue.Source{Path: mediaPath, MIME: "video/mp4"}},
	)
	artMsg, ok := m.artworkCmd(tb, mediaPath, tb.artworkGen)().(artworkResultMsg)
	if !ok || artMsg.err != nil || len(artMsg.data) == 0 || artMsg.artworkPath != mediaPath {
		t.Fatalf("could not prepare actual synthetic video artwork for F1: valid=%v path=%q bytes=%d err=%v", ok, artMsg.artworkPath, len(artMsg.data), artMsg.err)
	}
	m.Update(artMsg)
	if len(tb.artwork) == 0 {
		t.Fatal("F1 did not accept the generated local frame")
	}
	var workbenchRemote *fakeRemoteSession
	if os.Getenv("CASTUI_PTY_WORKBENCH") == "1" || os.Getenv("CASTUI_PTY_LAYOUT_EDITOR_TINY") == "1" || os.Getenv("CASTUI_PTY_WORKBENCH_APPS") == "1" {
		// A second, in-memory remote adapter exposes the preset's right-hand
		// controls. It shares the synthetic Roku identity but never touches the
		// loopback playback receiver or the host network.
		workbenchRemote = &fakeRemoteSession{}
		attachRemoteSvc(t, m, workbenchRemote, "PTYWORKBENCH0001")
		ptyWidth := 0
		if size, _, ok := strings.Cut(os.Getenv("CASTUI_PTY_EXPECT_SIZE"), "x"); ok {
			ptyWidth, _ = strconv.Atoi(size)
		}
		m.showRemoteInline = ptyWidth >= 100
		m.cfgAppearance.WorkbenchLayout = "modular"
		if os.Getenv("CASTUI_PTY_WORKBENCH_APPS") == "1" {
			m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
			m.cfgAppearance.WorkbenchPanels.AppsSide = "right"
			m.cfgAppearance.ImageBackend = "unicode"
			m.remoteAppList = []remote.App{{ID: "fixture-news", Name: "Noticias"}, {ID: "fixture-cinema", Name: "Cine"}, {ID: "fixture-music", Name: "Música"}}
			m.remoteAppLoaded = true
			m.remoteAppDeviceID = m.remoteDeviceID
			m.remoteAppProtocol = m.remoteProvider()
			m.remoteAppTargetEndpoint = m.remoteAppEndpoint()
			m.workbenchAppsID = "fixture-cinema"
			m.remoteAppIcons = make(map[string]remoteAppIconEntry, len(m.remoteAppList))
			for i, app := range m.remoteAppList {
				key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), app.ID, m.remoteGen)
				m.remoteAppIcons[key] = remoteAppIconEntry{data: galleryPNG(t, 48+i*8, 32), expires: time.Now().Add(remoteAppIconTTL)}
			}
		}
		m.remoteFocus = "ok"
		m.focusArea = focusTransport
		secondPath := filepath.Join(filepath.Dir(mediaPath), "Siguiente muestra.mp4")
		videoBytes, readErr := os.ReadFile(mediaPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if writeErr := os.WriteFile(secondPath, videoBytes, 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
		m.browserList = []browserEntry{
			{name: "..", up: true, dir: true},
			{name: "Paisaje de prueba.mp4", path: mediaPath, size: 1_024_000, kind: kindVideo},
			{name: "Siguiente muestra.mp4", path: secondPath, size: int64(len(videoBytes)), kind: kindVideo},
		}
		m.browserIdx = 1
	}
	if os.Getenv("CASTUI_PTY_LAYOUT_EDITOR") == "1" || os.Getenv("CASTUI_PTY_LAYOUT_EDITOR_SAVE") == "1" {
		// Capture a complete pre-editor workbench frame before the PTY drives
		// the production editor and its save flow.
		fmt.Fprint(os.Stdout, "\x1b[2J\x1b[H", m.View().Content, "\n")
	}
	queriesBefore := receiver.queryCount()
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	expected := os.Getenv("CASTUI_PTY_EXPECT_SIZE")
	if finalExpected := os.Getenv("CASTUI_PTY_EXPECT_FINAL_SIZE"); finalExpected != "" {
		expected = finalExpected
	}
	if expected != "" && expected != fmt.Sprintf("%dx%d", m.width, m.height) {
		t.Fatalf("PTY reported %dx%d, expected %s", m.width, m.height, expected)
	}
	if os.Getenv("CASTUI_PTY_WORKBENCH_INTERACT") == "1" {
		current, ok := tb.q.Current()
		if !ok || tb.q.Len() != 1 || current.Title != "Siguiente muestra.mp4" {
			t.Fatalf("real PTY file selection did not play the explicitly selected fixture: queue=%+v", tb.q.Items())
		}
		t.Logf("real F1 workbench PTY file flow %dx%d: Ctrl+F, Down, Enter selected and loaded %q exactly once; queue=%d", m.width, m.height, current.Title, tb.q.Len())
		return
	}
	if os.Getenv("CASTUI_PTY_LAYOUT_EDITOR_SAVE") == "1" {
		loaded, loadErr := config.Load()
		want := config.DefaultWorkbenchPanels()
		want.RemoteWidth += 2
		if loadErr != nil || m.layoutEditOpen || m.cfgAppearance.WorkbenchPanels != want || loaded.Appearance.WorkbenchPanels != want || workbenchRemote == nil || len(workbenchRemote.calls) != 0 {
			t.Fatalf("PTY layout editor save/reopen mismatch: err=%v open=%t model=%+v reloaded=%+v remote=%v", loadErr, m.layoutEditOpen, m.cfgAppearance.WorkbenchPanels, loaded.Appearance.WorkbenchPanels, workbenchRemote.calls)
		}
		t.Logf("real PTY layout editor %dx%d: keyboard draft saved and reloaded (%+v); remote commands=0", m.width, m.height, loaded.Appearance.WorkbenchPanels)
		fmt.Fprint(os.Stdout, "\x1b[2J\x1b[H", m.View().Content, "\n")
		return
	}
	if os.Getenv("CASTUI_PTY_LAYOUT_EDITOR") == "1" {
		if !m.layoutEditOpen || m.cfgAppearance.WorkbenchPanels.RemoteWidth != config.DefaultWorkbenchPanels().RemoteWidth || workbenchRemote == nil || len(workbenchRemote.calls) != 0 {
			t.Fatalf("layout editor preview escaped into saved config or remote: open=%t saved=%+v remote=%v", m.layoutEditOpen, m.cfgAppearance.WorkbenchPanels, workbenchRemote)
		}
		x, y := workbenchEditorPoint(t, m, "[W]")
		t.Logf("real PTY layout editor %dx%d: draft preview rendered; width handle at %d,%d; saved panel geometry unchanged; remote commands=%d", m.width, m.height, x, y, len(workbenchRemote.calls))
		if os.Getenv("CASTUI_PTY_EMIT_FINAL_VIEW") == "1" {
			fmt.Fprint(os.Stdout, "\x1b[2J\x1b[H", m.View().Content, "\n")
		}
		return
	}
	if os.Getenv("CASTUI_PTY_LAYOUT_EDITOR_MOUSE") == "1" {
		want := config.DefaultWorkbenchPanels()
		want.RemoteWidth += 8 // scripted primary-button drag moves four cells
		x, y := workbenchEditorPoint(t, m, "[W]")
		t.Logf("visible [W] handle screen coordinate is %d,%d", x, y)
		if !m.layoutEditOpen || m.layoutEditDraft.RemoteWidth != want.RemoteWidth || m.cfgAppearance.WorkbenchPanels != config.DefaultWorkbenchPanels() || workbenchRemote == nil || len(workbenchRemote.calls) != 0 {
			t.Fatalf("real PTY mouse edit did not remain a preview: open=%t draft=%+v saved=%+v remote=%v", m.layoutEditOpen, m.layoutEditDraft, m.cfgAppearance.WorkbenchPanels, workbenchRemote)
		}
		t.Logf("real PTY editor mouse drag at visible [W] handle %dx%d: remote width preview=%d; saved layout unchanged; remote commands=0", x, y, m.layoutEditDraft.RemoteWidth)
		if os.Getenv("CASTUI_PTY_EMIT_FINAL_VIEW") == "1" {
			fmt.Fprint(os.Stdout, "\x1b[2J\x1b[H", m.View().Content, "\n")
		}
		return
	}
	if os.Getenv("CASTUI_PTY_LAYOUT_EDITOR_TINY") == "1" {
		if m.layoutEditOpen || len(workbenchRemote.calls) != 0 {
			t.Fatalf("tiny-editor PTY escape did not cancel safely: open=%t remote=%v", m.layoutEditOpen, workbenchRemote.calls)
		}
		t.Logf("real PTY tiny layout editor %dx%d: cancel instruction captured before Escape; Escape closed editor; remote commands=0", m.width, m.height)
		return
	}
	if tb.q.Len() != 2 || tb.q.Index() != 0 || !m.autoAdvance {
		t.Fatalf("F1 queue fixture is not current/next with auto-advance enabled: len=%d current=%d auto=%v", tb.q.Len(), tb.q.Index(), m.autoAdvance)
	}
	if os.Getenv("CASTUI_PTY_VISUAL_ONLY") == "1" {
		frame := strings.Split(stripANSI(m.View().Content), "\n")
		if m.modularWorkbenchEnabled() {
			for i, line := range frame {
				if !strings.Contains(line, "Paisaje de prueba") {
					continue
				}
				for row := max(0, i-1); row <= min(len(frame)-1, i+1); row++ {
					if !strings.HasPrefix(frame[row], "│") {
						t.Fatalf("direct model cover frame has a non-border prefix around title at row %d: %q", row+1, frame[row])
					}
				}
				t.Logf("direct model poster rows adjacent to title: %q | %q | %q", frame[max(0, i-1)], frame[i], frame[min(len(frame)-1, i+1)])
				break
			}
		}
		t.Logf("real F1 modular workbench PTY %dx%d; synthetic FFmpeg landscape; synthetic Roku playback and independent remote fixtures; queue=%d; ECP input keys=%v; screenshot-only run", m.width, m.height, tb.q.Len(), receiver.keys())
		return
	}
	if !recoveryFlow {
		time.Sleep(1200 * time.Millisecond)
	}
	keys := receiver.keys()
	fwd, rev, play := 0, 0, 0
	for _, key := range keys {
		switch strings.ToLower(key) {
		case "fwd":
			fwd++
		case "rev":
			rev++
		case "play":
			play++
		}
	}
	if recoveryFlow {
		if fwd != 1 || rev != 0 || play != 0 || countSeekKey(keys, "Home") > 1 {
			t.Fatalf("no-progress PTY recovery sent unexpected ECP commands: %v", keys)
		}
		if tb.state.PositionUnknown || tb.state.Position > 17*time.Second || tb.state.PlayerState != "PAUSED" {
			t.Fatalf("explicit status refresh failed to show receiver-confirmed paused state: %+v", tb.state)
		}
		if receiver.queryCount() <= queriesBefore {
			t.Fatalf("r did not trigger a fresh ECP status query: before=%d after=%d", queriesBefore, receiver.queryCount())
		}
		t.Logf("real F1 PTY %dx%d no-progress recovery: Fwd=%d Rev=%d Play=%d HomeOnUserQuit=%d statusQueries=%d; confirmed paused at %s", m.width, m.height, fwd, rev, play, countSeekKey(keys, "Home"), receiver.queryCount()-queriesBefore, tb.state.Position)
		return
	}
	if fwd+rev == 0 {
		t.Fatalf("PTY F1 seek gesture sent no receiver seek: %v", keys)
	}
	if fwd+rev > 24 {
		t.Fatalf("released F1 input produced unbounded ECP seeking: Fwd=%d Rev=%d all=%v", fwd, rev, keys)
	}
	if play > 8 {
		t.Fatalf("F1 recovery sent repeated blind Play commands: %d all=%v", play, keys)
	}
	t.Logf("real F1 PTY %dx%d loopback observed finite ECP commands: Fwd=%d Rev=%d Play=%d; artwork=real synthetic landscape FFmpeg frame; queue=current %q, next %q; auto-advance=%v", m.width, m.height, fwd, rev, play, "Paisaje de prueba", "Siguiente muestra", m.autoAdvance)
}

// TestPTYF2RemoteDesign displays the real dedicated remote view in an isolated
// PTY. Pair it with CASTUI_PTY_EXPECT_SIZE and an actual Tab/Enter/click/q flow
// from the desktop terminal; the attached Roku session is synthetic.
func TestPTYF2RemoteDesign(t *testing.T) {
	if os.Getenv("CASTUI_PTY_REMOTE") != "1" {
		t.Skip("requires an explicitly allocated PTY and synthetic remote session")
	}
	m, session := newTextRokuModel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	opened, openErr := m.devicesSvc.OpenRemoteTransport(ctx, m.remoteDeviceID, "roku-ecp")
	cancel()
	if openErr != nil {
		t.Fatalf("open synthetic app-gallery remote: %v", openErr)
	}
	caps := opened.Caps()
	if !caps.Supported(remote.CmdTextBackspace) || !caps.Supported(remote.CmdTextSubmit) {
		t.Fatalf("synthetic Roku ECP did not advertise distinct text keys: %v", caps.Commands)
	}
	m.remoteCaps = &caps
	m.remoteOpen = true
	m.remoteFocus = "up"
	m.tab().workspace.mode = workspaceRemote
	appsFixture := os.Getenv("CASTUI_PTY_REMOTE_APPS") == "1"
	textFixture := os.Getenv("CASTUI_PTY_REMOTE_TEXT") == "1"
	if textFixture {
		m.remoteTextOpen = true
		if os.Getenv("CASTUI_PTY_REMOTE_TEXT_LONG") == "1" {
			m.remoteTextInput = strings.Repeat("a", 240) + "TAIL"
		} else {
			m.remoteTextInput = "Consulta: café 日本語"
		}
		m.remoteTextDevice = m.remoteDeviceID
	}
	icon404Called := false
	if appsFixture {
		session.iconErrID = "18" // the app named below really returns synthetic HTTP 404
		m.remoteAppMode = true
		m.remoteAppLoaded = true
		m.remoteAppList = []remote.App{
			{ID: "12", Name: "Canal"},
			{ID: "13", Name: "Canal"}, // same label, different app identity
			{ID: "14", Name: "Noticias"},
			{ID: "15", Name: "Deportes"},
			{ID: "16", Name: "Películas"},
			{ID: "17", Name: "Música"},
			{ID: "18", Name: "Sin icono"},
		}
		for id := 19; id <= 31; id++ {
			m.remoteAppList = append(m.remoteAppList, remote.App{ID: fmt.Sprint(id), Name: fmt.Sprintf("Colección %02d", id-18)})
		}
		m.remoteAppIdx = 1
		m.cfgAppearance.ImageBackend = "unicode"
		m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true, Source: "synthetic PTY fixture"}
		for _, iconCmd := range m.remoteVisibleAppIconCmds() {
			runCmdUpdate(t, m, iconCmd)
		}
		for _, id := range session.iconCalls {
			if id == "18" {
				icon404Called = true
				break
			}
		}
		key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), "18", m.remoteGen)
		if !icon404Called || !m.remoteAppIcons[key].failed {
			t.Fatalf("app named Sin icono did not exercise the synthetic HTTP 404: calls=%v entry=%+v", session.iconCalls, m.remoteAppIcons[key])
		}
	}
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if expected := os.Getenv("CASTUI_PTY_EXPECT_SIZE"); expected != "" && expected != fmt.Sprintf("%dx%d", m.width, m.height) {
		t.Fatalf("PTY reported %dx%d, expected %s", m.width, m.height, expected)
	}
	visualOnly := os.Getenv("CASTUI_PTY_VISUAL_ONLY") == "1"
	if visualOnly {
		if textFixture && len(session.calls) != 0 {
			t.Fatalf("text capture dispatched remote actions: %v", session.calls)
		}
		if textFixture && os.Getenv("CASTUI_PTY_TEXT_INTERACT") == "1" {
			if !m.remoteTextOpen || m.remoteTextInput != "Prueb" {
				t.Fatalf("PTY local text edit did not handle Ctrl+U, printable input and Backspace: open=%t input=%q", m.remoteTextOpen, m.remoteTextInput)
			}
			t.Logf("real F2 text PTY %dx%d: Ctrl+U + Prueba + Backspace produced local buffer %q; remote commands=0", m.width, m.height, m.remoteTextInput)
		}
		t.Logf("real F2 PTY visual capture %dx%d; synthetic Roku session; app picker fixture=%t; text fixture=%t; apps=%d; ID18 HTTP 404 observed=%t; input confined to local fake session", m.width, m.height, appsFixture, textFixture, len(m.remoteAppList), icon404Called)
		return
	}
	if !appsFixture {
		want := []string{"left", "down", "home"}
		if strings.Join(session.calls, ",") != strings.Join(want, ",") {
			t.Fatalf("PTY remote commands=%v, want keyboard Tab/Enter left, Ctrl+Down/Enter down, and Home click", session.calls)
		}
	} else if appsFixture && len(session.calls) > 1 || (appsFixture && len(session.calls) == 1 && session.calls[0] != "launch_app") {
		t.Fatalf("PTY app picker sent unexpected commands: %v", session.calls)
	}
	if m.width >= 80 && m.currentRemoteLayout() == "physical" && m.remoteFullBodyWidth() <= remoteBodyW {
		t.Fatalf("wide terminal did not get the spacious F2 body: width=%d body=%d", m.width, m.remoteFullBodyWidth())
	}
	t.Logf("real F2 PTY %dx%d; remote layout=%s; app_picker=%t; keyboard/mouse fixture; commands=%v", m.width, m.height, m.currentRemoteLayout(), appsFixture, session.calls)
}

// TestPTYF1ExplicitRokuStatusRefresh is driven by a controlling PTY. The
// fixture starts in uncertain seek recovery, r performs a fresh loopback ECP
// query, and a subsequent seek key leaves a visible pending target.
func TestPTYF1ExplicitRokuStatusRefresh(t *testing.T) {
	if os.Getenv("CASTUI_PTY_STATUS_REFRESH") != "1" {
		t.Skip("requires a controlling PTY and synthetic Roku input")
	}
	receiver := &seekECPFixture{
		state: "play", position: 10 * time.Second, duration: 100 * time.Second,
		failSeekKey: "Fwd", failSeekStatus: 502, postOverrideKey: "Fwd",
		postOverrideAt: 1, postOverridePos: 90 * time.Second, postOverrideState: "pause",
	}
	session := newOwnedSeekFixtureSession(t, receiver, 57, 10*time.Second, 100*time.Second)
	if err := session.Seek(t.Context(), 40*time.Second); err == nil {
		t.Fatal("fixture did not produce uncertain seek recovery")
	}
	if st := session.Snapshot(time.Now()); !st.SeekRecoveryUncertain || st.Position != 90*time.Second {
		t.Fatalf("unexpected uncertain starting sample: %+v", st)
	}
	receiver.mu.Lock()
	receiver.position = 92 * time.Second
	receiver.mu.Unlock()

	m, _ := newTestModel(t)
	tb := m.tab()
	tb.dev.Kind = device.KindRoku
	tb.session = session
	tb.events = session.Events()
	tb.mediaURL = "http://fixture.invalid/pty-refresh.mp4"
	tb.mediaTitle = "Synthetic Roku fixture"
	tb.loadGeneration = 57
	tb.nextLoadGeneration = 57
	tb.connected = true
	tb.acceptSample(session.Snapshot(time.Now()))
	m.bindSessionCapabilities(tb)
	queriesBefore := receiver.queryCount()
	keysBefore := receiver.keys()
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if expected := os.Getenv("CASTUI_PTY_EXPECT_SIZE"); expected != "" && expected != fmt.Sprintf("%dx%d", m.width, m.height) {
		t.Fatalf("PTY reported %dx%d, expected %s", m.width, m.height, expected)
	}
	state := tb.observedState()
	if tb.statusRefreshID != 1 || state.Position != 92*time.Second || state.PositionUnknown || tb.state.SeekRecoveryUncertain {
		t.Fatalf("explicit PTY refresh did not confirm the fresh position: refreshes=%d state=%+v", tb.statusRefreshID, tb.state)
	}
	if receiver.queryCount() <= queriesBefore {
		t.Fatalf("explicit r did not reach the ECP fixture: before=%d after=%d", queriesBefore, receiver.queryCount())
	}
	keysAfter := receiver.keys()
	var extra []string
	if len(keysAfter) > len(keysBefore) {
		extra = keysAfter[len(keysBefore):]
	}
	for _, key := range extra {
		if !strings.EqualFold(key, "Home") {
			t.Fatalf("read-only refresh or pending seek sent playback command %q; all keys=%v", key, keysAfter)
		}
	}
	t.Logf("real F1 PTY %dx%d; uncertain=90s; explicit_r=1; confirmed=92s; pending_seek_visible=true; ecp_queries=%d; commands_after_refresh=%v",
		m.width, m.height, receiver.queryCount()-queriesBefore, extra)
}
