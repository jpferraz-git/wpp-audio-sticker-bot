package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
)

// generateSyntheticVideo builds a tiny MP4 clip via ffmpeg lavfi so tests need zero binary fixtures in git.
func generateSyntheticVideo(t *testing.T, withAudio bool) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed in PATH")
	}

	out := filepath.Join(t.TempDir(), "sample.mp4")
	args := []string{
		"-y",
		"-f", "lavfi", "-i", "color=c=blue:s=320x240:d=2:r=15",
	}
	if withAudio {
		args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:duration=2")
	}
	args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p")
	if withAudio {
		args = append(args, "-c:a", "aac")
	}
	args = append(args, out)

	cmd := exec.Command("ffmpeg", args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to generate synthetic video: %v\n%s", err, string(output))
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read synthetic video: %v", err)
	}
	return data
}

func TestFFmpegProcessorConvertSuccess(t *testing.T) {
	video := generateSyntheticVideo(t, true)
	proc := NewFFmpegProcessor()

	res, err := proc.Convert(context.Background(), video, 0, 2*time.Second)
	if err != nil {
		t.Fatalf("Convert() unexpected error: %v", err)
	}

	if len(res.WebP) < 12 || !bytes.Equal(res.WebP[0:4], []byte("RIFF")) || !bytes.Equal(res.WebP[8:12], []byte("WEBP")) {
		t.Fatalf("WebP output missing RIFF/WEBP header (len=%d)", len(res.WebP))
	}
	if len(res.Opus) < 4 || !bytes.Equal(res.Opus[0:4], []byte("OggS")) {
		t.Fatalf("Opus output missing OggS header (len=%d)", len(res.Opus))
	}
	if res.DurationSec != 2 {
		t.Fatalf("DurationSec = %d, want 2", res.DurationSec)
	}
}

func TestFFmpegProcessorNoAudioReturnsSentinel(t *testing.T) {
	silentVideo := generateSyntheticVideo(t, false)
	proc := NewFFmpegProcessor()

	_, err := proc.Convert(context.Background(), silentVideo, 0, 2*time.Second)
	if !errors.Is(err, domain.ErrNoAudioTrack) {
		t.Fatalf("Convert(silent) err = %v, want %v", err, domain.ErrNoAudioTrack)
	}
}

func TestFFmpegProcessorRespectsCanceledContext(t *testing.T) {
	video := generateSyntheticVideo(t, true)
	proc := NewFFmpegProcessor()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := proc.Convert(ctx, video, 0, 2*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Convert(canceled) err = %v, want context.Canceled", err)
	}
}
