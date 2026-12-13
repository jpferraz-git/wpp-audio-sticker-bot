package web

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
)

const (
	tokenAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // avoids confusing 0/O/1/I
	tokenLen      = 6
	tokenPrefix   = "FIG-"
)

// TokenStore stores short-lived, single-use claim codes in memory so web users prove
// WhatsApp ownership by sending the code themselves (preventing third-party spam).
type TokenStore struct {
	mu       sync.Mutex
	ttl      time.Duration
	maxItems int
	now      func() time.Time
	items    map[string]domain.PendingClip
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
		items:    make(map[string]domain.PendingClip),
	}
}

// Create stores clip under a random FIG-XXXXXX token and returns the code.
func (s *TokenStore) Create(clip domain.PendingClip) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeExpiredLocked(s.now())
	if len(s.items) >= s.maxItems {
		return "", domain.ErrStoreFull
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
func (s *TokenStore) Consume(code string) (domain.PendingClip, bool) {
	key := strings.ToUpper(strings.TrimSpace(code))

	s.mu.Lock()
	defer s.mu.Unlock()

	clip, ok := s.items[key]
	if !ok {
		return domain.PendingClip{}, false
	}
	delete(s.items, key)

	if s.now().After(clip.ExpiresAt) {
		return domain.PendingClip{}, false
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
