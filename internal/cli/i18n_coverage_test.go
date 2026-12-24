package cli

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/i18n"
)

// TestAllConfigErrorsTranslatedToTurkish exercises every validation, Set,
// ApplyEnv, ApplyPreset, WriteTemplate, and PermissionWarning error from
// package config and verifies that translateConfigErr produces Turkish output
// with no leftover English fragments.
func TestAllConfigErrorsTranslatedToTurkish(t *testing.T) {
	trCat := i18n.For(i18n.LangTR)
	enCat := i18n.For(i18n.LangEN)

	englishLeaks := []string{
		"invalid configuration",
		"must be between",
		"must be at least",
		"must be one of",
		"must contain at least",
		"is not a valid",
		"must be at most",
		"must be valid UTF-8",
		"must not contain control characters",
		"expected integer",
		"expected boolean",
		"unknown setting",
		"unknown preset",
		"empty config path",
		"config already exists",
		"readable by other users",
		"environment WIFISENTINEL_",
	}

	assertTranslated := func(t *testing.T, name, raw string) {
		t.Helper()
		trOut := translateConfigErr(trCat, raw)
		enOut := translateConfigErr(enCat, raw)
		if trOut == raw || trOut == enOut {
			t.Errorf("%s: not translated to Turkish:\n  raw=%q\n  tr =%q", name, raw, trOut)
		}
		for _, leak := range englishLeaks {
			if strings.Contains(trOut, leak) {
				t.Errorf("%s: Turkish output still contains English %q: %q", name, leak, trOut)
			}
		}
	}

	// 1. config.Validate() problems.
	badCfg := config.Default()
	badCfg.SSID = strings.Repeat("a", 33)
	badCfg.Device = "wlan0\x00"
	badCfg.IntervalSec = 0
	badCfg.LogMaxBytes = 100
	badCfg.LogMaxTotalBytes = 100
	badCfg.LogLevel = "trace"
	badCfg.Language = "de"
	badCfg.Probes = nil
	badCfg.ExcludeSSIDs = []string{strings.Repeat("x", 65)}
	if err := badCfg.Validate(); err == nil {
		t.Fatal("expected ValidationError for badCfg")
	} else {
		assertTranslated(t, "Validate(multi)", err.Error())
	}

	badUTF8 := config.Default()
	badUTF8.SSID = string([]byte{0xff, 0xfe})
	if err := badUTF8.Validate(); err == nil {
		t.Fatal("expected ValidationError for invalid UTF-8 SSID")
	} else {
		assertTranslated(t, "Validate(utf8_ssid)", err.Error())
	}

	badCtrlSSID := config.Default()
	badCtrlSSID.SSID = "bad\nssid"
	if err := badCtrlSSID.Validate(); err == nil {
		t.Fatal("expected ValidationError for control-char SSID")
	} else {
		assertTranslated(t, "Validate(ctrl_ssid)", err.Error())
	}

	badProbe := config.Default()
	badProbe.Probes = []string{"ftp://example.com"}
	if err := badProbe.Validate(); err == nil {
		t.Fatal("expected ValidationError for bad probe URL")
	} else {
		assertTranslated(t, "Validate(probe_url)", err.Error())
	}

	// 2. config.Set() errors.
	cfg := config.Default()
	for _, tc := range []struct {
		name, k, v string
	}{
		{"Set(int)", "interval_sec", "x"},
		{"Set(int64)", "log_max_bytes", "nope"},
		{"Set(bool)", "failover_enabled", "maybe"},
		{"Set(unknown)", "does_not_exist", "1"},
	} {
		if err := config.Set(&cfg, tc.k, tc.v); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		} else {
			assertTranslated(t, tc.name, err.Error())
		}
	}

	// 3. config.ApplyEnv() errors.
	t.Run("ApplyEnv(int)", func(t *testing.T) {
		t.Setenv("WIFISENTINEL_INTERVAL_SEC", "abc")
		c := config.Default()
		if err := config.ApplyEnv(&c); err == nil {
			t.Fatal("expected ApplyEnv int error")
		} else {
			assertTranslated(t, "ApplyEnv(int)", err.Error())
			friendly := friendlyConfigErrorCat(trCat, "/tmp/c.yaml", err.Error())
			if strings.Contains(friendly, "expected integer") || strings.Contains(friendly, "environment ") {
				t.Errorf("friendlyConfigErrorCat(env int) leaked English: %q", friendly)
			}
		}
	})
	t.Run("ApplyEnv(bool)", func(t *testing.T) {
		t.Setenv("WIFISENTINEL_FAILOVER_ENABLED", "maybe")
		c := config.Default()
		if err := config.ApplyEnv(&c); err == nil {
			t.Fatal("expected ApplyEnv bool error")
		} else {
			assertTranslated(t, "ApplyEnv(bool)", err.Error())
		}
	})

	// 4. config.ApplyPreset() error.
	if err := config.ApplyPreset(&cfg, "unknown_preset"); err == nil {
		t.Fatal("expected ApplyPreset error")
	} else {
		assertTranslated(t, "ApplyPreset(unknown)", err.Error())
	}

	// 5. config.WriteTemplate() errors.
	if err := config.WriteTemplate("", cfg, false); err == nil {
		t.Fatal("expected WriteTemplate empty path error")
	} else {
		assertTranslated(t, "WriteTemplate(empty)", err.Error())
	}
	existing := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(existing, []byte("interval_sec: 15\n"), 0o600); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	if err := config.WriteTemplate(existing, cfg, false); err == nil {
		t.Fatal("expected WriteTemplate already exists error")
	} else {
		assertTranslated(t, "WriteTemplate(exists)", err.Error())
	}

	// 6. config.PermissionWarning() on Unix.
	if runtime.GOOS != "windows" {
		loose := filepath.Join(t.TempDir(), "loose.yaml")
		if err := os.WriteFile(loose, []byte("interval_sec: 15\n"), 0o644); err != nil {
			t.Fatalf("write loose: %v", err)
		}
		if err := os.Chmod(loose, 0o644); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		if warn := config.PermissionWarning(loose); warn == "" {
			t.Fatal("expected PermissionWarning for 0644 file")
		} else {
			assertTranslated(t, "PermissionWarning", warn)
		}
	}
}

