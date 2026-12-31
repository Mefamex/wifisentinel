package flow

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// MachineStateFile holds internal machine persistence (machine.json).
func MachineStateFile(paths contract.Paths) string {
	return filepath.Join(paths.StateDir, "machine.json")
}

// SafeSSID is re-exported for callers.
func SafeSSID(s string) string { return logx.SafeSSID(s) }

// BuildSnapshot renders the stable status contract. All SSID values are
// safe-encoded; `untrusted_fields` marks values that must not be treated as
// instructions. Cooldown keys are safe-encoded too.
func BuildSnapshot(cfg config.Config, m *state.Machine, at time.Time, status wifi.LinkStatus, obs state.Observation, d state.Decision, layers contract.Layers, running bool, lastError string) contract.Snapshot {
	if at.IsZero() {
		at = time.Now()
	}
	current := status.SSID
	if current == "" {
		current = obs.Link.SSID
	}
	target := cfg.SSID
	if target == "" {
		target = current
	}

	cooldowns := map[string]int{}
	for ssid, until := range m.Cooldowns(at) {
		remaining := int(until.Sub(at).Seconds())
		if remaining < 0 {
			remaining = 0
		}
		cooldowns[logx.SafeSSID(ssid)] = remaining
	}

	priority := append([]string(nil), cfg.Priority...)
	mode := "monitoring"
	switch d.State {
	case state.PortalGrace:
		mode = "portal_grace"
	case state.PortalBlocked:
		mode = "portal_blocked"
	case state.Recovering:
		mode = "recovering"
	case state.Failover:
		mode = "failover"
	case state.Disconnected:
		mode = "disconnected"
	case state.L7Exhausted:
		mode = "exhausted"
	}

	_, l7Recover, connectFails, consecutiveOK := m.Counters()

	lastRecoveryAt := ""
	if t := m.LastRecoveryAt(); !t.IsZero() {
		lastRecoveryAt = t.Format(time.RFC3339)
	}

	return contract.Snapshot{
		SchemaVersion: contract.SchemaVersion,
		Version:       buildinfo.Version,
		Running:       running,
		State:         strings.ToLower(string(m.State())),
		LastCheckAt:   at.Format(time.RFC3339),
		LastError:     lastError,
		Details: contract.Details{
			Device:                  status.Device,
			TargetSSID:              logx.SafeSSID(target),
			CurrentSSID:             logx.SafeSSID(current),
			RSSIDBM:                 status.RSSIDBM,
			IPv4:                    status.IPv4,
			IPv6:                    status.IPv6,
			Gateway:                 status.Gateway,
			InterfaceUp:             status.InterfaceUp,
			RadioOn:                 status.RadioOn,
			RFKillBlocked:           status.RFKillBlocked,
			PermissionDenied:        status.PermissionDenied,
			Metered:                 status.Metered,
			Layers:                  layers,
			PortalGraceRemainingSec: int(m.PortalRemaining(at).Seconds()),
			L7RecoverAttempts:       l7Recover,
			ConnectFailures:         connectFails,
			ConsecutiveHealthy:      consecutiveOK,
			Cooldowns:               cooldowns,
			Priority:                priority,
			Mode:                    mode,
			LastRecovery:            m.LastRecovery(),
			LastRecoveryAt:          lastRecoveryAt,
			UntrustedFields: []string{
				"details.current_ssid",
				"details.target_ssid",
				"details.cooldowns",
			},
		},
		// Keep an internal copy of counters accessible to consumers.
	}
}

// reportUncleanStop logs when the previous run ended without saying goodbye
// (crash, kill, power loss): its last snapshot still says running=true.
func reportUncleanStop(paths contract.Paths, logger *slog.Logger) {
	data, err := os.ReadFile(paths.RuntimeFile())
	if err != nil {
		return
	}
	var last contract.Snapshot
	if json.Unmarshal(data, &last) == nil && last.Running {
		logger.Warn("previous run did not stop cleanly", "last_check_at", last.LastCheckAt)
	}
}

// writeStatusSnapshot atomically writes a contract snapshot.
func writeStatusSnapshot(paths contract.Paths, snapshot contract.Snapshot) error {
	if err := os.MkdirAll(paths.StateDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(paths.StateDir, ".status-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := lockfile.RenameReplacing(tmpName, paths.RuntimeFile()); err != nil {
		return fmt.Errorf("rename status snapshot: %w", err)
	}
	return nil
}

// SortedKeys helper for tests.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
