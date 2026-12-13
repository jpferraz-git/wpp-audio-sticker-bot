package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const (
	defaultMaxVideoMB      = 16
	defaultMaxDurationSec  = 10
	defaultWorkers         = 4
	defaultRateLimitPerMin = 5
	defaultDBPath          = "data/session.db"
	defaultHTTPAddr        = ":8080"
	defaultLogLevel        = slog.LevelInfo
)

var (
	// ErrInvalidConfig is wrapped when an environment variable fails parsing or bounds validation.
	ErrInvalidConfig = errors.New("invalid configuration")

	// ErrMissingDependency is wrapped when a required external binary is not found in PATH.
	ErrMissingDependency = errors.New("missing runtime dependency")
)

// Config holds runtime limits, paths, web server settings, and logging settings loaded from env vars.
type Config struct {
	MaxVideoMB      int
	MaxDurationSec  int
	Workers         int
	RateLimitPerMin int
	DBPath          string
	HTTPAddr        string
	BotPhone        string
	LogLevel        slog.Level
}

// Load parses BOT_* environment variables with safe defaults and validates all limits fail-fast.
func Load() (Config, error) {
	maxVideoMB, err := parseIntEnv("BOT_MAX_VIDEO_MB", defaultMaxVideoMB)
	if err != nil {
		return Config{}, err
	}
	maxDurationSec, err := parseIntEnv("BOT_MAX_DURATION_SEC", defaultMaxDurationSec)
	if err != nil {
		return Config{}, err
	}
	workers, err := parseIntEnv("BOT_WORKERS", defaultWorkers)
	if err != nil {
		return Config{}, err
	}
	rateLimitPerMin, err := parseIntEnv("BOT_RATE_LIMIT_PER_MIN", defaultRateLimitPerMin)
	if err != nil {
		return Config{}, err
	}
	logLevel, err := parseLogLevelEnv("BOT_LOG_LEVEL", defaultLogLevel)
	if err != nil {
		return Config{}, err
	}

	dbPath := defaultDBPath
	if raw, ok := os.LookupEnv("BOT_DB_PATH"); ok {
		dbPath = strings.TrimSpace(raw)
	}

	httpAddr := defaultHTTPAddr
	if raw, ok := os.LookupEnv("BOT_HTTP_ADDR"); ok {
		httpAddr = strings.TrimSpace(raw)
	}

	botPhone := strings.TrimSpace(os.Getenv("BOT_PHONE_NUMBER"))

	cfg := Config{
		MaxVideoMB:      maxVideoMB,
		MaxDurationSec:  maxDurationSec,
		Workers:         workers,
		RateLimitPerMin: rateLimitPerMin,
		DBPath:          dbPath,
		HTTPAddr:        httpAddr,
		BotPhone:        botPhone,
		LogLevel:        logLevel,
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate enforces anti-abuse bounds so misconfiguration fails before accepting traffic.
func (c Config) Validate() error {
	if c.MaxVideoMB < 1 || c.MaxVideoMB > 100 {
		return fmt.Errorf("%w: BOT_MAX_VIDEO_MB must be between 1 and 100, got %d", ErrInvalidConfig, c.MaxVideoMB)
	}
	if c.MaxDurationSec < 1 || c.MaxDurationSec > 30 {
		return fmt.Errorf("%w: BOT_MAX_DURATION_SEC must be between 1 and 30, got %d", ErrInvalidConfig, c.MaxDurationSec)
	}
	if c.Workers < 1 || c.Workers > 64 {
		return fmt.Errorf("%w: BOT_WORKERS must be between 1 and 64, got %d", ErrInvalidConfig, c.Workers)
	}
	if c.RateLimitPerMin < 1 {
		return fmt.Errorf("%w: BOT_RATE_LIMIT_PER_MIN must be >= 1, got %d", ErrInvalidConfig, c.RateLimitPerMin)
	}
	if strings.TrimSpace(c.DBPath) == "" {
		return fmt.Errorf("%w: BOT_DB_PATH must not be empty", ErrInvalidConfig)
	}
	return nil
}

// CheckDependencies verifies required external binaries exist in PATH for fail-fast startup.
func CheckDependencies() error {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return fmt.Errorf("%w: ffmpeg not found in PATH (install via 'sudo apt install ffmpeg'): %w", ErrMissingDependency, err)
	}
	return nil
}

func parseIntEnv(key string, defaultVal int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return defaultVal, nil
	}
	val, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("%w: %s=%q must be an integer: %w", ErrInvalidConfig, key, raw, err)
	}
	return val, nil
}

func parseLogLevelEnv(key string, defaultVal slog.Level) (slog.Level, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return defaultVal, nil
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("%w: %s=%q must be one of debug, info, warn, error", ErrInvalidConfig, key, raw)
	}
}
