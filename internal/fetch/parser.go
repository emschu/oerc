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
	"log"
	"time"

	"github.com/alitto/pond"
	"gorm.io/gorm"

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
func (p *Parser) Fetch(ctx context.Context, parser ParserInterface) error {
	if parser == nil {
		return fmt.Errorf("no parser supplied for %s", p.ChannelFamilyKey)
	}
	if p.Fetcher == nil {
		return fmt.Errorf("no fetcher supplied for %s", p.ChannelFamilyKey)
	}
	if p.DB == nil {
		return fmt.Errorf("no database supplied for %s", p.ChannelFamilyKey)
	}
	family := model.GetChannelFamily(p.DB, p.ChannelFamilyKey)
	if family == nil || family.ID == 0 {
		return fmt.Errorf("channel family %q not found", p.ChannelFamilyKey)
	}
	p.ChannelFamily = *family

	if !parser.PreProcess(ctx) {
		return fmt.Errorf("parser %s is not ready to start", p.ChannelFamilyKey)
	}
	if p.Fetcher.Config.EnableTVShowCollection {
		parser.FetchTVShows(ctx)
	}
	if p.Window == nil {
		return fmt.Errorf("no fetch window supplied for %s", p.ChannelFamilyKey)
	}
	days := *p.Window.Dates()

	if p.Fetcher.Config.EnableProgramEntryCollection {
		pool := pond.New(p.ParallelWorkersCount, 100, WorkerPoolIdleTimeout(), pond.PanicHandler(func(v any) {
			log.Printf("Problem with goroutine pool: %v\n", v)
		}))
		for _, channel := range model.GetChannelsOfFamily(p.DB, family) {
			for _, day := range days {
				chn, dayToFetch := channel, day
				ok, err := parser.IsDateValidToFetch(&dayToFetch)
				if err != nil {
					return err
				}
				if ok {
					pool.Submit(func() { parser.HandleDay(ctx, chn, dayToFetch) })
				} else if p.Fetcher.Config.Debug {
					log.Printf("Skipping date '%s' of channel #%d\n", dayToFetch.Format("2006-01-02"), chn.ID)
				}
			}
		}
		pool.StopAndWait()
		parser.PostProcess(ctx)
	}
	if p.Fetcher.Config.Debug {
		log.Printf("%s parsed successfully\n", p.ChannelFamilyKey)
	}
	return nil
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
func (p *Parser) LogRecentFetch(customMessage string) {
	next := p.Fetcher.GetTimeOfNextUpdate()
	log.Printf("%s, due to recent fetch. Next regular fetch will be at: %s. "+
		"Use 'forceUpdate' = true to ignore this.", customMessage, next.Format(time.RFC822))
}
