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

package fetch

import (
	"context"
	"fmt"
	"time"

	"github.com/alitto/pond"
	"gorm.io/gorm"

	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
)

// Parser is the shared base for all Source parsers.
type Parser struct {
	ChannelFamilyKey     string
	ChannelFamily        model.ChannelFamily
	DB                   *gorm.DB
	Fetcher              *Fetcher
	Window               Window
	ParallelWorkersCount int
}

// ParserInterface is the strategy implemented by every Source parser. Its
// methods are exported because the implementations live in sibling packages.
type ParserInterface interface {
	HandleDay(ctx context.Context, channel model.Channel, day time.Time)
	FetchTVShows(ctx context.Context)
	PostProcess(ctx context.Context)
	PreProcess(ctx context.Context) bool
	IsDateValidToFetch(day *time.Time) (bool, error)
	// Base exposes the shared state that the fetch pipeline populates on the
	// strategy itself. It must be the same instance the strategy methods use.
	Base() *Parser
}

// Fetch orchestrates one Source import using the supplied parser strategy.
func (p *Parser) Fetch(ctx context.Context, parser ParserInterface) (err error) {
	sourceLogger := logging.From(ctx).With(logging.Fields{Source: p.ChannelFamilyKey})
	ctx = logging.WithLogger(ctx, sourceLogger)
	if parser == nil {
		return p.failBeforeStart(ctx, fmt.Errorf("no parser supplied for %s", p.ChannelFamilyKey))
	}
	if p.Fetcher == nil {
		return p.failBeforeStart(ctx, fmt.Errorf("no fetcher supplied for %s", p.ChannelFamilyKey))
	}
	if p.DB == nil {
		return p.failBeforeStart(ctx, fmt.Errorf("no database supplied for %s", p.ChannelFamilyKey))
	}
	if p.Fetcher.Run == nil {
		p.Fetcher.Run = NewFetchRun()
	}
	family := model.GetChannelFamily(p.DB, p.ChannelFamilyKey)
	if family == nil || family.ID == 0 {
		return p.failBeforeStart(ctx, fmt.Errorf("channel family %q not found", p.ChannelFamilyKey))
	}
	p.ChannelFamily = *family
	if p.Window == nil {
		return p.failBeforeStart(ctx, fmt.Errorf("no fetch window supplied for %s", p.ChannelFamilyKey))
	}
	days := *p.Window.Dates()
	channels := model.GetChannelsOfFamily(p.DB, family)

	started := time.Now()
	before := p.Fetcher.Run.Counters.Snapshot()
	sourceLogger.Info(ctx, fmt.Sprintf("Fetching %d channels over %d days (%s)",
		len(channels), len(days), formatDateBounds(days)))
	defer func() {
		p.Fetcher.FlushFailureSummary(ctx)
		delta := p.Fetcher.Run.Counters.Snapshot().Since(before)
		if err != nil {
			sourceLogger.Error(ctx, fmt.Sprintf(
				"Source fetch failed after %s: %v (%s)",
				time.Since(started).Round(time.Millisecond), err, formatCounterSummary(delta)))
			err = logging.MarkLogged(err)
			return
		}
		summary := fmt.Sprintf("Source fetch finished in %s: %s",
			time.Since(started).Round(time.Millisecond), formatCounterSummary(delta))
		if delta.Failures > 0 {
			sourceLogger.Warn(ctx, summary)
		} else {
			sourceLogger.Info(ctx, summary)
		}
	}()

	if !parser.PreProcess(withPhase(ctx, "preprocess")) {
		return fmt.Errorf("parser %s is not ready to start", p.ChannelFamilyKey)
	}
	if p.Fetcher.Config.EnableTVShowCollection {
		parser.FetchTVShows(withPhase(ctx, "tv_shows"))
	}
	if p.Fetcher.Config.EnableProgramEntryCollection {
		programCtx := withPhase(ctx, "program_items")
		pool := pond.New(p.ParallelWorkersCount, 100, WorkerPoolIdleTimeout(), pond.PanicHandler(func(v any) {
			p.Fetcher.ReportFailure(programCtx, fmt.Sprintf("Worker pool panic: %v", v))
		}))
		// Always wait for submitted work, whatever happens below.
		var poolStopped bool
		stopPool := func() {
			if !poolStopped {
				poolStopped = true
				pool.StopAndWait()
			}
		}
		defer stopPool()

		skipped := make(map[string]int)
		submitted := 0
		for _, channel := range channels {
			for _, day := range days {
				chn, dayToFetch := channel, day
				ok, dateErr := parser.IsDateValidToFetch(&dayToFetch)
				if ok && dateErr == nil {
					submitted++
					pool.Submit(func() { parser.HandleDay(programCtx, chn, dayToFetch) })
					continue
				}
				// Days outside of what the Source offers are skipped, they must not
				// abort the import of the remaining days and Sources.
				reason := "not available"
				if dateErr != nil {
					reason = dateErr.Error()
				}
				skipped[reason]++
				sourceLogger.Debug(programCtx, fmt.Sprintf("Skipping date %s of channel #%d: %s",
					dayToFetch.Format("2006-01-02"), chn.ID, reason))
			}
		}
		for reason, count := range skipped {
			sourceLogger.Warn(programCtx, fmt.Sprintf("Skipped %d channel days: %s", count, reason))
		}
		if submitted == 0 && len(skipped) > 0 {
			sourceLogger.Warn(programCtx, "No date of the requested window can be fetched from this Source")
		}
		stopPool()
		parser.PostProcess(withPhase(ctx, "postprocess"))
	}
	return nil
}

func (p *Parser) failBeforeStart(ctx context.Context, err error) error {
	logging.From(ctx).Error(ctx, fmt.Sprintf("Source fetch failed: %v", err))
	return logging.MarkLogged(err)
}

func formatCounterSummary(counters CounterSnapshot) string {
	return fmt.Sprintf("program items created=%d updated=%d skipped=%d; TV shows created=%d updated=%d; requests=%d; failures=%d",
		counters.CreatedPE, counters.UpdatedPE, counters.SkippedPE,
		counters.CreatedTVS, counters.UpdatedTVS, counters.Requests, counters.Failures)
}

func formatDateBounds(days []time.Time) string {
	if len(days) == 0 {
		return "no dates"
	}
	return days[0].Format("2006-01-02") + " to " + days[len(days)-1].Format("2006-01-02")
}

// IsMoreThanXDaysInFuture reports whether a day lies too far ahead.
func (p *Parser) IsMoreThanXDaysInFuture(day *time.Time, days uint) bool {
	if day == nil || days == 0 {
		return true
	}
	now := time.Now()
	return day.After(now) && day.Sub(now) > time.Duration(days)*24*time.Hour
}

// IsMoreThanXDaysInPast reports whether a day lies too far behind.
func (p *Parser) IsMoreThanXDaysInPast(day *time.Time, days uint) bool {
	if day == nil || days == 0 {
		return true
	}
	now := time.Now()
	return day.Before(now) && now.Sub(*day) > time.Duration(days)*24*time.Hour
}

// LogRecentFetch records why a fetch was skipped.
func (p *Parser) LogRecentFetch(ctx context.Context, customMessage string) {
	next := p.Fetcher.GetTimeOfNextUpdate()
	logging.From(ctx).Info(ctx, fmt.Sprintf(
		"%s because of a recent fetch; next regular fetch is at %s (set forceUpdate to override)",
		customMessage, next.Format(time.RFC822)))
}
