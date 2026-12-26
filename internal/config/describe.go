package config

import (
	"reflect"
	"strings"
)

// intRanges is the allowed range of each number setting. Validate and
// Describe both read it, so the two cannot disagree.
var intRanges = map[string]struct{ min, max int }{
	"interval_sec":              {1, 86400},
	"connect_timeout_sec":       {5, 600},
	"dns_timeout_sec":           {1, 30},
	"http_timeout_sec":          {1, 60},
	"keepalive_sec":             {0, 3600},
	"offline_limit":             {1, 100},
	"max_recovery_attempts":     {0, 50},
	"radio_after":               {1, 100},
	"max_backoff_sec":           {5, 3600},
	"slow_retry_sec":            {60, 86400},
	"rssi_warn_dbm":             {-100, -20},
	"portal_grace_sec":          {30, 600},
	"cooldown_sec":              {0, 86400},
	"failback_stable_polls":     {1, 100},
	"failback_min_sec":          {30, 86400},
	"log_max_files":             {2, 10000},
	"max_actions_per_hour":      {1, 1000},
	"max_radio_cycles_per_hour": {1, 100},
}

// KeyInfo describes one setting for programs that build a settings form.
type KeyInfo struct {
	Key         string   `json:"key"`
	Type        string   `json:"type"` // string, int, bool or list
	Default     any      `json:"default"`
	Min         *int     `json:"min,omitempty"`
	Max         *int     `json:"max,omitempty"`
	Values      []string `json:"values,omitempty"`
	RunsCommand bool     `json:"runs_command,omitempty"` // the value is executed
}

// Describe returns every setting of Keys(), in that order.
func Describe() []KeyInfo {
	def := reflect.ValueOf(Default())
	byTag := map[string]reflect.Value{}
	for i := 0; i < def.NumField(); i++ {
		tag, _, _ := strings.Cut(def.Type().Field(i).Tag.Get("json"), ",")
		byTag[tag] = def.Field(i)
	}
	out := make([]KeyInfo, 0, len(Keys()))
	for _, key := range Keys() {
		field := byTag[key]
		info := KeyInfo{Key: key, Default: field.Interface()}
		switch field.Kind() {
		case reflect.Bool:
			info.Type = "bool"
		case reflect.Int, reflect.Int64:
			info.Type = "int"
		case reflect.Slice:
			info.Type = "list"
		default:
			info.Type = "string"
		}
		if lim, ok := intRanges[key]; ok {
			info.Min, info.Max = &lim.min, &lim.max
		}
		switch key {
		case "log_max_bytes", "log_max_total_bytes":
			min := 4096
			info.Min = &min
		case "log_level":
			info.Values = []string{"debug", "info", "warn", "error"}
		case "language":
			info.Values = []string{"auto", "en", "tr"}
		case "portal_helper_status_cmd":
			info.RunsCommand = true
		}
		out = append(out, info)
	}
	return out
}
