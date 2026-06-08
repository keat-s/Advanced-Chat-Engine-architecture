package ratelimit

import (
	"context"
	"sync"
	"time"
)

// MemoryLimiter is an in-process implementation of the dual gate with the same
// semantics as the Redis version. It backs unit tests and single-node dev runs
// where standing up a Redis cluster is unnecessary. It is goroutine-safe but
// node-local, so it is NOT suitable for a multi-node fleet (use RedisLimiter).
type MemoryLimiter struct {
	mu   sync.Mutex
	now  func() time.Time // injectable clock for deterministic tests
	reqs map[string][]time.Time
	toks map[string][]tokenEntry
}

type tokenEntry struct {
	at     time.Time
	tokens int
}

// NewMemoryLimiter builds an in-memory limiter using the wall clock.
func NewMemoryLimiter() *MemoryLimiter {
	return &MemoryLimiter{
		now:  time.Now,
		reqs: make(map[string][]time.Time),
		toks: make(map[string][]tokenEntry),
	}
}

func (l *MemoryLimiter) Allow(_ context.Context, userID string, lim Limits) (Decision, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	cutoff := now.Add(-lim.Window)

	// Token gate: sum live token burn; deny if already at budget.
	live := l.toks[userID][:0:0]
	var tokenSum int
	for _, e := range l.toks[userID] {
		if e.at.After(cutoff) {
			live = append(live, e)
			tokenSum += e.tokens
		}
	}
	l.toks[userID] = live
	if tokenSum >= lim.Tokens {
		return Decision{Allowed: false, Reason: ReasonTokens, RetryAfter: lim.Window}, nil
	}

	// Request gate: evict expired timestamps, then check the count.
	kept := l.reqs[userID][:0:0]
	for _, t := range l.reqs[userID] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= lim.Requests {
		l.reqs[userID] = kept
		return Decision{Allowed: false, Reason: ReasonRequests, RetryAfter: lim.Window}, nil
	}
	l.reqs[userID] = append(kept, now)
	return Decision{Allowed: true}, nil
}

func (l *MemoryLimiter) ChargeTokens(_ context.Context, userID string, _ Limits, tokens int) error {
	if tokens <= 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.toks[userID] = append(l.toks[userID], tokenEntry{at: l.now(), tokens: tokens})
	return nil
}
