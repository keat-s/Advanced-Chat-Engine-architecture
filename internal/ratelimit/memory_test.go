package ratelimit

import (
	"context"
	"testing"
	"time"
)

func fixedClock(start time.Time) (*MemoryLimiter, *time.Time) {
	l := NewMemoryLimiter()
	now := start
	l.now = func() time.Time { return now }
	return l, &now
}

func TestRequestGate(t *testing.T) {
	ctx := context.Background()
	lim := Limits{Window: time.Minute, Requests: 3, Tokens: 1_000_000}
	l, _ := fixedClock(time.Now())

	for i := 0; i < 3; i++ {
		d, _ := l.Allow(ctx, "u1", lim)
		if !d.Allowed {
			t.Fatalf("request %d should be allowed", i)
		}
	}
	d, _ := l.Allow(ctx, "u1", lim)
	if d.Allowed || d.Reason != ReasonRequests {
		t.Fatalf("4th request: got %+v, want denied/requests", d)
	}
}

func TestRequestGateSlidesOpen(t *testing.T) {
	ctx := context.Background()
	lim := Limits{Window: time.Minute, Requests: 1, Tokens: 1_000_000}
	l, now := fixedClock(time.Now())

	if d, _ := l.Allow(ctx, "u1", lim); !d.Allowed {
		t.Fatal("first request should be allowed")
	}
	if d, _ := l.Allow(ctx, "u1", lim); d.Allowed {
		t.Fatal("second request in window should be denied")
	}
	*now = now.Add(61 * time.Second) // slide past the window
	if d, _ := l.Allow(ctx, "u1", lim); !d.Allowed {
		t.Fatal("request after window should be allowed again")
	}
}

func TestTokenGate(t *testing.T) {
	ctx := context.Background()
	lim := Limits{Window: time.Minute, Requests: 1000, Tokens: 100}
	l, _ := fixedClock(time.Now())

	// Under budget: allowed.
	if d, _ := l.Allow(ctx, "u1", lim); !d.Allowed {
		t.Fatal("should be allowed under token budget")
	}
	// Burn the whole budget, then the next request is denied on the token gate.
	if err := l.ChargeTokens(ctx, "u1", lim, 100); err != nil {
		t.Fatal(err)
	}
	d, _ := l.Allow(ctx, "u1", lim)
	if d.Allowed || d.Reason != ReasonTokens {
		t.Fatalf("got %+v, want denied/tokens", d)
	}
}

func TestTokenGateIsolatesUsers(t *testing.T) {
	ctx := context.Background()
	lim := Limits{Window: time.Minute, Requests: 1000, Tokens: 100}
	l, _ := fixedClock(time.Now())

	_ = l.ChargeTokens(ctx, "u1", lim, 100)
	if d, _ := l.Allow(ctx, "u2", lim); !d.Allowed {
		t.Fatal("u2 must not be throttled by u1's burn")
	}
}
