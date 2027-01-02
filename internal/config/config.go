// Package config persists castui state across restarts: last device and
// directory (v1, legacy fields preserved), plus the versioned v2 settings
// document (registered devices, keybindings, appearance, remote layouts,
// terminal image preferences). Local playlists and device history are opt-in. See
// docs/architecture.md §5.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Alignment positions a screen's content block inside the terminal.
// Valid values: top-left, top-center, top-right, middle-left,
// middle-center, middle-right, bottom-left, bottom-center, bottom-right.
// An empty value means top-left (the classic layout).
type Alignment string

const (
	AlignTopLeft      Alignment = "top-left"
	AlignTopCenter    Alignment = "top-center"
	AlignTopRight     Alignment = "top-right"
	AlignMiddleLeft   Alignment = "middle-left"
	AlignMiddleCenter Alignment = "middle-center"
	AlignMiddleRight  Alignment = "middle-right"
	AlignBottomLeft   Alignment = "bottom-left"
	AlignBottomCenter Alignment = "bottom-center"
	AlignBottomRight  Alignment = "bottom-right"
)

// ValidAlignment reports whether a is a known alignment (empty counts as
// valid: it means the top-left default).
func ValidAlignment(a Alignment) bool {
	switch a {
	case "", AlignTopLeft, AlignTopCenter, AlignTopRight,
		AlignMiddleLeft, AlignMiddleCenter, AlignMiddleRight,
		AlignBottomLeft, AlignBottomCenter, AlignBottomRight:
		return true
	}
	return false
}

// NormalizeAlignment maps an unknown/empty value to the top-left default.
func NormalizeAlignment(a Alignment) Alignment {
	if ValidAlignment(a) && a != "" {
		return a
	}
	return AlignTopLeft
}

// AllAlignments lists every alignment in reading order (for menus).
func AllAlignments() []Alignment {
	return []Alignment{
		AlignTopLeft, AlignTopCenter, AlignTopRight,
		AlignMiddleLeft, AlignMiddleCenter, AlignMiddleRight,
		AlignBottomLeft, AlignBottomCenter, AlignBottomRight,
	}
}

