package domain

import (
	"context"
	"time"
)

// MediaProcessor converts raw video bytes and a time window into WebP + Ogg/Opus output.
type MediaProcessor interface {
	Convert(ctx context.Context, input []byte, start, dur time.Duration) (MediaResult, error)
}

// Delivery sends converted sticker results or localized failure replies back to the requester.
type Delivery interface {
	SendResult(ctx context.Context, job Job, res MediaResult) error
	SendError(ctx context.Context, job Job, err error)
}

// JobEnqueuer submits media jobs to the bounded worker pool.
type JobEnqueuer interface {
	Enqueue(job Job) error
}

// TokenConsumer atomically claims single-use clips uploaded through the Web UI.
type TokenConsumer interface {
	Consume(code string) (PendingClip, bool)
}
