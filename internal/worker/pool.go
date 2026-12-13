package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
)

// Pool coordinates a fixed number of worker goroutines pulling jobs from a bounded channel.
type Pool struct {
	workers   int
	jobs      chan domain.Job
	processor domain.MediaProcessor
	delivery  domain.Delivery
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
	processor domain.MediaProcessor,
	delivery domain.Delivery,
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
		jobs:      make(chan domain.Job, queueSize),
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
func (p *Pool) Enqueue(job domain.Job) error {
	// Guard closed flag so we never send on a closed channel (which panics in Go).
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return domain.ErrPoolClosed
	}
	if !p.limiter.Allow(job.Sender) {
		return domain.ErrRateLimited
	}

	select {
	case p.jobs <- job:
		return nil
	default:
		return domain.ErrQueueFull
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