// State is the on-disk state. Fields are additive and optional.
type State struct {
	History    History    `json:"history,omitempty"`
	Playlists  []Playlist `json:"playlists,omitempty"`
	LastDevice string     `json:"last_device,omitempty"`
	LastHost   string     `json:"last_host,omitempty"`
	LastDir    string     `json:"last_dir,omitempty"`

	// LastDeviceID is the stable physical-device ID (see internal/device)
	// of the last device used. It is the identity pin for recall and
	// preselection; LastDevice (display name) and LastHost are legacy
	// fallbacks for states written before this field existed and must
	// never be treated as identity when LastDeviceID is present.
	LastDeviceID string `json:"last_device_id,omitempty"`

	// Alignment positions the whole UI block in the terminal (see
	// Alignment). Empty means top-left. Edit this JSON by hand or use the
	// in-app settings menu (key "o" on the main screen).
	Alignment Alignment `json:"alignment,omitempty"`

	// PerScreenAlignment optionally overrides Alignment for one screen
	// ("main", "picker", "browser", "queue", "device", "url", "remote",
	// "help", "settings"). Unknown keys/values are ignored.
	PerScreenAlignment map[string]Alignment `json:"per_screen_alignment,omitempty"`

	// --- v2 settings document (additive; absent in v1 files) ---

	// Version is the settings schema version. 0/absent in a v1 file means
	// "migrate on load". CurrentVersion is written by Save.
	Version int `json:"version,omitempty"`

	// Devices are registered physical devices (stable IDs from
	// internal/device; never display names). Remotes/streaming endpoints
	// are rediscovered at runtime; this only pins identity and labels.
	Devices []RegisteredDevice `json:"devices,omitempty"`

	// DeviceLinks are local, presentation-only associations between two
	// explicitly selected stable protocol identities. They never change the
	// device registry, routing, sessions, credentials, or per-device settings.
	DeviceLinks []DevicePresentationLink `json:"device_links,omitempty"`

	// LibraryFolders are references to existing directories; removing a
	// registration never removes or changes the referenced files.
	LibraryFolders []LibraryFolder `json:"library_folders,omitempty"`

	// Keybindings override defaults by action name (see Keybindings).
	Keybindings map[string]string `json:"keybindings,omitempty"`

	// Appearance holds layout/terminal preferences.
	Appearance Appearance `json:"appearance,omitempty"`

	// DeviceAppearance contains optional visual overrides keyed only by stable
	// physical-device ID. Empty values inherit Appearance; URLs, hosts and
	// credential material are not valid keys or values here.
	DeviceAppearance map[string]DeviceAppearance `json:"device_appearance,omitempty"`

	// RemoteLayouts holds per-protocol or per-device label overrides for
	// built-in remote button IDs. It never adds commands or bypasses caps.
	RemoteLayouts map[string]map[string]string `json:"remote_layouts,omitempty"`

	// AdapterSettings holds opaque per-protocol NON-SECRET settings
	// (e.g. pairing token file *paths*, timeouts). Secret material
	// itself (tokens, client-keys, ADB keys) must NEVER be stored here:
	// credentials belong to a remote.CredentialProvider (see
	// internal/remote), keyed by physical device ID + protocol, with
	// its own storage boundary. state.json is a preferences document,
	// synced and round-tripped wholesale — putting secrets in it would
	// spray them into every backup and sync (see docs/ADAPTERS.md §1).
	AdapterSettings map[string]map[string]string `json:"adapter_settings,omitempty"`

	// AutoAdvance defaults to enabled when absent (legacy configs). A pointer
	// preserves the distinction between an omitted setting and an explicit off.
	AutoAdvance *bool `json:"auto_advance,omitempty"`

	// DLNANearEndStopAsFinish explicitly opts into treating an otherwise
	// ambiguous, renderer-reported STOPPED near the end of CastUI-owned media as
	// natural completion. It is deliberately false for new and legacy configs.
	DLNANearEndStopAsFinish bool `json:"dlna_near_end_stop_as_finish,omitempty"`
}

// CurrentVersion is the on-disk settings schema version written by Save.
const CurrentVersion = 2

// RegisteredDevice pins one physical device by stable identity.
type RegisteredDevice struct {
	ID           string           `json:"id"`
	DisplayName  string           `json:"display_name,omitempty"`
	Manufacturer string           `json:"manufacturer,omitempty"`
	Model        string           `json:"model,omitempty"`
	Endpoints    []DeviceEndpoint `json:"endpoints,omitempty"`
}

// DeviceEndpoint is one registered protocol endpoint (host may change; it
// is a hint, rediscovery by stable ID wins at runtime).
type DeviceEndpoint struct {
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port,omitempty"`
}

// Keybinding action names. The settings screen (key C) edits these; the
// TUI resolves keys through them with built-in defaults.
const (
	KeyOpenSettings  = "open_settings"       // default "C"
	KeyOpenRemote    = "open_remote"         // default "k"
	KeyToggleRemote  = "toggle_remote"       // default "g"
	KeyRemoteHome    = "remote_home"         // default "h"
	KeyRemotePlay    = "remote_play"         // default "p"
	KeyRemoteFF      = "remote_fast_forward" // default "f"
	KeyRemoteRewind  = "remote_rewind"       // default "r"
	KeyRemoteVolUp   = "remote_volume_up"    // default "+"
	KeyRemoteVolDown = "remote_volume_down"  // default "-"
	KeyRemoteMute    = "remote_mute"         // default "m"
	KeyRemoteInfo    = "remote_info"         // default "i"
	KeyRemoteNext    = "remote_next"         // default "n"
	KeyRemoteStop    = "remote_stop"         // default "s"
	KeyRemoteReplay  = "remote_replay"       // default "e"
	KeyQueue         = "queue"               // default "c"
	KeyBrowser       = "browser"             // default "l"
	KeyURL           = "url"                 // default "u"
	KeyDevicePicker  = "device_picker"       // default "t"
	KeyHelp          = "help"                // default "?"
	KeyQuit          = "quit"                // default "q"
	KeyAlignment     = "alignment"           // default "o" (legacy overlay)
	KeySeekBack      = "seek_back"           // default "left"
	KeySeekForward   = "seek_forward"        // default "right"
	KeySeekFineBack  = "seek_fine_back"      // default "shift+left"
	KeySeekFineAhead = "seek_fine_forward"   // default "shift+right"
)

