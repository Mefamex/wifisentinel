package wifi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func wlanXML(name, ssid, mode string) string {
	return `<?xml version="1.0"?>
<WLANProfile xmlns="http://www.microsoft.com/networking/WLAN/profile/v1">
	<name>` + name + `</name>
	<SSIDConfig><SSID><hex>00</hex><name>` + ssid + `</name></SSID></SSIDConfig>
	<connectionType>ESS</connectionType>
	<connectionMode>` + mode + `</connectionMode>
</WLANProfile>`
}

// fakeNetsh writes the profiles on export and records every other call.
func fakeNetsh(t *testing.T, calls *[]string) netshRunner {
	mode := map[string]string{"Home": "auto", "Home 2": "manual", "Cafe": "auto"}
	return func(_ context.Context, args ...any) (string, error) {
		values := commandValues(args)
		if values[1] == "export" {
			dir := strings.TrimPrefix(values[3], "folder=")
			for file, body := range map[string]string{
				"a.xml": wlanXML("Home", "Home &amp; Co", mode["Home"]),
				"b.xml": wlanXML("Home 2", "Home &amp; Co", mode["Home 2"]),
				"c.xml": wlanXML("Cafe", "Cafe", mode["Cafe"]),
			} {
				if err := os.WriteFile(filepath.Join(dir, "Wi-Fi-"+file), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			return "", nil
		}
		*calls = append(*calls, strings.Join(values, " "))
		if values[2] == "profileparameter" {
			mode[strings.TrimPrefix(values[3], "name=")] = strings.TrimPrefix(values[4], "connectionmode=")
		}
		return "", nil
	}
}

func TestNetshSettings(t *testing.T) {
	ctx := context.Background()
	var calls []string
	run := fakeNetsh(t, &calls)

	if err := setNetshAutoconnect(ctx, run, "Home & Co", false); err != nil {
		t.Fatal(err)
	}
	if err := setNetshOrder(ctx, run, "Cafe", "Wi-Fi", 1); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"wlan set profileparameter name=Home connectionmode=manual",
		"wlan set profileparameter name=Home 2 connectionmode=manual",
		"wlan set profileorder name=Cafe interface=Wi-Fi priority=1",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls:\n%s", strings.Join(calls, "\n"))
	}
	if err := setNetshAutoconnect(ctx, run, "cafe", true); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("other case: err = %v", err)
	}
	if err := setNetshOrder(ctx, run, "Cafe", "Wi-Fi", 0); err == nil || len(calls) != 3 {
		t.Errorf("position 0: err = %v, calls = %d", err, len(calls))
	}

	exported, err := exportNetshProfiles(ctx, run, "")
	if err != nil {
		t.Fatal(err)
	}
	profiles := []SavedProfile{{Name: "Cafe", SSID: "Cafe", Autoconnect: true}, {Name: "Home 2", SSID: "Home 2", Autoconnect: true}}
	applyNetshSettings(profiles, exported)
	if profiles[0].Priority <= profiles[1].Priority || profiles[1].SSID != "Home & Co" || profiles[1].Autoconnect {
		t.Errorf("profiles = %+v", profiles)
	}
}
