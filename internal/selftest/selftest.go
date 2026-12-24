// Package selftest implements the built-in read-only `wifisentinel self-test`
// verification suite. Every check runs inside an isolated temporary directory
// with zero network changes, zero real OS Wi-Fi commands, and zero reads/writes
// to the user's real config, state, or log directories.
package selftest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/flow"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/update"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// CheckResult is the outcome of a single self-test check.
type CheckResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Report is the structured output of Run (also emitted by `self-test --json`).
type Report struct {
	SchemaVersion int           `json:"schema_version"`
	Version       string        `json:"version"`
	OS            string        `json:"os"`
	Arch          string        `json:"arch"`
	OK            bool          `json:"ok"`
	Checks        []CheckResult `json:"checks"`
}

// Run executes all built-in read-only self-test checks inside an isolated temp dir.
func Run() Report {
	rep := Report{
		SchemaVersion: contract.SchemaVersion,
		Version:       buildinfo.Version,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		OK:            true,
	}

	tmpDir, err := os.MkdirTemp("", "wifisentinel-selftest-*")
	if err != nil {
		rep.OK = false
		rep.Checks = append(rep.Checks, CheckResult{
			Name:   "sandbox",
			OK:     false,
			Detail: fmt.Sprintf("create temp dir: %v", err),
		})
		return rep
	}
	defer os.RemoveAll(tmpDir)

	checks := []struct {
		name string
		fn   func(dir string) error
	}{
		{"buildinfo", checkBuildInfo},
		{"config", checkConfig},
		{"contract_lockfile", checkContractAndLockfile},
		{"logx", checkLogx},
		{"state_flow", checkStateAndFlow},
		{"update_checksum", checkUpdateChecksum},
	}

	for _, c := range checks {
		if err := c.fn(tmpDir); err != nil {
			rep.OK = false
			rep.Checks = append(rep.Checks, CheckResult{Name: c.name, OK: false, Detail: err.Error()})
		} else {
			rep.Checks = append(rep.Checks, CheckResult{Name: c.name, OK: true})
		}
	}
	return rep
}

func checkBuildInfo(_ string) error {
	if strings.TrimSpace(buildinfo.Version) == "" {
		return fmt.Errorf("empty buildinfo.Version")
	}
	if runtime.GOOS == "" || runtime.GOARCH == "" {
		return fmt.Errorf("empty runtime GOOS/GOARCH")
	}
	return nil
}

func checkConfig(dir string) error {
	def := config.Default()
	if err := def.Validate(); err != nil {
		return fmt.Errorf("default config invalid: %w", err)
	}

	cfgPath := filepath.Join(dir, "config.yaml")
	if err := config.WriteTemplate(cfgPath, def, true); err != nil {
		return fmt.Errorf("write template: %w", err)
	}
	loaded, _, err := config.LoadFile(cfgPath)
	if err != nil {
		return fmt.Errorf("reload template: %w", err)
	}
	if loaded.IntervalSec != def.IntervalSec || loaded.MaxRetries != def.MaxRetries {
		return fmt.Errorf("round-trip mismatch: got interval=%d max_recovery_attempts=%d", loaded.IntervalSec, loaded.MaxRetries)
	}

	// Verify legacy alias max_retries still loads cleanly.
	aliasPath := filepath.Join(dir, "alias.yaml")
	if err := os.WriteFile(aliasPath, []byte("max_retries: 7\n"), 0o600); err != nil {
		return err
	}
	aliasCfg, _, err := config.LoadFile(aliasPath)
	if err != nil {
		return fmt.Errorf("load max_retries alias: %w", err)
	}
	if aliasCfg.MaxRetries != 7 {
		return fmt.Errorf("max_retries alias = %d, want 7", aliasCfg.MaxRetries)
	}
	return nil
}

