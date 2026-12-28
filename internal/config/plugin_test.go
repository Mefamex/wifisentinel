package config

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// plugin.yaml offers a subset of the settings: every one must exist and carry
// the built-in default.
func TestPluginSchemaMatchesDefaults(t *testing.T) {
	read := func(path string, into any) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(data, into); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	var plugin struct {
		Schema map[string]struct {
			Default any `yaml:"default"`
		} `yaml:"config_schema"`
	}
	read("../../plugin.yaml", &plugin)
	if len(plugin.Schema) == 0 {
		t.Fatal("plugin.yaml has no config_schema")
	}
	data, err := yaml.Marshal(Default())
	if err != nil {
		t.Fatal(err)
	}
	var defaults map[string]any
	if err := yaml.Unmarshal(data, &defaults); err != nil {
		t.Fatal(err)
	}
	for key, field := range plugin.Schema {
		if !slices.Contains(Keys(), key) {
			t.Errorf("plugin.yaml lists unknown setting %q", key)
		}
		// An argv setting is written as a string; "" is the empty command.
		if list, ok := defaults[key].([]any); ok && len(list) == 0 {
			defaults[key] = ""
		}
		// %#v tells "15" from 15, and a missing default from an empty one.
		if got, want := fmt.Sprintf("%#v", field.Default), fmt.Sprintf("%#v", defaults[key]); got != want {
			t.Errorf("plugin.yaml default of %q = %s, built-in is %s", key, got, want)
		}
	}
}
