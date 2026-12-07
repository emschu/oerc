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

package config

import "testing"

func TestAppConfig(t *testing.T) {
	cfg := &AppConfig{}
	if cfg.Verify() == nil {
		t.Fatal("empty config must not be valid")
	}
	cfg.TimeZone = "Europe/Berlin"
	if cfg.Verify() == nil {
		t.Fatal("config without DbType must not be valid")
	}
	cfg.DbType = "postgres"
	if cfg.Verify() == nil {
		t.Fatal("config without ServerHost must not be valid")
	}
	cfg.ServerHost = "127.0.0.1"
	if cfg.Verify() == nil {
		t.Fatal("config without ServerPort must not be valid")
	}
	cfg.ServerPort = 8000
	if cfg.Verify() == nil {
		t.Fatal("config without DbSchema must not be valid")
	}
	cfg.DbSchema = "public"
	if err := cfg.Verify(); err != nil {
		t.Fatalf("config should be valid: %v", err)
	}
}

func TestLoadConfiguration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	demoConfigFile := "../assets/config/.oerc.dist.yaml"
	cfg, found, err := Load(demoConfigFile, false)
	if err != nil || !found || cfg == nil {
		t.Fatalf("expected to load %s: found=%v err=%v", demoConfigFile, found, err)
	}
	_, found, err = Load("sdfsdf", true)
	if err != nil || found {
		t.Fatalf("wrong path must not be found: found=%v err=%v", found, err)
	}
}

func defaultAppConfig() *AppConfig {
	return &AppConfig{
		Debug: true, TimeZone: "Europe/Berlin", DbType: "postgres",
		ServerHost: "127.0.0.1", ServerPort: 8080, DbSchema: "public",
	}
}

func TestTrustedProxiesValidation(t *testing.T) {
	cfg := defaultAppConfig()
	cfg.TrustedProxies = []string{"127.0.0.1", "10.0.0.0/8"}
	if err := cfg.Verify(); err != nil {
		t.Fatalf("valid trusted proxies must be accepted: %v", err)
	}
	cfg.TrustedProxies = []string{"http://proxy.example:3128"}
	if cfg.Verify() == nil {
		t.Fatal("a proxy URL must not be accepted as trusted proxy")
	}
	cfg.TrustedProxies = []string{"10.0.0.0/64"}
	if cfg.Verify() == nil {
		t.Fatal("an invalid CIDR range must not be accepted")
	}
	cfg.TrustedProxies = nil
	if err := cfg.Verify(); err != nil {
		t.Fatalf("empty trusted proxies must be accepted: %v", err)
	}
}
