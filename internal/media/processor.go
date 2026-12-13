package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

const (
	// maxWebPBytes is WhatsApp's safe upper limit for animated WebP stickers (500 KB).
	maxWebPBytes = 500 * 1024

	// defaultJobTimeout caps a single ffmpeg conversion so corrupted clips never hang a worker.
	defaultJobTimeout = 25 * time.Second
)

var (
	// ErrNoAudioTrack is returned when the input video has no audio stream to extract.
	ErrNoAudioTrack = errors.New("video has no audio track")

	// ErrConversionFailed wraps unexpected ffmpeg execution failures.
	ErrConversionFailed = errors.New("media conversion failed")
)

// Result holds the encoded sticker animation and Opus audio ready for WhatsApp delivery.
type Result struct {
	WebP        []byte
	Opus        []byte
	DurationSec uint32
}

// FFmpegProcessor converts raw video clips into 512x512 animated WebP + 48kHz mono Ogg/Opus.
type FFmpegProcessor struct {
	Timeout time.Duration
}

// NewFFmpegProcessor creates a processor with a safe default per-job timeout.
func NewFFmpegProcessor() *FFmpegProcessor {
	return &FFmpegProcessor{Timeout: defaultJobTimeout}
}

// Convert trims the input video and encodes WebP and Ogg/Opus in parallel using errgroup.
// If either ffmpeg invocation fails, errgroup cancels the shared context to kill the sibling process immediately.
func (p *FFmpegProcessor) Convert(ctx context.Context, input []byte, start, dur time.Duration) (Result, error) {
	if len(input) == 0 {
		return Result{}, fmt.Errorf("%w: empty video payload", ErrConversionFailed)
	}
	if dur <= 0 {
		return Result{}, fmt.Errorf("%w: duration must be positive", ErrConversionFailed)
	}

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = defaultJobTimeout
	}
	jobCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Isolated temp dir guarantees zero permanent media storage and safe cleanup even on panic/error.
	tmpDir, err := os.MkdirTemp("", "wpp-sticker-*")
	if err != nil {
		return Result{}, fmt.Errorf("create temp workdir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "input.mp4")
	if err := os.WriteFile(inPath, input, 0o600); err != nil {
		return Result{}, fmt.Errorf("write temp input: %w", err)
	}

	webpPath := filepath.Join(tmpDir, "sticker.webp")
	opusPath := filepath.Join(tmpDir, "audio.ogg")

	g, gctx := errgroup.WithContext(jobCtx)

	g.Go(func() error {
		return encodeAnimatedWebP(gctx, inPath, webpPath, start, dur)
	})
	g.Go(func() error {
		return encodeOpusAudio(gctx, inPath, opusPath, start, dur)
	})

	if err := g.Wait(); err != nil {
		return Result{}, err
	}

	webpBytes, err := os.ReadFile(webpPath)
	if err != nil {
		return Result{}, fmt.Errorf("read generated webp: %w", err)
	}
	opusBytes, err := os.ReadFile(opusPath)
	if err != nil {
		return Result{}, fmt.Errorf("read generated opus: %w", err)
	}

	secs := uint32(dur.Seconds())
	if secs == 0 {
		secs = 1
	}

	return Result{
		WebP:        webpBytes,
		Opus:        opusBytes,
		DurationSec: secs,
	}, nil
}

func encodeAnimatedWebP(ctx context.Context, inPath, outPath string, start, dur time.Duration) error {
	// First pass: crisp 15fps / quality 50. If > 500 KB, retry once at 12fps / quality 30.
	attempts := []struct {
		fps     int
		quality int
	}{
		{fps: 15, quality: 50},
		{fps: 12, quality: 30},
	}

	for i, a := range attempts {
		vf := fmt.Sprintf("scale=512:512:force_original_aspect_ratio=increase,crop=512:512,fps=%d", a.fps)
		args := []string{
			"-y",
			"-ss", formatFFmpegSeconds(start),
			"-t", formatFFmpegSeconds(dur),
			"-i", inPath,
			"-an",
			"-vf", vf,
			"-c:v", "libwebp",
			"-lossless", "0",
			"-compression_level", "4",
			"-q:v", strconv.Itoa(a.quality),
			"-loop", "0",
			outPath,
		}
		if err := runFFmpeg(ctx, args); err != nil {
			return fmt.Errorf("encode webp: %w", err)
		}

		info, err := os.Stat(outPath)
		if err != nil {
			return fmt.Errorf("stat webp output: %w", err)
		}
		if info.Size() <= maxWebPBytes || i == len(attempts)-1 {
			return nil
		}
	}
	return nil
}

func encodeOpusAudio(ctx context.Context, inPath, outPath string, start, dur time.Duration) error {
	args := []string{
		"-y",
		"-ss", formatFFmpegSeconds(start),
		"-t", formatFFmpegSeconds(dur),
		"-i", inPath,
		"-vn",
		"-map", "0:a:0",
		"-c:a", "libopus",
		"-b:a", "64k",
		"-ar", "48000",
		"-ac", "1",
		outPath,
	}

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("encode opus: %w", ctx.Err())
		}
		msg := stderr.String()
		if strings.Contains(msg, "matches no streams") || strings.Contains(msg, "does not contain any stream") {
			return fmt.Errorf("%w: %s", ErrNoAudioTrack, strings.TrimSpace(lastLine(msg)))
		}
		return fmt.Errorf("%w (opus): %v: %s", ErrConversionFailed, err, strings.TrimSpace(lastLine(msg)))
	}
	return nil
}

func runFFmpeg(ctx context.Context, args []string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %v: %s", ErrConversionFailed, err, strings.TrimSpace(lastLine(stderr.String())))
	}
	return nil
}

func formatFFmpegSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}
