package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/emschu/oerc/internal/config"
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
	if err := s.LogEvent(ctx, "a test message", false); err != nil {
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
