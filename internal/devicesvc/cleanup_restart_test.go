package devicesvc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

func TestCredentialCleanupRetrySurvivesProcessRestartAndRepeatedRecovery(t *testing.T) {
	journalDir := t.TempDir()
	journal := NewFileCredentialCleanupJournal(journalDir)
	dev := multiTransportDevice(true, false)
	calls := 0
	cleanup := func(deviceID string) error {
		if deviceID != dev.ID {
			t.Fatalf("cleanup device ID = %q, want %q", deviceID, dev.ID)
		}
		calls++
		if calls <= 2 {
			return errors.New("private backend detail")
		}
		return nil
	}

	first := New(nil)
	first.SetCredentialCleanupJournal(journal)
	first.SetCredentialCleanup(cleanup)
	if err := first.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Register(dev); err != nil {
		t.Fatal(err)
	}
	if !first.Remove(dev.ID) {
		t.Fatal("first Remove returned false")
	}
	if calls != 1 {
		t.Fatalf("first cleanup attempts = %d, want 1", calls)
	}
	if got, err := journal.Pending(); err != nil || len(got) != 1 || got[0] != dev.ID {
		t.Fatalf("pending cleanup after interrupted deletion = %v, %v", got, err)
	}

	// Each fresh service models a process restart; the journal outlives the
	// service's in-memory retry map and keeps the device unavailable until done.
	for attempt := 2; attempt <= 3; attempt++ {
		restarted := New(nil)
		restarted.SetCredentialCleanupJournal(NewFileCredentialCleanupJournal(journalDir))
		restarted.SetCredentialCleanup(cleanup)
		err := restarted.RecoverCredentialCleanup()
		if attempt < 3 {
			if !errors.Is(err, ErrCredentialCleanupPending) {
				t.Fatalf("recovery attempt %d err = %v, want pending cleanup", attempt, err)
			}
			if _, err := restarted.Register(dev); !errors.Is(err, remote.ErrInvalid) {
				t.Fatalf("registration during pending cleanup err = %v", err)
			}
		} else if err != nil {
			t.Fatalf("final recovery err = %v", err)
		}
	}
	if calls != 3 {
		t.Fatalf("cleanup attempts across restarts = %d, want 3", calls)
	}
	if got, err := journal.Pending(); err != nil || len(got) != 0 {
		t.Fatalf("pending cleanup after successful recovery = %v, %v", got, err)
	}
	final := New(nil)
	if _, err := final.Register(dev); err != nil {
		t.Fatalf("registration after cleanup recovery: %v", err)
	}
}

func TestInterruptedCredentialCleanupRetriesOnlyItsDevice(t *testing.T) {
	journalDir := t.TempDir()
	journal := NewFileCredentialCleanupJournal(journalDir)
	dev := multiTransportDevice(true, false)
	other := multiTransportDevice(false, true)
	other.ID = "physical:other-multitransport"
	accounts := map[string]map[string]bool{
		dev.ID:   {"androidtv-remote-v2": true, "lg-ssap": true},
		other.ID: {"androidtv-remote-v2": true},
	}
	interrupted := false
	cleanup := func(deviceID string) error {
		if deviceID != dev.ID {
			t.Fatalf("cleanup scope = %q, want %q", deviceID, dev.ID)
		}
		for protocol := range accounts[deviceID] {
			delete(accounts[deviceID], protocol)
			if !interrupted {
				interrupted = true
				return errors.New("secret-bearing backend detail")
			}
		}
		return nil
	}
	first := New(nil)
	first.SetCredentialCleanupJournal(journal)
	first.SetCredentialCleanup(cleanup)
	if err := first.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Register(dev); err != nil {
		t.Fatal(err)
	}
	if !first.Remove(dev.ID) {
		t.Fatal("Remove returned false")
	}
	if len(accounts[dev.ID]) != 1 || !accounts[other.ID]["androidtv-remote-v2"] {
		t.Fatalf("partial cleanup affected wrong accounts: %v", accounts)
	}

	restarted := New(nil)
	restarted.SetCredentialCleanupJournal(NewFileCredentialCleanupJournal(journalDir))
	restarted.SetCredentialCleanup(cleanup)
	if err := restarted.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	if len(accounts[dev.ID]) != 0 || !accounts[other.ID]["androidtv-remote-v2"] {
		t.Fatalf("recovery did not finish exact-device cleanup: %v", accounts)
	}
}

