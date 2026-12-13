package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T, yaml string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

func TestSampleConfigLoads(t *testing.T) {
	cfg, err := Load("../../config/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Services) != 2 {
		t.Fatalf("got %d services, want 2", len(cfg.Services))
	}
}

func TestMatch(t *testing.T) {
	cfg, err := load(t, `
services:
  - {name: latest, repository: reg.azurecr.io/team/app, image_tags: [latest]}
  - {name: twin, repository: reg.azurecr.io/team/app, image_tags: [latest]}
  - {name: v1, repository: reg.azurecr.io/team/app, image_tags: ["v1.*.*", stable]}
  - {name: any, repository: reg.azurecr.io/team/app}
`)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ name, host, repo, tag, want string }{
		{"exact tag", "reg.azurecr.io", "team/app", "latest", "latest,twin,any"},
		{"host is case-insensitive", "REG.azurecr.io", "team/app", "latest", "latest,twin,any"},
		{"pattern", "reg.azurecr.io", "team/app", "v1.2.3", "v1,any"},
		{"second entry", "reg.azurecr.io", "team/app", "stable", "v1,any"},
		{"pattern needs every part", "reg.azurecr.io", "team/app", "v1.2", "any"},
		{"pattern is anchored", "reg.azurecr.io", "team/app", "xv1.2.3", "any"},
		{"other tag", "reg.azurecr.io", "team/app", "v2.0.0", "any"},
		{"other host", "evil.azurecr.io", "team/app", "latest", ""},
		{"other repository", "reg.azurecr.io", "app", "latest", ""},
		{"untagged push", "reg.azurecr.io", "team/app", "", ""},
		{"cosign signature", "reg.azurecr.io", "team/app", "sha256-" + strings.Repeat("a", 64) + ".sig", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var names []string
			for _, s := range cfg.Match(tt.host, tt.repo, tt.tag) {
				names = append(names, s.Name)
			}
			if got := strings.Join(names, ","); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadConfigRejects(t *testing.T) {
	tests := map[string]string{
		"no services":             `services: []`,
		"unknown field":           `services: [{name: a, repository: r.io/a, port: ["1:1"]}]`,
		"missing name":            `services: [{repository: r.io/a}]`,
		"invalid name":            `services: [{name: "a b", repository: r.io/a}]`,
		"duplicate name":          `services: [{name: a, repository: r.io/a}, {name: a, repository: r.io/b}]`,
		"missing repository":      `services: [{name: a}]`,
		"old image field":         `services: [{name: a, image: "r.io/a:latest"}]`,
		"repository without host": `services: [{name: a, repository: app}]`,
		"repository with tag":     `services: [{name: a, repository: "r.io/a:latest"}]`,
		"repository with digest":  `services: [{name: a, repository: "r.io/a@sha256:` + strings.Repeat("a", 64) + `"}]`,
		"bad tag pattern":         `services: [{name: a, repository: r.io/a, image_tags: ["v1.["]}]`,
		"empty tag":               `services: [{name: a, repository: r.io/a, image_tags: [""]}]`,
		"bad port":                `services: [{name: a, repository: r.io/a, ports: ["x:80"]}]`,
		"environment without":     `services: [{name: a, repository: r.io/a, environment: ["FOO"]}]`,
	}
	for name, yaml := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := load(t, yaml); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
