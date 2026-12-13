// Package config loads config.yaml and matches image pushes to services.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/distribution/reference"
	"github.com/docker/go-connections/nat"
	"github.com/moby/moby/api/types/network"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Services []Service `yaml:"services"`
}

type Service struct {
	Name       string `yaml:"name"`
	Repository string `yaml:"repository"` // registry host and image path, no tag
	// ImageTags lists the pushed tags that deploy the service, as exact tags or
	// patterns where * stands for any run of characters. Empty means every tag.
	ImageTags   []string `yaml:"image_tags"`
	Ports       []string `yaml:"ports"`
	Environment []string `yaml:"environment"`

	// Image is the old format, read only to explain how to replace it.
	Image string `yaml:"image"`
}

// Same rule Docker applies to container names.
var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]+$|^[a-zA-Z0-9]$`)

// Load reads and validates the config, so mistakes surface at startup
// rather than on the first push.
func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var cfg Config
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if len(cfg.Services) == 0 {
		return nil, fmt.Errorf("%s defines no services", path)
	}
	seen := map[string]bool{}
	for i, s := range cfg.Services {
		if err := s.validate(); err != nil {
			return nil, fmt.Errorf("service %d (%q): %w", i+1, s.Name, err)
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("duplicate service name %q", s.Name)
		}
		seen[s.Name] = true
	}
	return &cfg, nil
}

func (s Service) validate() error {
	if !validName.MatchString(s.Name) {
		return errors.New("name is missing or is not a valid container name")
	}
	if s.Image != "" {
		return errors.New("image is no longer supported: split it into repository (registry host and image path) and image_tags")
	}
	if _, _, err := s.RepositoryParts(); err != nil {
		return err
	}
	for _, t := range s.ImageTags {
		if _, err := path.Match(t, ""); err != nil || t == "" || strings.Contains(t, "/") {
			return fmt.Errorf("image_tags entry %q is not a valid tag or pattern", t)
		}
	}
	if _, _, err := s.PortBindings(); err != nil {
		return err
	}
	for _, e := range s.Environment {
		if key, _, ok := strings.Cut(e, "="); !ok || key == "" {
			return fmt.Errorf("environment entry %q must look like KEY=value", key)
		}
	}
	return nil
}

// RepositoryParts splits the configured repository into registry host and
// image path.
func (s Service) RepositoryParts() (host, repo string, err error) {
	if s.Repository == "" {
		return "", "", errors.New("repository is missing")
	}
	ref, err := reference.ParseNormalizedNamed(s.Repository)
	if err != nil {
		return "", "", fmt.Errorf("repository %q: %w", s.Repository, err)
	}
	if _, ok := ref.(reference.Digested); ok {
		return "", "", fmt.Errorf("repository %q must not contain a digest", s.Repository)
	}
	if _, ok := ref.(reference.Tagged); ok {
		return "", "", fmt.Errorf("repository %q must not contain a tag; list tags under image_tags", s.Repository)
	}
	host, repo = reference.Domain(ref), reference.Path(ref)
	if host == "docker.io" {
		return "", "", fmt.Errorf("repository %q must include the registry host, e.g. myregistry.azurecr.io/app", s.Repository)
	}
	return host, repo, nil
}

// MatchesTag reports whether a push of tag deploys the service.
func (s Service) MatchesTag(tag string) bool {
	if len(s.ImageTags) == 0 {
		return true
	}
	for _, pattern := range s.ImageTags {
		if ok, _ := path.Match(pattern, tag); ok { // patterns checked by Load
			return true
		}
	}
	return false
}

// PortBindings converts the configured ports to the form Docker expects.
func (s Service) PortBindings() (network.PortSet, network.PortMap, error) {
	_, parsed, err := nat.ParsePortSpecs(s.Ports)
	if err != nil {
		return nil, nil, fmt.Errorf("ports: %w", err)
	}
	exposed, bindings := network.PortSet{}, network.PortMap{}
	for p, hostBindings := range parsed {
		port, err := network.ParsePort(string(p))
		if err != nil {
			return nil, nil, fmt.Errorf("ports: %w", err)
		}
		exposed[port] = struct{}{}
		for _, b := range hostBindings {
			var ip netip.Addr
			if b.HostIP != "" {
				if ip, err = netip.ParseAddr(b.HostIP); err != nil {
					return nil, nil, fmt.Errorf("ports: %w", err)
				}
			}
			bindings[port] = append(bindings[port], network.PortBinding{HostIP: ip, HostPort: b.HostPort})
		}
	}
	return exposed, bindings, nil
}

// Service returns the service with the given name.
func (c *Config) Service(name string) (Service, bool) {
	for _, s := range c.Services {
		if s.Name == name {
			return s, true
		}
	}
	return Service{}, false
}

// Match returns the services a pushed tag should be deployed to.
func (c *Config) Match(host, repo, tag string) []Service {
	// Cosign stores signatures as "sha256-<digest>.sig" tags next to the image.
	if tag == "" || strings.HasPrefix(tag, "sha256-") {
		return nil
	}
	var matched []Service
	for _, s := range c.Services {
		h, r, err := s.RepositoryParts()
		if err == nil && strings.EqualFold(h, host) && r == repo && s.MatchesTag(tag) {
			matched = append(matched, s)
		}
	}
	return matched
}
