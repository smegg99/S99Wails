// shell/wailslog/wailslog.go

// Package wailslog sends the lines of Wails' own logger to s99logger, without the ones that bury or endanger an app's log.
package wailslog

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/smegg99/s99logger"
	"github.com/wailsapp/wails/v3/pkg/errs"
)

// returned must match the start of the line Wails v3.1.0 writes for the error of a bound method.
var returned = string(errs.BindingCallFailedError) + ": Bound method returned an error"

// served must match the end of the line Wails v3.1.0 writes for each file its asset server hands the webview.
const served = "] Handling request"

// Level is the level of Wails' logger in an app that logs at app. Its info lines go out only when the app logs debug.
func Level(app s99logger.Level) slog.Level {
	switch app {
	case s99logger.LevelDebug:
		return slog.LevelInfo
	case s99logger.LevelError:
		return slog.LevelError
	}
	return slog.LevelWarn
}

// Handler logs Wails' lines from Level(app) up as event id, on the logger that is the default when each is written.
// The error of a bound method counts as info, because the page gets it: an app that wants an unexpected one in its log
// writes it in application.Options.MarshalError. The line for each served file counts as debug.
func Handler(id s99logger.MessageID, app s99logger.Level) slog.Handler {
	return &handler{id: id, floor: Level(app)}
}

// handler must hold its floor: below info Wails logs every binding call with its arguments, passwords included.
type handler struct {
	id    s99logger.MessageID
	floor slog.Level
	// with holds the WithAttrs and WithGroup calls, repeated for each line because the default logger can change.
	with []func(slog.Handler) slog.Handler
}

func (h *handler) Enabled(_ context.Context, level slog.Level) bool { return level >= h.floor }

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	switch {
	case strings.HasPrefix(r.Message, returned):
		r.Level = slog.LevelInfo
	case strings.HasSuffix(r.Message, served):
		r.Level = slog.LevelDebug
	}
	if r.Level < h.floor {
		return nil
	}
	next := s99logger.Default().SlogHandler(h.id)
	for _, with := range h.with {
		next = with(next)
	}
	return next.Handle(ctx, r)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.and(func(next slog.Handler) slog.Handler { return next.WithAttrs(attrs) })
}

func (h *handler) WithGroup(name string) slog.Handler {
	return h.and(func(next slog.Handler) slog.Handler { return next.WithGroup(name) })
}

func (h *handler) and(with func(slog.Handler) slog.Handler) slog.Handler {
	return &handler{id: h.id, floor: h.floor, with: append(slices.Clone(h.with), with)}
}