func checkContractAndLockfile(dir string) error {
	lockPath := filepath.Join(dir, "wifisentinel.lock")
	lock, err := lockfile.Acquire(lockPath)
	if err != nil {
		return fmt.Errorf("acquire lock: %w", err)
	}
	if !lockfile.IsLocked(lockPath) {
		_ = lock.Close()
		return fmt.Errorf("IsLocked reported false while lock held")
	}
	if err := lock.Close(); err != nil {
		return fmt.Errorf("close lock: %w", err)
	}

	snap := contract.Snapshot{
		SchemaVersion: contract.SchemaVersion,
		Version:       buildinfo.Version,
		Running:       false,
		State:         string(state.Init),
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("marshal snapshot: %w", err)
	}
	var back contract.Snapshot
	if err := json.Unmarshal(raw, &back); err != nil || back.SchemaVersion != contract.SchemaVersion {
		return fmt.Errorf("unmarshal snapshot: %v", err)
	}
	return nil
}

func checkLogx(_ string) error {
	safe := logx.SafeSSID("Cafe\nEvil\x00Net")
	if strings.ContainsAny(safe, "\n\r\x00") {
		return fmt.Errorf("SafeSSID did not escape control characters: %q", safe)
	}
	r := logx.NewRedactor("strict", []byte("selftest-salt"))
	out := r.Line(`time=2026-12-24 msg="connected" network="SecretWiFi" ip=192.168.1.42 bssid=aa:bb:cc:dd:ee:ff`)
	if strings.Contains(out, "SecretWiFi") || strings.Contains(out, "192.168.1.42") || strings.Contains(out, "aa:bb:cc:dd:ee:ff") {
		return fmt.Errorf("strict redactor leaked sensitive field: %q", out)
	}
	return nil
}

func checkStateAndFlow(_ string) error {
	cfg := config.Default()
	cfg.OfflineLimit = 2
	m := state.New(cfg)
	t0 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	okObs := state.Observation{
		At:   t0,
		L2OK: true,
		L3OK: true,
		Link: wifi.LinkStatus{
			Device:    "wlan0",
			Connected: true,
			RadioOn:   true,
			SSID:      "HomeNet",
			IPv4:      "192.0.2.10",
			Gateway:   "192.0.2.1",
			RSSIDBM:   -55,
		},
		L7: probe.KindOK,
	}
	if d := m.Observe(okObs); d.State != state.Healthy {
		return fmt.Errorf("expected Healthy, got %s", d.State)
	}

	// DNS-only failure must stay degraded with zero disruptive Wi-Fi actions.
	dnsObs := okObs
	dnsObs.At = t0.Add(15 * time.Second)
	dnsObs.L7 = probe.KindDNSOnly
	if d := m.Observe(dnsObs); len(d.Actions) != 0 {
		return fmt.Errorf("DNS-only emitted %d recovery actions, want 0", len(d.Actions))
	}

	// RSSI candidate ranking smoke check.
	profiles := []wifi.SavedProfile{
		{SSID: "WeakBackup", Autoconnect: true, Priority: 5},
		{SSID: "StrongBackup", Autoconnect: true, Priority: 5},
	}
	chosen := flow.SelectCandidateWithSignals(
		profiles, cfg, nil, "HomeNet", t0,
		[]string{"WeakBackup", "StrongBackup"},
		map[string]int{"WeakBackup": -80, "StrongBackup": -52},
	)
	if chosen == nil || chosen.SSID != "StrongBackup" {
		return fmt.Errorf("SelectCandidateWithSignals = %v, want StrongBackup", chosen)
	}
	return nil
}

func checkUpdateChecksum(dir string) error {
	payload := []byte("wifisentinel-selftest-payload")
	fPath := filepath.Join(dir, "sample.tar.gz")
	if err := os.WriteFile(fPath, payload, 0o600); err != nil {
		return err
	}
	sum := update.SHA256Bytes(payload)
	csMap, err := update.ParseChecksums([]byte(sum + "  sample.tar.gz\n"))
	if err != nil {
		return fmt.Errorf("ParseChecksums: %w", err)
	}
	if err := update.VerifyFileSHA256(fPath, csMap["sample.tar.gz"]); err != nil {
		return fmt.Errorf("VerifyFileSHA256: %w", err)
	}
	return nil
}
