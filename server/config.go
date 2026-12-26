package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"go.yaml.in/yaml/v3"
	"io"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"time"
)

//go:embed example.yaml
var example []byte

type Limits struct {
	Sessions  int           `yaml:"max_sessions_per_device"`
	Channels  int           `yaml:"max_channels_per_session"`
	Mbps      int           `yaml:"bulk_total_mbps"`
	Pending   int           `yaml:"max_pending_handshakes"`
	Handshake time.Duration `yaml:"handshake_timeout"`
	UDP       int           `yaml:"max_udp_sessions_per_device"`
	Idle      time.Duration `yaml:"udp_idle_timeout"`
}
type Service struct {
	ID       string `yaml:"id" json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Protocol string `json:"protocol"`
	Lane     string `json:"lane"`
	Target   string `json:"-"`
	Port     uint16 `yaml:"default_local_port" json:"defaultLocalPort"`
	Policy   string `yaml:"port_policy" json:"portPolicy"`
}
type Config struct {
	Listen   string
	HostKey  string `yaml:"host_key_path"`
	State    Store  `yaml:"state_path"`
	Limits   Limits
	Groups   []PermissionGroup `yaml:"groups,omitempty"`
	Services []Service
	Revision string `yaml:"-"`
}

var idPattern = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,46}[a-z0-9])?$")

func validAddr(addr string) bool {
	a, e := netip.ParseAddrPort(addr)
	return e == nil && a.Addr().Is4() && a.Port() != 0
}
func parseConfig(buf []byte) (*Config, error) {
	c := &Config{}
	dec := yaml.NewDecoder(bytes.NewReader(buf))
	dec.KnownFields(true)
	if e := dec.Decode(c); e != nil {
		return nil, e
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("expected one YAML document")
	}
	l := c.Limits
	if !validAddr(c.Listen) || c.HostKey == "" || c.State == "" || l.Sessions < 1 || l.Sessions > 32 || l.Channels < 1 || l.Channels > 256 || l.Mbps < 1 || l.Mbps > 10000 || l.Pending < 1 || l.Pending > 256 || l.Handshake < time.Second || l.Handshake > time.Minute || l.UDP < 1 || l.UDP > 128 || l.Idle < time.Second || l.Idle > time.Hour || len(c.Services) > 64 {
		return nil, errors.New("invalid endpoint or limits")
	}
	seen := map[string]bool{}
	for _, s := range c.Services {
		a, _ := netip.ParseAddrPort(s.Target)
		if !validAddr(s.Target) || !(a.Addr().IsLoopback() || a.Addr().IsPrivate()) || s.Target == c.Listen || !idPattern.MatchString(s.ID) || seen[s.ID] || s.Name == "" || len(s.Name) > 128 || len(s.Kind) > 48 || s.Port == 0 || !slices.Contains([]string{"game", "voice", "bulk"}, s.Lane) || !slices.Contains([]string{"fixed", "dynamic", "preferred"}, s.Policy) || !(s.Protocol == "tcp" || s.Protocol == "udp" && s.Lane != "bulk") {
			return nil, fmt.Errorf("invalid service %q", s.ID)
		}
		seen[s.ID] = true
	}
	if err := c.checkGroups(); err != nil {
		return nil, err
	}
	c.Revision = digest(buf)
	return c, nil
}
func loadConfig() (*Config, error) {
	b, e := os.ReadFile("config.yaml")
	if e != nil {
		return nil, e
	}
	return parseConfig(b)
}
func (c *Config) visible(d Device) []Service {
	result := []Service{}
	p, ok := c.group(d.Group)
	if ok && p.Enabled {
		for _, app := range c.Services {
			if slices.Contains(p.Apps, app.ID) {
				result = append(result, app)
			}
		}
	}
	return result
}
