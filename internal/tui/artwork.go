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
	if tb.artworkCancel != nil {
		tb.artworkCancel()
	}
	tb.artworkCancel = cancel
	autoVideoFrame := config.NormalizeVideoArtwork(m.cfgAppearance.VideoArtwork) == "auto" && classifyPath(mediaPath) == kindVideo
	return func() tea.Msg {
		defer cancel()
		if err := ctx.Err(); err != nil {
			return nil
		}
		data, artworkPath, err := termimage.LoadForMedia(mediaPath)
		if err == nil && len(data) == 0 && autoVideoFrame {
			data, err = termimage.GenerateVideoThumbnail(ctx, mediaPath)
			if err == nil && len(data) > 0 {
				artworkPath = mediaPath
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		return artworkResultMsg{
			tabID:       tabID,
			gen:         gen,
			mediaPath:   mediaPath,
			artworkPath: artworkPath,
			data:        data,
			err:         err,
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
}

func (m *Model) artworkTile(tb *tab, kind mediaKind, widthCells, heightCells int) string {
	if m.quitting {
		return m.artworkDisplay.Hide() + m.coverTile(kind)
	}
	backend := termimage.Resolve(m.cfgAppearance.ImageBackend, m.graphicsCaps)
	var data []byte
	if tb != nil && tb.mediaURL != "" {
		data = tb.artwork
	}
	output := m.artworkDisplay.RenderWithCellPixels(m.artworkCache, backend, data, widthCells, heightCells,
		m.graphicsCaps.TrueColor, m.cellPixels.Width, m.cellPixels.Height)
	if m.artworkDisplay.Visible() {
		return output
	}
	return output + m.coverTile(kind)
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