// Defaults maps every action to its current built-in key. The table is the
// single source the settings screen edits against.
func DefaultKeybindings() map[string]string {
	return map[string]string{
		KeyOpenSettings:  "C",
		KeyOpenRemote:    "k",
		KeyToggleRemote:  "g",
		KeyRemoteHome:    "h",
		KeyRemotePlay:    "p",
		KeyRemoteFF:      "f",
		KeyRemoteRewind:  "r",
		KeyRemoteVolUp:   "+",
		KeyRemoteVolDown: "-",
		KeyRemoteMute:    "m",
		KeyRemoteInfo:    "i",
		KeyRemoteNext:    "n",
		KeyRemoteStop:    "s",
		KeyRemoteReplay:  "e",
		KeyQueue:         "c",
		KeyBrowser:       "l",
		KeyURL:           "u",
		KeyDevicePicker:  "t",
		KeyHelp:          "?",
		KeyQuit:          "q",
		KeyAlignment:     "o",
		KeySeekBack:      "left",
		KeySeekForward:   "right",
		KeySeekFineBack:  "shift+left",
		KeySeekFineAhead: "shift+right",
	}
}

// Appearance holds terminal/presentation preferences.
type Appearance struct {
	// ImageBackend: "auto" (default), "none", "unicode", "sixel", "kitty".
	ImageBackend string `json:"image_backend,omitempty"`
	// VideoArtwork controls extraction of a local frame when a video has no
	// sidecar or embedded artwork. Empty and "auto" enable extraction.
	VideoArtwork string `json:"video_artwork,omitempty"`
	// RemoteLayout selects the dedicated remote control surface: physical uses
	// the spacious hardware-inspired arrangement; compact keeps the same
	// capability-gated buttons in a short layout. Empty defaults to physical.
	RemoteLayout string `json:"remote_layout,omitempty"`
	// RemoteAppsView chooses the app launcher presentation: auto adapts to the
	// terminal, grid uses tiles, and list uses a compact row list.
	RemoteAppsView string `json:"remote_apps_view,omitempty"`
	// WorkbenchLayout selects the main playback arrangement. The modular preset
	// places the player/files on the left and a narrow remote on the right when
	// the terminal is wide enough; classic preserves the legacy composition.
	WorkbenchLayout string `json:"workbench_layout,omitempty"`
	// WorkbenchPanels is the optional, local-only geometry for the modular
	// workbench. Empty values normalize to the built-in player/files/remote
	// arrangement. It contains no device identity or session state.
	WorkbenchPanels WorkbenchPanels `json:"workbench_panels,omitempty"`
	// RemoteSectionLabels toggles decorative grouping rows on the remote
	// controls. The default is compact labels off; button names remain.
	RemoteSectionLabels bool `json:"remote_section_labels,omitempty"`
	// RemoteGalleryDividers toggles separators between application tiles.
	// The default is off; spacing and hit geometry stay unchanged.
	RemoteGalleryDividers bool `json:"remote_gallery_dividers,omitempty"`
	// Theme names a future palette; empty is the built-in theme.
	Theme string `json:"theme,omitempty"`
}

