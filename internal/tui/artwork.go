package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/termimage"
)

func (m *Model) artworkCmd(tb *tab, mediaPath string, gen uint64) tea.Cmd {
	if tb == nil || mediaPath == "" {
		return nil
	}
	tabID := tb.id
	ctx := tb.subCtx
	if ctx == nil {
		ctx = m.ctx
	}
	ctx, cancel := context.WithCancel(ctx)
	if m.artworkSlots == nil {
		m.artworkSlots = make(chan struct{}, 1)
	}
	slots := m.artworkSlots
	if tb.artworkCancel != nil {
		tb.artworkCancel()
	}
	tb.artworkCancel = cancel
	autoVideoFrame := m.videoArtworkPreference(tb) == "auto" && classifyPath(mediaPath) == kindVideo
	return func() tea.Msg {
		defer cancel()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			return nil
		}
		if err := ctx.Err(); err != nil {
			return nil
		}
		data, artworkPath, err := termimage.LoadForMedia(mediaPath)
		generatedVideo := false
		if err == nil && len(data) == 0 && autoVideoFrame {
			data, err = termimage.GenerateVideoThumbnail(ctx, mediaPath)
			if err == nil && len(data) > 0 {
				artworkPath = mediaPath
				generatedVideo = true
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		return artworkResultMsg{
			tabID:          tabID,
			gen:            gen,
			mediaPath:      mediaPath,
			artworkPath:    artworkPath,
			generatedVideo: generatedVideo,
			data:           data,
			err:            err,
		}
	}
}

func (m *Model) clearArtwork(tb *tab) {
	if tb == nil {
		return
	}
	if tb.artworkCancel != nil {
		tb.artworkCancel()
		tb.artworkCancel = nil
	}
	tb.artworkGen++
	tb.artworkPath = ""
	tb.artwork = nil
	tb.artworkGenerated = false
}

// reloadActiveVideoArtwork applies global or stable-device auto/off
// preferences to currently loaded local videos. It invalidates in-flight
// results before restarting lookup; explicit covers remain authoritative.
func (m *Model) reloadActiveVideoArtwork() tea.Cmd {
	var cmds []tea.Cmd
	for _, tb := range m.tabs {
		if tb == nil || tb.filePath == "" || tb.mediaURL == "" || classifyPath(tb.filePath) != kindVideo {
			continue
		}
		if tb.artworkCancel == nil && len(tb.artwork) > 0 &&
			(m.videoArtworkPreference(tb) == "auto" || !tb.artworkGenerated) {
			continue
		}
		m.clearArtwork(tb)
		if cmd := m.artworkCmd(tb, tb.filePath, tb.artworkGen); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	if len(cmds) == 1 {
		return cmds[0]
	}
	return tea.Batch(cmds...)
}

func (m *Model) artworkTile(tb *tab, kind mediaKind, widthCells, heightCells int) string {
	if m.quitting {
		return m.artworkDisplay.Hide() + m.coverTile(kind, widthCells, heightCells)
	}
	backend := termimage.Resolve(m.imageBackendPreference(tb), m.graphicsCaps)
	var data []byte
	if tb != nil && tb.mediaURL != "" {
		data = tb.artwork
	}
	output := m.artworkDisplay.RenderWithCellPixels(m.artworkCache, backend, data, widthCells, heightCells,
		m.graphicsCaps.TrueColor, m.cellPixels.Width, m.cellPixels.Height)
	if m.artworkDisplay.Visible() {
		return output
	}
	return output + m.coverTile(kind, widthCells, heightCells)
}

func (m *Model) videoArtworkPreference(tb *tab) string {
	if tb != nil {
		physical := tb.dev.Physical()
		if !physical.Provisional() {
			if value := m.cfgDeviceAppearance[physical.ID].VideoArtwork; value != "" {
				return config.NormalizeVideoArtwork(value)
			}
		}
	}
	return m.currentVideoArtwork()
}

func (m *Model) imageBackendPreference(tb *tab) string {
	if tb != nil {
		physical := tb.dev.Physical()
		if !physical.Provisional() {
			if value := m.cfgDeviceAppearance[physical.ID].ImageBackend; value != "" {
				return config.NormalizeImageBackend(value)
			}
		}
	}
	return m.currentImageBackend()
}

// GraphicsCleanup is called after Bubble Tea has restored the terminal. It
// returns only protocol cleanup; the caller serializes it with other output.
func (m *Model) GraphicsCleanup() string {
	if m == nil {
		return ""
	}
	output := m.pendingGraphics + m.artworkDisplay.Hide() + m.browserPreviewDisplay.Hide()
	m.pendingGraphics = ""
	if m.artworkCache != nil {
		m.artworkCache.Clear()
	}
	return output
}
