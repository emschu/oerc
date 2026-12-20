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

// Package overlap detects and stores overlaps between program items.
package overlap

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/fetch"
	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
	"github.com/emschu/oerc/internal/store"
)

// FindOverlaps processes the same window as a fetch run.
func FindOverlaps(ctx context.Context, s *store.Store, cfg config.AppConfig, window fetch.Window) error {
	started := time.Now()
	channels, err := s.GetChannels(ctx)
	if err != nil {
		return fmt.Errorf("fetch channels for overlap processing: %w", err)
	}
	days := *window.Dates()
	includedChannels := make([]model.Channel, 0, len(*channels))
	for _, channel := range *channels {
		if !isSourceExcluded(cfg, channel.ChannelFamily.Title) {
			includedChannels = append(includedChannels, channel)
		}
	}
	logging.From(ctx).Info(ctx, fmt.Sprintf("Checking overlaps for %d channels over %d days", len(includedChannels), len(days)))
	var wg sync.WaitGroup
	for i := range includedChannels {
		channel := &includedChannels[i]
		for _, day := range days {
			wg.Add(1)
			go handleOverlapsByDay(ctx, s, cfg, &wg, channel, day)
		}
	}
	wg.Wait()
	logging.From(ctx).Info(ctx, fmt.Sprintf("Overlap check finished in %s", time.Since(started).Round(time.Millisecond)))
	return nil
}

// FindOverlapsGlobal recalculates all overlaps in the database.
func FindOverlapsGlobal(ctx context.Context, s *store.Store, cfg config.AppConfig) error {
	if err := s.SetupMaterializedView(ctx); err != nil {
		return err
	}
	info, err := s.ReadStatusInfo(ctx)
	if err != nil {
		return err
	}
	if info.DataStartTime == "" || info.DataEndTime == "" {
		return nil
	}
	location, err := time.LoadLocation(cfg.TimeZone)
	if err != nil {
		return fmt.Errorf("load time zone: %w", err)
	}
	start, failed := model.ParseDate(info.DataStartTime, location)
	if failed {
		return fmt.Errorf("parse status view start time %q", info.DataStartTime)
	}
	end, failed := model.ParseDate(info.DataEndTime, location)
	if failed {
		return fmt.Errorf("parse status view end time %q", info.DataEndTime)
	}
	window := fetch.NewSpecificWindow(start.Add(-24*time.Hour), end.Add(24*time.Hour))
	return FindOverlaps(ctx, s, cfg, window)
}

func isSourceExcluded(cfg config.AppConfig, source string) bool {
	switch source {
	case "ARD":
		return !cfg.EnableARD
	case "ZDF":
		return !cfg.EnableZDF
	case "ORF":
		return !cfg.EnableORF
	case "SRF":
		return !cfg.EnableSRF
	}
	return false
}

func handleOverlapsByDay(ctx context.Context, s *store.Store, cfg config.AppConfig, wg *sync.WaitGroup, channel *model.Channel, day time.Time) {
	defer wg.Done()
	db := s.DB.WithContext(ctx)
	collisionMap, err := findOverlaps(cfg, db, channel, day)
	if err != nil {
		// Do not touch the stored collisions: an empty result caused by a failed
		// query must not be mistaken for "no collisions".
		logging.From(ctx).Error(ctx, fmt.Sprintf("Error executing overlap query for channel %d on %s: %v", channel.ID, day.Format("2006-01-02"), err))
		return
	}
	clearStaleCollisions(ctx, cfg, db, channel, day, collisionMap)
	if len(*collisionMap) == 0 {
		return
	}
	overlapIDs := storeCollisions(ctx, db, collisionMap)
	logging.From(ctx).Debug(ctx, fmt.Sprintf("Processing %d program item collisions of channel %q on %s",
		len(overlapIDs), channel.Title, day.Format("2006-01-02")))
	for id := range *collisionMap {
		processOverlaps(ctx, cfg, db, id)
	}
}

func clearStaleCollisions(ctx context.Context, cfg config.AppConfig, db *gorm.DB, channel *model.Channel, day time.Time, current *map[uint][]uint) {
	startOfDay := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	endOfDay := time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, day.Location())
	var entries []model.ProgramEntry
	result := db.Model(&model.ProgramEntry{}).
		Where("channel_id = ? AND start_date_time BETWEEN ? AND ?", channel.ID, startOfDay, endOfDay).
		Preload("CollisionEntries").Find(&entries)
	if result.Error != nil {
		logging.From(ctx).Error(ctx, fmt.Sprintf("Error fetching program items of channel %d on %s: %v", channel.ID, day.Format("2006-01-02"), result.Error))
		return
	}
	for i := range entries {
		entry := &entries[i]
		if _, ok := (*current)[entry.ID]; ok {
			continue
		}
		if len(entry.CollisionEntries) > 0 {
			if err := db.Model(entry).Association("CollisionEntries").Clear(); err != nil {
				logging.From(ctx).Error(ctx, fmt.Sprintf("Error clearing collision entries of program item #%d: %v", entry.ID, err))
				continue
			}
		}
		if entry.IsDeprecated {
			if err := db.Model(entry).Updates(map[string]any{"is_deprecated": false, "last_collision_check": time.Now()}).Error; err != nil {
				logging.From(ctx).Error(ctx, fmt.Sprintf("Error clearing deprecation status of program item #%d: %v", entry.ID, err))
			}
		}
	}
}

