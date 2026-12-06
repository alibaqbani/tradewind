package papertrade

import (
	"context"
	"sync"
)

// Logger is the logging interface the library writes to. The host
// supplies an implementation with SetLogger; with none set the library
// is silent. Activity is a structured audit-style entry.
type Logger interface {
	Error(ctx context.Context, msg string, args ...any)
	Warn(ctx context.Context, msg string, args ...any)
	Info(ctx context.Context, msg string, args ...any)
	Activity(ctx context.Context, category, severity, message, symbol string, details map[string]any)
}

var (
	loggerMu sync.RWMutex
	logger   Logger
)

// SetLogger installs the logger used by the library. Passing nil
// restores silent (no-op) logging.
func SetLogger(l Logger) {
	loggerMu.Lock()
	defer loggerMu.Unlock()
	logger = l
}

func getLogger() Logger {
	loggerMu.RLock()
	defer loggerMu.RUnlock()
	return logger
}

func logError(ctx context.Context, msg string, args ...any) {
	if l := getLogger(); l != nil {
		l.Error(ctx, msg, args...)
	}
}

func logWarn(ctx context.Context, msg string, args ...any) {
	if l := getLogger(); l != nil {
		l.Warn(ctx, msg, args...)
	}
}

func logInfo(ctx context.Context, msg string, args ...any) {
	if l := getLogger(); l != nil {
		l.Info(ctx, msg, args...)
	}
}

func logActivity(ctx context.Context, category, severity, message, symbol string, details map[string]any) {
	if l := getLogger(); l != nil {
		l.Activity(ctx, category, severity, message, symbol, details)
	}
}
