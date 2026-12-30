package termimage

import (
	"encoding/binary"
	"fmt"
	"os"
)

const (
	maxEmbeddedMetadataBytes = 16 << 20
	maxEmbeddedMP4Atoms      = 100_000
	maxEmbeddedMP4Depth      = 8
)

func openMediaContainer(path string) (*os.File, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, nil
	}
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	return file, info.Size(), nil
}

func loadFLACPicture(path string) ([]byte, error) {
	file, size, err := openMediaContainer(path)
	if err != nil || file == nil {
		return nil, err
	}
	defer file.Close()
	if size < 4 {
		return nil, nil
	}
	var marker [4]byte
	if _, err := file.ReadAt(marker[:], 0); err != nil {
		return nil, nil
	}
	if string(marker[:]) != "fLaC" {
		return nil, nil
	}

	offset := int64(4)
	metadataBytes := int64(0)
	var fallback []byte
	for offset < size {
		if size-offset < 4 {
			return nil, fmt.Errorf("read embedded FLAC artwork: truncated metadata header")
		}
		var header [4]byte
		if _, err := file.ReadAt(header[:], offset); err != nil {
			return nil, fmt.Errorf("read embedded FLAC artwork: truncated metadata header")
		}
		blockSize := int64(header[1])<<16 | int64(header[2])<<8 | int64(header[3])
		metadataBytes += 4 + blockSize
		if metadataBytes > maxEmbeddedMetadataBytes {
			return nil, fmt.Errorf("embedded FLAC metadata exceeds size limit")
		}
		blockStart := offset + 4
		blockEnd := blockStart + blockSize
		if blockEnd > size {
			return nil, fmt.Errorf("read embedded FLAC artwork: truncated metadata block")
		}
		if header[0]&0x7f == 6 {
			payload := make([]byte, int(blockSize))
			if _, err := file.ReadAt(payload, blockStart); err != nil {
				return nil, fmt.Errorf("read embedded FLAC artwork: truncated picture block")
			}
			pictureType, artwork, ok, err := parseFLACPicture(payload)
			if err != nil {
				return nil, fmt.Errorf("read embedded FLAC artwork: %w", err)
			}
			if ok && len(artwork) <= MaxArtworkBytes {
				if _, err := decodeConfig(artwork); err == nil {
					if pictureType == 3 {
						return artwork, nil
					}
					if fallback == nil {
						fallback = artwork
					}
				}
			}
		}
		offset = blockEnd
		if header[0]&0x80 != 0 {
			return fallback, nil
		}
	}
	return nil, fmt.Errorf("read embedded FLAC artwork: missing final metadata block")
}

func parseFLACPicture(payload []byte) (uint32, []byte, bool, error) {
	position := 0
	readUint32 := func() (uint32, bool) {
		if len(payload)-position < 4 {
			return 0, false
		}
		value := binary.BigEndian.Uint32(payload[position : position+4])
		position += 4
		return value, true
	}
	skipText := func() bool {
		length, ok := readUint32()
		if !ok || uint64(length) > uint64(len(payload)-position) {
			return false
		}
		position += int(length)
		return true
	}
	pictureType, ok := readUint32()
	if !ok || !skipText() || !skipText() || len(payload)-position < 16 {
		return 0, nil, false, fmt.Errorf("invalid PICTURE block")
	}
	position += 16 // width, height, color depth and palette size
	dataLength, ok := readUint32()
	if !ok || uint64(dataLength) != uint64(len(payload)-position) {
		return 0, nil, false, fmt.Errorf("invalid PICTURE image length")
	}
	if dataLength == 0 || dataLength > MaxArtworkBytes {
		return 0, nil, false, nil
	}
	return pictureType, payload[position:], true, nil
}

type mp4Atom struct {
	kind      string
	dataStart int64
	end       int64
}

func readMP4AtomAt(file *os.File, offset, parentEnd int64) (mp4Atom, error) {
	if offset < 0 || parentEnd-offset < 8 {
		return mp4Atom{}, fmt.Errorf("truncated atom header")
	}
	var header [16]byte
	if _, err := file.ReadAt(header[:8], offset); err != nil {
		return mp4Atom{}, fmt.Errorf("truncated atom header")
	}
	declaredSize := binary.BigEndian.Uint32(header[:4])
	if declaredSize == 1 {
		if parentEnd-offset < 16 {
			return mp4Atom{}, fmt.Errorf("truncated extended atom header")
		}
		if _, err := file.ReadAt(header[8:16], offset+8); err != nil {
			return mp4Atom{}, fmt.Errorf("truncated extended atom header")
		}
		largeSize := binary.BigEndian.Uint64(header[8:16])
		if largeSize > uint64(parentEnd-offset) {
			return mp4Atom{}, fmt.Errorf("invalid extended atom size")
		}
		atomSize := int64(largeSize)
		if atomSize < 16 {
			return mp4Atom{}, fmt.Errorf("invalid atom size")
		}
		return mp4Atom{kind: string(header[4:8]), dataStart: offset + 16, end: offset + atomSize}, nil
	}
	atomSize := int64(declaredSize)
	if declaredSize == 0 {
		atomSize = parentEnd - offset
	}
	if atomSize < 8 || atomSize > parentEnd-offset {
		return mp4Atom{}, fmt.Errorf("invalid atom size")
	}
	return mp4Atom{kind: string(header[4:8]), dataStart: offset + 8, end: offset + atomSize}, nil
}

