package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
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
	return writeAtomic(path, []byte(strings.Join(lines, "\n")), 0o600)
}

// MovePriority inserts ssid at the requested 1-based position in the priority
// list and writes it back to the config file.
func MovePriority(path, ssid string, position int) error {
	cfg, _, err := LoadFile(path)
	if err != nil {
		return err
	}
	if position < 1 {
		position = 1
	}
	list := make([]string, 0, len(cfg.Priority)+1)
	for _, item := range cfg.Priority {
		if !strings.EqualFold(item, ssid) {
			list = append(list, item)
		}
	}
	if position > len(list)+1 {
		position = len(list) + 1
	}
	list = append(list, "")
	copy(list[position:], list[position-1:])
	list[position-1] = ssid
	return SetListKey(path, "priority", list)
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
