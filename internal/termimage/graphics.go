package termimage

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"sync"
)

const (
	MaxCellWidth  = 64
	MaxCellHeight = 32
	defaultCache  = 8 << 20
	kittyChunk    = 4096
)

type renderer struct {
	backend    Backend
	trueColor  bool
	cellPixels CellPixels
}

// NewRenderer returns a pure encoder. It does not write to stdout or query a
// terminal; its output is intended to be included by the TUI renderer.
func NewRenderer(backend Backend, trueColor bool) Renderer {
	return NewRendererWithCellPixels(backend, trueColor, DefaultCellPixels().Width, DefaultCellPixels().Height)
}

// NewRendererWithCellPixels returns a pure encoder sized for the terminal's
// measured cell geometry. Invalid dimensions use the conservative fallback.
func NewRendererWithCellPixels(backend Backend, trueColor bool, cellWidth, cellHeight int) Renderer {
	return renderer{backend: backend, trueColor: trueColor, cellPixels: normalizeCellPixels(cellWidth, cellHeight)}
}

func (r renderer) Backend() Backend { return r.backend }

func (r renderer) Render(art []byte, widthCells, heightCells int) string {
	if r.backend == BackendNone || widthCells < 1 || heightCells < 1 ||
		widthCells > MaxCellWidth || heightCells > MaxCellHeight || len(art) == 0 || len(art) > MaxArtworkBytes {
		return ""
	}
	src, err := decodeArtwork(art)
	if err != nil {
		return ""
	}
	pixelWidth := min(widthCells*r.cellPixels.Width, 1024)
	pixelHeight := min(heightCells*r.cellPixels.Height, 1024)
	canvas := Fit(src, pixelWidth, pixelHeight)
	if canvas == nil {
		return ""
	}
	switch r.backend {
	case BackendKitty:
		return kittyImage(canvas, widthCells, heightCells, art)
	case BackendSixel:
		return sixelImage(canvas, widthCells, heightCells)
	case BackendUnicode:
		return unicodeImage(canvas, widthCells, heightCells, r.trueColor)
	default:
		return ""
	}
}

// Cache stores a bounded LRU of final terminal frames, avoiding repeated
// image decoding, resizing and protocol encoding on TUI redraws.
type Cache struct {
	mu      sync.Mutex
	max     int
	used    int
	entries map[string]*list.Element
	lru     *list.List
	hits    int
}

type cacheEntry struct {
	key   string
	value string
	size  int
}

func NewCache(maxBytes int) *Cache {
	if maxBytes < 1 {
		maxBytes = defaultCache
	}
	return &Cache{max: maxBytes, entries: make(map[string]*list.Element), lru: list.New()}
}

func (c *Cache) Render(backend Backend, art []byte, widthCells, heightCells int, trueColor bool) string {
	cellPixels := DefaultCellPixels()
	return c.RenderWithCellPixels(backend, art, widthCells, heightCells, trueColor, cellPixels.Width, cellPixels.Height)
}

func (c *Cache) RenderWithCellPixels(backend Backend, art []byte, widthCells, heightCells int, trueColor bool, cellWidth, cellHeight int) string {
	if backend == BackendNone || widthCells < 1 || heightCells < 1 ||
		widthCells > MaxCellWidth || heightCells > MaxCellHeight || len(art) == 0 || len(art) > MaxArtworkBytes {
		return ""
	}
	cellPixels := normalizeCellPixels(cellWidth, cellHeight)
	if c == nil {
		return NewRendererWithCellPixels(backend, trueColor, cellPixels.Width, cellPixels.Height).Render(art, widthCells, heightCells)
	}
	key := cacheKey(backend, art, widthCells, heightCells, trueColor, cellPixels)
	c.mu.Lock()
	defer c.mu.Unlock()
	if el := c.entries[key]; el != nil {
		c.hits++
		c.lru.MoveToFront(el)
		return el.Value.(*cacheEntry).value
	}
	value := NewRendererWithCellPixels(backend, trueColor, cellPixels.Width, cellPixels.Height).Render(art, widthCells, heightCells)
	if value == "" || len(value) > c.max {
		return value
	}
	entry := &cacheEntry{key: key, value: value, size: len(value)}
	c.entries[key] = c.lru.PushFront(entry)
	c.used += entry.size
	for c.used > c.max {
		last := c.lru.Back()
		old := last.Value.(*cacheEntry)
		delete(c.entries, old.key)
		c.used -= old.size
		c.lru.Remove(last)
	}
	return value
}

func (c *Cache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*list.Element)
	c.lru.Init()
	c.used = 0
}

func cacheKey(backend Backend, data []byte, widthCells, heightCells int, trueColor bool, cellPixels CellPixels) string {
	hash := sha256.Sum256(data)
	return fmt.Sprintf("%s:%dx%d:%t:%dx%d:%x", backend, widthCells, heightCells, trueColor, cellPixels.Width, cellPixels.Height, hash)
}

