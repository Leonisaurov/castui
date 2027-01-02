package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPathUsesXDG(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if got, want := Dir(), filepath.Join(dir, "castui"); got != want {
		t.Fatalf("Dir() = %q, want %q", got, want)
	}
	if got, want := Path(), filepath.Join(dir, "castui", "state.json"); got != want {
		t.Fatalf("Path() = %q, want %q", got, want)
	}
}

func TestSaveLoadRoundtrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	want := State{
		LastDevice: "CastTestReceiver", LastHost: "receiver.example", LastDir: "/path/to/videos",
		LibraryFolders: []LibraryFolder{{Path: "/media/movies", Name: "Films"}},
	}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// Save/Load migrate v1-shaped state to the current version (Version,
	// default Keybindings, ImageBackend "auto", normalized Alignment):
	// the round-trip must preserve the migrated form, not the raw input.
	if migrated := Migrate(want); !reflect.DeepEqual(got, migrated) {
		t.Fatalf("Load() = %+v, want %+v (migrated)", got, migrated)
	}
}

func TestLibraryFolderOperationsPreserveReferencesAndOrder(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "Movies")
	second := filepath.Join(root, "Series")
	if err := os.Mkdir(first, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(second, 0o700); err != nil {
		t.Fatal(err)
	}
	st := State{}
	if !st.AddLibraryFolder(first, "Movies") || st.AddLibraryFolder(filepath.Join(root, ".", "Movies"), "Duplicate") {
		t.Fatal("library folder registration did not reject a duplicate path")
	}
	if !st.AddLibraryFolder(second, "Series") {
		t.Fatal("second library folder was not registered")
	}
	if !st.RenameLibraryFolder(first, "Cinema") {
		t.Fatal("library folder rename failed")
	}
	if !st.MoveLibraryFolder(second, -1) || st.LibraryFolders[0].Path != second {
		t.Fatalf("library order after move = %+v", st.LibraryFolders)
	}
	if !st.RemoveLibraryFolder(first) || len(st.LibraryFolders) != 1 || st.LibraryFolders[0].Path != second {
		t.Fatalf("library removal changed unexpected registrations: %+v", st.LibraryFolders)
	}
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("removing a registration changed the referenced directory: stat err=%v", err)
	}
}

func TestSavePermissions(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	if err := Save(State{LastDevice: "X"}); err != nil {
		t.Fatal(err)
	}
	di, err := os.Stat(Dir())
	if err != nil {
		t.Fatal(err)
	}
	if got := di.Mode().Perm(); got != 0o700 {
		t.Fatalf("dir mode = %o, want 700", got)
	}
	fi, err := os.Stat(Path())
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("file mode = %o, want 600", got)
	}
}

func TestLoadMissingAndCorrupt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if st, err := Load(); err != nil || !reflect.DeepEqual(st, State{}) {
		t.Fatalf("Load() on missing file = %+v, %v", st, err)
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Corrupt is distinguished from missing: Load returns ErrCorrupt and
	// the file is preserved (Save must refuse too).
	if _, err := Load(); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Load() on corrupt file err = %v, want ErrCorrupt", err)
	}
	if err := Save(State{LastDevice: "X"}); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Save over corrupt file err = %v, want ErrCorrupt", err)
	}
	b, _ := os.ReadFile(Path())
	if string(b) != "{corrupt" {
		t.Fatalf("corrupt file was overwritten: %q", b)
	}
}

func TestSaveStampsCurrentVersion(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// Version-less (v1-shaped) state must be written at CurrentVersion.
	if err := Save(State{LastDevice: "TV"}); err != nil {
		t.Fatal(err)
	}
	st, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != CurrentVersion {
		t.Fatalf("saved version = %d, want %d", st.Version, CurrentVersion)
	}
	// Idempotent: migrating twice yields the same state.
	if a, b := Migrate(st), Migrate(Migrate(st)); !reflect.DeepEqual(a, b) {
		t.Fatalf("Migrate not idempotent: %+v vs %+v", a, b)
	}
	// Newer-than-current is never downgraded by Migrate.
	newer := Migrate(State{Version: CurrentVersion + 5})
	if newer.Version != CurrentVersion+5 {
		t.Fatalf("future version downgraded: %d", newer.Version)
	}
}

func TestImageBackendPreferenceNormalization(t *testing.T) {
	for input, want := range map[string]string{
		"":        "auto",
		"auto":    "auto",
		"kitty":   "kitty",
		"sixel":   "sixel",
		"unicode": "unicode",
		"none":    "none",
		"invalid": "auto",
		"Kitty":   "auto",
	} {
		if got := NormalizeImageBackend(input); got != want {
			t.Errorf("NormalizeImageBackend(%q) = %q, want %q", input, got, want)
		}
	}
	state := Migrate(State{Appearance: Appearance{ImageBackend: "invalid"}})
	if state.Appearance.ImageBackend != "auto" {
		t.Fatalf("Migrate retained invalid image preference: %+v", state.Appearance)
	}
}

func TestVideoArtworkPreferenceDefaultsOnAndCanBeDisabled(t *testing.T) {
	for input, want := range map[string]string{"": "auto", "auto": "auto", "off": "off", "invalid": "auto", "AUTO": "auto"} {
		if got := NormalizeVideoArtwork(input); got != want {
			t.Errorf("NormalizeVideoArtwork(%q) = %q, want %q", input, got, want)
		}
	}
	legacy := Migrate(State{})
	if legacy.Appearance.VideoArtwork != "auto" {
		t.Fatalf("legacy config default = %q, want auto", legacy.Appearance.VideoArtwork)
	}
	disabled := Migrate(State{Appearance: Appearance{VideoArtwork: "off"}})
	if disabled.Appearance.VideoArtwork != "off" {
		t.Fatalf("explicit opt-out lost during migration: %+v", disabled.Appearance)
	}
}

