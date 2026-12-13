package config

import (
	"errors"
	"log/slog"
	"os"
	"testing"
)

func TestLoad(t *testing.T) {
	allKeys := []string{
		"BOT_MAX_VIDEO_MB",
		"BOT_MAX_DURATION_SEC",
		"BOT_WORKERS",
		"BOT_RATE_LIMIT_PER_MIN",
		"BOT_DB_PATH",
		"BOT_HTTP_ADDR",
		"BOT_PHONE_NUMBER",
		"BOT_LOG_LEVEL",
	}

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr error
	}{
		{
			name: "defaults when env vars are unset",
			want: Config{
				MaxVideoMB:      defaultMaxVideoMB,
				MaxDurationSec:  defaultMaxDurationSec,
				Workers:         defaultWorkers,
				RateLimitPerMin: defaultRateLimitPerMin,
				DBPath:          defaultDBPath,
				HTTPAddr:        defaultHTTPAddr,
				LogLevel:        defaultLogLevel,
			},
		},
		{
			name: "custom valid overrides",
			env: map[string]string{
				"BOT_MAX_VIDEO_MB":       "25",
				"BOT_MAX_DURATION_SEC":   "15",
				"BOT_WORKERS":            "8",
				"BOT_RATE_LIMIT_PER_MIN": "12",
				"BOT_DB_PATH":            "/tmp/custom.db",
				"BOT_HTTP_ADDR":          "127.0.0.1:9090",
				"BOT_PHONE_NUMBER":       "5511999999999",
				"BOT_LOG_LEVEL":          "debug",
			},
			want: Config{
				MaxVideoMB:      25,
				MaxDurationSec:  15,
				Workers:         8,
				RateLimitPerMin: 12,
				DBPath:          "/tmp/custom.db",
				HTTPAddr:        "127.0.0.1:9090",
				BotPhone:        "5511999999999",
				LogLevel:        slog.LevelDebug,
			},
		},
		{
			name: "case-insensitive log level",
			env: map[string]string{
				"BOT_LOG_LEVEL": "WARN",
			},
			want: Config{
				MaxVideoMB:      defaultMaxVideoMB,
				MaxDurationSec:  defaultMaxDurationSec,
				Workers:         defaultWorkers,
				RateLimitPerMin: defaultRateLimitPerMin,
				DBPath:          defaultDBPath,
				HTTPAddr:        defaultHTTPAddr,
				LogLevel:        slog.LevelWarn,
			},
		},
		{
			name: "non-integer max video mb",
			env: map[string]string{
				"BOT_MAX_VIDEO_MB": "abc",
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "zero max video mb",
			env: map[string]string{
				"BOT_MAX_VIDEO_MB": "0",
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "excessive max video mb",
			env: map[string]string{
				"BOT_MAX_VIDEO_MB": "101",
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "excessive max duration sec",
			env: map[string]string{
				"BOT_MAX_DURATION_SEC": "31",
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "zero workers",
			env: map[string]string{
				"BOT_WORKERS": "0",
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "negative rate limit",
			env: map[string]string{
				"BOT_RATE_LIMIT_PER_MIN": "-1",
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "blank db path",
			env: map[string]string{
				"BOT_DB_PATH": "   ",
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "invalid log level",
			env: map[string]string{
				"BOT_LOG_LEVEL": "verbose",
			},
			wantErr: ErrInvalidConfig,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Clear BOT_* vars hermetically while letting t.Setenv restore any host values.
			for _, k := range allKeys {
				t.Setenv(k, "")
				if err := os.Unsetenv(k); err != nil {
					t.Fatalf("unset %s: %v", k, err)
				}
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			got, err := Load()
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Load() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("Load() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCheckDependenciesMissingFFmpeg(t *testing.T) {
	// Point PATH to an empty temp directory so the check does not depend on host tools.
	t.Setenv("PATH", t.TempDir())

	err := CheckDependencies()
	if !errors.Is(err, ErrMissingDependency) {
		t.Fatalf("CheckDependencies() error = %v, want %v", err, ErrMissingDependency)
	}
}