// Display tracks the one artwork placement currently owned by this TUI.
// Kitty placements are explicitly deleted; SIXEL has no portable targeted
// delete operation, so the TUI repaints its reserved cell rectangle on hide.
type Display struct {
	backend Backend
	key     string
	data    []byte
	width   int
	height  int
	visible bool
}

func (d *Display) Render(cache *Cache, backend Backend, art []byte, widthCells, heightCells int, trueColor bool) string {
	cellPixels := DefaultCellPixels()
	return d.RenderWithCellPixels(cache, backend, art, widthCells, heightCells, trueColor, cellPixels.Width, cellPixels.Height)
}

func (d *Display) RenderWithCellPixels(cache *Cache, backend Backend, art []byte, widthCells, heightCells int, trueColor bool, cellWidth, cellHeight int) string {
	cellPixels := normalizeCellPixels(cellWidth, cellHeight)
	if d == nil {
		return cache.RenderWithCellPixels(backend, art, widthCells, heightCells, trueColor, cellPixels.Width, cellPixels.Height)
	}
	if backend == BackendNone || widthCells < 1 || heightCells < 1 ||
		widthCells > MaxCellWidth || heightCells > MaxCellHeight || len(art) == 0 || len(art) > MaxArtworkBytes {
		return d.Hide()
	}
	key := cacheKey(backend, art, widthCells, heightCells, trueColor, cellPixels)
	prefix := ""
	if d.visible && d.key != key {
		prefix = Clear(d.backend, d.data)
	}
	output := cache.RenderWithCellPixels(backend, art, widthCells, heightCells, trueColor, cellPixels.Width, cellPixels.Height)
	if output == "" {
		d.reset()
		return prefix
	}
	d.backend = backend
	d.key = key
	d.width = widthCells
	d.height = heightCells
	d.data = append(d.data[:0], art...)
	d.visible = true
	return prefix + output
}

func (d *Display) Hide() string {
	if d == nil || !d.visible {
		return ""
	}
	output := Clear(d.backend, d.data)
	d.reset()
	return output
}

func (d *Display) Visible() bool { return d != nil && d.visible }

func (d *Display) reset() {
	d.backend = BackendNone
	d.key = ""
	d.data = nil
	d.width = 0
	d.height = 0
	d.visible = false
}

// Clear returns a protocol cleanup sequence when the backend supports a
// targeted delete. Other backends are removed by repainting their cell area.
func Clear(backend Backend, art []byte) string {
	if backend != BackendKitty || len(art) == 0 {
		return ""
	}
	hash := sha256.Sum256(art)
	id := kittyImageID(hash)
	return fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
}

// Fit resizes an image into a fixed canvas with letterboxing, preserving its
// aspect ratio. The nearest-neighbour scaler is bounded and has no CGO needs.
func Fit(src image.Image, width, height int) *image.RGBA {
	if src == nil || width < 1 || height < 1 || width > 1024 || height > 1024 || width*height > MaxArtworkPixels {
		return nil
	}
	bounds := src.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	if invalidDimensions(sw, sh) {
		return nil
	}
	scale := min(float64(width)/float64(sw), float64(height)/float64(sh))
	dw := max(1, int(float64(sw)*scale+0.5))
	dh := max(1, int(float64(sh)*scale+0.5))
	left, top := (width-dw)/2, (height-dh)/2
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < dh; y++ {
		sy := bounds.Min.Y + min(sh-1, y*sh/dh)
		for x := 0; x < dw; x++ {
			sx := bounds.Min.X + min(sw-1, x*sw/dw)
			dst.Set(left+x, top+y, src.At(sx, sy))
		}
	}
	return dst
}

func kittyImage(img image.Image, widthCells, heightCells int, source []byte) string {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return ""
	}
	data := base64.StdEncoding.EncodeToString(pngBuf.Bytes())
	hash := sha256.Sum256(source)
	id := kittyImageID(hash)
	var out strings.Builder
	for offset, part := 0, 0; offset < len(data); offset, part = offset+kittyChunk, part+1 {
		end := min(len(data), offset+kittyChunk)
		chunk := data[offset:end]
		var header string
		if part == 0 {
			header = fmt.Sprintf("a=T,f=100,i=%d,c=%d,r=%d,q=2", id, widthCells, heightCells)
		} else {
			header = "q=2"
		}
		if end < len(data) {
			header += ",m=1"
		} else if part > 0 {
			header += ",m=0"
		}
		fmt.Fprintf(&out, "\x1b_G%s;%s\x1b\\", header, chunk)
	}
	out.WriteString(cellBlank(widthCells, heightCells))
	return out.String()
}

func kittyImageID(hash [32]byte) uint32 {
	id := uint32(hash[0])<<24 | uint32(hash[1])<<16 | uint32(hash[2])<<8 | uint32(hash[3])
	id ^= uint32(os.Getpid())
	if id == 0 {
		return 1
	}
	return id
}