// WorkbenchPanels stores a reversible presentation preference for the
// modular workbench. RemoteWidth is the inner terminal-cell width;
// RemoteHeight is the requested remote body height; FilesHeight is the
// requested file-panel height. Zero selects defaults.
type WorkbenchPanels struct {
	RemoteSide   string `json:"remote_side,omitempty"`
	RemoteWidth  int    `json:"remote_width,omitempty"`
	RemoteHeight int    `json:"remote_height,omitempty"`
	FilesHeight  int    `json:"files_height,omitempty"`
	HideFiles    bool   `json:"hide_files,omitempty"`
	HideRemote   bool   `json:"hide_remote,omitempty"`
	// AppsSide places the optional remote-app launcher beside the file list;
	// "hidden" is the backward-compatible default.
	AppsSide string `json:"apps_side,omitempty"`
	// AppsWidth is the app panel's requested inner width in terminal cells.
	AppsWidth int `json:"apps_width,omitempty"`
}

func DefaultWorkbenchPanels() WorkbenchPanels {
	return WorkbenchPanels{RemoteSide: "right", RemoteWidth: 32, RemoteHeight: 22, FilesHeight: 10, AppsSide: "hidden", AppsWidth: 24}
}

func NormalizeWorkbenchPanels(v WorkbenchPanels) WorkbenchPanels {
	d := DefaultWorkbenchPanels()
	if v.RemoteSide != "left" && v.RemoteSide != "right" {
		v.RemoteSide = d.RemoteSide
	}
	if v.RemoteWidth == 0 {
		v.RemoteWidth = d.RemoteWidth
	}
	v.RemoteWidth = max(24, min(48, v.RemoteWidth))
	if v.RemoteHeight == 0 {
		v.RemoteHeight = d.RemoteHeight
	}
	v.RemoteHeight = max(14, min(28, v.RemoteHeight))
	if v.FilesHeight == 0 {
		v.FilesHeight = d.FilesHeight
	}
	v.FilesHeight = max(4, min(16, v.FilesHeight))
	if v.AppsSide != "left" && v.AppsSide != "right" && v.AppsSide != "hidden" {
		v.AppsSide = d.AppsSide
	}
	if v.AppsWidth == 0 {
		v.AppsWidth = d.AppsWidth
	}
	v.AppsWidth = max(18, min(40, v.AppsWidth))
	return v
}

// DeviceAppearance selectively overrides global image and video-artwork
// preferences for one stable physical device. Empty means inherit globally.
type DeviceAppearance struct {
	ImageBackend string `json:"image_backend,omitempty"`
	VideoArtwork string `json:"video_artwork,omitempty"`
}

// NormalizeImageBackend keeps unknown or malformed preferences on the safe,
// non-probing automatic path while preserving the existing config schema.
func NormalizeImageBackend(backend string) string {
	switch backend {
	case "", "auto", "none", "unicode", "sixel", "kitty":
		if backend == "" {
			return "auto"
		}
		return backend
	default:
		return "auto"
	}
}

// NormalizeVideoArtwork preserves the legacy default while allowing users to
// turn automatic local frame extraction off without disabling other artwork.
func NormalizeVideoArtwork(value string) string {
	switch value {
	case "", "auto", "off":
		if value == "" {
			return "auto"
		}
		return value
	default:
		return "auto"
	}
}

func NormalizeRemoteLayout(value string) string {
	switch value {
	case "", "physical", "compact":
		if value == "" {
			return "physical"
		}
		return value
	default:
		return "physical"
	}
}

func NormalizeRemoteAppsView(value string) string {
	switch value {
	case "grid", "list":
		return value
	default:
		return "auto"
	}
}

func NormalizeWorkbenchLayout(value string) string {
	switch value {
	case "modular":
		return value
	default:
		return "classic"
	}
}

// Dir is $XDG_CONFIG_HOME/castui (default ~/.config/castui).
func Dir() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "castui")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "castui")
	}
	return filepath.Join(home, ".config", "castui")
}

// Path is the state file path.
func Path() string { return filepath.Join(Dir(), "state.json") }

// ErrCorrupt marks a state file that exists but could not be decoded.
// Load returns it (wrapped) so callers can distinguish "no file yet" from
// "file is broken" and must not overwrite the broken file with defaults:
// the user recovers deliberately (fix or remove the file).
var ErrCorrupt = errors.New("config: state.json corrupto")

