package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenDebugLogOffWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "castui.log")
	t.Setenv("CASTUI_LOG", path)

	lg, closeLog, err := openDebugLog(false)
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	if lg != nil {
		t.Fatal("logger != nil without debug")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("log file created without debug: %v", err)
	}
}

func TestOpenDebugLogOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "castui.log")
	t.Setenv("CASTUI_LOG", path)

	lg, closeLog, err := openDebugLog(true)
	if err != nil {
		t.Fatal(err)
	}
	if lg == nil {
		t.Fatal("logger == nil with debug")
	}
	lg.Printf("hola %s", "mundo")
	closeLog()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "hola mundo") {
		t.Fatalf("log content = %q", b)
	}
}
