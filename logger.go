package tradewind

import (
	"context"
	"sync"
)

// Logger is the logging interface the library writes to. The host
// supplies an implementation with SetLogger; with none set the library
// is silent. A component also accepts its own logger through its
// With*Logger option (or SetLogger method where the constructor takes
// no options): the component writes to its own logger when one is
// set, otherwise to the process-global logger, so a host running two
// adapters can separate their logs. Activity is a structured
// audit-style entry.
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
// restores silent (no-op) logging. It is the global default: a
// component with its own logger (see the With*Logger options) writes
// to that logger instead of this one.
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

// effectiveLogger returns the logger a component writes to: its own
// logger when one was set, otherwise the process-global logger
// installed with SetLogger, or nil when neither is set.
func effectiveLogger(instance Logger) Logger {
	if instance != nil {
		return instance
	}

	return getLogger()
}

// logErrorTo forwards msg and args to the Error method of the logger
// the component writes to (its own logger, else the global one), and
// drops the entry when no logger is set.
func logErrorTo(l Logger, ctx context.Context, msg string, args ...any) {
	if logger := effectiveLogger(l); logger != nil {
		logger.Error(ctx, msg, args...)
	}
}

// logWarnTo forwards msg and args to the Warn method of the logger
// the component writes to (its own logger, else the global one), and
// drops the entry when no logger is set.
func logWarnTo(l Logger, ctx context.Context, msg string, args ...any) {
	if logger := effectiveLogger(l); logger != nil {
		logger.Warn(ctx, msg, args...)
	}
}

// logInfoTo forwards msg and args to the Info method of the logger
// the component writes to (its own logger, else the global one), and
// drops the entry when no logger is set.
func logInfoTo(l Logger, ctx context.Context, msg string, args ...any) {
	if logger := effectiveLogger(l); logger != nil {
		logger.Info(ctx, msg, args...)
	}
}

// logActivityTo forwards a structured audit entry to the Activity
// method of the logger the component writes to (its own logger, else
// the global one), and drops the entry when no logger is set.
func logActivityTo(l Logger, ctx context.Context, category, severity, message, symbol string, details map[string]any) {
	if logger := effectiveLogger(l); logger != nil {
		logger.Activity(ctx, category, severity, message, symbol, details)
	}
}

// LogError forwards msg and args to the Error method of the logger installed with SetLogger, and drops the entry when no logger is set.
func LogError(ctx context.Context, msg string, args ...any) {
	if l := getLogger(); l != nil {
		l.Error(ctx, msg, args...)
	}
}

// LogWarn forwards msg and args to the Warn method of the logger installed with SetLogger, and drops the entry when no logger is set.
func LogWarn(ctx context.Context, msg string, args ...any) {
	if l := getLogger(); l != nil {
		l.Warn(ctx, msg, args...)
	}
}

// LogInfo forwards msg and args to the Info method of the logger installed with SetLogger, and drops the entry when no logger is set.
func LogInfo(ctx context.Context, msg string, args ...any) {
	if l := getLogger(); l != nil {
		l.Info(ctx, msg, args...)
	}
}

// LogActivity forwards a structured audit entry, category, severity, message, symbol, and details, to the Activity method of the logger installed with SetLogger, and drops the entry when no logger is set.
func LogActivity(ctx context.Context, category, severity, message, symbol string, details map[string]any) {
	if l := getLogger(); l != nil {
		l.Activity(ctx, category, severity, message, symbol, details)
	}
}