// Load reads the state. A missing file yields the zero state with nil
// error (fresh install). A corrupt (undecodable) file yields ErrCorrupt
// wrapped with the cause, so callers never silently treat it as empty and
// never overwrite it. Load migrates v1 files in memory only (never writes)
// and never downgrades a newer version: a state newer than CurrentVersion
// is returned untouched and Save will refuse to write over it (see Save).
func Load() (State, error) {
	var st State
	b, err := os.ReadFile(Path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return State{}, nil
		}
		return State{}, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, fmt.Errorf("%w: %v (archivo: %s; corrígelo o bórralo a mano para recuperarte)", ErrCorrupt, err, Path())
	}
	// In-memory migration only: v1 → CurrentVersion. Already-current and
	// newer-than-current states are returned as-is (idempotent, no
	// downgrade). Nothing is written here.
	if st.Version < CurrentVersion {
		st = Migrate(st)
	}
	return st, nil
}

// Migrate normalizes a state to CurrentVersion in memory. It is
// deterministic and idempotent: migrating an already-current (or newer)
// state returns it unchanged except for filling still-empty v2 defaults,
// and never lowers Version. v1 states (Version 0/absent) keep their
// legacy fields and gain v2 defaults. Persist the result with Save to
// write it back.
// Unknown future versions are kept as-is (see Save's refusal to downgrade;
// unknown JSON fields are still dropped on round-trip — documented
// limitation, see docs/architecture.md §5).
func Migrate(st State) State {
	if st.Version > CurrentVersion {
		return st
	}
	st.Version = CurrentVersion
	st.History = CleanHistory(st.History)
	if st.Keybindings == nil {
		st.Keybindings = DefaultKeybindings()
	}
	st.Appearance.ImageBackend = NormalizeImageBackend(st.Appearance.ImageBackend)
	st.Appearance.VideoArtwork = NormalizeVideoArtwork(st.Appearance.VideoArtwork)
	st.Appearance.RemoteLayout = NormalizeRemoteLayout(st.Appearance.RemoteLayout)
	st.Appearance.RemoteAppsView = NormalizeRemoteAppsView(st.Appearance.RemoteAppsView)
	st.Appearance.WorkbenchLayout = NormalizeWorkbenchLayout(st.Appearance.WorkbenchLayout)
	st.Appearance.WorkbenchPanels = NormalizeWorkbenchPanels(st.Appearance.WorkbenchPanels)
	st.DeviceAppearance = SanitizeDeviceAppearance(st.DeviceAppearance)
	st.Alignment = NormalizeAlignment(st.Alignment)
	if len(st.PerScreenAlignment) > 0 {
		clean := make(map[string]Alignment, len(st.PerScreenAlignment))
		for screen, a := range st.PerScreenAlignment {
			if screen == "" || !ValidAlignment(a) {
				continue // unknown screen/value: never persisted back
			}
			clean[screen] = NormalizeAlignment(a)
		}
		st.PerScreenAlignment = clean
	}
	// Registered devices: identity pins only. Drop entries with no ID
	// (unnamable identity), duplicate IDs (first wins for metadata,
	// endpoints unioned by protocol), and endpoint rows without a
	// protocol/host, then sort by ID for a stable on-disk order. This
	// is the single sanitization point every writer goes through (Save
	// migrates first), so a hand-edited or obsolete file cannot re-enter
	// the document unchanged. Idempotent: re-migrating is a no-op.
	st.Devices = SanitizeDevices(st.Devices)
	st.DeviceLinks = SanitizeDevicePresentationLinks(st.DeviceLinks)
	st.LibraryFolders = SanitizeLibraryFolders(st.LibraryFolders)
	// A LastDeviceID with no registered record is not an error: it is a
	// pin to a device merely not yet rediscovered this run. It is kept
	// (recall matches only on rediscovery); the in-memory model drops
	// the pin only when the user explicitly picks another device.
	return st
}

