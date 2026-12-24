package update

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
)

func TestCheckSelfUpdateEligible(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "wifisentinel")
	if err := os.WriteFile(bin, []byte("bin"), 0o755); err != nil {
		t.Fatalf("write bin: %v", err)
	}

	// Non-official build without AllowNonOfficialForTest -> ErrNotOfficialRelease.
	if _, err := CheckSelfUpdateEligible(bin, false); !errors.Is(err, ErrNotOfficialRelease) {
		t.Fatalf("non-official err = %v, want ErrNotOfficialRelease", err)
	}

	// Non-official with test flag -> allowed in writable temp dir.
	if got, err := CheckSelfUpdateEligible(bin, true); err != nil || got == "" {
		t.Fatalf("eligible with test flag = (%q, %v)", got, err)
	}

	// Managed paths are rejected.
	for _, p := range []string{
		"/usr/bin/wifisentinel",
		"/opt/homebrew/bin/wifisentinel",
		"/nix/store/abc-wifisentinel/bin/wifisentinel",
		`C:\Program Files\wifisentinel\wifisentinel.exe`,
		`C:\Tools\scoop\apps\wifisentinel\current\wifisentinel.exe`,
	} {
		if !isManagedPath(p) {
			t.Errorf("isManagedPath(%q) = false, want true", p)
		}
	}

	// Official build ignores health window override.
	prev := buildinfo.OfficialRelease
	buildinfo.OfficialRelease = "true"
	t.Cleanup(func() { buildinfo.OfficialRelease = prev })
	if got := EffectiveHealthWindow(time.Second); got != DefaultHealthWindow {
		t.Fatalf("EffectiveHealthWindow in official build = %v, want %v", got, DefaultHealthWindow)
	}
}

func TestSwapRollbackMachineBackupAndEarlyAttempts(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatalf("mkdir state: %v", err)
	}

	exePath := filepath.Join(dir, "wifisentinel")
	candPath := filepath.Join(dir, "wifisentinel.new-0.7.1")
	machinePath := filepath.Join(stateDir, "machine.json")

	if err := os.WriteFile(exePath, []byte("OLD-BINARY-0.7.0"), 0o755); err != nil {
		t.Fatalf("write old: %v", err)
	}
	if err := os.WriteFile(candPath, []byte("NEW-BINARY-0.7.1"), 0o755); err != nil {
		t.Fatalf("write new: %v", err)
	}
	if err := os.WriteFile(machinePath, []byte(`{"state":"healthy","v":"old"}`), 0o600); err != nil {
		t.Fatalf("write machine.json: %v", err)
	}

	pending, err := SwapBinary(exePath, candPath, "0.7.0", "0.7.1", stateDir, 5*time.Second)
	if err != nil {
		t.Fatalf("SwapBinary: %v", err)
	}
	if pending.BackupBinaryPath != exePath+".old-0.7.0" {
		t.Fatalf("unexpected versioned backup path: %q", pending.BackupBinaryPath)
	}

	// Verify new binary is active and machine.json.pre-update exists.
	gotBin, _ := os.ReadFile(exePath)
	if string(gotBin) != "NEW-BINARY-0.7.1" {
		t.Fatalf("exePath after swap = %q", gotBin)
	}
	if _, err := os.Stat(pending.MachineBackupPath); err != nil {
		t.Fatalf("machine.json.pre-update missing: %v", err)
	}

	// Simulate new version overwriting machine.json with a newer schema.
	if err := os.WriteFile(machinePath, []byte(`{"state":"init","v":"new-broken"}`), 0o600); err != nil {
		t.Fatalf("overwrite machine.json: %v", err)
	}

	// Early startup attempt counter: 1st and 2nd attempts do not roll back yet,
	// 3rd attempt (> maxStartupAttempts) triggers automatic rollback.
	for i := 1; i <= 2; i++ {
		rolled, _, err := RecordStartupAttempt(stateDir, "0.7.1")
		if err != nil || rolled {
			t.Fatalf("attempt %d: rolled=%v err=%v, want false/nil", i, rolled, err)
		}
		p, ok := LoadPending(stateDir)
		if !ok || p.Attempts != i {
			t.Fatalf("attempt %d: pending.Attempts=%d, want %d", i, p.Attempts, i)
		}
	}

	rolled, fromVer, err := RecordStartupAttempt(stateDir, "0.7.1")
	if err != nil || !rolled || fromVer != "0.7.0" {
		t.Fatalf("attempt 3: rolled=%v fromVer=%q err=%v, want true/0.7.0/nil", rolled, fromVer, err)
	}

	// Binary, machine.json, blacklist, and pending file must all be restored/updated.
	restoredBin, _ := os.ReadFile(exePath)
	if string(restoredBin) != "OLD-BINARY-0.7.0" {
		t.Fatalf("exePath after rollback = %q, want OLD-BINARY-0.7.0", restoredBin)
	}
	restoredMachine, _ := os.ReadFile(machinePath)
	if string(restoredMachine) != `{"state":"healthy","v":"old"}` {
		t.Fatalf("machine.json after rollback = %q", restoredMachine)
	}
	if !IsBlacklisted(stateDir, "0.7.1") {
		t.Fatal("0.7.1 should be blacklisted after rollback")
	}
	if _, ok := LoadPending(stateDir); ok {
		t.Fatal("update-pending.json should be removed after rollback")
	}
}
