package ratelimit

import (
	"net/http"
	"strconv"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/auth"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
)

// Middleware applies the per-user dual gate to a route. It must run after the
// auth middleware so the principal (and its tier) is on the context.
func Middleware(l Limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.FromContext(r.Context())
			if !ok {
				httpx.WriteError(w, httpx.ErrUnauthorized)
				return
			}
			lim := LimitsFor(p.Tier)
			d, err := l.Allow(r.Context(), p.UserID.String(), lim)
			if err != nil {
				httpx.WriteError(w, err)
				return
			}
			if !d.Allowed {
				w.Header().Set("Retry-After", strconv.Itoa(int(d.RetryAfter.Seconds())))
				httpx.WriteError(w, httpx.NewError(
					http.StatusTooManyRequests, "rate_limited",
					"rate limit exceeded ("+string(d.Reason)+" budget)"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