// SanitizeDeviceAppearance drops empty/endpoint-like keys and normalizes
// preference values so persisted per-device choices stay deterministic.
func SanitizeDeviceAppearance(in map[string]DeviceAppearance) map[string]DeviceAppearance {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]DeviceAppearance, len(in))
	for id, appearance := range in {
		id = strings.TrimSpace(id)
		if id == "" || strings.ContainsAny(id, "\r\n\t") || strings.Contains(id, "://") || strings.ContainsAny(id, "/\\") {
			continue
		}
		if appearance.ImageBackend != "" {
			appearance.ImageBackend = NormalizeImageBackend(appearance.ImageBackend)
		}
		if appearance.VideoArtwork != "" {
			appearance.VideoArtwork = NormalizeVideoArtwork(appearance.VideoArtwork)
		}
		if appearance.ImageBackend == "" && appearance.VideoArtwork == "" {
			continue
		}
		out[id] = appearance
	}
	return out
}

// SanitizeDevices normalizes a registered-device list: entries with an
// empty ID are dropped, duplicate IDs merge (first entry's labels win,
// endpoints unioned by protocol with later rows filling missing fields),
// endpoint rows without protocol/host or with an invalid port are
// dropped, and the result is sorted by ID. Pure and idempotent.
func SanitizeDevices(devices []RegisteredDevice) []RegisteredDevice {
	if len(devices) == 0 {
		return devices
	}
	byID := make(map[string]int, len(devices))
	out := make([]RegisteredDevice, 0, len(devices))
	for _, d := range devices {
		d.ID = strings.TrimSpace(d.ID)
		if d.ID == "" {
			continue
		}
		eps := make([]DeviceEndpoint, 0, len(d.Endpoints))
		seenEp := map[string]int{}
		for _, ep := range d.Endpoints {
			ep.Protocol = strings.TrimSpace(ep.Protocol)
			ep.Host = strings.TrimSpace(ep.Host)
			if ep.Protocol == "" || ep.Host == "" || ep.Port < 0 || ep.Port > 65535 {
				continue
			}
			if i, dup := seenEp[ep.Protocol]; dup {
				// Same protocol twice for one device: latest host wins,
				// a zero port in the later row must not erase a known one.
				prev := eps[i]
				prev.Host = ep.Host
				if ep.Port != 0 {
					prev.Port = ep.Port
				}
				eps[i] = prev
				continue
			}
			seenEp[ep.Protocol] = len(eps)
			eps = append(eps, ep)
		}
		if i, dup := byID[d.ID]; dup {
			// Duplicate record: keep the first labels, union endpoints.
			have := make(map[string]bool, len(out[i].Endpoints))
			for _, ep := range out[i].Endpoints {
				have[ep.Protocol] = true
			}
			for _, ep := range eps {
				if !have[ep.Protocol] {
					out[i].Endpoints = append(out[i].Endpoints, ep)
				}
			}
			continue
		}
		d.Endpoints = eps
		byID[d.ID] = len(out)
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// UpsertDevice inserts or replaces the pinned record for id and returns
// the sanitized record. Endpoints are hints: the caller passes the last
// known endpoints; a device re-observed with fresh endpoints updates the
// pin, never the identity. Deterministic and safe on a zero State.
func (st *State) UpsertDevice(d RegisteredDevice) {
	clean := SanitizeDevices([]RegisteredDevice{d})
	if len(clean) != 1 {
		return // no usable identity: never pin a nameless record
	}
	d = clean[0]
	for i := range st.Devices {
		if st.Devices[i].ID == d.ID {
			st.Devices[i] = d
			st.Devices = SanitizeDevices(st.Devices)
			return
		}
	}
	st.Devices = SanitizeDevices(append(st.Devices, d))
}

// RemoveDevice drops the pinned record for id (keeping the order stable)
// and reports whether it existed. It does not touch LastDeviceID: the
// caller decides whether a stale pin survives removal (the TUI clears it
// when the removed device was the last one used).
func (st *State) RemoveDevice(id string) bool {
	for i := range st.Devices {
		if st.Devices[i].ID == id {
			st.Devices = append(st.Devices[:i], st.Devices[i+1:]...)
			return true
		}
	}
	return false
}

// DeviceByID returns the pinned record for id, if any.
func (st State) DeviceByID(id string) (RegisteredDevice, bool) {
	for _, d := range st.Devices {
		if d.ID == id {
			return d, true
		}
	}
	return RegisteredDevice{}, false
}

// LibraryFolder is a named reference to an existing directory.
type LibraryFolder struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// SanitizeLibraryFolders normalizes paths, fills empty names from the path,
// drops empty entries and duplicates, and preserves the user's order.
func SanitizeLibraryFolders(folders []LibraryFolder) []LibraryFolder {
	if len(folders) == 0 {
		return nil
	}
	out := make([]LibraryFolder, 0, len(folders))
	seen := make(map[string]bool, len(folders))
	for _, folder := range folders {
		folder.Path = strings.TrimSpace(folder.Path)
		if folder.Path == "" {
			continue
		}
		if absolute, err := filepath.Abs(folder.Path); err == nil {
			folder.Path = absolute
		}
		folder.Path = filepath.Clean(folder.Path)
		if seen[folder.Path] {
			continue
		}
		folder.Name = strings.TrimSpace(folder.Name)
		if folder.Name == "" {
			folder.Name = filepath.Base(folder.Path)
			if folder.Name == "." || folder.Name == string(filepath.Separator) {
				folder.Name = folder.Path
			}
		}
		seen[folder.Path] = true
		out = append(out, folder)
	}
	return out
}

// AddLibraryFolder registers a directory reference unless its normalized path
// is already present. It does not inspect or modify the filesystem.
func (st *State) AddLibraryFolder(path, name string) bool {
	clean := SanitizeLibraryFolders([]LibraryFolder{{Path: path, Name: name}})
	if len(clean) != 1 {
		return false
	}
	st.LibraryFolders = SanitizeLibraryFolders(st.LibraryFolders)
	for _, folder := range st.LibraryFolders {
		if folder.Path == clean[0].Path {
			return false
		}
	}
	st.LibraryFolders = append(SanitizeLibraryFolders(st.LibraryFolders), clean[0])
	return true
}

// RemoveLibraryFolder removes only the directory registration.
func (st *State) RemoveLibraryFolder(path string) bool {
	clean := SanitizeLibraryFolders([]LibraryFolder{{Path: path}})
	if len(clean) != 1 {
		return false
	}
	st.LibraryFolders = SanitizeLibraryFolders(st.LibraryFolders)
	for i, folder := range st.LibraryFolders {
		if folder.Path == clean[0].Path {
			st.LibraryFolders = append(st.LibraryFolders[:i], st.LibraryFolders[i+1:]...)
			return true
		}
	}
	return false
}

// RenameLibraryFolder changes the display name but retains the path.
func (st *State) RenameLibraryFolder(path, name string) bool {
	clean := SanitizeLibraryFolders([]LibraryFolder{{Path: path, Name: name}})
	if len(clean) != 1 || strings.TrimSpace(name) == "" {
		return false
	}
	st.LibraryFolders = SanitizeLibraryFolders(st.LibraryFolders)
	for i := range st.LibraryFolders {
		if st.LibraryFolders[i].Path == clean[0].Path {
			st.LibraryFolders[i].Name = clean[0].Name
			return true
		}
	}
	return false
}

// MoveLibraryFolder reorders a registration without changing its path.
func (st *State) MoveLibraryFolder(path string, delta int) bool {
	clean := SanitizeLibraryFolders([]LibraryFolder{{Path: path}})
	if len(clean) != 1 || delta == 0 {
		return false
	}
	st.LibraryFolders = SanitizeLibraryFolders(st.LibraryFolders)
	for i := range st.LibraryFolders {
		if st.LibraryFolders[i].Path != clean[0].Path {
			continue
		}
		to := i + delta
		if to < 0 || to >= len(st.LibraryFolders) {
			return false
		}
		folder := st.LibraryFolders[i]
		if delta < 0 {
			copy(st.LibraryFolders[to+1:i+1], st.LibraryFolders[to:i])
		} else {
			copy(st.LibraryFolders[i:to], st.LibraryFolders[i+1:to+1])
		}
		st.LibraryFolders[to] = folder
		return true
	}
	return false
}

// ErrVersionDowngrade is returned by Save when asked to write a state
// older than the on-disk file's version (never silently downgrade a newer
// configuration the user/running binary may have written).
var ErrVersionDowngrade = errors.New("config: se niega a degradar la versión del archivo")

// Save writes the state atomically (temp file + rename), creating the
// directory with 0700 and the file with 0600.
//
// Versioning rules (the single authoritative current version is
// CurrentVersion): Save migrates the given state in memory and stamps
// CurrentVersion, so every production save persists the current schema —
// a v1 or partial state can never be written version-less again. A state
// newer than CurrentVersion is written back untouched (forward
// compatibility). If the on-disk file is newer than the state being saved,
// Save refuses with ErrVersionDowngrade instead of overwriting newer data.
// If the on-disk file is corrupt, Save refuses with ErrCorrupt: the broken
// file is preserved for deliberate user recovery, never replaced. "Corrupt"
// means the *full* document fails to decode into State (syntax error or
// structural/type error in any field) — probing only the version field is
// not sufficient to declare an existing file safe to overwrite. Any
// uncertain validation of an existing file fails closed; only a cleanly
// missing file or a cleanly decoded file may be overwritten. The write
// itself stays atomic (temp file + rename, 0600).
// saveMu serializes concurrent Save callers (headless + TUI, or two
// goroutines in one process): without it, two writers could interleave
// the version guard, the temp-file write and the rename, and the guard's
// read of the on-disk file could race a peer's rename. Load is lock-free
// (a concurrent rename is atomic; a reader sees the old or new document).
var saveMu sync.Mutex

func Save(st State) error {
	saveMu.Lock()
	defer saveMu.Unlock()
	if st.Version > CurrentVersion {
		// Newer-than-current in memory: write as-is (do not downgrade).
	} else {
		st = Migrate(st)
	}
	// Fail-closed overwrite guard: a fully decoded existing file yields
	// its version; a missing file yields 0,nil; anything else (syntax or
	// type corruption, unreadable file) refuses the write.
	if existing, err := existingStateVersion(); err == nil {
		if existing > st.Version {
			return fmt.Errorf("%w: archivo v%d, estado v%d", ErrVersionDowngrade, existing, st.Version)
		}
	} else {
		return err
	}
	dir := Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// MkdirAll does not tighten permissions of a pre-existing directory;
	// state.json holds no secrets by contract, but the directory may be
	// shared with other castui files. Best-effort tighten (a chmod
	// failure does not fail the save: the file itself is 0600).
	_ = os.Chmod(dir, 0o700)
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')

	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once renamed
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, Path()); err != nil {
		return err
	}
	// Fsync the directory so the rename itself is durable (a crash between
	// rename and metadata flush could otherwise lose the new state file).
	// Best-effort on platforms that reject directory sync.
	if dirFile, err := os.Open(dir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
	return nil
}

// existingStateVersion fully decodes the on-disk state and returns its
// schema version. A missing file reports 0 with nil error (fresh install,
// safe to create). A decode failure of any kind — syntax error or a
// structural/type error in any field — returns ErrCorrupt (wrapped): the
// caller must fail closed and preserve the original file. Probing only
// the version field would miss exactly that case (valid JSON whose
// version decodes but another field does not), so the whole document is
// decoded with the same struct Load uses.
func existingStateVersion() (int, error) {
	b, err := os.ReadFile(Path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("%w: lectura de %s: %v", ErrCorrupt, Path(), err)
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return 0, fmt.Errorf("%w: %v (archivo: %s; corrígelo o bórralo a mano para recuperarte)", ErrCorrupt, err, Path())
	}
	return st.Version, nil
}

// Playlist stores only explicitly saved local references, never session URLs.
type Playlist struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}