func TestCleanupJournalContainsNoCredentialMaterialAndUsesPrivateFiles(t *testing.T) {
	dir := t.TempDir()
	journal := NewFileCredentialCleanupJournal(dir)
	deviceID := "physical:journal-fixture"
	if err := journal.MarkPending(deviceID); err != nil {
		t.Fatal(err)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("journal directory mode = %o, want 700", dirInfo.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("journal entries = %v, want one", entries)
	}
	info, err := entries[0].Info()
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("journal entry mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "pairing-secret") || strings.Contains(string(data), "private-key") {
		t.Fatal("journal persisted credential material")
	}
	if err := journal.MarkPending(deviceID); err != nil {
		t.Fatalf("repeated MarkPending: %v", err)
	}
	if err := journal.Complete(deviceID); err != nil {
		t.Fatal(err)
	}
	if err := journal.Complete(deviceID); err != nil {
		t.Fatalf("repeated Complete: %v", err)
	}
}

func TestCleanupJournalCreatesMissingDirectoryAncestorsPrivately(t *testing.T) {
	root := t.TempDir()
	configHome := filepath.Join(root, "new-config-home")
	dir := filepath.Join(configHome, "castui", "credential-cleanup")
	journal := NewFileCredentialCleanupJournal(dir)
	if err := journal.MarkPending("physical:ancestor-fixture"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{configHome, filepath.Join(configHome, "castui"), dir} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("created directory %q mode = %o, want 700", path, info.Mode().Perm())
		}
	}
}

func TestCleanupJournalRejectsFinalDirectorySymlinkWithTrailingSeparator(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "journal-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	journal := NewFileCredentialCleanupJournal(link + string(os.PathSeparator))
	if err := journal.MarkPending("physical:symlink-fixture"); !errors.Is(err, ErrCredentialCleanupJournal) {
		t.Fatalf("MarkPending through final symlink = %v, want journal error", err)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("marker was written through final symlink: %v", entries)
	}
}

type cleanupJournalMarkFailure struct{}

func (cleanupJournalMarkFailure) MarkPending(string) error   { return ErrCredentialCleanupJournal }
func (cleanupJournalMarkFailure) Pending() ([]string, error) { return nil, nil }
func (cleanupJournalMarkFailure) Complete(string) error      { return nil }

func TestCredentialCleanupMarkerFailurePreservesDeviceAndDoesNotRunDeletion(t *testing.T) {
	dev := multiTransportDevice(true, false)
	svc := New(nil)
	svc.SetCredentialCleanupJournal(cleanupJournalMarkFailure{})
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupCalls++
		return nil
	})
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	if svc.Remove(dev.ID) {
		t.Fatal("Remove reported success without a durable marker")
	}
	if cleanupCalls != 0 {
		t.Fatalf("cleanup called %d times before durable marker", cleanupCalls)
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatalf("device registration should remain available after aborted removal: %v", err)
	}
}

func TestExpiryPreservesDeviceWhenDurableMarkerCannotBeWritten(t *testing.T) {
	dev := multiTransportDevice(true, false)
	svc := New(nil)
	svc.SetCredentialCleanupJournal(cleanupJournalMarkFailure{})
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupCalls++
		return nil
	})
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	if expired := svc.ExpireOlderThan(time.Now().Add(time.Hour)); expired != 0 {
		t.Fatalf("expiration count without a durable marker = %d, want 0", expired)
	}
	if got := svc.List(); len(got) != 1 || got[0].ID != dev.ID {
		t.Fatalf("device was removed despite marker failure: %v", got)
	}
	if cleanupCalls != 0 {
		t.Fatalf("cleanup ran %d times without a durable marker", cleanupCalls)
	}
}

