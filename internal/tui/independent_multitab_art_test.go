package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/queue"
)

func TestIndependentGlobalArtworkOffBackgroundTab(t *testing.T) {
	dir := t.TempDir()
	a := independentVideo(t, dir, "A", "red", "2")
	b := independentVideo(t, dir, "B", "blue", "2")
	m, _ := newTestModel(t)
	ta := m.tab()
	tb := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "FixtureB", Host: "192.0.2.40", Port: 8060}, newFakeRoku())
	for _, spec := range []struct {
		tab         *tab
		path, title string
	}{{ta, a, "A"}, {tb, b, "B"}} {
		spec.tab.nextLoadGeneration = 1
		_, cmd := m.Update(playResultMsg{tabID: spec.tab.id, loadGeneration: 1, item: queue.Item{Title: spec.title, Source: queue.Source{Path: spec.path}}, url: "http://fixture.invalid/" + spec.title + ".mp4"})
		ar := independentArtResult(t, cmd)
		if ar.err != nil || len(ar.data) == 0 || !ar.generatedVideo {
			t.Fatalf("precondition: generated image failed %v", ar.err)
		}
		m.Update(ar)
	}
	m.active = tabIndex(m, ta)
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 1
	cmd := m.fullSettingsAdjust(1)
	if cmd != nil {
		applyArtworkSettingCmd(t, m, cmd)
	}
	if m.currentVideoArtwork() != "off" {
		t.Fatal("setting not off")
	}
	update(t, m, key("tab"))
	if m.tab() != tb {
		t.Fatal("did not switch to B")
	}
	t.Logf("global_setting=%s active_A_generated=%t active_A_bytes=%d background_B_generated=%t background_B_bytes=%d", m.currentVideoArtwork(), ta.artworkGenerated, len(ta.artwork), tb.artworkGenerated, len(tb.artwork))
	if tb.artworkGenerated && len(tb.artwork) > 0 {
		t.Fatal("global off preference left generated artwork visible in the other playback tab")
	}
}

func TestArtworkGlobalAutoOffAutoInvalidatesPendingAndReloadsAllTabs(t *testing.T) {
	dir := t.TempDir()
	a := independentVideo(t, dir, "A", "red", "2")
	b := independentVideo(t, dir, "B", "blue", "2")
	m, _ := newTestModel(t)
	ta := m.tab()
	tb := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "FixtureB", Host: "192.0.2.40", Port: 8060}, newFakeRoku())
	for _, item := range []struct {
		tb   *tab
		path string
	}{{ta, a}, {tb, b}} {
		item.tb.filePath, item.tb.mediaURL = item.path, "http://fixture.invalid/owned.mp4"
	}
	// Leave both generated-art commands pending, then flip the shared setting.
	lateA := m.artworkCmd(ta, a, ta.artworkGen)
	lateB := m.artworkCmd(tb, b, tb.artworkGen)
	m.fullSettingsTab, m.fullSettingsIdx = fullTabAppearance, 1
	off := m.fullSettingsAdjust(1)
	if m.currentVideoArtwork() != "off" || off == nil || ta.artworkCancel == nil || tb.artworkCancel == nil {
		t.Fatal("global off did not schedule/cancel active-tab artwork work")
	}
	applyArtworkSettingCmd(t, m, off)
	if lateA() != nil || lateB() != nil {
		t.Fatal("preference change allowed an old generated command to return")
	}
	if len(ta.artwork) != 0 || len(tb.artwork) != 0 || ta.artworkGenerated || tb.artworkGenerated {
		t.Fatal("off retained generated frames in one of the playback tabs")
	}

	// Auto again should regenerate each tab without changing either session.
	states := []cast.State{ta.state, tb.state}
	m.fullSettingsTab, m.fullSettingsIdx = fullTabAppearance, 1
	auto := m.fullSettingsAdjust(1)
	if m.currentVideoArtwork() != "auto" || auto == nil {
		t.Fatal("global auto did not restart artwork for both loaded videos")
	}
	applyArtworkSettingCmd(t, m, auto)
	if !ta.artworkGenerated || !tb.artworkGenerated || len(ta.artwork) == 0 || len(tb.artwork) == 0 {
		t.Fatal("auto did not regenerate background and active tab artwork")
	}
	if ta.mediaURL == "" || tb.mediaURL == "" || ta.state != states[0] || tb.state != states[1] {
		t.Fatal("artwork preference changed playback URL or state")
	}
}

func TestArtworkPendingClosedTabCannotApplyLateResult(t *testing.T) {
	p := independentVideo(t, t.TempDir(), "close", "yellow", "2")
	m, _ := newTestModel(t)
	active := m.tab()
	background := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "FixtureClose", Host: "192.0.2.41", Port: 8060}, newFakeRoku())
	background.filePath, background.mediaURL = p, "http://fixture.invalid/close.mp4"
	late := m.artworkCmd(background, p, background.artworkGen)
	if m.closeTab(tabIndex(m, background)) != nil {
		t.Fatal("closing inactive fixture tab unexpectedly returned UI command")
	}
	if msg := late(); msg != nil {
		m.Update(msg)
	}
	if m.tab() != active || m.tabByID(background.id) != nil {
		t.Fatal("closed background tab remained selected or registered")
	}
}

func applyArtworkSettingCmd(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	switch result := cmd().(type) {
	case artworkResultMsg:
		m.Update(result)
	case tea.BatchMsg:
		for _, child := range result {
			if msg := child(); msg != nil {
				m.Update(msg)
			}
		}
	default:
		t.Fatalf("unexpected artwork setting message %T", result)
	}
}
