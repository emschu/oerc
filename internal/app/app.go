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

// Package app wires OERC's use cases together and owns their dependencies.
package app

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/fetch"
	"github.com/emschu/oerc/internal/fetch/ard"
	"github.com/emschu/oerc/internal/fetch/orf"
	"github.com/emschu/oerc/internal/fetch/srf"
	"github.com/emschu/oerc/internal/fetch/zdf"
	"github.com/emschu/oerc/internal/overlap"
	"github.com/emschu/oerc/internal/search"
	"github.com/emschu/oerc/internal/store"
	"github.com/emschu/oerc/internal/xmltv"
)

// App holds the dependencies shared by all use cases. No package-level state
// is used: callers construct an App and pass it explicitly.
type App struct {
	Config  config.AppConfig
	Store   *store.Store
	Fetcher *fetch.Fetcher
}

// New opens the database, migrates it and prepares the fetch pipeline.
func New(cfg config.AppConfig) (*App, error) {
	s, err := store.Open(cfg)
	if err != nil {
		return nil, err
	}
	if err := s.Migrate(context.Background()); err != nil {
		s.Close()
		return nil, err
	}
	f, err := fetch.New(cfg, s)
	if err != nil {
		s.Close()
		return nil, err
	}
	return &App{Config: cfg, Store: s, Fetcher: f}, nil
}

// Close releases the database connection.
func (a *App) Close() error { return a.Store.Close() }

// sources returns one parser per enabled Source.
func (a *App) sources() []fetch.Source {
	sources := make([]fetch.Source, 0, 4)
	if a.Config.EnableARD {
		sources = append(sources, fetch.Source{Key: "ARD", Parser: &ard.ARDParser{}, Workers: 8})
	}
	if a.Config.EnableZDF {
		sources = append(sources, fetch.Source{Key: "ZDF", Parser: &zdf.ZDFParser{}, Workers: 8})
	}
	if a.Config.EnableORF {
		sources = append(sources, fetch.Source{Key: "ORF", Parser: &orf.ORFParser{}, Workers: 4})
	}
	if a.Config.EnableSRF {
		sources = append(sources, fetch.Source{Key: "SRF", Parser: &srf.SRFParser{}, Workers: 4})
	}
	return sources
}

// Fetch imports the default window and refreshes the overlap state.
func (a *App) Fetch(ctx context.Context) error {
	started := time.Now()
	log.Println("Starting fetch process")
	if err := a.Fetcher.ConnectivityCheck(ctx); err != nil {
		return err
	}
	if err := a.Fetcher.FetchAll(ctx, a.sources(), fetch.NewDefaultWindow(a.Config)); err != nil {
		return err
	}
	if err := a.FindOverlaps(ctx, fetch.NewDefaultWindowPadded(a.Config, 1)); err != nil {
		return err
	}
	return a.FinishFetch(ctx, started, nil, nil)
}

// FetchRange imports an explicit window and refreshes the overlap state.
func (a *App) FetchRange(ctx context.Context, start, end time.Time) error {
	if start.After(end) {
		return fmt.Errorf("invalid date range: start is after end")
	}
	started := time.Now()
	log.Println("Starting fetch-range process")
	if err := a.Fetcher.ConnectivityCheck(ctx); err != nil {
		return err
	}
	if err := a.Fetcher.FetchAll(ctx, a.sources(), fetch.NewSpecificWindow(start, end)); err != nil {
		return err
	}
	if err := a.FindOverlaps(ctx, fetch.NewSpecificWindowPadded(start, end, 1)); err != nil {
		return err
	}
	return a.FinishFetch(ctx, started, &start, &end)
}

// FindOverlaps recalculates overlaps for a window.
func (a *App) FindOverlaps(ctx context.Context, window fetch.Window) error {
	return overlap.FindOverlaps(ctx, a.Store, a.Config, window)
}

