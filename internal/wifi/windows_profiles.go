package wifi

// Saved-profile settings through netsh. No build tag, so that it is tested on
// every system; only the Windows adapter calls it.

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
)

type netshRunner func(ctx context.Context, args ...any) (string, error)

type netshProfile struct {
	Name        string
	SSID        string
	Autoconnect bool
}

// parseWlanProfileXML reads an exported profile. The XML does not depend on the
// Windows display language, unlike `netsh wlan show profile`.
func parseWlanProfileXML(data []byte) (netshProfile, bool) {
	var doc struct {
		Name string `xml:"name"`
		SSID string `xml:"SSIDConfig>SSID>name"`
		Mode string `xml:"connectionMode"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil || doc.Name == "" {
		return netshProfile{}, false
	}
	if doc.SSID == "" {
		doc.SSID = doc.Name
	}
	return netshProfile{Name: doc.Name, SSID: doc.SSID, Autoconnect: doc.Mode != "manual"}, true
}

// exportNetshProfiles returns the saved profiles by name. Keys are exported
// protected (no key=clear) and the files are removed right after.
func exportNetshProfiles(ctx context.Context, run netshRunner) (map[string]netshProfile, error) {
	dir, err := os.MkdirTemp("", "wifisentinel-profiles-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if _, err := run(ctx, "wlan", "export", "profile", ofProfile("folder=", dir)); err != nil {
		return nil, fmt.Errorf("netsh wlan export profile: %w", err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.xml"))
	if err != nil {
		return nil, err
	}
	profiles := map[string]netshProfile{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if p, ok := parseWlanProfileXML(data); ok {
			profiles[p.Name] = p
		}
	}
	if len(profiles) == 0 {
		return nil, errors.New("netsh wlan export profile: no readable profile")
	}
	return profiles, nil
}

// netshProfilesFor returns the names of every profile of the network.
func netshProfilesFor(ctx context.Context, run netshRunner, ssid string) ([]string, error) {
	profiles, err := exportNetshProfiles(ctx, run)
	if err != nil {
		return nil, err
	}
	var names []string
	for name, p := range profiles {
		if p.SSID == ssid {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrProfileNotFound, ssid)
	}
	slices.Sort(names)
	return names, nil
}

func setNetshAutoconnect(ctx context.Context, run netshRunner, ssid string, on bool) error {
	names, err := netshProfilesFor(ctx, run, ssid)
	if err != nil {
		return err
	}
	mode := "connectionmode=manual"
	if on {
		mode = "connectionmode=auto"
	}
	for done, name := range names {
		if out, err := run(ctx, "wlan", "set", "profileparameter", ofProfile("name=", name), mode); err != nil {
			return fmt.Errorf("set auto-connect for %q (%d of %d saved profiles changed): %w: %s", ssid, done, len(names), err, tailLine(out))
		}
	}
	return nil
}

// setNetshOrder moves the network to a place in the profile order, 1 = first.
func setNetshOrder(ctx context.Context, run netshRunner, ssid, iface string, position int) error {
	if position < 1 {
		return fmt.Errorf("on Windows the value is the place in the network order, 1 = first; got %d", position)
	}
	names, err := netshProfilesFor(ctx, run, ssid)
	if err != nil {
		return err
	}
	if out, err := run(ctx, "wlan", "set", "profileorder", ofProfile("name=", names[0]), ofDevice("interface=", iface), "priority="+strconv.Itoa(position)); err != nil {
		return fmt.Errorf("set position of %q: %w: %s", ssid, err, tailLine(out))
	}
	return nil
}

// applyNetshSettings fills in what `netsh wlan show profiles` does not say. Its
// order is the preference order, so earlier profiles get a higher priority.
func applyNetshSettings(profiles []SavedProfile, exported map[string]netshProfile) {
	for i := range profiles {
		profiles[i].Priority = len(profiles) - i
		if p, ok := exported[profiles[i].Name]; ok {
			profiles[i].SSID = p.SSID
			profiles[i].Autoconnect = p.Autoconnect
		}
	}
}
