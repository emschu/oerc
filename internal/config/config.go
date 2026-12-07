// oerc, alias oer-collector
// Copyright (C) 2021-2026 emschu[aet]mailbox.org
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as
// published by the Free Software Foundation, either version 3 of the
// License, or (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public
// License along with this program.
// If not, see <https://www.gnu.org/licenses/>.

// Package config loads and validates OERC's YAML configuration.
package config

import (
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v2"
)

// AppConfig holds the operator-supplied configuration.
type AppConfig struct {
	Debug                        bool     `yaml:"Debug,omitempty"`
	ProfilingEnabled             bool     `yaml:"ProfilingEnabled,omitempty"`
	ForceUpdate                  bool     `yaml:"ForceUpdate"`
	TimeToRefreshInMinutes       int32    `yaml:"TimeToRefreshInMinutes"`
	DaysInPast                   uint     `yaml:"DaysInPast"`
	DaysInFuture                 uint     `yaml:"DaysInFuture"`
	EnableARD                    bool     `yaml:"EnableARD"`
	EnableZDF                    bool     `yaml:"EnableZDF"`
	EnableORF                    bool     `yaml:"EnableORF"`
	EnableSRF                    bool     `yaml:"EnableSRF"`
	EnableTVShowCollection       bool     `yaml:"EnableTVShowCollection"`
	EnableProgramEntryCollection bool     `yaml:"EnableProgramEntryCollection"`
	ProxyURL                     string   `yaml:"ProxyUrl"`
	ServerHost                   string   `yaml:"ServerHost"`
	ServerPort                   uint16   `yaml:"ServerPort"`
	ClientEnabled                bool     `yaml:"ClientEnabled"`
	TimeZone                     string   `yaml:"TimeZone"`
	DbType                       string   `yaml:"DbType"`
	DbHost                       string   `yaml:"DbHost"`
	DbPort                       uint32   `yaml:"DbPort"`
	DbName                       string   `yaml:"DbName"`
	DbSchema                     string   `yaml:"DbSchema"`
	DbUser                       string   `yaml:"DbUser"`
	DbPassword                   string   `yaml:"DbPassword"`
	DbSSLEnabled                 bool     `yaml:"DbSSLEnabled"`
	SearchKeywords               []string `yaml:"SearchKeywords"`
	SearchSkipChannels           []string `yaml:"SearchSkipChannels"`
	SearchDaysInFuture           uint     `yaml:"SearchDaysInFuture"`
	AccessControlAllowOrigin     string   `yaml:"AccessControlAllowOrigin,omitempty"`
	TrustedProxies               []string `yaml:"TrustedProxies,omitempty"`
}

// Load reads the configuration at path. When path is empty, the default path
// (~/.oerc.yaml) is used. If the file does not exist and allowMissing is true,
// Load returns (nil, false, nil) so the caller can create a default file.
func Load(path string, allowMissing bool) (*AppConfig, bool, error) {
	candidates := []string{}
	if strings.TrimSpace(path) != "" {
		candidates = append(candidates, filepath.Clean(path))
	}
	defaultPath, err := DefaultPath()
	if err != nil {
		return nil, false, err
	}
	candidates = append(candidates, defaultPath)

	for _, candidate := range candidates {
		info, statErr := os.Stat(candidate)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return nil, false, fmt.Errorf("stat configuration %q: %w", candidate, statErr)
		}
		if !info.Mode().IsRegular() {
			return nil, false, fmt.Errorf("configuration path %q is not a regular file", candidate)
		}
		cfg, loadErr := LoadYAML(candidate)
		if loadErr != nil {
			return nil, false, loadErr
		}
		return cfg, true, nil
	}
	if allowMissing {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("no configuration file found (tried: %s)", strings.Join(candidates, ", "))
}

// LoadYAML parses a configuration file with strict field checking.
func LoadYAML(path string) (*AppConfig, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read configuration %q: %w", path, err)
	}
	var cfg AppConfig
	if err := yaml.UnmarshalStrict(content, &cfg); err != nil {
		return nil, fmt.Errorf("parse configuration %q: %w", path, err)
	}
	return &cfg, nil
}

// DefaultPath returns the conventional location of the configuration file.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(filepath.Clean(home), ".oerc.yaml"), nil
}

// Verify checks the configuration and returns a descriptive error on failure.
func (a *AppConfig) Verify() error {
	if _, err := time.LoadLocation(a.TimeZone); err != nil {
		return fmt.Errorf("invalid time zone %q: %w", a.TimeZone, err)
	}
	dbType := strings.ToLower(a.DbType)
	if dbType == "" {
		return fmt.Errorf("invalid empty DbType given in configuration")
	}
	if dbType != "postgres" && dbType != "sqlite" {
		return fmt.Errorf("invalid DbType %q given", a.DbType)
	}
	if net.ParseIP(a.ServerHost) == nil {
		return fmt.Errorf("invalid ServerHost %q provided in configuration", a.ServerHost)
	}
	if a.ServerPort == 0 || a.ServerPort > uint16(math.Pow(2, 16)-2) {
		return fmt.Errorf("invalid port number %d for server provided in configuration", a.ServerPort)
	}
	if dbType != "sqlite" && strings.TrimSpace(a.DbSchema) == "" {
		return fmt.Errorf("invalid empty database schema provided in configuration")
	}
	for _, trustedProxy := range a.TrustedProxies {
		if strings.Contains(trustedProxy, "/") {
			if _, _, err := net.ParseCIDR(trustedProxy); err != nil {
				return fmt.Errorf("invalid trusted proxy %q: must be an IP address or CIDR range", trustedProxy)
			}
		} else if net.ParseIP(trustedProxy) == nil {
			return fmt.Errorf("invalid trusted proxy %q: must be an IP address or CIDR range", trustedProxy)
		}
	}
	return nil
}
