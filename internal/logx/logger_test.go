package logx

import (
	"testing"
)

func TestLoggerBasic(t *testing.T) {
	tmp := t.TempDir()
	logPath := tmp + "/test.log"

	logger, closer, err := New(Options{
		LogPath: logPath,
		Level:   "debug",
		Limits:  Limits{FileBytes: 1024, Files: 3},
		Console: false,
		Version: "test",
		OS:      "linux",
		Arch:    "amd64",
	})
	if err != nil {
		t.Fatalf("New logger error: %v", err)
	}
	defer closer.Close()

	logger.Info("Application started")
	logger.Debug("Checking configuration", "key", "value")
	logger.Warn("Configuration value is low", "offline_limit", 1)
	logger.Error("Failed to connect", "reason", "auth_failed", "ssid", SafeSSID("MyNetwork"))

	lines, err := Tail(logPath, StreamMain, 100)
	if err != nil {
		t.Fatalf("Tail error: %v", err)
	}
	if len(lines) == 0 {
		t.Fatal("No log lines written")
	}
	found := false
	for _, l := range lines {
		if contains(l, "Application started") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing expected log message; lines=%v", lines)
	}
}

func TestSafeSSID(t *testing.T) {
	in := "a\nb\x1b[31m"
	out := SafeSSID(in)
	if contains(out, "\n") || contains(out, "\x1b") {
		t.Fatalf("control not escaped: %q", out)
	}
	if !contains(out, `\x0a`) || !contains(out, `\x1b`) {
		t.Fatalf("missing escaped sequences: %s", out)
	}
	if out[0] != '"' || out[len(out)-1] != '"' {
		t.Fatalf("not quoted: %s", out)
	}
	bad := "x\xffy"
	if !contains(SafeSSID(bad), `\xff`) {
		t.Fatalf("invalid utf8 not escaped: %s", SafeSSID(bad))
	}
	long := "0123456789012345678901234567890123456789"
	if got := SafeSSID(long); len(got) > 34 {
		t.Fatalf("not truncated: %s (len %d)", got, len(got))
	}
}

func TestRedactor(t *testing.T) {
	salt, _ := NewSalt()
	redactor := NewRedactor("standard", salt)

	result := redactor.Line("password=my_secret token=abc123 secret=xyz api_key=key123")
	if contains(result, "my_secret") || contains(result, "abc123") || contains(result, "xyz") || contains(result, "key123") {
		t.Fatalf("Secret not redacted: %s", result)
	}

	result = redactor.Line("Connected to 192.168.1.1 gateway 10.0.0.1 ip=8.8.8.8")
	if contains(result, "192.168.1.1") || contains(result, "10.0.0.1") || contains(result, "8.8.8.8") {
		t.Fatalf("IP not redacted: %s", result)
	}

	result = redactor.Line("BSSID=00:11:22:33:44:55")
	if contains(result, "00:11:22:33:44:55") {
		t.Fatalf("MAC not redacted: %s", result)
	}

	result = redactor.Line("ssid=MyHomeWiFi current_ssid=\"My WiFi Network\"")
	if contains(result, "MyHomeWiFi") || contains(result, "My WiFi Network") {
		t.Fatalf("SSID not pseudonymized: %s", result)
	}
}

func contains(s, substr string) bool { return stringsContains(s, substr) }

func stringsContains(s, substr string) bool {
	return len(substr) == 0 || len(s) >= len(substr) && (s == substr || findSubstring(s, substr))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
