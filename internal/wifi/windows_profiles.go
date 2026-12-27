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
	"time"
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

const exportPrefix = "wifisentinel-profiles-"

// sweepOldExports removes folders a killed run may have left behind.
func sweepOldExports() {
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), exportPrefix+"*"))
	for _, dir := range old {
		if info, err := os.Stat(dir); err == nil && time.Since(info.ModTime()) > time.Minute {
			_ = os.RemoveAll(dir)
		}
	}
}

// exportNetshProfiles returns the saved profiles by name, of one interface or,
// with iface empty, of all. Keys are exported protected (no key=clear) and the
// files are removed right after.
func exportNetshProfiles(ctx context.Context, run netshRunner, iface string) (map[string]netshProfile, error) {
	sweepOldExports()
	dir, err := os.MkdirTemp("", exportPrefix)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	args := []any{"wlan", "export", "profile", ofProfile("folder=", dir)}
	if iface != "" {
		args = append(args, ofDevice("interface=", iface))
	}
	if _, err := run(ctx, args...); err != nil {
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
func netshProfilesFor(ctx context.Context, run netshRunner, ssid, iface string) ([]string, error) {
	profiles, err := exportNetshProfiles(ctx, run, iface)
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
	names, err := netshProfilesFor(ctx, run, ssid, "")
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
	// Read back: success must not depend on netsh's exit code alone.
	after, err := exportNetshProfiles(ctx, run, "")
	if err != nil {
		return fmt.Errorf("set auto-connect for %q: cannot verify: %w", ssid, err)
	}
	for _, name := range names {
		if after[name].Autoconnect != on {
			return fmt.Errorf("set auto-connect for %q: Windows did not keep the change", ssid)
		}
	}
	return nil
}

// setNetshOrder moves the network to a place in the profile order, 1 = first.
func setNetshOrder(ctx context.Context, run netshRunner, ssid, iface string, position int) error {
	if position < 1 {
		return fmt.Errorf("on Windows the value is the place in the network order, 1 = first; got %d", position)
	}
	names, err := netshProfilesFor(ctx, run, ssid, iface)
	if err != nil {
		return err
	}
	// Every profile of the network, together: inserting each at the same place,
	// last one first, never asks for a place past the end.
	for i := len(names) - 1; i >= 0; i-- {
		if out, err := run(ctx, "wlan", "set", "profileorder", ofProfile("name=", names[i]), ofDevice("interface=", iface), "priority="+strconv.Itoa(position)); err != nil {
			return fmt.Errorf("set position of %q (%d of %d saved profiles moved): %w: %s", ssid, len(names)-1-i, len(names), err, tailLine(out))
		}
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
