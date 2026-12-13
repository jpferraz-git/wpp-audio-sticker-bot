package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/media"
)

type fakeProcessor struct {
	block chan struct{}
	err   error
	calls atomic.Int32
}

func (f *fakeProcessor) Convert(ctx context.Context, input []byte, start, dur time.Duration) (media.Result, error) {
	f.calls.Add(1)
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return media.Result{}, ctx.Err()
		}
	}
	if f.err != nil {
		return media.Result{}, f.err
	}
	return media.Result{WebP: []byte("RIFFxxxxWEBP"), Opus: []byte("OggS"), DurationSec: 2}, nil
}

type fakeDelivery struct {
	results atomic.Int32
	errs    atomic.Int32
}

func (d *fakeDelivery) SendResult(ctx context.Context, job Job, res media.Result) error {
	d.results.Add(1)
	return nil
}

func (d *fakeDelivery) SendError(ctx context.Context, job Job, err error) {
	d.errs.Add(1)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestRateLimiterWindowWithFakeClock(t *testing.T) {
	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	limiter := newRateLimiterWithClock(2, time.Minute, func() time.Time { return now })

	if !limiter.Allow("userA") || !limiter.Allow("userA") {
		t.Fatal("first two requests for userA should be allowed")
	}
	if limiter.Allow("userA") {
		t.Fatal("third request within same window should be rejected")
	}
	if !limiter.Allow("userB") {
		t.Fatal("independent sender userB should not be affected by userA")
	}

	// Advance fake clock past the 1-minute window without using time.Sleep.
	now = now.Add(61 * time.Second)
	if !limiter.Allow("userA") {
		t.Fatal("userA should be allowed again after sliding window expires")
	}
}

func TestPoolBackpressureQueueFull(t *testing.T) {
	blocker := make(chan struct{})
	proc := &fakeProcessor{block: blocker}
	deliv := &fakeDelivery{}

	// 1 worker + buffer of 1 => 1 active + 1 queued = 2 accepted, 3rd must return ErrQueueFull.
	pool := NewPool(1, 1, 100, proc, deliv, discardLogger())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Do not start workers yet so the buffer fills deterministically.
	if err := pool.Enqueue(Job{Sender: "u1"}); err != nil {
		t.Fatalf("first enqueue failed: %v", err)
	}
	if err := pool.Enqueue(Job{Sender: "u2"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("second enqueue err = %v, want ErrQueueFull", err)
	}

	pool.Start(ctx)
	close(blocker)
	pool.Shutdown()

	if deliv.results.Load() != 1 {
		t.Fatalf("delivered results = %d, want 1", deliv.results.Load())
	}
}

func TestPoolConcurrentEnqueueRaceSafety(t *testing.T) {
	proc := &fakeProcessor{}
	deliv := &fakeDelivery{}

	pool := NewPool(4, 32, 10, proc, deliv, discardLogger())
	pool.Start(context.Background())

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_ = pool.Enqueue(Job{
				Sender:     "sender-concurrent",
				VideoBytes: []byte("fake"),
				Duration:   2 * time.Second,
			})
		}(i)
	}
	wg.Wait()
	pool.Shutdown()

	// Rate limit is 10/min for the same sender => at most 10 jobs must execute.
	if got := deliv.results.Load(); got != 10 {
		t.Fatalf("processed jobs = %d, want exactly 10 (rate limit)", got)
	}
	if err := pool.Enqueue(Job{Sender: "late"}); !errors.Is(err, ErrPoolClosed) {
		t.Fatalf("enqueue after Shutdown err = %v, want ErrPoolClosed", err)
	}
}

func TestPoolRoutesConversionErrorsToDelivery(t *testing.T) {
	proc := &fakeProcessor{err: media.ErrNoAudioTrack}
	deliv := &fakeDelivery{}

	pool := NewPool(2, 4, 10, proc, deliv, discardLogger())
	pool.Start(context.Background())

	if err := pool.Enqueue(Job{Sender: "u1"}); err != nil {
		t.Fatalf("enqueue failed: %v", err)
	}
	pool.Shutdown()

	if deliv.errs.Load() != 1 || deliv.results.Load() != 0 {
		t.Fatalf("errs=%d results=%d, want errs=1 results=0", deliv.errs.Load(), deliv.results.Load())
	}
}
