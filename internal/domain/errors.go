package domain

import "errors"

var (
	// Configuration & runtime dependencies
	ErrInvalidConfig     = errors.New("invalid configuration")
	ErrMissingDependency = errors.New("missing runtime dependency")

	// Command & timestamp parsing
	ErrInvalidTimestamp = errors.New("invalid timestamp")
	ErrInvalidRange     = errors.New("invalid time range")
	ErrDurationExceeded = errors.New("requested duration exceeds limit")

	// Media processing & encryption
	ErrNoAudioTrack     = errors.New("video has no audio track")
	ErrConversionFailed = errors.New("media conversion failed")
	ErrEncHashMismatch  = errors.New("encrypted audio hash mismatch")

	// Worker pool, rate limiting & web token store
	ErrRateLimited = errors.New("sender rate limit exceeded")
	ErrQueueFull   = errors.New("worker queue is full")
	ErrPoolClosed  = errors.New("worker pool is closed")
	ErrStoreFull   = errors.New("pending token store is full")
)
