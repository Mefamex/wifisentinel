package cli

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTurkishHelpAnd80RuneLimit(t *testing.T) {
	dir := isolateEnv(t)
	t.Setenv("WIFISENTINEL_LANGUAGE", "tr")

	code, _, errOut := run("help")
	if code != ExitOK {
		t.Fatalf("help code=%d err=%q", code, errOut)
	}
	for _, want := range []string{
		"Hızlı başlangıç:",
		"Günlük kullanım:",
		"Ayarlar:",
		"Tanılama:",
		"Entegrasyon (JSON):",
		"Bu bilgisayarda:",
		"Çıkış kodları:",
		"Ortam değişkenleri: WIFISENTINEL_*",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("Turkish help missing %q\n%s", want, errOut)
		}
	}
	for _, line := range strings.Split(errOut, "\n") {
		if strings.Contains(line, dir) || strings.Contains(line, testRoot) {
			continue
		}
		if n := utf8.RuneCountInString(line); n > 80 {
			t.Errorf("Turkish help line too long (%d runes > 80): %s", n, line)
		}
	}

	// Per-command help in Turkish.
	code, _, errOut = run("help", "run")
	if code != ExitOK {
		t.Fatalf("help run code=%d", code)
	}
	if !strings.Contains(errOut, "kullanım:") || !strings.Contains(errOut, "örnekler:") {
		t.Errorf("help run missing Turkish labels: %q", errOut)
	}
}

func TestTurkishSettingsShowAndPreset(t *testing.T) {
	isolateEnv(t)
	t.Setenv("WIFISENTINEL_LANGUAGE", "tr")

	code, _, errOut := run("settings", "show")
	if code != ExitOK {
		t.Fatalf("settings show code=%d err=%q", code, errOut)
	}
	if !strings.Contains(errOut, "ayar dosyası:") || !strings.Contains(errOut, "(şu an bağlı olunan ağ)") {
		t.Errorf("settings show missing Turkish output: %q", errOut)
	}
	// Config keys must stay English.
	if !strings.Contains(errOut, "interval_sec:") || !strings.Contains(errOut, "language:") {
		t.Errorf("settings show missing English config keys: %q", errOut)
	}

	code, _, errOut = run("settings", "preset", "list")
	if code != ExitOK {
		t.Fatalf("settings preset list code=%d err=%q", code, errOut)
	}
	if !strings.Contains(errOut, "home") || !strings.Contains(errOut, "Tek güvenilir ağ") {
		t.Errorf("settings preset list missing Turkish description: %q", errOut)
	}
}

func TestTurkishStatusHumanVsJSONContract(t *testing.T) {
	isolateEnv(t)
	t.Setenv("WIFISENTINEL_LANGUAGE", "tr")

	code, _, errOut := run("status")
	if code != ExitOK {
		t.Fatalf("status code=%d err=%q", code, errOut)
	}
	for _, want := range []string{"durum", "çalışıyor", "hedef", "(mevcut)"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("status human missing Turkish %q: %q", want, errOut)
		}
	}

	// JSON contract must remain 100% English.
	code, out, _ := run("status", "--json")
	if code != ExitOK {
		t.Fatalf("status --json code=%d", code)
	}
	for _, want := range []string{`"schema_version": 1`, `"running": false`, `"state": "init"`, `"last_check_at"`} {
		if !strings.Contains(out, want) {
			t.Errorf("status --json missing English field %s: %q", want, out)
		}
	}
}

