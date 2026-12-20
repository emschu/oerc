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

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/fetch"
	"github.com/emschu/oerc/internal/fetch/ard"
	"github.com/emschu/oerc/internal/fetch/orf"
	"github.com/emschu/oerc/internal/fetch/srf"
	"github.com/emschu/oerc/internal/fetch/zdf"
	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
)

func TestParserInterfaceCompliance(t *testing.T) {
	parsers := map[string]fetch.ParserInterface{
		"ARD": &ard.ARDParser{},
		"ZDF": &zdf.ZDFParser{},
		"ORF": &orf.ORFParser{},
		"SRF": &srf.SRFParser{},
	}
	for name, parser := range parsers {
		if parser == nil {
			t.Fatalf("%s parser is not compliant", name)
		}
	}
}

func TestFindOverlapsPersistsEventsWithInheritedRunID(t *testing.T) {
	cfg := config.AppConfig{
		DbType: "sqlite", DbHost: filepath.Join(t.TempDir(), "test.sqlite"),
		TimeZone: "UTC", ServerHost: "[IP_ADDRESS]", ServerPort: 8080,
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	ctx := logging.WithLogger(context.Background(),
		a.Logger.With(logging.Fields{Component: "fetch", RunID: "run-overlap"}))
	window := fetch.NewSpecificWindow(
		time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC))
	if err := a.FindOverlaps(ctx, window); err != nil {
		t.Fatalf("FindOverlaps: %v", err)
	}
	var entries []model.LogEntry
	if err := a.Store.DB.Where("component = ?", "overlap").Find(&entries).Error; err != nil {
		t.Fatalf("read log entries: %v", err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected overlap lifecycle events, got %+v", entries)
	}
	for _, entry := range entries {
		if entry.FetchRunID != "run-overlap" || entry.Level != "info" {
			t.Fatalf("unexpected overlap event context: %+v", entry)
		}
	}
}
