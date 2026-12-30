//go:build !linux && !android

package termimage

// DetectCellPixels falls back on platforms without the Linux terminal-size
// ioctl used by the TUI.
func DetectCellPixels(uintptr) CellPixels { return DefaultCellPixels() }