func loadMP4Cover(path string) ([]byte, error) {
	file, size, err := openMediaContainer(path)
	if err != nil || file == nil {
		return nil, err
	}
	defer file.Close()
	var marker [8]byte
	if size < int64(len(marker)) {
		return nil, nil
	}
	if _, err := file.ReadAt(marker[:], 0); err != nil {
		return nil, nil
	}
	if string(marker[4:8]) != "ftyp" {
		return nil, nil
	}
	var atomCount int
	for offset := int64(0); offset < size; {
		atom, err := readMP4AtomAt(file, offset, size)
		if err != nil {
			return nil, fmt.Errorf("read embedded MP4 artwork: %w", err)
		}
		atomCount++
		if atomCount > maxEmbeddedMP4Atoms {
			return nil, fmt.Errorf("embedded MP4 metadata exceeds atom limit")
		}
		if atom.kind == "moov" {
			artwork, err := findMP4Cover(file, atom.dataStart, atom.end, 1, &atomCount)
			if err != nil || len(artwork) > 0 {
				return artwork, err
			}
		}
		offset = atom.end
	}
	return nil, nil
}

func findMP4Cover(file *os.File, start, end int64, depth int, atomCount *int) ([]byte, error) {
	if depth > maxEmbeddedMP4Depth {
		return nil, fmt.Errorf("MP4 metadata nesting exceeds limit")
	}
	for offset := start; offset < end; {
		atom, err := readMP4AtomAt(file, offset, end)
		if err != nil {
			return nil, err
		}
		(*atomCount)++
		if *atomCount > maxEmbeddedMP4Atoms {
			return nil, fmt.Errorf("embedded MP4 metadata exceeds atom limit")
		}
		switch atom.kind {
		case "meta":
			if atom.end-atom.dataStart < 4 {
				return nil, fmt.Errorf("truncated MP4 meta header")
			}
			artwork, err := findMP4Cover(file, atom.dataStart+4, atom.end, depth+1, atomCount)
			if err != nil || len(artwork) > 0 {
				return artwork, err
			}
		case "moov", "udta", "ilst":
			artwork, err := findMP4Cover(file, atom.dataStart, atom.end, depth+1, atomCount)
			if err != nil || len(artwork) > 0 {
				return artwork, err
			}
		case "covr":
			artwork, err := readMP4CoverData(file, atom.dataStart, atom.end, atomCount)
			if err != nil || len(artwork) > 0 {
				return artwork, err
			}
		}
		offset = atom.end
	}
	return nil, nil
}

func readMP4CoverData(file *os.File, start, end int64, atomCount *int) ([]byte, error) {
	for offset := start; offset < end; {
		atom, err := readMP4AtomAt(file, offset, end)
		if err != nil {
			return nil, err
		}
		(*atomCount)++
		if *atomCount > maxEmbeddedMP4Atoms {
			return nil, fmt.Errorf("embedded MP4 metadata exceeds atom limit")
		}
		if atom.kind == "data" {
			if atom.end-atom.dataStart < 8 {
				return nil, fmt.Errorf("truncated MP4 cover data header")
			}
			artworkSize := atom.end - atom.dataStart - 8
			if artworkSize > MaxArtworkBytes {
				return nil, fmt.Errorf("embedded MP4 artwork exceeds size limit")
			}
			if artworkSize > 0 {
				artwork := make([]byte, int(artworkSize))
				n, err := file.ReadAt(artwork, atom.dataStart+8)
				if err != nil {
					return nil, fmt.Errorf("read embedded MP4 artwork: %w", err)
				}
				if n != len(artwork) {
					return nil, fmt.Errorf("read embedded MP4 artwork: truncated image data")
				}
				if _, err := decodeConfig(artwork); err == nil {
					return artwork, nil
				}
			}
		}
		offset = atom.end
	}
	return nil, nil
}
