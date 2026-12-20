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

// Package store owns persistence: connection setup, migrations, event logging,
// run state and the queries shared across OERC's use cases.
package store

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
)

// Setting keys stored in the database.
const (
	SettingKeyLastFetch             = "last_fetch_time"
	SettingKeyLastSearch            = "last_search_time"
	SettingKeyRequestsTotal         = "general_request_counter"
	SettingKeyRequestsLastExecution = "last_request_counter"
)

var settingDefaults = map[string]string{
	SettingKeyLastFetch:             "",
	SettingKeyRequestsTotal:         "0",
	SettingKeyRequestsLastExecution: "0",
}

// Store is the single persistence adapter. It hides GORM and the differences
// between SQLite and PostgreSQL behind a small method set.
type Store struct {
	DB     *gorm.DB
	Config config.AppConfig
}

// Open connects to the configured database.
func Open(cfg config.AppConfig) (*Store, error) {
	gormLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{SlowThreshold: 3 * time.Second, LogLevel: logger.Silent, Colorful: true},
	)

	var db *gorm.DB
	var err error
	switch strings.ToLower(cfg.DbType) {
	case "postgres":
		sslMode := "disable"
		if cfg.DbSSLEnabled {
			sslMode = "require"
		}
		// search_path is part of the DSN so that every pooled connection resolves
		// unqualified relation names (like the status view) in the configured schema.
		dsn := fmt.Sprintf("host=%s port=%d user=%s dbname=%s password=%s sslmode=%s TimeZone=%s search_path=%s",
			cfg.DbHost, cfg.DbPort, cfg.DbUser, cfg.DbName, cfg.DbPassword, sslMode, cfg.TimeZone, cfg.DbSchema)
		db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{
			SkipDefaultTransaction: true,
			Logger:                 gormLogger,
			PrepareStmt:            true,
			FullSaveAssociations:   true,
			NamingStrategy: schema.NamingStrategy{
				TablePrefix: fmt.Sprintf("%s.", cfg.DbSchema),
			},
		})
		if err == nil {
			var sqlDB interface {
				SetMaxOpenConns(int)
			}
			sqlDB, err = db.DB()
			if err == nil {
				sqlDB.SetMaxOpenConns(50)
			}
		}
	case "sqlite":
		path := resolvePath(cfg.DbHost)
		// pure-Go driver: pragmas are passed as _pragma parameters
		dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", path)
		db, err = gorm.Open(sqlite.Open(dsn), &gorm.Config{
			SkipDefaultTransaction: true,
			Logger:                 gormLogger,
			PrepareStmt:            true,
			FullSaveAssociations:   true,
		})
		if err == nil {
			var sqlDB interface {
				SetMaxOpenConns(int)
				SetMaxIdleConns(int)
			}
			sqlDB, err = db.DB()
			if err == nil {
				sqlDB.SetMaxOpenConns(1)
				sqlDB.SetMaxIdleConns(1)
			}
		}
	default:
		return nil, fmt.Errorf("DbType %q is not implemented", cfg.DbType)
	}
	if err != nil {
		return nil, fmt.Errorf("connect to %s database: %w", cfg.DbType, err)
	}
	return &Store{DB: db, Config: cfg}, nil
}

