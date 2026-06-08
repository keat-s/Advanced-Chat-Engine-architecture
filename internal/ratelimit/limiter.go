// Package ratelimit implements the dual-gate governor: every request is checked
// against BOTH a maximum-requests budget and a maximum-token-burn budget over a
// sliding window, per user, scaled by account tier. Token-heavy traffic is the
// real cost driver for an LLM platform, so requests alone are insufficient.
package ratelimit

import (
	"context"
	"time"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// Limits is a single tier's budget over one sliding window.
type Limits struct {
	Window   time.Duration
	Requests int // max HTTP requests per window
	Tokens   int // max tokens burned per window
}

// Reason identifies which gate denied a request.
type Reason string

const (
	ReasonNone     Reason = ""
	ReasonRequests Reason = "requests"
	ReasonTokens   Reason = "tokens"
)

// Decision is the outcome of an Allow check.
type Decision struct {
	Allowed    bool
	Reason     Reason
	RetryAfter time.Duration
}

// Limiter enforces the dual gate. Allow is called before work begins (it counts
// the request and verifies the token budget is not already exhausted);
// ChargeTokens records actual token burn after a generation completes.
type Limiter interface {
	Allow(ctx context.Context, userID string, l Limits) (Decision, error)
	ChargeTokens(ctx context.Context, userID string, l Limits, tokens int) error
}

// TierLimits maps account tiers to their budgets. Values are illustrative but
// reflect the intended free-vs-paid split.
var TierLimits = map[models.Tier]Limits{
	models.TierFree: {Window: time.Minute, Requests: 20, Tokens: 20_000},
	models.TierPaid: {Window: time.Minute, Requests: 200, Tokens: 400_000},
}

// LimitsFor returns the budget for a tier, defaulting to the free tier for any
// unknown value so a malformed token can never escalate privileges.
func LimitsFor(tier models.Tier) Limits {
	if l, ok := TierLimits[tier]; ok {
		return l
	}
	return TierLimits[models.TierFree]
}
