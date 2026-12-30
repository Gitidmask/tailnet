package secure

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"sync"
	"time"
)

const maxAdminSessions = 32

type AdminSessions struct {
	mu     sync.Mutex
	ttl    time.Duration
	now    func() time.Time
	random io.Reader
	tokens map[[32]byte]time.Time
}

func NewAdminSessions(ttl time.Duration, now func() time.Time, random io.Reader) *AdminSessions {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if now == nil {
		now = time.Now
	}
	if random == nil {
		random = rand.Reader
	}
	return &AdminSessions{
		ttl:    ttl,
		now:    now,
		random: random,
		tokens: make(map[[32]byte]time.Time),
	}
}

func (s *AdminSessions) Issue() (string, time.Time, error) {
	raw := make([]byte, 32)
	if _, err := io.ReadFull(s.random, raw); err != nil {
		return "", time.Time{}, fmt.Errorf("generate admin token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := s.now().Add(s.ttl)
	key := sha256.Sum256([]byte(token))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	if len(s.tokens) >= maxAdminSessions {
		var oldestKey [32]byte
		var oldest time.Time
		for candidate, expiry := range s.tokens {
			if oldest.IsZero() || expiry.Before(oldest) {
				oldestKey = candidate
				oldest = expiry
			}
		}
		delete(s.tokens, oldestKey)
	}
	s.tokens[key] = expires
	return token, expires, nil
}

func (s *AdminSessions) Validate(token string) bool {
	if token == "" {
		return false
	}
	key := sha256.Sum256([]byte(token))
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	expires, ok := s.tokens[key]
	if !ok {
		return false
	}
	if !expires.After(now) {
		delete(s.tokens, key)
		return false
	}
	return true
}

func (s *AdminSessions) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.tokens)
}

func (s *AdminSessions) pruneLocked(now time.Time) {
	for key, expires := range s.tokens {
		if !expires.After(now) {
			delete(s.tokens, key)
		}
	}
}
