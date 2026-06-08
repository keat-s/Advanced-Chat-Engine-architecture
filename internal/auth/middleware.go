package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

type ctxKey int

const principalKey ctxKey = iota

// Principal is the authenticated identity attached to a request context after
// the JWT is verified. Carrying the tier avoids a DB lookup on every request.
type Principal struct {
	UserID uuid.UUID
	Tier   models.Tier
}

// Middleware verifies the bearer token and injects the Principal into context.
// Requests without a valid token are rejected with 401 before reaching handlers.
func Middleware(tok *Tokenizer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := bearerToken(r)
			if raw == "" {
				httpx.WriteError(w, httpx.ErrUnauthorized)
				return
			}
			claims, err := tok.Verify(raw)
			if err != nil {
				httpx.WriteError(w, httpx.ErrUnauthorized)
				return
			}
			userID, err := uuid.Parse(claims.Subject)
			if err != nil {
				httpx.WriteError(w, httpx.ErrUnauthorized)
				return
			}
			p := Principal{UserID: userID, Tier: claims.Tier}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
		})
	}
}

// FromContext returns the authenticated principal, or false if the request was
// not authenticated (which should never happen on guarded routes).
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey).(Principal)
	return p, ok
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if after, ok := strings.CutPrefix(h, "Bearer "); ok {
		return strings.TrimSpace(after)
	}
	// EventSource cannot set headers; allow a query-param token for SSE clients.
	return r.URL.Query().Get("access_token")
}
