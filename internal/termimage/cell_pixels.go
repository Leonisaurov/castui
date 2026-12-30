package termimage

const maxCellPixelDimension = 256

// CellPixels describes one terminal cell in physical pixel dimensions.
type CellPixels struct {
	Width  int
	Height int
}

// DefaultCellPixels is used when the terminal does not report pixel geometry.
func DefaultCellPixels() CellPixels { return CellPixels{Width: 8, Height: 16} }

// CellPixelsFromTerminalSize derives cell geometry from terminal dimensions.
// Invalid or implausible reports fall back rather than producing huge frames.
func CellPixelsFromTerminalSize(columns, rows, pixelWidth, pixelHeight int) CellPixels {
	if columns < 1 || rows < 1 || pixelWidth < 1 || pixelHeight < 1 {
		return DefaultCellPixels()
	}
	return normalizeCellPixels(pixelWidth/columns, pixelHeight/rows)
}

func normalizeCellPixels(width, height int) CellPixels {
	if width < 1 || width > maxCellPixelDimension || height < 1 || height > maxCellPixelDimension {
		return DefaultCellPixels()
	}
	return CellPixels{Width: width, Height: height}
}
