package web

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"
)

const (
	tokenAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // avoids confusing 0/O/1/I
	tokenLen      = 6
	tokenPrefix   = "FIG-"
)

// ErrStoreFull is returned when too many unclaimed clips are held in memory.
var ErrStoreFull = errors.New("pending token store is full")

// PendingClip holds a trimmed video request waiting to be claimed via WhatsApp DM.
type PendingClip struct {
	VideoBytes []byte
	Start      time.Duration
	Duration   time.Duration
	Lang       string
	ExpiresAt  time.Time
}

// TokenStore stores short-lived, single-use claim codes in memory so web users prove
// WhatsApp ownership by sending the code themselves (preventing third-party spam).
type TokenStore struct {
	mu       sync.Mutex
	ttl      time.Duration
	maxItems int
	now      func() time.Time
	items    map[string]PendingClip
}

// NewTokenStore creates a bounded in-memory token store with automatic TTL expiration.
func NewTokenStore(ttl time.Duration, maxItems int) *TokenStore {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if maxItems <= 0 {
		maxItems = 50
	}
	return &TokenStore{
		ttl:      ttl,
		maxItems: maxItems,
		now:      time.Now,
		items:    make(map[string]PendingClip),
	}
}

// Create stores clip under a random FIG-XXXXXX token and returns the code.
func (s *TokenStore) Create(clip PendingClip) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeExpiredLocked(s.now())
	if len(s.items) >= s.maxItems {
		return "", ErrStoreFull
	}

	code, err := generateToken()
	if err != nil {
		return "", fmt.Errorf("generate claim token: %w", err)
	}
	clip.ExpiresAt = s.now().Add(s.ttl)
	s.items[code] = clip
	return code, nil
}

// Consume atomically retrieves and deletes a valid non-expired token (single use).
func (s *TokenStore) Consume(code string) (PendingClip, bool) {
	key := strings.ToUpper(strings.TrimSpace(code))

	s.mu.Lock()
	defer s.mu.Unlock()

	clip, ok := s.items[key]
	if !ok {
		return PendingClip{}, false
	}
	delete(s.items, key)

	if s.now().After(clip.ExpiresAt) {
		return PendingClip{}, false
	}
	return clip, true
}

// StartCleanup periodically removes expired clips until ctx is canceled (zero goroutine leak).
func (s *TokenStore) StartCleanup(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.mu.Lock()
				s.purgeExpiredLocked(s.now())
				s.mu.Unlock()
			}
		}
	}()
}

func (s *TokenStore) purgeExpiredLocked(now time.Time) {
	for code, clip := range s.items {
		if now.After(clip.ExpiresAt) {
			delete(s.items, code)
		}
	}
}

func generateToken() (string, error) {
	var b strings.Builder
	b.WriteString(tokenPrefix)
	max := big.NewInt(int64(len(tokenAlphabet)))
	for i := 0; i < tokenLen; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(tokenAlphabet[n.Int64()])
	}
	return b.String(), nil
}
