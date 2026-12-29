// shell/wailslog/wailslog_test.go

package wailslog

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/smegg99/s99logger"
	"github.com/smegg99/s99logger/logtest"
	"github.com/wailsapp/wails/v3/pkg/errs"
)

const runtimeLine = "wails_runtime"

func TestWailsLogsOneLevelBehindTheApp(t *testing.T) {
	for level, want := range map[s99logger.Level]slog.Level{
		s99logger.LevelDebug: slog.LevelInfo,
		s99logger.LevelInfo:  slog.LevelWarn,
		s99logger.LevelWarn:  slog.LevelWarn,
		s99logger.LevelError: slog.LevelError,
	} {
		if got := Level(level); got != want {
			t.Errorf("app at %s: Wails at %s, want %s", level, got, want)
		}
	}
}

func TestAnErrorTheWindowGetsIsQuiet(t *testing.T) {
	refused := errs.WrapBindingCallFailedErrorf(errors.New("api: 422 error.validation"), "Bound method returned an error").Error()
	for _, level := range []s99logger.Level{s99logger.LevelInfo, s99logger.LevelWarn, s99logger.LevelError} {
		records := logtest.Capture(t)
		wails := slog.New(Handler(runtimeLine, level))
		wails.Error(refused)
		wails.Error("systray error: failed to register")
		lines := records.Of(runtimeLine)
		if len(lines) != 1 || lines[0].Level != s99logger.LevelError {
			t.Fatalf("app at %s: lines = %+v, want only Wails' own error", level, lines)
		}
		if detail, _ := lines[0].Get("detail"); detail != "systray error: failed to register" {
			t.Errorf("app at %s: detail = %q", level, detail)
		}
	}
	records := logtest.Capture(t)
	slog.New(Handler(runtimeLine, s99logger.LevelDebug)).Error(refused)
	if lines := records.Of(runtimeLine); len(lines) != 1 || lines[0].Level != s99logger.LevelInfo {
		t.Errorf("app at debug: lines = %+v, want one info line", lines)
	}
}

func TestBindingArgumentsAndServedFilesNeverReachTheLog(t *testing.T) {
	records := logtest.Capture(t)
	wails := slog.New(Handler(runtimeLine, s99logger.LevelDebug))
	wails.Debug("Binding call complete:", "args", `["hunter2"]`)
	wails.Info("[AssetFileServerFS] Handling request", "url", "/_nuxt/app.js")
	if lines := records.All(); len(lines) != 0 {
		t.Errorf("lines = %+v, want none even in an app that logs debug", lines)
	}
}

func TestAttributesAndGroupsStayWithTheirLogger(t *testing.T) {
	parent := slog.New(Handler(runtimeLine, s99logger.LevelInfo)).With("source", "wails")
	left := parent.WithGroup("left").With("side", 1)
	right := parent.WithGroup("right").With("side", 2)
	// Made before the capture, so the lines also show that the handler follows the default logger.
	records := logtest.Capture(t)
	left.Error("failed", "error", errors.New("disk full"), slog.Group("db", "path", "session.db"))
	right.Warn("slow")
	lines := records.Of(runtimeLine)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	for key, want := range map[string]string{
		"source": "wails", "detail": "failed", "left.side": "1", "left.error": "disk full", "left.db.path": "session.db",
	} {
		if got, _ := lines[0].Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got, _ := lines[1].Get("right.side"); got != "2" {
		t.Errorf("right.side = %q, want 2", got)
	}
	if _, ok := lines[1].Get("left.side"); ok {
		t.Error("one group's attributes reached another")
	}
}
