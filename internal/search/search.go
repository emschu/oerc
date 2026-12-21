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

// Package search matches configured keywords against program items and stores
// the resulting recommendations.
package search

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
	"github.com/emschu/oerc/internal/store"
)

// SearchProgram creates recommendations for the coming days.
func SearchProgram(ctx context.Context, s *store.Store, cfg config.AppConfig) error {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	endDate := now.Add(time.Duration(cfg.SearchDaysInFuture+1) * 24 * time.Hour)
	end := time.Date(endDate.Year(), endDate.Month(), endDate.Day(), 3, 0, 0, 0, now.Location())

	excluded, err := GetExcludedChannels(ctx, s.DB, cfg)
	if err != nil {
		return err
	}
	response, err := s.GetProgramOf(ctx, &start, &end, nil)
	if err != nil || response == nil {
		return fmt.Errorf("retrieve program for search range %s-%s: %w", start, end, err)
	}

	matches := make([]model.ProgramEntry, 0)
	skipped := 0
	for _, entry := range *response {
		if entry.IsDeprecated || IsChannelExcluded(excluded, &entry) {
			skipped++
			continue
		}
		keywords := make([]string, 0)
		for _, word := range cfg.SearchKeywords {
			if strings.Contains(strings.ToLower(entry.Title), strings.ToLower(word)) ||
				strings.Contains(strings.ToLower(entry.Description), strings.ToLower(word)) ||
				strings.Contains(strings.ToLower(entry.Tags), strings.ToLower(word)) {
				matches = append(matches, entry)
				keywords = append(keywords, word)
			}
		}
		matches = UniqueProgramEntryList(&matches)
		if len(keywords) == 0 {
			continue
		}
		if err := storeRecommendation(ctx, s.DB, &entry, UniqueStrSlice(&keywords)); err != nil {
			return err
		}
	}

	logging.From(ctx).Info(ctx, fmt.Sprintf(
		"Found %d search results in the program of today + %d days; searched %d program items",
		len(matches), cfg.SearchDaysInFuture, len(*response)-skipped))
	return nil
}

func storeRecommendation(ctx context.Context, db *gorm.DB, entry *model.ProgramEntry, keywords []string) error {
	var recommendation model.Recommendation
	if err := db.WithContext(ctx).Model(&model.Recommendation{}).
		Where("program_entry_id = ?", entry.ID).First(&recommendation).Error; err != nil && err != gorm.ErrRecordNotFound {
		return fmt.Errorf("find recommendation: %w", err)
	}
	now := time.Now()
	recommendation.CreatedAt = &now
	recommendation.ProgramEntry = *entry
	recommendation.ProgramEntryID = entry.ID
	recommendation.ChannelID = entry.ChannelID
	recommendation.StartDateTime = entry.StartDateTime
	recommendation.Keywords = strings.Join(keywords, ",")
	if recommendation.ID > 0 {
		return db.WithContext(ctx).Model(&recommendation).Updates(map[string]any{
			"keywords": recommendation.Keywords, "start_date_time": entry.StartDateTime,
			"channel_id": entry.ChannelID,
		}).Error
	}
	return db.WithContext(ctx).Create(&recommendation).Error
}

// GetExcludedChannels resolves configured channel names to database IDs.
func GetExcludedChannels(ctx context.Context, db *gorm.DB, cfg config.AppConfig) (*[]uint, error) {
	ids := make([]uint, 0)
	for _, name := range cfg.SearchSkipChannels {
		var channel model.Channel
		err := db.WithContext(ctx).Model(&model.Channel{}).
			Where("is_deprecated is false AND title = ?", name).First(&channel).Error
		switch {
		case err != nil && err != gorm.ErrRecordNotFound:
			return nil, fmt.Errorf("find skipped channel %s: %w", name, err)
		case channel.ID == 0:
			logging.From(ctx).Warn(ctx, fmt.Sprintf("Skipping unknown search-skip channel %q", name))
		default:
			ids = append(ids, channel.ID)
		}
	}
	return &ids, nil
}

// UniqueStrSlice removes duplicate strings, keeping their order.
func UniqueStrSlice(stringSlice *[]string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0)
	for _, item := range *stringSlice {
		if !seen[item] {
			seen[item] = true
			result = append(result, item)
		}
	}
	return result
}

// UniqueProgramEntryList removes duplicate program items by ID.
func UniqueProgramEntryList(entries *[]model.ProgramEntry) []model.ProgramEntry {
	seen := make(map[uint]bool)
	result := make([]model.ProgramEntry, 0)
	for _, entry := range *entries {
		if !seen[entry.ID] {
			seen[entry.ID] = true
			result = append(result, entry)
		}
	}
	return result
}

// IsChannelExcluded reports whether an item's channel is excluded from search.
func IsChannelExcluded(excluded *[]uint, entry *model.ProgramEntry) bool {
	return slices.Contains(*excluded, entry.ChannelID)
}
