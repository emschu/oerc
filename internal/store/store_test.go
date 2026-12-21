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

package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	cfg := config.AppConfig{
		DbType: "sqlite", DbHost: filepath.Join(t.TempDir(), "test.sqlite"),
		TimeZone: "UTC", ServerHost: "127.0.0.1", ServerPort: 8080,
	}
	s, err := Open(cfg)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate test store: %v", err)
	}
	return s
}

func TestMigrateSeedsChannelCatalog(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	channels, err := s.GetChannels(ctx)
	if err != nil {
		t.Fatalf("get channels: %v", err)
	}
	if len(*channels) != 27 {
		t.Fatalf("expected 27 channels, got %d", len(*channels))
	}
	families, err := s.GetChannelFamilies(ctx)
	if err != nil {
		t.Fatalf("get channel families: %v", err)
	}
	if len(*families) != 4 {
		t.Fatalf("expected 4 channel families, got %d", len(*families))
	}
}

func TestSettings(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	setting := s.GetSetting(ctx, SettingKeyRequestsTotal)
	if setting == nil || setting.Value != "0" {
		t.Fatalf("expected default setting value 0, got %+v", setting)
	}
	if err := s.SetSetting(ctx, SettingKeyRequestsTotal, "42"); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	if got := s.GetSetting(ctx, SettingKeyRequestsTotal); got.Value != "42" {
		t.Fatalf("expected 42, got %s", got.Value)
	}
}

func TestEventLogAndClear(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.AppendEvent(ctx, logging.Event{Level: "info", Component: "fetch", Source: "ARD", RunID: "run-1", Message: "a test message"}); err != nil {
		t.Fatalf("log event: %v", err)
	}
	var count int64
	if err := s.DB.WithContext(ctx).Model(&model.LogEntry{}).Count(&count).Error; err != nil {
		t.Fatalf("count events: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected one event, got %d", count)
	}
	if err := s.ClearLogs(ctx); err != nil {
		t.Fatalf("clear logs: %v", err)
	}
	if err := s.DB.WithContext(ctx).Model(&model.LogEntry{}).Count(&count).Error; err != nil {
		t.Fatalf("count events after clear: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no events after clear, got %d", count)
	}
}

func TestStatusView(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.SetupMaterializedView(ctx); err != nil {
		t.Fatalf("setup status view: %v", err)
	}
	info, err := s.ReadStatusInfo(ctx)
	if err != nil {
		t.Fatalf("read status view: %v", err)
	}
	if info.ChannelCount != 27 {
		t.Fatalf("expected 27 channels in status view, got %d", info.ChannelCount)
	}
}

func TestStatusViewName(t *testing.T) {
	postgres := &Store{Config: config.AppConfig{DbType: "Postgres", DbSchema: "oerc"}}
	if got := postgres.StatusViewName(); got != "oerc.status_info" {
		t.Fatalf("postgres view must be schema-qualified, got %q", got)
	}
	sqliteStore := &Store{Config: config.AppConfig{DbType: "sqlite"}}
	if got := sqliteStore.StatusViewName(); got != "status_info" {
		t.Fatalf("sqlite view must not be qualified, got %q", got)
	}
}
