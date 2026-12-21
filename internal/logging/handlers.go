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
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

type multiHandler struct {
	handlers []slog.Handler
}

func newMultiHandler(handlers []slog.Handler) slog.Handler {
	return &multiHandler{handlers: handlers}
}

func (h *multiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, handler := range h.handlers {
		if handler.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (h *multiHandler) Handle(ctx context.Context, record slog.Record) error {
	for _, handler := range h.handlers {
		if handler.Enabled(ctx, record.Level) {
			if err := handler.Handle(ctx, record.Clone()); err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := make([]slog.Handler, 0, len(h.handlers))
	for _, handler := range h.handlers {
		next = append(next, handler.WithAttrs(attrs))
	}
	return &multiHandler{handlers: next}
}

func (h *multiHandler) WithGroup(name string) slog.Handler {
	next := make([]slog.Handler, 0, len(h.handlers))
	for _, handler := range h.handlers {
		next = append(next, handler.WithGroup(name))
	}
	return &multiHandler{handlers: next}
}

type consoleHandler struct {
	console *consoleSink
	attrs   []slog.Attr
}

func newConsoleHandler(console *consoleSink) slog.Handler {
	return &consoleHandler{console: console}
}

func (h *consoleHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.console.level
}

func (h *consoleHandler) Handle(_ context.Context, record slog.Record) error {
	writeConsoleEntry(h.console, record.Time, record.Level, extractFields(h.attrs, record), record.Message)
	return nil
}

func (h *consoleHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	combined := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	combined = append(combined, h.attrs...)
	combined = append(combined, attrs...)
	return &consoleHandler{console: h.console, attrs: combined}
}

func (h *consoleHandler) WithGroup(_ string) slog.Handler { return h }

func writeConsoleEntry(console *consoleSink, at time.Time, level slog.Level, fields Fields, message string) {
	component := fields.Component
	if component == "" {
		component = "oerc"
	}
	line := fmt.Sprintf("%s %-5s %s", at.Local().Format("2006-01-02 15:04:05"), levelName(level), component)
	if fields.Source != "" {
		line += " " + fields.Source
	}
	if fields.RunID != "" {
		line += " run=" + fields.RunID
	}
	line += " " + message + "\n"

	console.mu.Lock()
	defer console.mu.Unlock()
	_, _ = console.write.Write([]byte(line))
}

type eventHandler struct {
	sink    EventSink
	console *consoleSink
	attrs   []slog.Attr
}

func newEventHandler(sink EventSink, console *consoleSink) slog.Handler {
	return &eventHandler{sink: sink, console: console}
}

func (h *eventHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelInfo
}

func (h *eventHandler) Handle(ctx context.Context, record slog.Record) error {
	fields := extractFields(h.attrs, record)
	event := Event{
		Level:     eventLevelName(record.Level),
		Component: fields.Component,
		Source:    fields.Source,
		RunID:     fields.RunID,
		Message:   record.Message,
	}
	if h.sink == nil {
		return nil
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := h.sink.AppendEvent(writeCtx, event); err != nil {
		writeConsoleEntry(h.console, time.Now(), slog.LevelWarn, Fields{
			Component: "logging",
			Source:    fields.Source,
			RunID:     fields.RunID,
		}, "Could not write event log: "+SanitizeText(err.Error()))
	}
	return nil
}

func (h *eventHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	combined := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	combined = append(combined, h.attrs...)
	combined = append(combined, attrs...)
	return &eventHandler{sink: h.sink, console: h.console, attrs: combined}
}

func (h *eventHandler) WithGroup(_ string) slog.Handler { return h }

func extractFields(attrs []slog.Attr, record slog.Record) Fields {
	var fields Fields
	apply := func(attr slog.Attr) {
		attr.Value = attr.Value.Resolve()
		if attr.Value.Kind() != slog.KindString {
			return
		}
		switch attr.Key {
		case attrComponent:
			fields.Component = attr.Value.String()
		case attrSource:
			fields.Source = attr.Value.String()
		case attrRunID:
			fields.RunID = attr.Value.String()
		}
	}
	for _, attr := range attrs {
		apply(attr)
	}
	record.Attrs(func(attr slog.Attr) bool {
		apply(attr)
		return true
	})
	return fields
}

func levelName(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return "ERROR"
	case level >= slog.LevelWarn:
		return "WARN"
	case level >= slog.LevelInfo:
		return "INFO"
	default:
		return "DEBUG"
	}
}

func eventLevelName(level slog.Level) string {
	return strings.ToLower(levelName(level))
}
