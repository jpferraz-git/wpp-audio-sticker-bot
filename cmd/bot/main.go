package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/config"
	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/whatsapp"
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

	// Cancel root context cleanly on Ctrl+C (SIGINT) or container stop (SIGTERM).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	bot, err := whatsapp.NewBot(ctx, cfg.DBPath, cfg.MaxDurationSec, logger)
	if err != nil {
		return fmt.Errorf("init whatsapp bot: %w", err)
	}
	defer func() {
		if closeErr := bot.Close(); closeErr != nil {
			logger.Error("failed to close whatsapp bot cleanly", "error", closeErr)
		}
	}()

	if err := bot.Connect(ctx); err != nil {
		return fmt.Errorf("connect whatsapp bot: %w", err)
	}

	logger.Info("bot is running; press Ctrl+C to shut down gracefully")
	<-ctx.Done()
	logger.Info("shutdown signal received; closing connections")
	return nil
}
