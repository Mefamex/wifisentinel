package config

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// SetListKey updates a top-level list key while preserving the rest of the
// file (including comments). It is used by `priority set`.
func SetListKey(path, key string, values []string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	lines := strings.Split(string(data), "\n")
	replacement := key + ":" + yamlListInline(values)
	found := false
	for i, line := range lines {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		if strings.HasPrefix(line, key+":") {
			end := i + 1
			// A [ ... ] list can go on over several lines.
			if value := strings.TrimSpace(line[len(key)+1:]); strings.HasPrefix(value, "[") && !strings.Contains(value, "]") {
				for end < len(lines) && !strings.Contains(lines[end], "]") {
					end++
				}
				end = min(end+1, len(lines))
			}
			for end < len(lines) {
				trimmed := strings.TrimSpace(lines[end])
				if strings.HasPrefix(trimmed, "-") {
					end++
					continue
				}
				if trimmed == "" || strings.HasPrefix(trimmed, "#") {
					j := end + 1
					for j < len(lines) {
						jt := strings.TrimSpace(lines[j])
						if jt == "" || strings.HasPrefix(jt, "#") {
							j++
							continue
						}
						break
					}
					if j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j]), "-") {
						end = j + 1
						continue
					}
				}
				break
			}
			updated := make([]string, 0, len(lines)-(end-i)+1)
			updated = append(updated, lines[:i]...)
			updated = append(updated, replacement)
			updated = append(updated, lines[end:]...)
			lines = updated
			found = true
			break
		}
	}
	if !found {
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
		lines = append(lines, replacement)
	}
	out := []byte(strings.Join(lines, "\n"))
	// Never leave a file behind that cannot be read again.
	var doc yaml.Node
	if err := yaml.Unmarshal(out, &doc); err != nil {
		return fmt.Errorf("edit config %s: %w", path, err)
	}
	return writeAtomic(path, out, 0o600)
}

// MovePriority puts ssid at the 1-based position of the priority list in the
// config file; positions past the end mean last. Position 0 removes it. It
// returns the new list.
func MovePriority(path, ssid string, position int) ([]string, error) {
	cfg, _, err := loadFile(path, func(*Config) error { return nil })
	if err != nil {
		return nil, err
	}
	list := make([]string, 0, len(cfg.Priority)+1)
	for _, item := range cfg.Priority {
		if !strings.EqualFold(item, ssid) {
			list = append(list, item)
		}
	}
	if position > 0 {
		list = slices.Insert(list, min(position-1, len(list)), ssid)
	}
	cfg.Priority = list
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return list, Save(path, cfg)
	}
	return list, SetListKey(path, "priority", list)
}

// FormatValue renders a scalar for `config show`.
func FormatValue(v any) string {
	switch x := v.(type) {
	case string:
		return strconv.Quote(x)
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case []string:
		if len(x) == 0 {
			return "[]"
		}
		return "[" + strings.Join(x, ", ") + "]"
	default:
		return fmt.Sprint(v)
	}
}