type blockingCleanupJournal struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func (j *blockingCleanupJournal) MarkPending(string) error {
	j.once.Do(func() {
		close(j.started)
		<-j.release
	})
	return nil
}
func (*blockingCleanupJournal) Pending() ([]string, error) { return nil, nil }
func (*blockingCleanupJournal) Complete(string) error      { return nil }

func TestExpirySkipsDeviceWhileConcurrentRemovalOwnsCleanup(t *testing.T) {
	journal := &blockingCleanupJournal{started: make(chan struct{}), release: make(chan struct{})}
	svc := New(nil)
	svc.SetCredentialCleanupJournal(journal)
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	var cleanupMu sync.Mutex
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupMu.Lock()
		cleanupCalls++
		cleanupMu.Unlock()
		return nil
	})
	removeDone := make(chan bool, 1)
	go func() { removeDone <- svc.Remove(dev.ID) }()
	<-journal.started

	expireDone := make(chan int, 1)
	go func() { expireDone <- svc.ExpireOlderThan(time.Now().Add(time.Hour)) }()
	select {
	case expired := <-expireDone:
		if expired != 0 {
			close(journal.release)
			<-removeDone
			t.Fatalf("concurrent expiry removed a device owned by Remove: %d", expired)
		}
	case <-time.After(time.Second):
		close(journal.release)
		<-removeDone
		expired := <-expireDone
		t.Fatalf("expiry blocked on another cleanup and removed %d devices", expired)
	}
	close(journal.release)
	if !<-removeDone {
		t.Fatal("Remove returned false")
	}
	cleanupMu.Lock()
	defer cleanupMu.Unlock()
	if cleanupCalls != 1 {
		t.Fatalf("overlapping removal/expiry cleanup calls = %d, want 1", cleanupCalls)
	}
}

func TestIdentityPromotionWaitsForExpiredDeviceCleanup(t *testing.T) {
	journal := &blockingCleanupJournal{started: make(chan struct{}), release: make(chan struct{})}
	svc := New(nil)
	svc.SetCredentialCleanupJournal(journal)
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	provisional := multiTransportDevice(true, false)
	provisional.ID = "roku-ecp:ep:provisional"
	provisional.IdentityKind = device.IdentityEndpointDerived
	provisional.HardwareID = "shared-hardware-fixture"
	provisional.LastSeen = time.Now().Add(-time.Hour)
	if _, err := svc.Register(provisional); err != nil {
		t.Fatal(err)
	}
	persistent := multiTransportDevice(true, false)
	persistent.ID = "roku:serial:persistent-fixture"
	persistent.IdentityKind = device.IdentityPersistent
	persistent.HardwareID = provisional.HardwareID
	var cleanupMu sync.Mutex
	var cleaned []string
	svc.SetCredentialCleanup(func(deviceID string) error {
		cleanupMu.Lock()
		cleaned = append(cleaned, deviceID)
		cleanupMu.Unlock()
		return nil
	})
	expireDone := make(chan int, 1)
	go func() { expireDone <- svc.ExpireOlderThan(time.Now()) }()
	<-journal.started

	_, registerErr := svc.Register(persistent)
	if !errors.Is(registerErr, remote.ErrInvalid) {
		close(journal.release)
		<-expireDone
		t.Fatalf("persistent registration during provisional cleanup err = %v, want blocked", registerErr)
	}
	if got := svc.List(); len(got) != 1 || got[0].ID != provisional.ID {
		close(journal.release)
		<-expireDone
		t.Fatalf("provisional identity changed while cleanup was pending: %v", got)
	}
	close(journal.release)
	if expired := <-expireDone; expired != 1 {
		t.Fatalf("expiration after cleanup = %d, want 1", expired)
	}
	cleanupMu.Lock()
	defer cleanupMu.Unlock()
	if len(cleaned) != 1 || cleaned[0] != provisional.ID {
		t.Fatalf("cleanup identities = %v, want only %q", cleaned, provisional.ID)
	}
	if _, err := svc.Register(persistent); err != nil {
		t.Fatalf("persistent identity registration after cleanup: %v", err)
	}
}

