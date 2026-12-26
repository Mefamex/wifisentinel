package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func isolateEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(name, dir)
	}
	t.Setenv("WIFISENTINEL_CONFIG", filepath.Join(dir, "config.yaml"))
	return dir
}

func TestDispatchAliasesEnvHintAndEmitJSONError(t *testing.T) {
	isolateEnv(t)

	// Hidden global aliases routed safely with --help so nothing touches network.
	for _, argv := range [][]string{
		{"--help"},
		{"-h"},
		{"--version"},
		{"-v"},
		{"--daemon", "--help"},
		{"daemon", "--help"},
		{"--once", "--help"},
		{"--probe", "--help"},
		{"--current", "--help"},
		{"help", "--help"},
	} {
		code, _, _ := run(argv...)
		if code != ExitOK {
			t.Errorf("run(%v) = %d, want ExitOK", argv, code)
		}
	}

	// KEY=VALUE as first argument prints env var hint and exits with ExitUsage.
	code, _, errOut := run("interval_sec=10")
	if code != ExitUsage || !strings.Contains(errOut, "WIFISENTINEL_INTERVAL_SEC") {
		t.Fatalf("env hint code=%d err=%q", code, errOut)
	}

	// emitJSON failure path returns ExitError.
	var out, errBuf bytes.Buffer
	app := &App{Out: &out, ErrOut: &errBuf}
	if got := app.emitJSON(func() {}); got != ExitError || !strings.Contains(errBuf.String(), "marshal JSON") {
		t.Fatalf("emitJSON(func) = %d err=%q", got, errBuf.String())
	}
}

func TestFriendlyConfigErrorAndLoadConfigTolerant(t *testing.T) {
	isolateEnv(t)

	// loadConfigTolerant returns defaults cleanly when config file is absent.
	cfg, _, err := loadConfigTolerant()
	if err != nil || cfg.IntervalSec <= 0 {
		t.Fatalf("loadConfigTolerant = (%+v, %v)", cfg, err)
	}

	cases := []struct {
		name       string
		path       string
		errMsg     string
		wantSubstr string
	}{
		{
			name:       "unknown field with type",
			path:       "/tmp/c.yaml",
			errMsg:     "parse config /tmp/c.yaml: yaml: unmarshal errors:\n  line 3: field bogus not found in type config.Config",
			wantSubstr: `unknown setting "bogus"`,
		},
		{
			name:       "unknown field generic",
			path:       "",
			errMsg:     "line 4: field extra not found",
			wantSubstr: `(unknown path)`,
		},
		{
			name:       "env integer error",
			path:       "/tmp/c.yaml",
			errMsg:     `environment WIFISENTINEL_INTERVAL_SEC: expected integer, got "abc"`,
			wantSubstr: "unset WIFISENTINEL_INTERVAL_SEC or set it to a whole number",
		},
		{
			name:       "env bool error",
			path:       "/tmp/c.yaml",
			errMsg:     `environment WIFISENTINEL_LOG_JSON: expected boolean, got "maybe"`,
			wantSubstr: "unset WIFISENTINEL_LOG_JSON or set it to a valid value",
		},
		{
			name:       "validation error",
			path:       "/tmp/c.yaml",
			errMsg:     "invalid configuration:\n  - interval_sec must be between 1 and 86400",
			wantSubstr: "wifisentinel settings keys",
		},
		{
			name:       "generic error",
			path:       "/tmp/c.yaml",
			errMsg:     "permission denied",
			wantSubstr: "error: permission denied",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := friendlyConfigError(tc.path, tc.errMsg)
			if !strings.Contains(got, tc.wantSubstr) {
				t.Fatalf("friendlyConfigError = %q, want substring %q", got, tc.wantSubstr)
			}
		})
	}

	// configProblem renders single-line message without hint.
	prob := configProblem("/tmp/c.yaml", errors.New("parse config /tmp/c.yaml: line 2: field foo not found in type config.Config"))
	if strings.Contains(prob, "\n") || strings.Contains(prob, "hint:") || !strings.Contains(prob, `unknown setting "foo"`) {
		t.Fatalf("configProblem = %q", prob)
	}
}