func sixelImage(img *image.RGBA, widthCells, heightCells int) string {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	pixels := make([]uint8, w*h)
	used := [64]bool{}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := opaqueColor(img.RGBAAt(x, y))
			idx := sixelPaletteIndex(p)
			pixels[y*w+x] = idx
			used[idx] = true
		}
	}
	var out strings.Builder
	out.WriteString("\x1b[s\x1bPq\"1;1;")
	fmt.Fprintf(&out, "%d;%d", w, h)
	for idx, present := range used {
		if !present {
			continue
		}
		c := sixelPaletteColor(uint8(idx))
		fmt.Fprintf(&out, "#%d;2;%d;%d;%d", idx, int(c.R)*100/255, int(c.G)*100/255, int(c.B)*100/255)
	}
	for band := 0; band < h; band += 6 {
		colors := 0
		for idx, present := range used {
			if !present {
				continue
			}
			var line strings.Builder
			for x := 0; x < w; x++ {
				var mask uint8
				for dy := 0; dy < 6 && band+dy < h; dy++ {
					if pixels[(band+dy)*w+x] == uint8(idx) {
						mask |= 1 << dy
					}
				}
				line.WriteByte('?' + mask)
			}
			fmt.Fprintf(&out, "#%d", idx)
			writeSixelRuns(&out, line.String())
			colors++
			if colors < countPalette(used) {
				out.WriteByte('$')
			}
		}
		if band+6 < h {
			out.WriteByte('-')
		}
	}
	out.WriteString("\x1b\\\x1b[u")
	out.WriteString(cellBlank(widthCells, heightCells))
	return out.String()
}

func countPalette(present [64]bool) int {
	n := 0
	for _, value := range present {
		if value {
			n++
		}
	}
	return n
}

func writeSixelRuns(out *strings.Builder, line string) {
	for i := 0; i < len(line); {
		j := i + 1
		for j < len(line) && line[j] == line[i] {
			j++
		}
		if count := j - i; count > 3 {
			fmt.Fprintf(out, "!%d%c", count, line[i])
		} else {
			for n := 0; n < count; n++ {
				out.WriteByte(line[i])
			}
		}
		i = j
	}
}

func sixelPaletteIndex(c color.RGBA) uint8 {
	r := (uint16(c.R)*3 + 127) / 255
	g := (uint16(c.G)*3 + 127) / 255
	b := (uint16(c.B)*3 + 127) / 255
	return uint8(r*16 + g*4 + b)
}

func sixelPaletteColor(idx uint8) color.RGBA {
	return color.RGBA{R: uint8(idx/16) * 85, G: uint8((idx/4)%4) * 85, B: uint8(idx%4) * 85, A: 255}
}

func unicodeImage(img *image.RGBA, widthCells, heightCells int, trueColor bool) string {
	var out strings.Builder
	for row := 0; row < heightCells; row++ {
		for col := 0; col < widthCells; col++ {
			x0, x1 := col*8, (col+1)*8
			top := average(img, x0, row*16, x1, row*16+8)
			bottom := average(img, x0, row*16+8, x1, row*16+16)
			if trueColor {
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀", top.R, top.G, top.B, bottom.R, bottom.G, bottom.B)
			} else {
				fmt.Fprintf(&out, "\x1b[38;5;%d;48;5;%dm▀", ansi256(top), ansi256(bottom))
			}
		}
		out.WriteString("\x1b[0m")
		if row+1 < heightCells {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func average(img *image.RGBA, x0, y0, x1, y1 int) color.RGBA {
	var r, g, b, count uint32
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := opaqueColor(img.RGBAAt(x, y))
			r += uint32(c.R)
			g += uint32(c.G)
			b += uint32(c.B)
			count++
		}
	}
	if count == 0 {
		return color.RGBA{A: 255}
	}
	return color.RGBA{R: uint8(r / count), G: uint8(g / count), B: uint8(b / count), A: 255}
}

func opaqueColor(c color.RGBA) color.RGBA {
	if c.A == 255 {
		return c
	}
	background := uint32(16) * (255 - uint32(c.A)) / 255
	return color.RGBA{
		R: uint8(min(255, uint32(c.R)+background)),
		G: uint8(min(255, uint32(c.G)+background)),
		B: uint8(min(255, uint32(c.B)+background)),
		A: 255,
	}
}

func ansi256(c color.RGBA) int {
	r := (int(c.R)*5 + 127) / 255
	g := (int(c.G)*5 + 127) / 255
	b := (int(c.B)*5 + 127) / 255
	return 16 + 36*r + 6*g + b
}

func cellBlank(width, height int) string {
	row := strings.Repeat(" ", width)
	rows := make([]string, height)
	for i := range rows {
		rows[i] = row
	}
	return strings.Join(rows, "\n")
}
