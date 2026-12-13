package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/media"
)

var (
	// ErrRateLimited is returned when a sender exceeds their per-minute quota.
	ErrRateLimited = errors.New("sender rate limit exceeded")

	// ErrQueueFull is returned immediately via select/default when the job buffer is saturated.
	ErrQueueFull = errors.New("worker queue is full")

	// ErrPoolClosed is returned when trying to enqueue after Shutdown has started.
	ErrPoolClosed = errors.New("worker pool is closed")
)

// MediaProcessor is a small consumer-side interface so Pool can be unit-tested without ffmpeg.
type MediaProcessor interface {
	Convert(ctx context.Context, input []byte, start, dur time.Duration) (media.Result, error)
}

// Delivery decouples worker execution from the WhatsApp transport layer.
type Delivery interface {
	SendResult(ctx context.Context, job Job, res media.Result) error
	SendError(ctx context.Context, job Job, err error)
}

// Job represents a single media conversion request queued for a worker goroutine.
type Job struct {
	ChatID     string
	Sender     string
	Lang       string
	VideoBytes []byte
	Start      time.Duration
	Duration   time.Duration
}

// Pool coordinates a fixed number of worker goroutines pulling jobs from a bounded channel.
type Pool struct {
	workers   int
	jobs      chan Job
	processor MediaProcessor
	delivery  Delivery
	limiter   *RateLimiter
	logger    *slog.Logger

	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
}

// NewPool creates a bounded worker pool with per-sender rate limiting.
func NewPool(
	workers int,
	queueSize int,
	rateLimitPerMin int,
	processor MediaProcessor,
	delivery Delivery,
	logger *slog.Logger,
) *Pool {
	if workers < 1 {
		workers = 1
	}
	if queueSize < 1 {
		queueSize = workers * 4
	}
	return &Pool{
		workers:   workers,
		jobs:      make(chan Job, queueSize),
		processor: processor,
		delivery:  delivery,
		limiter:   NewRateLimiter(rateLimitPerMin, time.Minute),
		logger:    logger,
	}
}

// Start launches the fixed worker goroutines. Call Shutdown to drain and wait for them.
func (p *Pool) Start(ctx context.Context) {
	for i := 0; i < p.workers; i++ {
		workerID := i + 1
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.runWorker(ctx, workerID)
		}()
	}
}

// Enqueue validates rate limits and pushes a job without blocking the WhatsApp event loop.
func (p *Pool) Enqueue(job Job) error {
	// Guard closed flag so we never send on a closed channel (which panics in Go).
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrPoolClosed
	}
	if !p.limiter.Allow(job.Sender) {
		return ErrRateLimited
	}

	select {
	case p.jobs <- job:
		return nil
	default:
		return ErrQueueFull
	}
}

// Shutdown closes the jobs channel (producer side) and waits for all active workers to finish.
func (p *Pool) Shutdown() {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.jobs)
	}
	p.mu.Unlock()

	p.wg.Wait()
}

func (p *Pool) runWorker(ctx context.Context, id int) {
	p.logger.Debug("media worker started", "worker_id", id)
	for job := range p.jobs {
		if ctx.Err() != nil {
			p.logger.Debug("stopping worker due to canceled context", "worker_id", id)
			return
		}

		res, err := p.processor.Convert(ctx, job.VideoBytes, job.Start, job.Duration)
		if err != nil {
			p.logger.Warn("media conversion failed", "worker_id", id, "sender", job.Sender, "error", err)
			p.delivery.SendError(ctx, job, err)
			continue
		}

		if err := p.delivery.SendResult(ctx, job, res); err != nil {
			p.logger.Error("failed to deliver sticker result", "worker_id", id, "sender", job.Sender, "error", err)
		}
	}
	p.logger.Debug("media worker stopped cleanly", "worker_id", id)
}