func TestUpdateCommandAndVersionCheck(t *testing.T) {
	isolateEnv(t)

	// 1. Update available (human + JSON).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v99.0.0","html_url":"https://example.com/v99.0.0"}`)
	}))
	defer srv.Close()
	t.Setenv("WIFISENTINEL_UPDATE_URL", srv.URL)

	code, _, errOut := run("update")
	if code != ExitOK || !strings.Contains(errOut, "v99.0.0") {
		t.Fatalf("update human code=%d err=%q", code, errOut)
	}
	code, out, _ := run("update", "--json")
	if code != ExitOK || !strings.Contains(out, `"update_available": true`) {
		t.Fatalf("update json code=%d out=%q", code, out)
	}
	code, _, errOut = run("version", "--check")
	if code != ExitOK || !strings.Contains(errOut, "v99.0.0") {
		t.Fatalf("version --check code=%d err=%q", code, errOut)
	}

	// 2. Up to date.
	srvSame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v0.0.1","html_url":"https://example.com/v0.0.1"}`)
	}))
	defer srvSame.Close()
	t.Setenv("WIFISENTINEL_UPDATE_URL", srvSame.URL)

	code, _, errOut = run("update", "check")
	if code != ExitOK || !strings.Contains(errOut, "up to date") {
		t.Fatalf("update up-to-date code=%d err=%q", code, errOut)
	}

	// 3. Server error -> ExitError for both human and JSON.
	srvErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srvErr.Close()
	t.Setenv("WIFISENTINEL_UPDATE_URL", srvErr.URL)

	code, _, errOut = run("update")
	if code != ExitError || !strings.Contains(errOut, "could not check for updates") {
		t.Fatalf("update err human code=%d err=%q", code, errOut)
	}
	code, out, _ = run("update", "--json")
	if code != ExitError || !strings.Contains(out, `"error":`) {
		t.Fatalf("update err json code=%d out=%q", code, out)
	}
}

func TestStatusWithRuntimeSnapshotAndCorruptFileAndLock(t *testing.T) {
	isolateEnv(t)

	paths, err := contract.Resolve(version())
	if err != nil {
		t.Fatalf("contract.Resolve: %v", err)
	}
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}

	// Corrupt runtime.json falls back cleanly to default snapshot.
	if err := os.WriteFile(paths.RuntimeFile(), []byte("{broken"), 0o600); err != nil {
		t.Fatalf("write corrupt runtime: %v", err)
	}
	code, _, errOut := run("status")
	if code != ExitOK || !strings.Contains(errOut, "state     : init") {
		t.Fatalf("status corrupt code=%d err=%q", code, errOut)
	}

	// Valid runtime.json + active lock reports running=true, last check, last error.
	snap := contract.Snapshot{
		SchemaVersion: contract.SchemaVersion,
		Version:       version(),
		State:         "healthy",
		LastCheckAt:   time.Now().UTC().Format(time.RFC3339),
		LastError:     "transient dns timeout",
		Details: contract.Details{
			CurrentSSID: "TestNet",
			TargetSSID:  "TestNet",
			IPv4:        "192.0.2.10",
		},
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if err := os.WriteFile(paths.RuntimeFile(), raw, 0o600); err != nil {
		t.Fatalf("write runtime: %v", err)
	}
	// Without a running instance the old state is shown as old.
	code, _, errOut = run("status")
	if code != ExitOK || !strings.Contains(errOut, "state     : unknown, not running (last seen: healthy)") {
		t.Fatalf("status stale code=%d err=%q", code, errOut)
	}

	lk, err := lockfile.Acquire(paths.LockFile)
	if err != nil {
		t.Fatalf("Acquire lock: %v", err)
	}
	defer lk.Close()

	code, _, errOut = run("status")
	if code != ExitOK || !strings.Contains(errOut, "state     : healthy") || !strings.Contains(errOut, "running   : true") || !strings.Contains(errOut, "transient dns timeout") {
		t.Fatalf("status active code=%d err=%q", code, errOut)
	}

	// Non-RFC3339 last_check_at still prints verbatim.
	snap.LastCheckAt = "custom-time"
	raw, err = json.Marshal(snap)
	if err != nil {
		t.Fatalf("json.Marshal non-RFC3339: %v", err)
	}
	if err := os.WriteFile(paths.RuntimeFile(), raw, 0o600); err != nil {
		t.Fatalf("write runtime non-RFC3339: %v", err)
	}
	code, _, errOut = run("status")
	if code != ExitOK || !strings.Contains(errOut, "custom-time") {
		t.Fatalf("status non-RFC3339 code=%d err=%q", code, errOut)
	}

	// Invalid config makes status fail with ExitUsage.
	if err := os.WriteFile(os.Getenv("WIFISENTINEL_CONFIG"), []byte("unknown_setting: 1\n"), 0o600); err != nil {
		t.Fatalf("write bad config: %v", err)
	}
	if code, _, _ = run("status"); code != ExitUsage {
		t.Fatalf("status bad config code=%d, want ExitUsage", code)
	}
}

