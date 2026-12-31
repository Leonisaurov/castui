package termimage

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	MaxArtworkBytes        = 12 << 20
	MaxArtworkDimension    = 4096
	MaxArtworkPixels       = 16_000_000
	maxEmbeddedID3TagBytes = 16 << 20
)

var artworkExtensions = []string{".png", ".jpg", ".jpeg", ".gif"}

// FindArtwork resolves an image file or a conventional image sidecar next to
// local media. It never searches the network or recursively scans a library.
func FindArtwork(mediaPath string) string {
	if mediaPath == "" {
		return ""
	}
	if isArtworkFile(mediaPath) {
		return mediaPath
	}
	dir := filepath.Dir(mediaPath)
	base := filepath.Base(mediaPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	candidates := make([]string, 0, len(artworkExtensions)*5)
	// Prefer media-specific art before shared directory covers so a generic
	// folder image does not mask a title-specific sidecar.
	for _, name := range []string{stem + ".cover", stem, base, "cover", "folder"} {
		for _, ext := range artworkExtensions {
			candidates = append(candidates, filepath.Join(dir, name+ext))
		}
	}
	for _, candidate := range candidates {
		if isArtworkFile(candidate) {
			return candidate
		}
	}
	return ""
}

// LoadForMedia reads a local sidecar or a supported embedded cover. Sidecars
// take precedence; missing artwork is not an error.
func LoadForMedia(mediaPath string) ([]byte, string, error) {
	path := FindArtwork(mediaPath)
	if path == "" {
		var data []byte
		var err error
		switch strings.ToLower(filepath.Ext(mediaPath)) {
		case ".mp3":
			data, err = loadID3APIC(mediaPath)
		case ".flac":
			data, err = loadFLACPicture(mediaPath)
		case ".mp4", ".m4a", ".m4v":
			data, err = loadMP4Cover(mediaPath)
		}
		if err != nil {
			return nil, mediaPath, err
		}
		if len(data) > 0 {
			return data, mediaPath, nil
		}
		return nil, "", nil
	}
	data, err := LoadPhoto(path)
	return data, path, err
}

// LoadPhoto reads and validates a bounded local image without applying media
// sidecar or embedded-cover lookup. It is intended for explicit browser
// previews, not player artwork resolution.
func LoadPhoto(path string) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("empty image path")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > MaxArtworkBytes {
		return nil, fmt.Errorf("image file is not a bounded regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxArtworkBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxArtworkBytes {
		return nil, fmt.Errorf("image file exceeds size limit")
	}
	if _, err := decodeConfig(data); err != nil {
		return nil, err
	}
	return data, nil
}

func loadID3APIC(mediaPath string) ([]byte, error) {
	info, err := os.Stat(mediaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil
	}
	file, err := os.Open(mediaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer file.Close()

	var header [10]byte
	read, err := io.ReadFull(file, header[:])
	if err != nil {
		if read >= 3 && string(header[:3]) == "ID3" {
			return nil, fmt.Errorf("read embedded ID3 artwork: truncated tag header")
		}
		return nil, nil
	}
	if string(header[:3]) != "ID3" {
		return nil, nil
	}
	version := header[3]
	if version != 3 && version != 4 {
		return nil, nil
	}
	if header[5]&0x80 != 0 {
		return nil, nil
	}
	tagSize, err := id3SyncSafeSize(header[6:10])
	if err != nil {
		return nil, fmt.Errorf("read embedded ID3 artwork: %w", err)
	}
	if tagSize > maxEmbeddedID3TagBytes {
		return nil, fmt.Errorf("embedded ID3 tag exceeds size limit")
	}
	if tagSize == 0 {
		return nil, nil
	}
	body := make([]byte, tagSize)
	if _, err := io.ReadFull(file, body); err != nil {
		return nil, fmt.Errorf("read embedded ID3 artwork: truncated tag body")
	}
	return extractID3APIC(body, version, header[5])
}

func extractID3APIC(body []byte, version, tagFlags byte) ([]byte, error) {
	if tagFlags&0x80 != 0 {
		return nil, nil
	}
	offset := 0
	if tagFlags&0x40 != 0 {
		if len(body) < 4 {
			return nil, fmt.Errorf("read embedded ID3 artwork: truncated extended header")
		}
		if version == 3 {
			extendedSize := binary.BigEndian.Uint32(body[:4])
			if uint64(extendedSize) > uint64(len(body)-4) {
				return nil, fmt.Errorf("read embedded ID3 artwork: invalid extended header size")
			}
			offset = 4 + int(extendedSize)
		} else {
			extendedSize, err := id3SyncSafeSize(body[:4])
			if err != nil || extendedSize < 4 || extendedSize > len(body) {
				return nil, fmt.Errorf("read embedded ID3 artwork: invalid extended header size")
			}
			offset = extendedSize
		}
	}

	var fallback []byte
	for offset < len(body) {
		remaining := body[offset:]
		if len(remaining) < 10 {
			if allZero(remaining) {
				break
			}
			return nil, fmt.Errorf("read embedded ID3 artwork: truncated frame header")
		}
		frameID := remaining[:4]
		if allZero(frameID) {
			break
		}
		if !validID3FrameID(frameID) {
			return nil, fmt.Errorf("read embedded ID3 artwork: invalid frame identifier")
		}
		frameFlags := remaining[9]
		if version == 4 && frameFlags&0x02 != 0 {
			return fallback, nil
		}
		var frameSize int
		if version == 3 {
			size := binary.BigEndian.Uint32(remaining[4:8])
			if uint64(size) > uint64(len(remaining)-10) {
				return nil, fmt.Errorf("read embedded ID3 artwork: invalid frame size")
			}
			frameSize = int(size)
		} else {
			size, err := id3SyncSafeSize(remaining[4:8])
			if err != nil || size > len(remaining)-10 {
				return nil, fmt.Errorf("read embedded ID3 artwork: invalid frame size")
			}
			frameSize = size
		}
		payload := remaining[10 : 10+frameSize]
		offset += 10 + frameSize
		if string(frameID) != "APIC" {
			continue
		}
		if version == 3 && frameFlags&0xe0 != 0 || version == 4 && frameFlags&0x4c != 0 {
			continue
		}
		if version == 4 && frameFlags&0x01 != 0 {
			if len(payload) < 4 {
				continue
			}
			if _, err := id3SyncSafeSize(payload[:4]); err != nil {
				continue
			}
			payload = payload[4:]
		}
		pictureType, artwork, ok := parseID3APIC(payload)
		if !ok || len(artwork) > MaxArtworkBytes {
			continue
		}
		if _, err := decodeConfig(artwork); err != nil {
			continue
		}
		if pictureType == 3 {
			return artwork, nil
		}
		if fallback == nil {
			fallback = artwork
		}
	}
	return fallback, nil
}

func parseID3APIC(payload []byte) (byte, []byte, bool) {
	if len(payload) < 5 || payload[0] > 3 {
		return 0, nil, false
	}
	mimeEnd := bytes.IndexByte(payload[1:], 0)
	if mimeEnd < 0 {
		return 0, nil, false
	}
	mimeEnd++
	if mimeEnd+2 >= len(payload) {
		return 0, nil, false
	}
	pictureType := payload[mimeEnd+1]
	descriptionStart := mimeEnd + 2
	terminatorSize := 1
	if payload[0] == 1 || payload[0] == 2 {
		terminatorSize = 2
	}
	imageStart := -1
	for i := descriptionStart; i+terminatorSize <= len(payload); i += terminatorSize {
		if payload[i] != 0 || terminatorSize == 2 && payload[i+1] != 0 {
			continue
		}
		imageStart = i + terminatorSize
		break
	}
	if imageStart < 0 || imageStart >= len(payload) {
		return 0, nil, false
	}
	return pictureType, payload[imageStart:], true
}

func id3SyncSafeSize(data []byte) (int, error) {
	if len(data) < 4 {
		return 0, fmt.Errorf("truncated syncsafe size")
	}
	var size uint32
	for _, value := range data[:4] {
		if value&0x80 != 0 {
			return 0, fmt.Errorf("invalid syncsafe size")
		}
		size = size<<7 | uint32(value)
	}
	return int(size), nil
}

func validID3FrameID(id []byte) bool {
	if len(id) != 4 {
		return false
	}
	for _, value := range id {
		if value < 'A' || value > 'Z' {
			if value < '0' || value > '9' {
				return false
			}
		}
	}
	return true
}

func allZero(data []byte) bool {
	for _, value := range data {
		if value != 0 {
			return false
		}
	}
	return true
}

func isArtworkFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if !supportedExtension(ext) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func supportedExtension(ext string) bool {
	for _, supported := range artworkExtensions {
		if ext == supported {
			return true
		}
	}
	return false
}

func decodeConfig(data []byte) (image.Config, error) {
	if len(data) == 0 || len(data) > MaxArtworkBytes {
		return image.Config{}, fmt.Errorf("invalid artwork size")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Config{}, fmt.Errorf("decode artwork: %w", err)
	}
	if invalidDimensions(config.Width, config.Height) {
		return image.Config{}, fmt.Errorf("artwork dimensions exceed limits")
	}
	return config, nil
}

func decodeArtwork(data []byte) (image.Image, error) {
	if _, err := decodeConfig(data); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode artwork: %w", err)
	}
	return img, nil
}

func invalidDimensions(width, height int) bool {
	return width < 1 || height < 1 || width > MaxArtworkDimension || height > MaxArtworkDimension ||
		int64(width)*int64(height) > MaxArtworkPixels
}
