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
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/fetch"
	"github.com/emschu/oerc/internal/fetch/ard"
	"github.com/emschu/oerc/internal/fetch/orf"
	"github.com/emschu/oerc/internal/fetch/srf"
	"github.com/emschu/oerc/internal/fetch/zdf"
	"github.com/emschu/oerc/internal/logging"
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
	Logger  *logging.Logger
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
	level := logging.LevelInfo
	if cfg.Debug {
		level = logging.LevelDebug
	}
	logger := logging.New(logging.Options{Writer: os.Stderr, Level: level, Sink: s})
	f.Logger = logger.With(logging.Fields{Component: "fetch"})
	return &App{Config: cfg, Store: s, Fetcher: f, Logger: logger}, nil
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
	runID := logging.NewRunID()
	runLogger := a.Logger.With(logging.Fields{Component: "fetch", RunID: runID})
	ctx = logging.WithLogger(ctx, runLogger)
	a.Fetcher.Run = fetch.NewFetchRun()
	sources := a.sources()
	window := fetch.NewDefaultWindow(a.Config)
	runLogger.Info(ctx, fmt.Sprintf(
		"Fetch run started: mode=default window=%s sources=%s program_items=%t tv_shows=%t force_update=%t",
		describeWindow(window), describeSources(sources),
		a.Config.EnableProgramEntryCollection, a.Config.EnableTVShowCollection, a.Config.ForceUpdate))
	if err := a.Fetcher.ConnectivityCheck(ctx); err != nil {
		return logAndMark(runLogger, ctx, "Connectivity check failed", err)
	}
	if err := a.Fetcher.FetchAll(ctx, sources, window); err != nil {
		return logAndMark(runLogger, ctx, "Fetch run failed", err)
	}
	if err := a.FindOverlaps(ctx, fetch.NewDefaultWindowPadded(a.Config, 1)); err != nil {
		return err
	}
	if err := a.FinishFetch(ctx, started, nil, nil); err != nil {
		return logAndMark(runLogger, ctx, "Fetch run could not be finalised", err)
	}
	return nil
}

// FetchRange imports an explicit window and refreshes the overlap state.
func (a *App) FetchRange(ctx context.Context, start, end time.Time) error {
	if start.After(end) {
		return fmt.Errorf("invalid date range: start is after end")
	}
	started := time.Now()
	runID := logging.NewRunID()
	runLogger := a.Logger.With(logging.Fields{Component: "fetch", RunID: runID})
	ctx = logging.WithLogger(ctx, runLogger)
	a.Fetcher.Run = fetch.NewFetchRun()
	sources := a.sources()
	window := fetch.NewSpecificWindow(start, end)
	runLogger.Info(ctx, fmt.Sprintf(
		"Fetch run started: mode=range window=%s sources=%s program_items=%t tv_shows=%t force_update=%t",
		describeWindow(window), describeSources(sources),
		a.Config.EnableProgramEntryCollection, a.Config.EnableTVShowCollection, a.Config.ForceUpdate))
	if err := a.Fetcher.ConnectivityCheck(ctx); err != nil {
		return logAndMark(runLogger, ctx, "Connectivity check failed", err)
	}
	if err := a.Fetcher.FetchAll(ctx, sources, window); err != nil {
		return logAndMark(runLogger, ctx, "Fetch run failed", err)
	}
	if err := a.FindOverlaps(ctx, fetch.NewSpecificWindowPadded(start, end, 1)); err != nil {
		return err
	}
	if err := a.FinishFetch(ctx, started, &start, &end); err != nil {
		return logAndMark(runLogger, ctx, "Fetch run could not be finalised", err)
	}
	return nil
}

func logAndMark(logger *logging.Logger, ctx context.Context, prefix string, err error) error {
	if err == nil {
		return nil
	}
	if logging.IsLogged(err) {
		return err
	}
	logger.Error(ctx, fmt.Sprintf("%s: %v", prefix, err))
	return logging.MarkLogged(err)
}

func describeWindow(window fetch.Window) string {
	dates := window.Dates()
	if dates == nil || len(*dates) == 0 {
		return "no dates"
	}
	all := *dates
	return fmt.Sprintf("%s to %s (%d days)",
		all[0].Format("2006-01-02"), all[len(all)-1].Format("2006-01-02"), len(all))
}

func describeSources(sources []fetch.Source) string {
	keys := make([]string, 0, len(sources))
	for _, source := range sources {
		keys = append(keys, source.Key)
	}
	if len(keys) == 0 {
		return "none"
	}
	return strings.Join(keys, ",")
}

// FindOverlaps recalculates overlaps for a window.
func (a *App) FindOverlaps(ctx context.Context, window fetch.Window) error {
	ctx, logger := a.withOverlapLogger(ctx)
	if err := overlap.FindOverlaps(ctx, a.Store, a.Config, window); err != nil {
		return logAndMark(logger, ctx, "Overlap check failed", err)
	}
	return nil
}

// FindOverlapsGlobal recalculates overlaps for the whole database.
func (a *App) FindOverlapsGlobal(ctx context.Context) error {
	ctx, logger := a.withOverlapLogger(ctx)
	if err := overlap.FindOverlapsGlobal(ctx, a.Store, a.Config); err != nil {
		return logAndMark(logger, ctx, "Global overlap check failed", err)
	}
	return nil
}

func (a *App) withOverlapLogger(ctx context.Context) (context.Context, *logging.Logger) {
	existing := logging.FieldsFrom(ctx)
	logger := a.Logger.With(logging.Fields{Component: "overlap", RunID: existing.RunID})
	return logging.WithLogger(ctx, logger), logger
}

// Search creates recommendations from the configured keywords.
func (a *App) Search(ctx context.Context) error {
	started := time.Now()
	logger := a.Logger.With(logging.Fields{Component: "search"})
	ctx = logging.WithLogger(ctx, logger)
	logger.Info(ctx, fmt.Sprintf("Search started for the next %d days", a.Config.SearchDaysInFuture))
	if err := search.SearchProgram(ctx, a.Store, a.Config); err != nil {
		return logAndMark(logger, ctx, "Search failed", err)
	}
	if err := a.Store.RefreshMaterializedView(ctx); err != nil {
		return logAndMark(logger, ctx, "Search could not refresh the status view", err)
	}
	if err := a.Store.SetSetting(ctx, store.SettingKeyLastSearch, started.Format(time.RFC3339)); err != nil {
		return logAndMark(logger, ctx, "Search could not store its completion time", err)
	}
	logger.Info(ctx, fmt.Sprintf("Search finished in %s", time.Since(started).Round(time.Millisecond)))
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
	logger := logging.From(ctx)
	if start != nil && end != nil {
		logger.Info(ctx, fmt.Sprintf("Fetched date range: %s to %s",
			start.Format("2006-01-02"), end.Format("2006-01-02")))
	}
	logger.Info(ctx, fmt.Sprintf(
		"Fetch run finished in %s: program items created=%d updated=%d skipped=%d; TV shows created=%d updated=%d; requests=%d; failures=%d",
		time.Since(started).Round(time.Millisecond),
		counters.TotalCreatedPE.Load(), counters.TotalUpdatedPE.Load(), counters.TotalSkippedPE.Load(),
		counters.TotalCreatedTVS.Load(), counters.TotalUpdatedTVS.Load(),
		counters.TotalRequests.Load(), counters.Snapshot().Failures))
	if err := a.Store.RefreshMaterializedView(ctx); err != nil {
		return logAndMark(logger, ctx, "Fetch run could not refresh the status view", err)
	}
	return nil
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