func TestLogsTailAndExportHermetic(t *testing.T) {
	dir := isolateEnv(t)

	paths, err := contract.Resolve(version())
	if err != nil {
		t.Fatalf("contract.Resolve: %v", err)
	}
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}

	// Write a daily log file so `logs` and `logs export` read real hermetic data.
	today := time.Now().Format("2006-01-02")
	mainLog := filepath.Join(paths.LogDir, "wifisentinel-"+today+".log")
	content := "2026-12-24T00:00:01Z INFO line one\n2026-12-24T00:00:02Z INFO line two\n2026-12-24T00:00:03Z INFO line three\n"
	if err := os.WriteFile(mainLog, []byte(content), 0o600); err != nil {
		t.Fatalf("write log: %v", err)
	}

	code, out, errOut := run("logs", "--tail", "2")
	if code != ExitOK || strings.Contains(out, "line one") || !strings.Contains(out, "line three") {
		t.Fatalf("logs --tail 2 code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = run("logs", "1")
	if code != ExitOK || !strings.Contains(out, "line three") {
		t.Fatalf("logs 1 code=%d out=%q err=%q", code, out, errOut)
	}
	if code, _, _ = run("logs", "--tail", "0"); code != ExitUsage {
		t.Fatalf("logs --tail 0 code=%d, want ExitUsage", code)
	}
	if code, _, _ = run("logs", "notanum"); code != ExitUsage {
		t.Fatalf("logs notanum code=%d, want ExitUsage", code)
	}

	// Export with --yes --out.
	bundlePath := filepath.Join(dir, "export.txt")
	code, _, errOut = run("logs", "export", "--yes", "--redact-level", "strict", "--out", bundlePath)
	if code != ExitOK || !strings.Contains(errOut, "written:") {
		t.Fatalf("logs export code=%d err=%q", code, errOut)
	}
	if _, err := os.Stat(bundlePath); err != nil {
		t.Fatalf("export file missing: %v", err)
	}

	// Cancelled export via stdin "n".
	var outBuf, errBuf bytes.Buffer
	app := &App{
		In:     strings.NewReader("n\n"),
		Out:    &outBuf,
		ErrOut: &errBuf,
	}
	if code := app.cmdLogsExport([]string{"--level", "standard", "--out", filepath.Join(dir, "cancelled.txt")}); code != ExitOK || !strings.Contains(errBuf.String(), "cancelled") {
		t.Fatalf("cancelled export code=%d err=%q", code, errBuf.String())
	}
}

func TestOpenCommandHermetic(t *testing.T) {
	isolateEnv(t)

	var opened []string
	var openErr error
	orig := openPath
	openPath = func(p string) error {
		opened = append(opened, p)
		return openErr
	}
	t.Cleanup(func() { openPath = orig })

	// Missing config file -> ExitError with helpful hint.
	code, _, errOut := run("open", "config")
	if code != ExitError || !strings.Contains(errOut, "no config file yet") {
		t.Fatalf("open missing config code=%d err=%q", code, errOut)
	}

	// Missing logs dir -> ExitError.
	code, _, errOut = run("open", "logs")
	if code != ExitError || !strings.Contains(errOut, "does not exist yet") {
		t.Fatalf("open missing logs code=%d err=%q", code, errOut)
	}

	// Create config and dirs, verify openPath is invoked without spawning GUI.
	if code, _, errOut = run("settings", "init"); code != ExitOK {
		t.Fatalf("settings init code=%d err=%q", code, errOut)
	}
	paths, err := contract.Resolve(version())
	if err != nil {
		t.Fatalf("contract.Resolve: %v", err)
	}
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}

	for _, target := range []string{"config", "logs", "state", "export"} {
		code, _, errOut = run("open", target)
		if code != ExitOK || !strings.Contains(errOut, "opening ") {
			t.Fatalf("open %s code=%d err=%q", target, code, errOut)
		}
	}
	if len(opened) != 4 {
		t.Fatalf("opened count = %d, want 4", len(opened))
	}

	// Launcher failure prints path and returns ExitError.
	openErr = errors.New("no display")
	code, _, errOut = run("open", "state")
	if code != ExitError || !strings.Contains(errOut, "open failed") {
		t.Fatalf("open error code=%d err=%q", code, errOut)
	}
}

