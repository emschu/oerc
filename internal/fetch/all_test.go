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
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
	"github.com/emschu/oerc/internal/store"
)

type observedState struct {
	hasFetcher bool
	hasDB      bool
	key        string
	window     Window
	familyID   uint
}

// recordingParser captures the dependencies visible from each strategy method.
type recordingParser struct {
	Parser
	mu           sync.Mutex
	preProcess   *observedState
	fetchTVShows *observedState
	validDay     *observedState
	postProcess  *observedState
	handledDays  []observedState
}

func (p *recordingParser) Base() *Parser { return &p.Parser }

func (p *recordingParser) observe() observedState {
	return observedState{
		hasFetcher: p.Fetcher != nil,
		hasDB:      p.DB != nil,
		key:        p.ChannelFamilyKey,
		window:     p.Window,
		familyID:   p.ChannelFamily.ID,
	}
}

func (p *recordingParser) PreProcess(_ context.Context) bool {
	state := p.observe()
	p.preProcess = &state
	p.ParallelWorkersCount = 2
	return true
}

func (p *recordingParser) FetchTVShows(_ context.Context) {
	state := p.observe()
	p.fetchTVShows = &state
}

func (p *recordingParser) IsDateValidToFetch(*time.Time) (bool, error) {
	state := p.observe()
	p.validDay = &state
	return true, nil
}

func (p *recordingParser) HandleDay(_ context.Context, _ model.Channel, _ time.Time) {
	state := p.observe()
	p.mu.Lock()
	p.handledDays = append(p.handledDays, state)
	p.mu.Unlock()
}

func (p *recordingParser) PostProcess(_ context.Context) {
	state := p.observe()
	p.postProcess = &state
}

func TestFetchAllInjectsStateIntoStrategy(t *testing.T) {
	cfg := config.AppConfig{
		DbType:                       "sqlite",
		DbHost:                       filepath.Join(t.TempDir(), "test.sqlite"),
		TimeZone:                     "UTC",
		ServerHost:                   "127.0.0.1",
		ServerPort:                   8080,
		EnableTVShowCollection:       true,
		EnableProgramEntryCollection: true,
	}
	s, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate test store: %v", err)
	}
	f := &Fetcher{Config: cfg, Store: s, Run: NewFetchRun()}

	start := time.Date(2026, 3, 2, 20, 0, 0, 0, time.UTC)
	end := time.Date(2026, 3, 2, 23, 0, 0, 0, time.UTC)
	window := NewSpecificWindow(start, end)
	recorder := &recordingParser{}
	if err := f.FetchAll(context.Background(), []Source{{Key: "ARD", Parser: recorder, Workers: 1}}, window); err != nil {
		t.Fatalf("FetchAll: %v", err)
	}

	states := []*observedState{recorder.preProcess, recorder.fetchTVShows, recorder.validDay, recorder.postProcess}
	for _, state := range recorder.handledDays {
		states = append(states, &state)
	}
	if len(recorder.handledDays) == 0 {
		t.Fatal("expected at least one HandleDay call")
	}
	for i, state := range states {
		if state == nil {
			t.Fatalf("strategy method %d was not called", i)
		}
		if !state.hasFetcher || !state.hasDB {
			t.Errorf("strategy method %d sees missing fetcher or database: %+v", i, *state)
		}
		if state.key != "ARD" {
			t.Errorf("strategy method %d sees channel family key %q, want ARD", i, state.key)
		}
		if state.window != window {
			t.Errorf("strategy method %d sees the wrong window", i)
		}
		if state.familyID == 0 {
			t.Errorf("strategy method %d sees an empty channel family", i)
		}
	}
	if got := recorder.ParallelWorkersCount; got != 2 {
		t.Errorf("worker count set in PreProcess was lost: got %d, want 2", got)
	}
}

type eventRecorder struct {
	mu     sync.Mutex
	events []logging.Event
}

func (r *eventRecorder) AppendEvent(_ context.Context, event logging.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
	return nil
}

func (r *eventRecorder) all() []logging.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]logging.Event(nil), r.events...)
}