func TestRemoteLayoutDefaultsPhysicalAndNormalizes(t *testing.T) {
	for input, want := range map[string]string{"": "physical", "physical": "physical", "compact": "compact", "wide": "physical"} {
		if got := NormalizeRemoteLayout(input); got != want {
			t.Errorf("NormalizeRemoteLayout(%q) = %q, want %q", input, got, want)
		}
	}
	legacy := Migrate(State{})
	if legacy.Appearance.RemoteLayout != "physical" {
		t.Fatalf("legacy config layout = %q, want physical", legacy.Appearance.RemoteLayout)
	}
}

func TestRemoteAppsViewDefaultsAutoAndNormalizes(t *testing.T) {
	for input, want := range map[string]string{"": "auto", "auto": "auto", "grid": "grid", "list": "list", "wide": "auto"} {
		if got := NormalizeRemoteAppsView(input); got != want {
			t.Errorf("NormalizeRemoteAppsView(%q) = %q, want %q", input, got, want)
		}
	}
	if got := Migrate(State{}).Appearance.RemoteAppsView; got != "auto" {
		t.Fatalf("legacy app view = %q, want auto", got)
	}
}

func TestWorkbenchLayoutDefaultsClassicAndNormalizes(t *testing.T) {
	for input, want := range map[string]string{"": "classic", "classic": "classic", "modular": "modular", "unknown": "classic"} {
		if got := NormalizeWorkbenchLayout(input); got != want {
			t.Errorf("NormalizeWorkbenchLayout(%q) = %q, want %q", input, got, want)
		}
	}
	legacy := Migrate(State{})
	if legacy.Appearance.WorkbenchLayout != "classic" {
		t.Fatalf("legacy workbench layout = %q, want classic", legacy.Appearance.WorkbenchLayout)
	}
}

func TestWorkbenchPanelsNormalizeBoundsAndPersistAsPresentationOnly(t *testing.T) {
	if got := NormalizeWorkbenchPanels(WorkbenchPanels{}); got != DefaultWorkbenchPanels() {
		t.Fatalf("empty workbench panel settings = %+v, want defaults %+v", got, DefaultWorkbenchPanels())
	}
	got := NormalizeWorkbenchPanels(WorkbenchPanels{RemoteSide: "other", RemoteWidth: 200, RemoteHeight: 40, FilesHeight: -4, HideFiles: true, AppsSide: "broken", AppsWidth: 100})
	if got.RemoteSide != "right" || got.RemoteWidth != 48 || got.RemoteHeight != 28 || got.FilesHeight != 4 || !got.HideFiles || got.HideRemote || got.AppsSide != "hidden" || got.AppsWidth != 40 {
		t.Fatalf("workbench panel settings were not safely normalized: %+v", got)
	}
	state := Migrate(State{Appearance: Appearance{WorkbenchLayout: "modular", WorkbenchPanels: WorkbenchPanels{
		RemoteSide: "left", RemoteWidth: 40, RemoteHeight: 24, FilesHeight: 12, HideRemote: true, AppsSide: "left", AppsWidth: 30,
	}, RemoteSectionLabels: true}})
	if state.Appearance.WorkbenchPanels.RemoteSide != "left" || state.Appearance.WorkbenchPanels.RemoteWidth != 40 ||
		state.Appearance.WorkbenchPanels.RemoteHeight != 24 || state.Appearance.WorkbenchPanels.FilesHeight != 12 || !state.Appearance.WorkbenchPanels.HideRemote || state.Appearance.WorkbenchPanels.AppsSide != "left" || state.Appearance.WorkbenchPanels.AppsWidth != 30 || !state.Appearance.RemoteSectionLabels {
		t.Fatalf("valid panel layout did not survive config migration: %+v", state.Appearance.WorkbenchPanels)
	}
}

func TestDeviceAppearanceOverridesAreOptionalAndSanitized(t *testing.T) {
	state := Migrate(State{DeviceAppearance: map[string]DeviceAppearance{
		"fixture-a": {ImageBackend: "kitty", VideoArtwork: "off"},
		"":          {ImageBackend: "none"},
		"http://x":  {ImageBackend: "none"},
		"fixture-b": {ImageBackend: "bad"},
	}})
	if len(state.DeviceAppearance) != 2 {
		t.Fatalf("unexpected per-device preferences: %#v", state.DeviceAppearance)
	}
	if got := state.DeviceAppearance["fixture-a"]; got.ImageBackend != "kitty" || got.VideoArtwork != "off" {
		t.Fatalf("valid override changed during migration: %#v", got)
	}
	if got := state.DeviceAppearance["fixture-b"]; got.ImageBackend != "auto" {
		t.Fatalf("invalid override was not normalized safely: %#v", got)
	}
	if legacy := Migrate(State{}); len(legacy.DeviceAppearance) != 0 || legacy.Appearance.VideoArtwork != "auto" {
		t.Fatalf("legacy settings did not retain global defaults: %#v", legacy)
	}
}

func TestSaveIsAtomic(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(State{LastDevice: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := Save(State{LastDevice: "second"}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(Dir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
	st, _ := Load()
	if st.LastDevice != "second" {
		t.Fatalf("LastDevice = %q", st.LastDevice)
	}
}
