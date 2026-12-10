package logger

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/lmittmann/tint"

	"github.com/thec1oud/billing/internal/config"
)

type LogWriterAdapter interface {
	GetWriter() (io.Writer, error)
	Close() error
}

type ConsoleAdapter struct{}

func (c *ConsoleAdapter) GetWriter() (io.Writer, error) {
	return os.Stdout, nil
}

func (c *ConsoleAdapter) Close() error {
	return nil // No-op for stdout
}

func InitGlobalLogger(cfg *config.Config) ([]io.Closer, error) {
	var writers []io.Writer
	var closers []io.Closer

	for _, target := range cfg.LogTargets {
		switch target {
		case config.TargetConsole:
			adapter := &ConsoleAdapter{}
			w, err := adapter.GetWriter()
			if err != nil {
				return nil, fmt.Errorf("failed to initialize console adapter: %w", err)
			}
			writers = append(writers, w)
			closers = append(closers, adapter)

		case config.TargetFile:
			return nil, fmt.Errorf("log target 'FILE' is declared but not yet implemented")

		default:
			// Fallback to console for unknown/unhandled target types
			adapter := &ConsoleAdapter{}
			w, _ := adapter.GetWriter()
			writers = append(writers, w)
			closers = append(closers, adapter)
		}
	}

	// GUARD: If LogTargets was empty or failed to parse, fallback to os.Stdout directly
	if len(writers) == 0 {
		writers = append(writers, os.Stdout)
	}

	combinedWriter := io.MultiWriter(writers...)

	// Configure log level based on environment
	opts := &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}

	if strings.EqualFold(cfg.AppEnv, "development") {
		opts.Level = slog.LevelDebug
		opts.AddSource = true // Helps trace log origin during dev
	}

	var appLogger *slog.Logger
	if strings.EqualFold(cfg.AppEnv, "production") {
		appLogger = slog.New(slog.NewJSONHandler(combinedWriter, opts))
	} else {
		appLogger = slog.New(tint.NewTextHandler(combinedWriter, &tint.Options{
			Level:      opts.Level,
			TimeFormat: time.RFC3339,
			AddSource:  opts.AddSource,
		}))
	}

	// 1. Set global slog default
	slog.SetDefault(appLogger)

	// 2. Redirect standard log package output (used by third-party packages / driver internals) to slog
	log.SetFlags(0)
	log.SetOutput(slog.NewLogLogger(appLogger.Handler(), slog.LevelInfo).Writer())

	appLogger.Info("logger pipeline initialized successfully",
		slog.String("env", cfg.AppEnv),
		slog.Int("targets_count", len(writers)),
	)

	return closers, nil
}

// Err returns a standardized error attribute for all error cases.
func Err(err error) slog.Attr {
	return slog.Any("error", err)
}

// ForComponent creates a child logger tagged with the submodule name.
func ForComponent(name string) *slog.Logger {
	return slog.Default().With(slog.String("component", name))
}

type requestIDKey struct{}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, requestID)
}

func RequestID(ctx context.Context) string {
	requestID, _ := ctx.Value(requestIDKey{}).(string)
	return requestID
}

func FromContext(ctx context.Context, log *slog.Logger) *slog.Logger {
	if requestID := RequestID(ctx); requestID != "" {
		return log.With(slog.String("request_id", requestID))
	}
	return log
}
