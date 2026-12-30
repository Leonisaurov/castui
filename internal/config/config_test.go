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
	want := State{LastDevice: "CastTestReceiver", LastHost: "receiver.example", LastDir: "/path/to/videos"}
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