func TestHelpersSortProfilesTruncateProbeWritableSleepShort(t *testing.T) {
	dir := isolateEnv(t)

	// sortProfiles sorts descending by priority stably.
	profiles := []wifi.SavedProfile{
		{SSID: "Low", Priority: 1},
		{SSID: "High1", Priority: 10},
		{SSID: "Mid", Priority: 5},
		{SSID: "High2", Priority: 10},
	}
	sortProfiles(profiles)
	if profiles[0].SSID != "High1" || profiles[1].SSID != "High2" || profiles[2].SSID != "Mid" || profiles[3].SSID != "Low" {
		t.Fatalf("sortProfiles = %+v", profiles)
	}

	// truncate short and long strings.
	if got := truncate("short", 10); got != "short" {
		t.Fatalf("truncate short = %q", got)
	}
	if got := truncate("abcdefghij", 5); got != "abcd…" {
		t.Fatalf("truncate long = %q", got)
	}

	// probeWritable succeeds on temp dir and fails when path is a regular file.
	if err := probeWritable(filepath.Join(dir, "writable")); err != nil {
		t.Fatalf("probeWritable valid dir: %v", err)
	}
	regFile := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(regFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write regFile: %v", err)
	}
	if err := probeWritable(regFile); err == nil {
		t.Fatal("probeWritable on regular file should fail")
	}

	// lockPath resolves a non-empty path in isolated env.
	if lp := lockPath(); lp == "" {
		t.Fatal("lockPath returned empty")
	}

	// configFileExists and configFilePermissionWarning.
	if configFileExists() {
		t.Fatal("missing config file reported existing")
	}
	if err := os.WriteFile(os.Getenv("WIFISENTINEL_CONFIG"), []byte("interval_sec: 15\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if !configFileExists() {
		t.Fatal("existing config file reported missing")
	}
	if warn := configFilePermissionWarning(); warn != "" {
		t.Fatalf("configFilePermissionWarning(0600) = %q, want empty", warn)
	}

	// sleepShort normal completion and cancelled context.
	if err := sleepShort(context.Background(), time.Millisecond); err != nil {
		t.Fatalf("sleepShort(1ms) = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepShort(ctx, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("sleepShort(canceled) = %v, want context.Canceled", err)
	}

	// settings with no args shows current settings.
	if code, _, errOut := run("settings"); code != ExitOK || !strings.Contains(errOut, "interval_sec") {
		t.Fatalf("settings no-args code=%d err=%q", code, errOut)
	}
	// settings preset on invalid config fails without overwriting.
	badCfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(badCfg, []byte("bogus_key: 1\n"), 0o600); err != nil {
		t.Fatalf("write badCfg: %v", err)
	}
	if code, _, _ := run("settings", "preset", "home"); code != ExitUsage {
		t.Fatalf("settings preset invalid config code=%d, want ExitUsage", code)
	}
	data, err := os.ReadFile(badCfg)
	if err != nil {
		t.Fatalf("read badCfg: %v", err)
	}
	if string(data) != "bogus_key: 1\n" {
		t.Fatalf("invalid config was overwritten: %q", string(data))
	}
}