func processOverlaps(ctx context.Context, cfg config.AppConfig, db *gorm.DB, id uint) {
	var entry model.ProgramEntry
	_ = db.Model(&model.ProgramEntry{}).Preload("CollisionEntries").Preload("Channel").Find(&entry, id)
	if entry.ID == 0 || len(entry.CollisionEntries) == 0 {
		return
	}
	entry.IsDeprecated = true
	now := time.Now()
	entry.LastCollisionCheck = &now
	if err := db.Save(&entry).Error; err != nil {
		logging.From(ctx).Error(ctx, fmt.Sprintf("Error saving overlap status of program item #%d: %v", entry.ID, err))
	}
}

// overlapResult maps raw SQL results for overlapping program items.
type overlapResult struct {
	ChannelID  uint `gorm:"column:channel_id"`
	Program1ID uint `gorm:"column:program1_id"`
	Program2ID uint `gorm:"column:program2_id"`
}

func storeCollisions(ctx context.Context, db *gorm.DB, collisions *map[uint][]uint) []uint {
	affected := make([]uint, 0)
	for id, relatedIDs := range *collisions {
		var entry model.ProgramEntry
		_ = db.Model(&model.ProgramEntry{}).Preload("Channel").Preload("CollisionEntries").Find(&entry, id)
		if entry.ID == 0 {
			continue
		}
		var related []model.ProgramEntry
		if len(relatedIDs) > 0 {
			_ = db.Model(&model.ProgramEntry{}).Where("id IN(?)", relatedIDs).Find(&related)
		}
		if len(related) > 0 {
			if err := db.Model(&entry).Association("CollisionEntries").Replace(related); err != nil {
				logging.From(ctx).Error(ctx, fmt.Sprintf("Error storing collisions of program item #%d: %v", entry.ID, err))
				continue
			}
		}
		affected = append(affected, entry.ID)
	}
	return affected
}

func findOverlaps(cfg config.AppConfig, db *gorm.DB, channel *model.Channel, day time.Time) (*map[uint][]uint, error) {
	startOfDay := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	endOfDay := time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, day.Location())
	var query string
	dbType := strings.ToLower(cfg.DbType)
	switch dbType {
	case "postgres":
		query = `
		SELECT a.channel_id, a.id as program1_id, b.id as program2_id
		FROM program_entries a
		JOIN program_entries b ON a.channel_id = b.channel_id
		WHERE a.id < b.id AND a.channel_id = ?
		  AND date_trunc('minute', a.start_date_time) BETWEEN ? AND ?
		  AND date_trunc('minute', a.start_date_time) < date_trunc('minute', b.end_date_time)
		  AND date_trunc('minute', a.end_date_time) > date_trunc('minute', b.start_date_time)
		ORDER BY a.channel_id, a.start_date_time`
	case "sqlite":
		query = `
		SELECT a.channel_id, a.id AS program1_id, b.id AS program2_id
		FROM program_entries AS a
		JOIN program_entries AS b ON a.channel_id = b.channel_id
		WHERE a.id < b.id AND a.channel_id = ?
		  AND strftime('%Y-%m-%d %H:%M:00', a.start_date_time) BETWEEN ? AND ?
		  AND strftime('%Y-%m-%d %H:%M:00', a.start_date_time) < strftime('%Y-%m-%d %H:%M:00', b.end_date_time)
		  AND strftime('%Y-%m-%d %H:%M:00', a.end_date_time) > strftime('%Y-%m-%d %H:%M:00', b.start_date_time)
		ORDER BY a.channel_id, a.start_date_time`
	default:
		return nil, fmt.Errorf("unsupported database type %q", cfg.DbType)
	}
	var results []overlapResult
	if err := db.Raw(query, channel.ID, startOfDay, endOfDay).Scan(&results).Error; err != nil {
		return nil, err
	}
	collisions := make(map[uint][]uint)
	for _, result := range results {
		collisions[result.Program1ID] = append(collisions[result.Program1ID], result.Program2ID)
	}
	return &collisions, nil
}
