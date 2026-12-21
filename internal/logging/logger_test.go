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
// You should have received a copy of the GNU Affero General Public License
// along with this program.
// If not, see <https://www.gnu.org/licenses/>.

package logging

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

type memorySink struct {
	mu     sync.Mutex
	events []Event
	err    error
}

func (s *memorySink) AppendEvent(_ context.Context, event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.events = append(s.events, event)
	return nil
}

func (s *memorySink) snapshot() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Event(nil), s.events...)
}

func TestLoggerWritesScopedConsoleAndEventEntries(t *testing.T) {
	var console bytes.Buffer
	sink := &memorySink{}
	logger := New(Options{Writer: &console, Level: LevelInfo, Sink: sink}).
		With(Fields{Component: "fetch", Source: "ARD", RunID: "run-1"})
	ctx := context.Background()
	logger.Info(ctx, "Fetching 8 channels over 9 days")
	logger.Debug(ctx, "Skipping one date")
	logger.Warn(ctx, "Source finished with failures")

	output := console.String()
	if !strings.Contains(output, "INFO  fetch ARD run=run-1 Fetching 8 channels over 9 days") {
		t.Fatalf("console output missing scoped info entry: %q", output)
	}
	if strings.Contains(output, "Skipping one date") {
		t.Fatalf("info-level console printed debug entry: %q", output)
	}
	events := sink.snapshot()
	if len(events) != 2 {
		t.Fatalf("expected two persisted events, got %+v", events)
	}
	if events[0].Level != "info" || events[0].Source != "ARD" || events[0].RunID != "run-1" || events[0].Component != "fetch" {
		t.Fatalf("unexpected persisted context: %+v", events[0])
	}
	if events[1].Level != "warn" {
		t.Fatalf("expected warn severity, got %+v", events[1])
	}
}

func TestDebugConsoleOutputDoesNotPersist(t *testing.T) {
	var console bytes.Buffer
	sink := &memorySink{}
	logger := New(Options{Writer: &console, Level: LevelDebug, Sink: sink})
	logger.Debug(context.Background(), "technical detail")
	if !strings.Contains(console.String(), "DEBUG") {
		t.Fatalf("expected debug output, got %q", console.String())
	}
	if events := sink.snapshot(); len(events) != 0 {
		t.Fatalf("debug output must not be persisted: %+v", events)
	}
}

func TestEventWriteFailureFallsBackToConsoleWithoutFailingCaller(t *testing.T) {
	var console bytes.Buffer
	sink := &memorySink{err: errors.New("database unavailable")}
	logger := New(Options{Writer: &console, Level: LevelInfo, Sink: sink}).
		With(Fields{Component: "fetch", Source: "ZDF", RunID: "run-2"})
	logger.Info(context.Background(), "Source started")
	output := console.String()
	if !strings.Contains(output, "Source started") {
		t.Fatalf("console should contain original entry: %q", output)
	}
	if !strings.Contains(output, "WARN  logging ZDF run=run-2 Could not write event log: database unavailable") {
		t.Fatalf("console should contain a fallback warning: %q", output)
	}
}

func TestConsoleOnlyLoggerDoesNotPersist(t *testing.T) {
	var console bytes.Buffer
	sink := &memorySink{}
	logger := New(Options{Writer: &console, Level: LevelInfo, Sink: sink})
	logger.WithoutEvents().Error(context.Background(), "request failed")
	if events := sink.snapshot(); len(events) != 0 {
		t.Fatalf("console-only logger persisted events: %+v", events)
	}
	if !strings.Contains(console.String(), "request failed") {
		t.Fatalf("console-only logger did not write output: %q", console.String())
	}
}

func TestLoggerRedactsSecretsInURLs(t *testing.T) {
	var console bytes.Buffer
	sink := &memorySink{}
	logger := New(Options{Writer: &console, Level: LevelInfo, Sink: sink})
	logger.Error(context.Background(), `request to https://user:secret@example.test/path?apikey=secret#token failed`)
	for _, output := range []string{console.String(), sink.snapshot()[0].Message} {
		if !strings.Contains(output, "https://example.test/path") {
			t.Fatalf("expected sanitized URL, got %q", output)
		}
		for _, secret := range []string{"user", "pass", "secret", "apikey", "token"} {
			if strings.Contains(output, secret) {
				t.Fatalf("log output leaked %q: %q", secret, output)
			}
		}
	}
}

func TestSanitizeURLKeepsTrailingPunctuation(t *testing.T) {
	got := SanitizeURL("https://example.test/path?token=abc).")
	want := "https://example.test/path)."
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestSamplerCapsAndAggregatesPerGroup(t *testing.T) {
	sampler := NewSampler(2)
	for i := 0; i < 5; i++ {
		sampler.Allow("ARD|program_items", fmt.Sprintf("failure %d", i))
	}
	sampler.Allow("ARD|tv_shows", "other failure")
	suppressed := sampler.TakeSuppressed()
	if len(suppressed) != 1 {
		t.Fatalf("expected one suppressed group, got %+v", suppressed)
	}
	group := suppressed["ARD|program_items"]
	if group.Count != 3 || group.Last != "failure 4" {
		t.Fatalf("unexpected aggregate: %+v", group)
	}
	if next := sampler.TakeSuppressed(); len(next) != 0 {
		t.Fatalf("expected aggregates to be cleared, got %+v", next)
	}
}

func TestMarkLoggedSurvivesWrapping(t *testing.T) {
	original := errors.New("fetch failed")
	wrapped := fmt.Errorf("outer: %w", MarkLogged(original))
	if !IsLogged(wrapped) {
		t.Fatal("expected wrapped logged error to be detected")
	}
	if IsLogged(errors.New("plain")) {
		t.Fatal("plain error must not be treated as logged")
	}
}
