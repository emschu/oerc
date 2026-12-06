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
	"fmt"
	"time"

	"github.com/emschu/oerc/internal/model"
)

// GetProgramOf returns the program items in a range, including deprecated
// ones. The range is capped at 14 days.
func (s *Store) GetProgramOf(ctx context.Context, start, end *time.Time, channel *model.Channel) (*[]model.ProgramEntry, error) {
	entries := []model.ProgramEntry{}
	endDateTime := *end
	if end.Sub(*start).Hours()/24 > 14 {
		endDateTime = start.Add(14 * 24 * time.Hour)
	}
	query := s.DB.WithContext(ctx).Model(&model.ProgramEntry{}).
		Where("start_date_time between ? and ?", start, endDateTime).
		Preload("ImageLinks").
		Preload("CollisionEntries").
		Order("channel_id")
	if channel != nil {
		query.Where("channel_id", channel.ID)
	}
	if err := query.Find(&entries).Error; err != nil {
		return nil, fmt.Errorf("fetch program items: %w", err)
	}
	return &entries, nil
}

// GetAllProgramEntriesOf returns all non-deprecated program items in a range,
// grouped per channel.
func (s *Store) GetAllProgramEntriesOf(ctx context.Context, start, end time.Time) (*[]model.ProgramEntry, error) {
	channels, err := s.GetChannels(ctx)
	if err != nil {
		return nil, err
	}
	all := make([]model.ProgramEntry, 0)
	for _, channel := range *channels {
		channelCopy := channel
		response, err := s.GetProgramOf(ctx, &start, &end, &channelCopy)
		if err != nil {
			return nil, err
		}
		for i := range *response {
			all = append(all, (*response)[i])
		}
	}
	return &all, nil
}

// GetChannels returns all non-deprecated channels ordered by priority.
func (s *Store) GetChannels(ctx context.Context) (*[]model.Channel, error) {
	channels := []model.Channel{}
	result := s.DB.WithContext(ctx).Model(&model.Channel{}).
		Preload("ChannelFamily").Where("is_deprecated is false").Order("priority asc").Find(&channels)
	if result.Error != nil {
		return nil, fmt.Errorf("fetch channels: %w", result.Error)
	}
	return &channels, nil
}

// GetChannelFamilies returns all channel families.
func (s *Store) GetChannelFamilies(ctx context.Context) (*[]model.ChannelFamily, error) {
	families := []model.ChannelFamily{}
	if err := s.DB.WithContext(ctx).Model(&model.ChannelFamily{}).Find(&families).Error; err != nil {
		return nil, fmt.Errorf("fetch channel families: %w", err)
	}
	return &families, nil
}

// GetTvShows returns all TV shows.
func (s *Store) GetTvShows(ctx context.Context) (*[]model.TvShow, error) {
	shows := []model.TvShow{}
	if err := s.DB.WithContext(ctx).Model(&model.TvShow{}).Preload("ChannelFamily").Find(&shows).Error; err != nil {
		return nil, fmt.Errorf("fetch tv shows: %w", err)
	}
	return &shows, nil
}

// SaveProgramEntry creates or updates a program entry and returns how many
// records were created or updated.
func (s *Store) SaveProgramEntry(ctx context.Context, entry *model.ProgramEntry) (created, updated int, err error) {
	db := s.DB.WithContext(ctx)
	if entry.ID != 0 {
		if len(entry.Description) > 30000 {
			entry.Description = entry.Description[0:30000]
		}
		err = db.Model(entry).Updates(map[string]any{
			"Description": entry.Description, "StartDateTime": entry.StartDateTime,
			"EndDateTime": entry.EndDateTime, "DurationMinutes": entry.DurationMinutes,
			"Tags": entry.Tags, "Title": entry.Title, "Homepage": entry.Homepage,
			"LastCheck": time.Now(),
		}).Error
		if err == nil && len(entry.ImageLinks) > 0 {
			err = db.Where("program_entry_id = ?", entry.ID).Delete(&model.ImageLink{}).Error
			for i := range entry.ImageLinks {
				entry.ImageLinks[i].ID = 0
				entry.ImageLinks[i].ProgramEntryID = entry.ID
			}
			if err == nil {
				err = db.Create(&entry.ImageLinks).Error
			}
		}
		return 0, 1, err
	}
	now := time.Now()
	entry.LastCheck = &now
	err = db.Create(entry).Error
	return 1, 0, err
}

// SaveTvShow creates or updates a TV show and returns the created/updated counts.
func (s *Store) SaveTvShow(ctx context.Context, show *model.TvShow) (created, updated int, err error) {
	db := s.DB.WithContext(ctx)
	if show.ID == 0 {
		err = db.Create(show).Error
		return 1, 0, err
	}
	err = db.Model(show).Updates(model.TvShow{ManagedRecord: model.ManagedRecord{
		Title: show.Title, URL: show.URL, Homepage: show.Homepage,
	}}).Error
	return 0, 1, err
}

// IsRecentlyUpdated reports whether an entry was checked recently enough to
// be skipped.
func (s *Store) IsRecentlyUpdated(entry *model.ProgramEntry) bool {
	if entry.LastCheck == nil || entry.LastCheck.IsZero() || s.Config.ForceUpdate {
		return false
	}
	return time.Since(*entry.LastCheck).Seconds() < float64(s.Config.TimeToRefreshInMinutes*60)
}

// IsRecentlyFetched reports whether a fetch happened recently enough to be skipped.
func (s *Store) IsRecentlyFetched() bool {
	if s.Config.ForceUpdate {
		return false
	}
	setting := s.GetSetting(context.Background(), SettingKeyLastFetch)
	if setting == nil || setting.ID == 0 || setting.Value == "" {
		return false
	}
	last, err := time.Parse(time.RFC3339, setting.Value)
	if err != nil {
		return false
	}
	location, _ := time.LoadLocation(s.Config.TimeZone)
	return time.Since(last.In(location)).Minutes() < float64(s.Config.TimeToRefreshInMinutes)
}