// TestConfigValidationASTCoverage scans internal/config/config.go for every
// validation problem format string in Config.Validate(), validSSID(), and
// validPlain() so that adding a new validation error without adding a Turkish
// translation rule in config_load.go fails CI immediately.
func TestConfigValidationASTCoverage(t *testing.T) {
	trCat := i18n.For(i18n.LangTR)
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	cfgGo := filepath.Join(filepath.Dir(thisFile), "..", "config", "config.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, cfgGo, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", cfgGo, err)
	}

	var formats []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			if fn.Name == "add" {
				if s, ok := astStringLit(call.Args[0]); ok && s != "%v" && s != "ssid: %v" {
					formats = append(formats, s)
				}
			}
		case *ast.SelectorExpr:
			if (fn.Sel.Name == "Errorf" || fn.Sel.Name == "New") && len(call.Args) > 0 {
				if s, ok := astStringLit(call.Args[0]); ok {
					// Skip LoadFile parse/read wrappers handled separately.
					if !strings.HasPrefix(s, "parse config ") && !strings.HasPrefix(s, "read config ") {
						formats = append(formats, s)
					}
				}
			}
		}
		return true
	})

	if len(formats) < 8 {
		t.Fatalf("AST scan found only %d config validation format strings", len(formats))
	}

	// Render a concrete sample for each format string and ensure translateConfigProblem translates it.
	for _, fm := range formats {
		sample := instantiateFormat(fm)
		if fm == "must be at most 32 bytes" || fm == "must be valid UTF-8" {
			sample = "ssid: " + sample
		}
		trOut := translateConfigProblem(trCat, sample)
		if trOut == sample {
			t.Errorf("config validation format %q (sample %q) is not translated by translateConfigProblem", fm, sample)
		}
	}
}

func astStringLit(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func instantiateFormat(fm string) string {
	var args []any
	for i := 0; i < len(fm)-1; i++ {
		if fm[i] != '%' {
			continue
		}
		switch fm[i+1] {
		case '%':
			i++
		case 's':
			args = append(args, "field_x")
		case 'd':
			args = append(args, 42)
		case 'q':
			args = append(args, "bad")
		}
	}
	if len(args) == 0 {
		return fm
	}
	return fmt.Sprintf(fm, args...)
}