// FindOverlapsGlobal recalculates overlaps for the whole database.
func (a *App) FindOverlapsGlobal(ctx context.Context) error {
	return overlap.FindOverlapsGlobal(ctx, a.Store, a.Config)
}

// Search creates recommendations from the configured keywords.
func (a *App) Search(ctx context.Context) error {
	started := time.Now()
	if err := search.SearchProgram(ctx, a.Store, a.Config); err != nil {
		return err
	}
	if err := a.Store.RefreshMaterializedView(ctx); err != nil {
		return err
	}
	if err := a.Store.SetSetting(ctx, store.SettingKeyLastSearch, started.Format(time.RFC3339)); err != nil {
		return err
	}
	log.Printf("Duration: %.2f Seconds, %.2f Minutes\n", time.Since(started).Seconds(), time.Since(started).Minutes())
	return nil
}

// FinishFetch persists run state and logs the outcome.
func (a *App) FinishFetch(ctx context.Context, started time.Time, start, end *time.Time) error {
	counters := &a.Fetcher.Run.Counters
	if counters.TotalCreatedPE.Load() > 0 || counters.TotalCreatedTVS.Load() > 0 ||
		counters.TotalUpdatedPE.Load() > 0 || counters.TotalUpdatedTVS.Load() > 0 {
		if err := a.Store.SetSetting(ctx, store.SettingKeyLastFetch, time.Now().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	if err := a.Store.SetSetting(ctx, store.SettingKeyRequestsLastExecution, strconv.FormatUint(counters.TotalRequests.Load(), 10)); err != nil {
		return err
	}
	total := a.Store.GetSetting(ctx, store.SettingKeyRequestsTotal)
	var previous uint64
	if total != nil {
		previous, _ = strconv.ParseUint(total.Value, 10, 64)
	}
	if err := a.Store.SetSetting(ctx, store.SettingKeyRequestsTotal,
		strconv.FormatUint(previous+counters.TotalRequests.Load(), 10)); err != nil {
		return err
	}
	if start != nil && end != nil {
		log.Printf("Fetched date range: %s to %s", start.Format("2006-01-02"), end.Format("2006-01-02"))
	}
	log.Printf("HTTP request counter of this fetch process: %d\n", counters.TotalRequests.Load())
	log.Printf("Duration: %.2f Seconds, %.2f Minutes\n", time.Since(started).Seconds(), time.Since(started).Minutes())
	log.Printf("Created program items: %d. Updated: %d. Skipped: %d ",
		counters.TotalCreatedPE.Load(), counters.TotalUpdatedPE.Load(), counters.TotalSkippedPE.Load())
	log.Printf("Created tv shows: %d. Updated: %d.", counters.TotalCreatedTVS.Load(), counters.TotalUpdatedTVS.Load())
	return a.Store.RefreshMaterializedView(ctx)
}

// SetupView creates the status view.
func (a *App) SetupView(ctx context.Context) error { return a.Store.SetupMaterializedView(ctx) }

// RefreshView refreshes the status view.
func (a *App) RefreshView(ctx context.Context) error { return a.Store.RefreshMaterializedView(ctx) }

// ExportXMLTV exports the database to XMLTV format.
func (a *App) ExportXMLTV(ctx context.Context, from, to time.Time) (string, error) {
	doc, err := xmltv.Export(ctx, a.Store, from, to)
	if err != nil {
		return "", err
	}
	return xmltv.WriteToString(doc)
}

// Clear removes data, selected by scope.
func (a *App) Clear(ctx context.Context, scope string) error {
	switch scope {
	case "logs":
		return a.Store.ClearLogs(ctx)
	case "recommendations":
		return a.Store.ClearRecommendations(ctx)
	case "recommendations-old":
		return a.Store.ClearOldRecommendations(ctx)
	case "overlaps":
		return a.Store.ClearDeprecations(ctx)
	case "all":
		return a.Store.ClearAll(ctx)
	default:
		return fmt.Errorf("unknown clear scope %q", scope)
	}
}
