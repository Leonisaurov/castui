package tui

import (
	"container/list"
	"context"
	"fmt"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/termimage"
)

const browserPreviewCacheBytes = 24 << 20

type browserPreviewResultMsg struct {
	tabID int
	gen   uint64
	path  string
	key   string
	data  []byte
	err   error
}

type browserPreviewCacheItem struct {
	key  string
	data []byte
}

type browserPreviewCache struct {
	max   int
	used  int
	items map[string]*list.Element
	lru   list.List
}

func newBrowserPreviewCache(max int) *browserPreviewCache {
	return &browserPreviewCache{max: max, items: make(map[string]*list.Element)}
}

func (c *browserPreviewCache) get(key string) []byte {
	if c == nil {
		return nil
	}
	el := c.items[key]
	if el == nil {
		return nil
	}
	c.lru.MoveToFront(el)
	item := el.Value.(browserPreviewCacheItem)
	return append([]byte(nil), item.data...)
}

func (c *browserPreviewCache) put(key string, data []byte) {
	if c == nil || key == "" || len(data) == 0 || len(data) > c.max {
		return
	}
	if old := c.items[key]; old != nil {
		c.used -= len(old.Value.(browserPreviewCacheItem).data)
		c.lru.Remove(old)
		delete(c.items, key)
	}
	for c.used+len(data) > c.max {
		oldest := c.lru.Back()
		if oldest == nil {
			break
		}
		item := oldest.Value.(browserPreviewCacheItem)
		c.used -= len(item.data)
		delete(c.items, item.key)
		c.lru.Remove(oldest)
	}
	copyData := append([]byte(nil), data...)
	el := c.lru.PushFront(browserPreviewCacheItem{key: key, data: copyData})
	c.items[key] = el
	c.used += len(copyData)
}

func browserPreviewKey(entry browserEntry) string {
	return fmt.Sprintf("%s:%d:%d:%s", entry.kind, entry.size, entry.mtime.UnixNano(), filepath.Clean(entry.path))
}

func (m *Model) requestBrowserPreview() tea.Cmd {
	tb := m.tab()
	entry, ok := m.browserSelected()
	if !m.browserOpen || tb == nil || !ok || entry.dir || entry.path == "" ||
		(entry.kind != kindImage && entry.kind != kindVideo) {
		m.clearBrowserPreviewRequest()
		return nil
	}
	key := browserPreviewKey(entry)
	if m.browserPreviewTabID == tb.id && m.browserPreviewKey == key {
		return nil
	}
	m.clearBrowserPreviewRequest()
	m.browserPreviewGen++
	m.browserPreviewTabID = tb.id
	m.browserPreviewPath = entry.path
	m.browserPreviewKey = key
	m.browserPreviewData = m.browserPreviewCache.get(key)
	m.browserPreviewPending = len(m.browserPreviewData) == 0
	m.browserPreviewErr = false
	if !m.browserPreviewPending {
		return nil
	}

	gen, tabID, path, kind := m.browserPreviewGen, tb.id, entry.path, entry.kind
	ctx, cancel := context.WithCancel(m.ctx)
	m.browserPreviewCancel = cancel
	return func() tea.Msg {
		var data []byte
		var err error
		if kind == kindImage {
			data, err = termimage.LoadPhoto(path)
		} else {
			data, err = termimage.GenerateVideoThumbnail(ctx, path)
		}
		if ctx.Err() != nil {
			return nil
		}
		return browserPreviewResultMsg{tabID: tabID, gen: gen, path: path, key: key, data: data, err: err}
	}
}

func (m *Model) clearBrowserPreviewRequest() {
	if m.browserPreviewCancel != nil {
		m.browserPreviewCancel()
		m.browserPreviewCancel = nil
	}
	if m.browserPreviewPath != "" || m.browserPreviewPending {
		m.browserPreviewGen++
	}
	m.browserPreviewTabID = 0
	m.browserPreviewPath = ""
	m.browserPreviewKey = ""
	m.browserPreviewData = nil
	m.browserPreviewPending = false
	m.browserPreviewErr = false
}

func (m *Model) updateBrowserPreview(msg browserPreviewResultMsg) {
	if msg.tabID != m.browserPreviewTabID || msg.gen != m.browserPreviewGen ||
		msg.path != m.browserPreviewPath || msg.key != m.browserPreviewKey {
		return
	}
	if m.browserPreviewCancel != nil {
		m.browserPreviewCancel()
	}
	m.browserPreviewCancel = nil
	m.browserPreviewPending = false
	if msg.err != nil || len(msg.data) == 0 {
		m.browserPreviewErr = true
		m.browserPreviewData = nil
		m.debugf("BROWSER preview tab=%d path=%s failed: %v", msg.tabID, msg.path, msg.err)
		return
	}
	m.browserPreviewErr = false
	m.browserPreviewData = append(m.browserPreviewData[:0], msg.data...)
	m.browserPreviewCache.put(msg.key, msg.data)
}

func (m *Model) browserPreviewFrame(entry browserEntry, width, height int) (string, bool, bool) {
	if entry.path == "" || entry.dir || (entry.kind != kindImage && entry.kind != kindVideo) {
		return m.browserPreviewDisplay.Hide(), false, false
	}
	if width < 1 || height < 1 {
		return m.browserPreviewDisplay.Hide(), false, false
	}
	var data []byte
	pending, unavailable := false, false
	tb := m.tab()
	if tb != nil && m.browserPreviewTabID == tb.id && m.browserPreviewPath == entry.path {
		data = m.browserPreviewData
		pending = m.browserPreviewPending
		unavailable = m.browserPreviewErr
	}
	backend := termimage.Resolve(m.cfgAppearance.ImageBackend, m.graphicsCaps)
	frame := m.browserPreviewDisplay.RenderWithCellPixels(m.artworkCache, backend, data, width, height,
		m.graphicsCaps.TrueColor, m.cellPixels.Width, m.cellPixels.Height)
	return frame, pending, unavailable
}
