package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestIndependentDebugLogOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ACL semantics require separate validation")
	}
	for _, existing := range []bool{false, true} {
		p := filepath.Join(t.TempDir(), "castui.log")
		if existing {
			if err := os.WriteFile(p, []byte("synthetic prior log\n"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("CASTUI_LOG", p)
		logger, close, err := openDebugLog(true)
		if err != nil {
			t.Fatal(err)
		}
		logger.Print("synthetic test")
		close()
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("existing=%v actual log mode=%04o", existing, st.Mode().Perm())
		if st.Mode().Perm() != 0600 {
			t.Errorf("debug log not owner-only")
		}
	}
}