func TestTurkishDoctorPathsUpdateArgsAndConfigErrors(t *testing.T) {
	isolateEnv(t)
	t.Setenv("WIFISENTINEL_LANGUAGE", "tr")

	// paths human vs JSON
	code, _, errOut := run("paths")
	if code != ExitOK || !strings.Contains(errOut, "ayar_dosyası") || !strings.Contains(errOut, "log_klasörü") {
		t.Errorf("paths human TR failed: code=%d err=%q", code, errOut)
	}
	code, out, _ := run("paths", "--json")
	if code != ExitOK || !strings.Contains(out, `"config_file"`) || !strings.Contains(out, `"log_dir"`) {
		t.Errorf("paths --json must stay English: code=%d out=%q", code, out)
	}

	// doctor in Turkish
	_, _, errOut = run("doctor")
	if !strings.Contains(errOut, "[tamam]") && !strings.Contains(errOut, "[uyarı]") && !strings.Contains(errOut, "[hata]") {
		t.Errorf("doctor missing Turkish tags: %q", errOut)
	}
	if !strings.Contains(errOut, "ayar geçerliliği:") {
		t.Errorf("doctor missing Turkish config validity label: %q", errOut)
	}

	// update in Turkish (available + up-to-date + error)
	srvNew := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v99.0.0","html_url":"https://example.com/v99.0.0"}`)
	}))
	defer srvNew.Close()
	t.Setenv("WIFISENTINEL_UPDATE_URL", srvNew.URL)
	code, _, errOut = run("update")
	if code != ExitOK || !strings.Contains(errOut, "Yeni bir sürüm mevcut: v99.0.0") || !strings.Contains(errOut, "İndirme bağlantısı:") {
		t.Errorf("update available TR failed: code=%d err=%q", code, errOut)
	}

	srvSame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v0.0.1","html_url":"https://example.com/v0.0.1"}`)
	}))
	defer srvSame.Close()
	t.Setenv("WIFISENTINEL_UPDATE_URL", srvSame.URL)
	code, _, errOut = run("update")
	if code != ExitOK || !strings.Contains(errOut, "güncel.") {
		t.Errorf("update up-to-date TR failed: code=%d err=%q", code, errOut)
	}

	// args usage error in Turkish
	code, _, errOut = run("run", "--replce")
	if code != ExitUsage || !strings.HasPrefix(errOut, "hata: ") || !strings.Contains(errOut, "bilinmeyen seçenek") {
		t.Errorf("args error TR failed: code=%d err=%q", code, errOut)
	}

	// friendlyConfigError + configProblem in Turkish
	got := friendlyConfigError("/tmp/c.yaml", "parse config /tmp/c.yaml: yaml: unmarshal errors:\n  line 3: field bogus not found in type config.Config")
	if !strings.Contains(got, "hata: ayar dosyası /tmp/c.yaml") || !strings.Contains(got, `satır 3: bilinmeyen ayar "bogus"`) || !strings.Contains(got, "ipucu:") {
		t.Errorf("friendlyConfigError TR failed: %q", got)
	}
	envGot := friendlyConfigError("/tmp/c.yaml", `environment WIFISENTINEL_INTERVAL_SEC: expected integer, got "abc"`)
	if !strings.Contains(envGot, "ipucu: WIFISENTINEL_INTERVAL_SEC değişkenini kaldırın veya bir tam sayı atayın.") {
		t.Errorf("friendlyConfigError env int TR failed: %q", envGot)
	}
	prob := configProblem("/tmp/c.yaml", errors.New("parse config /tmp/c.yaml: line 2: field foo not found in type config.Config"))
	if strings.Contains(prob, "\n") || strings.Contains(prob, "ipucu:") || !strings.Contains(prob, `bilinmeyen ayar "foo"`) {
		t.Errorf("configProblem TR failed: %q", prob)
	}
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	prev, had := os.LookupEnv(key)
	_ = os.Unsetenv(key)
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, prev)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func TestLanguagePrecedenceEnvVsConfig(t *testing.T) {
	dir := isolateEnv(t)
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("language: tr\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("WIFISENTINEL_CONFIG", cfgPath)
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")

	// 1. WIFISENTINEL_LANGUAGE=en overrides config.yaml language: tr.
	t.Setenv("WIFISENTINEL_LANGUAGE", "en")
	code, _, errOut := run("help")
	if code != ExitOK || !strings.Contains(errOut, "Quick start:") {
		t.Fatalf("env=en should override config=tr: code=%d err=%q", code, errOut)
	}

	// 2. Unsetting WIFISENTINEL_LANGUAGE lets config.yaml language: tr override English OS locale.
	unsetEnv(t, "WIFISENTINEL_LANGUAGE")
	code, _, errOut = run("help")
	if code != ExitOK || !strings.Contains(errOut, "Hızlı başlangıç:") {
		t.Fatalf("config=tr should take effect when env unset: code=%d err=%q", code, errOut)
	}
}
