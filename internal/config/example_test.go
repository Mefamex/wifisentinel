package config

import (
	"os"
	"regexp"
	"testing"
)

// The tracked example documents every setting, with a value that loads.
func TestExampleConfigListsEveryKey(t *testing.T) {
	const path = "../../config.example.yaml"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range Keys() {
		if !regexp.MustCompile(`(?m)^` + key + `:`).Match(data) {
			t.Errorf("config.example.yaml has no %q", key)
		}
	}
	if _, _, err := loadFile(path, func(*Config) error { return nil }); err != nil {
		t.Errorf("config.example.yaml does not load: %v", err)
	}
}
