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

package overlap

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/model"
	"github.com/emschu/oerc/internal/store"
)

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	cfg := config.AppConfig{
		DbType: "sqlite", DbHost: filepath.Join(t.TempDir(), "test.sqlite"),
		TimeZone: "UTC", ServerHost: "127.0.0.1", ServerPort: 8080,
	}
	s, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate store: %v", err)
	}
	return s
}

func createTestEntry(t *testing.T, s *store.Store, channel *model.Channel, start time.Time, duration time.Duration) *model.ProgramEntry {
	t.Helper()
	end := start.Add(duration)
	entry := model.ProgramEntry{
		ManagedRecord: model.ManagedRecord{
			Title: "overlap test entry",
			Hash:  model.BuildHash([]string{channel.Hash, start.Format(time.RFC3339Nano), duration.String()}),
		},
		StartDateTime: &start, EndDateTime: &end, ChannelID: channel.ID,
	}
	if err := s.DB.Create(&entry).Error; err != nil {
		t.Fatalf("create test program item: %v", err)
	}
	return &entry
}

func firstChannel(t *testing.T, s *store.Store) model.Channel {
	t.Helper()
	channels, err := s.GetChannels(context.Background())
	if err != nil || len(*channels) == 0 {
		t.Fatalf("no channels present after setup: %v", err)
	}
	return (*channels)[0]
}

func TestHandleOverlapsByDayStoresAndClearsCollisions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	cfg := s.Config
	channel := firstChannel(t, s)
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)

	first := createTestEntry(t, s, &channel, day.Add(20*time.Hour), time.Hour)
	second := createTestEntry(t, s, &channel, day.Add(20*time.Hour+30*time.Minute), time.Hour)
	unrelated := createTestEntry(t, s, &channel, day.Add(6*time.Hour), time.Hour)

	var wg sync.WaitGroup
	wg.Add(1)
	handleOverlapsByDay(ctx, s, cfg, &wg, &channel, day)
	wg.Wait()

	var deprecated model.ProgramEntry
	s.DB.Preload("CollisionEntries").First(&deprecated, first.ID)
	if !deprecated.IsDeprecated {
		t.Fatal("the overlapping item must be deprecated")
	}
	if len(deprecated.CollisionEntries) != 1 || deprecated.CollisionEntries[0].ID != second.ID {
		t.Fatalf("expected one collision entry, got %+v", deprecated.CollisionEntries)
	}
	var unrelatedEntry model.ProgramEntry
	s.DB.First(&unrelatedEntry, unrelated.ID)
	if unrelatedEntry.IsDeprecated {
		t.Fatal("the non-overlapping item must not be deprecated")
	}

	if err := s.DB.Model(&model.ProgramEntry{}).Where("id = ?", second.ID).
		Update("start_date_time", day.Add(22*time.Hour+30*time.Minute)).Error; err != nil {
		t.Fatalf("move overlapping item: %v", err)
	}
	wg.Add(1)
	handleOverlapsByDay(ctx, s, cfg, &wg, &channel, day)
	wg.Wait()

	s.DB.Preload("CollisionEntries").First(&deprecated, first.ID)
	if deprecated.IsDeprecated {
		t.Fatal("deprecation status must be cleared when the overlap disappears")
	}
	if len(deprecated.CollisionEntries) != 0 {
		t.Fatalf("stale collision entries must be removed, got %+v", deprecated.CollisionEntries)
	}
}

func TestClearDeprecationsResetsCollisionCheck(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	channel := firstChannel(t, s)
	now := time.Now().Truncate(time.Second)
	entry := createTestEntry(t, s, &channel, now, time.Hour)
	lastCheck := now.Add(-time.Hour)
	if err := s.DB.Model(&model.ProgramEntry{}).Where("id = ?", entry.ID).
		Updates(map[string]any{"is_deprecated": true, "last_collision_check": &lastCheck}).Error; err != nil {
		t.Fatalf("deprecate test item: %v", err)
	}
	if err := s.ClearDeprecations(ctx); err != nil {
		t.Fatalf("clear deprecations: %v", err)
	}
	var cleared model.ProgramEntry
	s.DB.First(&cleared, entry.ID)
	if cleared.IsDeprecated || cleared.LastCollisionCheck != nil {
		t.Fatalf("deprecation state must be reset, got %+v", cleared)
	}
}

func TestHandleOverlapsByDayKeepsCollisionsWhenQueryFails(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	channel := firstChannel(t, s)
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	first := createTestEntry(t, s, &channel, day.Add(20*time.Hour), time.Hour)
	createTestEntry(t, s, &channel, day.Add(20*time.Hour+30*time.Minute), time.Hour)

	var wg sync.WaitGroup
	wg.Add(1)
	handleOverlapsByDay(ctx, s, s.Config, &wg, &channel, day)
	wg.Wait()

	// an unsupported database type makes the overlap query fail
	broken := s.Config
	broken.DbType = "unsupported"
	wg.Add(1)
	handleOverlapsByDay(ctx, s, broken, &wg, &channel, day)
	wg.Wait()

	var entry model.ProgramEntry
	s.DB.Preload("CollisionEntries").First(&entry, first.ID)
	if !entry.IsDeprecated || len(entry.CollisionEntries) != 1 {
		t.Fatalf("collisions must survive a failed overlap query, got deprecated=%t collisions=%d",
			entry.IsDeprecated, len(entry.CollisionEntries))
	}
}