func TestFetchAllLogsSourceLifecycleWithRunAndSourceContext(t *testing.T) {
	cfg := config.AppConfig{
		DbType: "sqlite", DbHost: filepath.Join(t.TempDir(), "test.sqlite"),
		TimeZone: "UTC", ServerHost: "[IP_ADDRESS]", ServerPort: 8080,
	}
	s, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate test store: %v", err)
	}
	sink := &eventRecorder{}
	logger := logging.New(logging.Options{Sink: sink}).With(logging.Fields{Component: "fetch", RunID: "run-42"})
	ctx := logging.WithLogger(context.Background(), logger)
	f := &Fetcher{Config: cfg, Store: s, Run: NewFetchRun()}
	window := NewSpecificWindow(time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC))
	if err := f.FetchAll(ctx, []Source{{Key: "ARD", Parser: &recordingParser{}, Workers: 1}}, window); err != nil {
		t.Fatalf("FetchAll: %v", err)
	}
	events := sink.all()
	if len(events) != 2 {
		t.Fatalf("expected source start and finish events, got %+v", events)
	}
	for _, event := range events {
		if event.Source != "ARD" || event.RunID != "run-42" || event.Component != "fetch" {
			t.Fatalf("event lacks source context: %+v", event)
		}
	}
	if events[0].Level != "info" || events[1].Level != "info" {
		t.Fatalf("expected successful source lifecycle to be info: %+v", events)
	}
}

func TestReportFailureCapsSamplesAndLogsAggregate(t *testing.T) {
	f := &Fetcher{Run: NewFetchRun()}
	sink := &eventRecorder{}
	logger := logging.New(logging.Options{Sink: sink}).With(logging.Fields{Component: "fetch", Source: "ZDF", RunID: "run-7"})
	ctx := logging.WithLogger(withPhase(context.Background(), "program_items"), logger)
	for i := 0; i < 7; i++ {
		f.ReportFailure(ctx, "item could not be saved")
	}
	f.FlushFailureSummary(ctx)
	events := sink.all()
	if len(events) != 6 {
		t.Fatalf("expected five samples and one aggregate, got %d: %+v", len(events), events)
	}
	if !strings.Contains(events[5].Message, "2 additional failures in phase program_items") {
		t.Fatalf("unexpected aggregate message: %q", events[5].Message)
	}
	if got := f.Run.Counters.Snapshot().Failures; got != 7 {
		t.Fatalf("expected all failures counted, got %d", got)
	}
}

// selectiveParser only accepts days that are not before a cutoff.
type selectiveParser struct {
	recordingParser
	cutoff time.Time
}

func (p *selectiveParser) Base() *Parser { return &p.Parser }

func (p *selectiveParser) IsDateValidToFetch(day *time.Time) (bool, error) {
	if day.Before(p.cutoff) {
		return false, errors.New("day is too far in the past")
	}
	return true, nil
}

func TestFetchSkipsUnavailableDaysInsteadOfFailing(t *testing.T) {
	cfg := config.AppConfig{
		DbType: "sqlite", DbHost: filepath.Join(t.TempDir(), "test.sqlite"), TimeZone: "UTC",
		ServerHost: "127.0.0.1", ServerPort: 8080, EnableProgramEntryCollection: true,
	}
	s, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate test store: %v", err)
	}
	f := &Fetcher{Config: cfg, Store: s, Run: NewFetchRun()}

	// three days, only the last two are available
	window := NewSpecificWindow(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC))
	parser := &selectiveParser{cutoff: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)}
	if err := f.FetchAll(context.Background(), []Source{{Key: "ARD", Parser: parser, Workers: 1}}, window); err != nil {
		t.Fatalf("unavailable days must be skipped, got: %v", err)
	}
	channels := model.GetChannelsOfFamily(s.DB, model.GetChannelFamily(s.DB, "ARD"))
	if len(parser.handledDays) != 2*len(channels) {
		t.Fatalf("expected %d handled days, got %d", 2*len(channels), len(parser.handledDays))
	}
	if parser.postProcess == nil {
		t.Fatal("post processing must still run when days were skipped")
	}

	// no day at all is available: still no failure
	parser = &selectiveParser{cutoff: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := f.FetchAll(context.Background(), []Source{{Key: "ARD", Parser: parser, Workers: 1}}, window); err != nil {
		t.Fatalf("a window without available days must not fail, got: %v", err)
	}
	if len(parser.handledDays) != 0 {
		t.Fatalf("expected no handled days, got %d", len(parser.handledDays))
	}
}
