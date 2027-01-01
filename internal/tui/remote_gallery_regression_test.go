package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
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

func TestRemoteAppsVisibilityMatchesRenderedHitRowsAndDisabledImages(t *testing.T) {
	for _, size := range [][2]int{{40, 18}, {60, 21}, {60, 30}, {100, 24}, {100, 40}} {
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