func TestForgetRefusesCleanupThatHasNotReachedDurableMarker(t *testing.T) {
	journal := &blockingCleanupJournal{started: make(chan struct{}), release: make(chan struct{})}
	svc := New(nil)
	svc.SetCredentialCleanupJournal(journal)
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupCalls++
		return nil
	})
	removeDone := make(chan bool, 1)
	go func() { removeDone <- svc.Remove(dev.ID) }()
	<-journal.started
	if err := svc.ForgetDevice(dev.ID); !errors.Is(err, ErrCredentialCleanupInProgress) {
		close(journal.release)
		<-removeDone
		t.Fatalf("concurrent ForgetDevice error = %v, want in-progress", err)
	}
	if len(svc.List()) != 1 || cleanupCalls != 0 {
		close(journal.release)
		<-removeDone
		t.Fatalf("device or credentials changed before marker commit: devices=%v cleanupCalls=%d", svc.List(), cleanupCalls)
	}
	close(journal.release)
	if !<-removeDone {
		t.Fatal("Remove returned false")
	}
	if cleanupCalls != 1 {
		t.Fatalf("cleanup calls = %d, want 1", cleanupCalls)
	}
}

func TestDeviceRegistrationWaitsForCleanupRecovery(t *testing.T) {
	svc := New(nil)
	svc.SetCredentialCleanupJournal(NewFileCredentialCleanupJournal(t.TempDir()))
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); !errors.Is(err, remote.ErrInvalid) {
		t.Fatalf("registration before recovery err = %v", err)
	}
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatalf("registration after recovery: %v", err)
	}
}

func TestForgetDeviceRetriesUnregisteredSavedIdentityAfterRestart(t *testing.T) {
	journalDir := t.TempDir()
	first := New(nil)
	first.SetCredentialCleanupJournal(NewFileCredentialCleanupJournal(journalDir))
	if err := first.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	calls := 0
	first.SetCredentialCleanup(func(deviceID string) error {
		if deviceID != "physical:saved-only" {
			t.Fatalf("cleanup device ID = %q", deviceID)
		}
		calls++
		return errors.New("private backend detail")
	})
	if err := first.ForgetDevice("physical:saved-only"); !errors.Is(err, ErrCredentialCleanupPending) {
		t.Fatalf("ForgetDevice error = %v, want pending cleanup", err)
	}
	if calls != 1 {
		t.Fatalf("cleanup attempts = %d, want 1", calls)
	}

	restarted := New(nil)
	restarted.SetCredentialCleanupJournal(NewFileCredentialCleanupJournal(journalDir))
	restarted.SetCredentialCleanup(func(deviceID string) error {
		if deviceID != "physical:saved-only" {
			t.Fatalf("recovery device ID = %q", deviceID)
		}
		calls++
		return nil
	})
	if err := restarted.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("cleanup attempts after restart = %d, want 2", calls)
	}
	if got, err := NewFileCredentialCleanupJournal(journalDir).Pending(); err != nil || len(got) != 0 {
		t.Fatalf("pending cleanup after restart = %v, %v", got, err)
	}
}

func TestCorruptCleanupJournalBlocksDeviceRegistration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, cleanupMarkerName("expected")), []byte(`{"version":1,"device_id":"other"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := New(nil)
	svc.SetCredentialCleanupJournal(NewFileCredentialCleanupJournal(dir))
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupCalls++
		return nil
	})
	if err := svc.RecoverCredentialCleanup(); !errors.Is(err, ErrCredentialCleanupJournal) {
		t.Fatalf("recovery error = %v, want journal error", err)
	}
	if _, err := svc.Register(multiTransportDevice(true, false)); !errors.Is(err, remote.ErrInvalid) {
		t.Fatalf("registration with corrupt journal err = %v", err)
	}
	if cleanupCalls != 0 {
		t.Fatalf("cleanup called %d times for corrupt journal", cleanupCalls)
	}
}
