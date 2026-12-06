package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "startup failed: %v\n", err)
		os.Exit(1)
	}
}

// run keeps startup logic testable and ensures deferred cleanups execute before exiting.
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))
	slog.SetDefault(logger)

	logger.Info("configuration loaded",
		"max_video_mb", cfg.MaxVideoMB,
		"max_duration_sec", cfg.MaxDurationSec,
		"workers", cfg.Workers,
		"rate_limit_per_min", cfg.RateLimitPerMin,
		"db_path", cfg.DBPath,
		"log_level", cfg.LogLevel.String(),
	)

	if err := config.CheckDependencies(); err != nil {
		logger.Error("required external dependency missing", "error", err)
		return fmt.Errorf("check dependencies: %w", err)
	}

	logger.Info("phase 0 bootstrap complete; ready for whatsapp transport wiring")
	return nil
}
