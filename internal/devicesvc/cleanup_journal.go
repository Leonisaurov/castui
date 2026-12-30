package devicesvc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

var (
	ErrCredentialCleanupJournal    = errors.New("devicesvc: durable credential cleanup journal unavailable")
	ErrCredentialCleanupPending    = errors.New("devicesvc: credential cleanup remains pending")
	ErrCredentialCleanupInProgress = errors.New("devicesvc: credential cleanup is already in progress")
)

// CredentialCleanupJournal persists only the device identities whose
// credentials still need deletion. Implementations must make MarkPending and
// Complete idempotent and must never persist credential material.
type CredentialCleanupJournal interface {
	MarkPending(deviceID string) error
	Pending() ([]string, error)
	Complete(deviceID string) error
}

// FileCredentialCleanupJournal stores one atomically written marker per
// device under a private directory. Filenames are hashes of the device IDs;
// the marker contains the ID itself so a collision or malformed file fails
// closed rather than widening a credential deletion.
type FileCredentialCleanupJournal struct {
	dir string
	mu  sync.Mutex
}

type cleanupJournalEntry struct {
	Version  int    `json:"version"`
	DeviceID string `json:"device_id"`
}

const cleanupJournalVersion = 1

// NewFileCredentialCleanupJournal stores pending device IDs in dir.
func NewFileCredentialCleanupJournal(dir string) *FileCredentialCleanupJournal {
	if strings.TrimSpace(dir) != "" {
		dir = filepath.Clean(dir)
	}
	return &FileCredentialCleanupJournal{dir: dir}
}

func validCleanupDeviceID(deviceID string) bool {
	return strings.TrimSpace(deviceID) != "" && len(deviceID) <= 4096 && utf8.ValidString(deviceID)
}

func cleanupMarkerName(deviceID string) string {
	sum := sha256.Sum256([]byte(deviceID))
	return hex.EncodeToString(sum[:]) + ".json"
}

func (j *FileCredentialCleanupJournal) markerPath(deviceID string) string {
	return filepath.Join(j.dir, cleanupMarkerName(deviceID))
}

func ensureCleanupDirectoryChain(dir string) error {
	info, err := os.Stat(dir)
	if err == nil {
		if !info.IsDir() {
			return ErrCredentialCleanupJournal
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return ErrCredentialCleanupJournal
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return ErrCredentialCleanupJournal
	}
	if err := ensureCleanupDirectoryChain(parent); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return ErrCredentialCleanupJournal
	}
	info, err = os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ErrCredentialCleanupJournal
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return ErrCredentialCleanupJournal
	}
	if err := syncCleanupDirectory(parent); err != nil {
		return err
	}
	return syncCleanupDirectory(dir)
}

func (j *FileCredentialCleanupJournal) ensureDir() error {
	if j == nil || strings.TrimSpace(j.dir) == "" {
		return ErrCredentialCleanupJournal
	}
	j.dir = filepath.Clean(j.dir)
	if j.dir == "." || filepath.Dir(j.dir) == j.dir {
		return ErrCredentialCleanupJournal
	}
	if err := ensureCleanupDirectoryChain(j.dir); err != nil {
		return err
	}
	info, err := os.Lstat(j.dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrCredentialCleanupJournal
	}
	if err := os.Chmod(j.dir, 0o700); err != nil {
		return ErrCredentialCleanupJournal
	}
	return syncCleanupDirectory(j.dir)
}

func readCleanupMarker(path string) (cleanupJournalEntry, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return cleanupJournalEntry{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > 8192 {
		return cleanupJournalEntry{}, ErrCredentialCleanupJournal
	}
	f, err := os.Open(path)
	if err != nil {
		return cleanupJournalEntry{}, ErrCredentialCleanupJournal
	}
	defer f.Close()
	decoder := json.NewDecoder(io.LimitReader(f, 8193))
	decoder.DisallowUnknownFields()
	var entry cleanupJournalEntry
	if err := decoder.Decode(&entry); err != nil || entry.Version != cleanupJournalVersion || !validCleanupDeviceID(entry.DeviceID) {
		return cleanupJournalEntry{}, ErrCredentialCleanupJournal
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return cleanupJournalEntry{}, ErrCredentialCleanupJournal
	}
	return entry, nil
}

func syncCleanupDirectory(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return ErrCredentialCleanupJournal
	}
	defer f.Close()
	if err := f.Sync(); err != nil {
		return ErrCredentialCleanupJournal
	}
	return nil
}

func syncCleanupDirectoryEntry(dir string) error {
	if err := syncCleanupDirectory(dir); err != nil {
		return err
	}
	parent := filepath.Dir(dir)
	if parent != dir {
		return syncCleanupDirectory(parent)
	}
	return nil
}

func (j *FileCredentialCleanupJournal) MarkPending(deviceID string) error {
	if j == nil || !validCleanupDeviceID(deviceID) {
		return ErrCredentialCleanupJournal
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.ensureDir(); err != nil {
		return err
	}
	path := j.markerPath(deviceID)
	entry, err := readCleanupMarker(path)
	if err == nil {
		if entry.DeviceID != deviceID {
			return ErrCredentialCleanupJournal
		}
		return syncCleanupDirectoryEntry(j.dir)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return ErrCredentialCleanupJournal
	}

	data, err := json.Marshal(cleanupJournalEntry{Version: cleanupJournalVersion, DeviceID: deviceID})
	if err != nil {
		return ErrCredentialCleanupJournal
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(j.dir, ".cleanup-*.tmp")
	if err != nil {
		return ErrCredentialCleanupJournal
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return ErrCredentialCleanupJournal
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return ErrCredentialCleanupJournal
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return ErrCredentialCleanupJournal
	}
	if err := tmp.Close(); err != nil {
		return ErrCredentialCleanupJournal
	}
	if err := os.Rename(tmpName, path); err != nil {
		return ErrCredentialCleanupJournal
	}
	return syncCleanupDirectoryEntry(j.dir)
}

func (j *FileCredentialCleanupJournal) Pending() ([]string, error) {
	if j == nil {
		return nil, ErrCredentialCleanupJournal
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.ensureDir(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(j.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrCredentialCleanupJournal
	}
	var pending []string
	for _, item := range entries {
		if !strings.HasSuffix(item.Name(), ".json") {
			continue // an interrupted temporary write is not a committed marker
		}
		if item.IsDir() || item.Type()&os.ModeSymlink != 0 {
			return nil, ErrCredentialCleanupJournal
		}
		path := filepath.Join(j.dir, item.Name())
		entry, err := readCleanupMarker(path)
		if err != nil || item.Name() != cleanupMarkerName(entry.DeviceID) {
			return nil, ErrCredentialCleanupJournal
		}
		pending = append(pending, entry.DeviceID)
	}
	sort.Strings(pending)
	return pending, nil
}

func (j *FileCredentialCleanupJournal) Complete(deviceID string) error {
	if j == nil || !validCleanupDeviceID(deviceID) {
		return ErrCredentialCleanupJournal
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.ensureDir(); err != nil {
		return err
	}
	path := j.markerPath(deviceID)
	entry, err := readCleanupMarker(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || entry.DeviceID != deviceID {
		return ErrCredentialCleanupJournal
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrCredentialCleanupJournal
	}
	return syncCleanupDirectory(j.dir)
}
