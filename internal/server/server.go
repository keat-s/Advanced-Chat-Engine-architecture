// Package server assembles the HTTP routing fabric, wiring each service's
// handlers behind the shared auth and rate-limit middleware. It maps the
// logical microservices (Auth, Conversation, Message) onto one stateless binary
// that can be replicated horizontally across the fleet.
package server

import (
	"net/http"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/auth"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/conversation"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/message"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/ratelimit"
)

// Deps are the fully-constructed dependencies the router needs.
type Deps struct {
	Tokenizer *auth.Tokenizer
	Auth      *auth.Handlers
	Convos    *conversation.Handlers
	Messages  *message.Handlers
	Limiter   ratelimit.Limiter
}

// New builds the application's HTTP handler.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()

	// Liveness probe — unauthenticated, used by the load balancer.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Public auth endpoints.
	mux.HandleFunc("POST /api/auth/register", d.Auth.Register)
	mux.HandleFunc("POST /api/auth/login", d.Auth.Login)

	// Protected endpoints run behind auth then the dual-gate rate limiter.
	guard := chain(auth.Middleware(d.Tokenizer), ratelimit.Middleware(d.Limiter))
	protected := map[string]http.HandlerFunc{
		"POST /api/conversations":               d.Convos.Create,
		"GET /api/conversations":                d.Convos.List,
		"PATCH /api/conversations/{id}":         d.Convos.Rename,
		"DELETE /api/conversations/{id}":        d.Convos.Delete,
		"GET /api/conversations/{id}/messages":  d.Messages.History,
		"POST /api/conversations/{id}/messages": d.Messages.Stream,
	}
	for pattern, h := range protected {
		mux.Handle(pattern, guard(h))
	}

	return mux
}

// chain composes middleware so the first listed runs outermost.
func chain(mws ...func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(final http.Handler) http.Handler {
		for i := len(mws) - 1; i >= 0; i-- {
			final = mws[i](final)
		}
		return final
	}
}
