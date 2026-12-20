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

// Package logging provides human-readable CLI logging and the persisted event
// log without coupling either sink to the code producing events.
package logging

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"sync"
	"time"
)

const (
	LevelDebug = slog.LevelDebug
	LevelInfo  = slog.LevelInfo
	LevelWarn  = slog.LevelWarn
	LevelError = slog.LevelError
)

const (
	attrComponent = "component"
	attrSource    = "source"
	attrRunID     = "fetch_run_id"
)

// Fields are the fixed, filterable context attached to log events.
type Fields struct {
	Component string
	Source    string
	RunID     string
}

// Event is one entry destined for the persisted event log.
type Event struct {
	Level     string
	Component string
	Source    string
	RunID     string
	Message   string
}

// EventSink persists event log entries. Implementations must be safe for
// concurrent use.
type EventSink interface {
	AppendEvent(ctx context.Context, event Event) error
}

// Options configures a Logger.
type Options struct {
	Writer io.Writer
	Level  slog.Level
	Sink   EventSink
}

type consoleSink struct {
	mu    sync.Mutex
	write io.Writer
	level slog.Level
}

// Logger writes human-readable records to the CLI and, unless created
// console-only, meaningful records to the event sink.
type Logger struct {
	logger  *slog.Logger
	console *consoleSink
	fields  Fields
}

type loggerContextKey struct{}

// New builds a logger with independent console and event-log thresholds.
func New(options Options) *Logger {
	writer := options.Writer
	if writer == nil {
		writer = io.Discard
	}
	console := &consoleSink{write: writer, level: options.Level}
	handlers := []slog.Handler{newConsoleHandler(console)}
	if options.Sink != nil {
		handlers = append(handlers, newEventHandler(options.Sink, console))
	}
	return &Logger{
		logger:  slog.New(newMultiHandler(handlers)),
		console: console,
	}
}

// WithoutEvents returns a logger that uses the same console configuration but
// never writes persisted events.
func (l *Logger) WithoutEvents() *Logger {
	handler := newConsoleHandler(l.console)
	attrs := make([]slog.Attr, 0, 3)
	if l.fields.Component != "" {
		attrs = append(attrs, slog.String(attrComponent, l.fields.Component))
	}
	if l.fields.Source != "" {
		attrs = append(attrs, slog.String(attrSource, l.fields.Source))
	}
	if l.fields.RunID != "" {
		attrs = append(attrs, slog.String(attrRunID, l.fields.RunID))
	}
	if len(attrs) > 0 {
		handler = handler.WithAttrs(attrs)
	}
	return &Logger{
		logger:  slog.New(handler),
		console: l.console,
		fields:  l.fields,
	}
}

// With derives a logger with additional context. Non-empty fields replace the
// corresponding inherited values.
func (l *Logger) With(fields Fields) *Logger {
	merged := l.fields
	attrs := make([]any, 0, 3)
	if fields.Component != "" {
		merged.Component = fields.Component
		attrs = append(attrs, attrComponent, fields.Component)
	}
	if fields.Source != "" {
		merged.Source = fields.Source
		attrs = append(attrs, attrSource, fields.Source)
	}
	if fields.RunID != "" {
		merged.RunID = fields.RunID
		attrs = append(attrs, attrRunID, fields.RunID)
	}
	return &Logger{
		logger:  l.logger.With(attrs...),
		console: l.console,
		fields:  merged,
	}
}

func (l *Logger) Debug(ctx context.Context, message string) {
	l.logger.DebugContext(ctx, SanitizeText(message))
}

func (l *Logger) Info(ctx context.Context, message string) {
	l.logger.InfoContext(ctx, SanitizeText(message))
}

func (l *Logger) Warn(ctx context.Context, message string) {
	l.logger.WarnContext(ctx, SanitizeText(message))
}

func (l *Logger) Error(ctx context.Context, message string) {
	l.logger.ErrorContext(ctx, SanitizeText(message))
}

var discardLogger = New(Options{Writer: io.Discard, Level: slog.LevelError + 1})

// WithLogger attaches a logger to a context.
func WithLogger(ctx context.Context, logger *Logger) context.Context {
	return context.WithValue(ctx, loggerContextKey{}, logger)
}

// From returns the logger attached to ctx, or a silent logger when none exists.
func From(ctx context.Context) *Logger {
	if logger, ok := ctx.Value(loggerContextKey{}).(*Logger); ok && logger != nil {
		return logger
	}
	return discardLogger
}

// FieldsFrom returns the context fields attached to ctx.
func FieldsFrom(ctx context.Context) Fields {
	return From(ctx).fields
}

// NewRunID generates an opaque identifier that groups all events of a fetch run.
func NewRunID() string {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return time.Now().UTC().Format("20060102T150405Z")
	}
	return time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(suffix)
}

type loggedError struct {
	err error
}

func (e *loggedError) Error() string { return e.err.Error() }
func (e *loggedError) Unwrap() error { return e.err }

// MarkLogged marks an error as already represented in a log entry.
func MarkLogged(err error) error {
	if err == nil {
		return nil
	}
	return &loggedError{err: err}
}

// IsLogged reports whether err was already represented in a log entry.
func IsLogged(err error) bool {
	for err != nil {
		if _, ok := err.(*loggedError); ok {
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}