func resolvePath(path string) string {
	if strings.HasPrefix(path, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// Close releases the underlying connection pool.
func (s *Store) Close() error {
	sqlDB, err := s.DB.DB()
	if err != nil {
		return fmt.Errorf("access database handle: %w", err)
	}
	return sqlDB.Close()
}

// Ping verifies that the database is reachable.
func (s *Store) Ping() error {
	sqlDB, err := s.DB.DB()
	if err != nil {
		return fmt.Errorf("access database handle: %w", err)
	}
	return sqlDB.Ping()
}

// Migrate migrates all models and seeds the channel catalog.
func (s *Store) Migrate(ctx context.Context) error {
	db := s.DB
	if strings.ToLower(s.Config.DbType) == "postgres" {
		if s.Config.TimeZone != "" {
			if err := db.WithContext(ctx).Exec(fmt.Sprintf("SET TIME ZONE '%s'", s.Config.TimeZone)).Error; err != nil {
				return fmt.Errorf("set time zone: %w", err)
			}
			if s.Config.DbName != "" {
				if err := db.WithContext(ctx).Exec(fmt.Sprintf("ALTER DATABASE %s SET timezone TO '%s'", s.Config.DbName, s.Config.TimeZone)).Error; err != nil {
					return fmt.Errorf("set database time zone: %w", err)
				}
			}
			if err := db.WithContext(ctx).Exec(fmt.Sprintf("SET search_path TO %s;", s.Config.DbSchema)).Error; err != nil {
				return fmt.Errorf("set search path: %w", err)
			}
		}
	}
	if err := db.WithContext(ctx).AutoMigrate(
		&model.ChannelFamily{}, &model.Channel{}, &model.TvShow{}, &model.ProgramEntry{},
		&model.LogEntry{}, &model.ImageLink{}, &model.Settings{}, &model.Recommendation{},
	); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	if err := s.setupChannelFamilies(ctx); err != nil {
		return err
	}
	return s.setupChannels(ctx)
}

func (s *Store) setupChannelFamilies(ctx context.Context) error {
	db := s.DB
	for _, family := range model.ChannelFamilyKeys {
		var record model.ChannelFamily
		if err := db.WithContext(ctx).Where("title like ?", family).First(&record).Error; err != nil && err != gorm.ErrRecordNotFound {
			return fmt.Errorf("find channel family %s: %w", family, err)
		}
		if record.ID <= 0 {
			if err := db.WithContext(ctx).Create(&model.ChannelFamily{Title: family}).Error; err != nil {
				return fmt.Errorf("create channel family %s: %w", family, err)
			}
		}
	}
	return nil
}

func (s *Store) setupChannels(ctx context.Context) error {
	db := s.DB
	var updatedIDs []uint
	var families []model.ChannelFamily
	if err := db.WithContext(ctx).Find(&families).Error; err != nil {
		return fmt.Errorf("read channel families: %w", err)
	}
	for _, family := range families {
		var channels *[]model.Channel
		switch family.Title {
		case "ARD":
			channels = model.GetArdChannels()
		case "ZDF":
			channels = model.GetZdfChannels()
		case "SRF":
			channels = model.GetSrfChannels()
		case "ORF":
			channels = model.GetOrfChannels()
		default:
			continue
		}
		for _, candidate := range *channels {
			candidate.ChannelFamily = family
			var existing model.Channel
			err := db.WithContext(ctx).Where("hash = ? AND is_deprecated is false", candidate.Hash).First(&existing).Error
			switch {
			case err != nil && err != gorm.ErrRecordNotFound:
				return fmt.Errorf("find channel %s: %w", candidate.Title, err)
			case existing.ID == 0:
				if err := db.WithContext(ctx).Create(&candidate).Error; err != nil {
					return fmt.Errorf("create channel %s: %w", candidate.Title, err)
				}
				updatedIDs = append(updatedIDs, candidate.ID)
			default:
				existing.Title = candidate.Title
				existing.URL = candidate.URL
				existing.TechnicalID = candidate.TechnicalID
				existing.Homepage = candidate.Homepage
				if err := db.WithContext(ctx).Save(&existing).Error; err != nil {
					return fmt.Errorf("update channel %s: %w", candidate.Title, err)
				}
				updatedIDs = append(updatedIDs, existing.ID)
			}
		}
	}
	var stale []model.Channel
	if err := db.WithContext(ctx).Model(&model.Channel{}).
		Where("is_deprecated = false AND id not IN(?)", updatedIDs).Find(&stale).Error; err != nil {
		return fmt.Errorf("find stale channels: %w", err)
	}
	for i := range stale {
		stale[i].IsDeprecated = true
		if err := db.WithContext(ctx).Save(&stale[i]).Error; err != nil {
			return fmt.Errorf("deprecate channel %d: %w", stale[i].ID, err)
		}
	}
	return nil
}

// AppendEvent persists one event log entry. Callers handle persistence
// failures as best-effort logging failures.
func (s *Store) AppendEvent(ctx context.Context, event logging.Event) error {
	entry := &model.LogEntry{
		Level:      event.Level,
		Component:  event.Component,
		Source:     event.Source,
		FetchRunID: event.RunID,
		Message:    model.TrimAndSanitizeString(event.Message),
	}
	if err := s.DB.WithContext(ctx).Create(entry).Error; err != nil {
		return fmt.Errorf("append event log entry: %w", err)
	}
	return nil
}

// GetSetting returns a setting, creating it with its default value if needed.
func (s *Store) GetSetting(ctx context.Context, key string) *model.Settings {
	var setting model.Settings
	result := s.DB.WithContext(ctx).Model(&model.Settings{}).Where("setting_key = ?", key).Find(&setting)
	if result.Error != nil {
		return nil
	}
	if setting.ID == 0 {
		setting = model.Settings{SettingKey: key, Value: settingDefaults[key]}
		if result := s.DB.WithContext(ctx).Create(&setting); result.Error != nil {
			return nil
		}
	}
	return &setting
}

// SetSetting updates a setting value.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	setting := s.GetSetting(ctx, key)
	if setting == nil {
		return fmt.Errorf("setting %q not found", key)
	}
	return s.DB.WithContext(ctx).Model(setting).Update("value", value).Error
}

func (s *Store) ClearLogs(ctx context.Context) error {
	return s.DB.WithContext(ctx).Where("id > 0").Delete(&model.LogEntry{}).Error
}

func (s *Store) ClearRecommendations(ctx context.Context) error {
	return s.DB.WithContext(ctx).Where("id > 0").Delete(&model.Recommendation{}).Error
}

func (s *Store) ClearOldRecommendations(ctx context.Context) error {
	return s.DB.WithContext(ctx).Where("start_date_time < ?", time.Now()).Delete(&model.Recommendation{}).Error
}

// ClearDeprecations resets the overlap state of all program items.
func (s *Store) ClearDeprecations(ctx context.Context) error {
	return s.DB.WithContext(ctx).Model(&model.ProgramEntry{}).Where("is_deprecated = true").
		Updates(map[string]any{"is_deprecated": false, "last_collision_check": nil}).Error
}

// ClearAll removes all collected data, keeping the channel catalog.
func (s *Store) ClearAll(ctx context.Context) error {
	if err := s.ClearLogs(ctx); err != nil {
		return err
	}
	if err := s.ClearRecommendations(ctx); err != nil {
		return err
	}
	for _, target := range []any{&model.TvShow{}, &model.ImageLink{}, &model.ProgramEntry{}, &model.Settings{}} {
		if err := s.DB.WithContext(ctx).Where("id > 0").Delete(target).Error; err != nil {
			return fmt.Errorf("clear %T: %w", target, err)
		}
	}
	if err := s.DB.WithContext(ctx).Exec("DELETE FROM collision_entries;").Error; err != nil {
		return fmt.Errorf("clear collision entries: %w", err)
	}
	return nil
}
