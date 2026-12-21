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
	"strings"

	"gorm.io/gorm"
)

// StatusInfoModel maps the status_info view/materialized view.
type StatusInfoModel struct {
	ChannelFamilyCount  uint64
	ChannelCount        uint64
	ProgramEntryCount   uint64
	TvShowCount         uint64
	ImageLinkCount      uint64
	LogCount            uint64
	RecommendationCount uint64
	DataStartTime       string
	DataEndTime         string
	CreatedAt           string
}

// TableName returns the unqualified view name. Use Store.StatusViewName to get
// the name that is valid for the configured database.
func (s *StatusInfoModel) TableName() string { return "status_info" }

// StatusViewName returns the (schema-qualified for PostgreSQL) status view name.
func (s *Store) StatusViewName() string {
	if strings.ToLower(s.Config.DbType) == "postgres" {
		return fmt.Sprintf("%s.status_info", s.Config.DbSchema)
	}
	return "status_info"
}

// GetMaterializedStatusViewQuery builds the SQL behind the status view.
func (s *Store) GetMaterializedStatusViewQuery() string {
	nowFunc := "now()"
	if strings.ToLower(s.Config.DbType) == "sqlite" {
		nowFunc = "datetime('now')"
	}
	return fmt.Sprintf(`SELECT min(program_entries.start_date_time) AS data_start_time,
	max(program_entries.end_date_time)   AS data_end_time,
	count(*) as program_entry_count,
	(SELECT count(*) from channel_families) as channel_family_count,
	(SELECT count(*) from channels) as channel_count,
	(SELECT count(*) from image_links) as image_link_count,
	(SELECT count(*) from tv_shows) as tv_show_count,
	(SELECT count(*) from log_entries) as log_count,
	(SELECT count(*) from recommendations) as recommendation_count,
	%s as created_at
	FROM program_entries`, nowFunc)
}

// SetupMaterializedView (re)creates the status view. PostgreSQL uses a
// materialized view; SQLite uses a regular view.
func (s *Store) SetupMaterializedView(ctx context.Context) error {
	query := s.GetMaterializedStatusViewQuery()
	var statements []string
	if strings.ToLower(s.Config.DbType) == "postgres" {
		statements = []string{
			fmt.Sprintf(`drop materialized view if exists %s`, s.StatusViewName()),
			fmt.Sprintf(`create materialized view %s as %s`, s.StatusViewName(), query),
		}
	} else {
		statements = []string{
			`drop view if exists status_info`,
			fmt.Sprintf(`create view status_info as %s`, query),
		}
	}
	for _, statement := range statements {
		if err := s.DB.WithContext(ctx).Exec(statement).Error; err != nil {
			return fmt.Errorf("setup status view: %w", err)
		}
	}
	return nil
}

// RefreshMaterializedView refreshes the PostgreSQL materialized view. SQLite's
// regular view is always current and needs no refresh.
func (s *Store) RefreshMaterializedView(ctx context.Context) error {
	if strings.ToLower(s.Config.DbType) != "postgres" {
		return nil
	}
	var exists bool
	result := s.DB.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM pg_matviews WHERE schemaname = ? AND matviewname = 'status_info')`, s.Config.DbSchema).Scan(&exists)
	if result.Error != nil {
		return fmt.Errorf("check status view: %w", result.Error)
	}
	if !exists {
		return s.SetupMaterializedView(ctx)
	}
	if err := s.DB.WithContext(ctx).Exec(fmt.Sprintf(`REFRESH MATERIALIZED VIEW %s`, s.StatusViewName())).Error; err != nil {
		return fmt.Errorf("refresh status view: %w", err)
	}
	return nil
}

// ReadStatusInfo reads the aggregated status view.
func (s *Store) ReadStatusInfo(ctx context.Context) (*StatusInfoModel, error) {
	var info StatusInfoModel
	if err := s.DB.WithContext(ctx).Table(s.StatusViewName()).Take(&info).Error; err != nil && err != gorm.ErrRecordNotFound {
		return nil, fmt.Errorf("read status view: %w", err)
	}
	return &info, nil
}
