package update

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBinaryRunTimeoutCoversAVirusScan(t *testing.T) {
	// Windows Defender held the first run of a new binary for 12 seconds.
	if binaryRunTimeout < time.Minute {
		t.Fatalf("binaryRunTimeout = %s, want at least a minute", binaryRunTimeout)
	}
}

func TestSlowCandidateIsReportedAsATimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the candidate")
	}
	prev := binaryRunTimeout
	binaryRunTimeout = 200 * time.Millisecond
	t.Cleanup(func() { binaryRunTimeout = prev })

	slow := filepath.Join(t.TempDir(), "wifisentinel")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 5\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := VerifyCandidateBinary(context.Background(), slow, "1.0.0")
	if err == nil || !strings.Contains(err.Error(), "no answer within") {
		t.Fatalf("err = %v, want a named timeout", err)
	}
}
