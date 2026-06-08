// Package message is the Message Service: it owns the streaming chat pipeline.
// A single user prompt flows through moderation, durable persistence, context
// assembly, LLM streaming, and token accounting. The assistant reply is saved
// even if the client disconnects mid-stream, satisfying the zero-message-loss
// durability requirement.
package message

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/auth"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/conversation"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/llm"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/moderation"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/ratelimit"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/store"
)

// historyLimit caps how many prior turns are loaded as context. A real system
// would do token-budget-aware truncation; a fixed cap is sufficient here.
const historyLimit = 50

// Service orchestrates the streaming chat pipeline.
type Service struct {
	convSvc *conversation.Service
	convos  *store.ConversationRepo
	msgs    *store.MessageRepo
	gateway llm.Gateway
	mod     *moderation.Filter
	limiter ratelimit.Limiter
}

// NewService wires the message service.
func NewService(
	convSvc *conversation.Service,
	convos *store.ConversationRepo,
	msgs *store.MessageRepo,
	gateway llm.Gateway,
	mod *moderation.Filter,
	limiter ratelimit.Limiter,
) *Service {
	return &Service{convSvc: convSvc, convos: convos, msgs: msgs, gateway: gateway, mod: mod, limiter: limiter}
}

// History returns a thread's messages chronologically, after verifying ownership.
func (s *Service) History(ctx context.Context, userID, convID uuid.UUID) ([]models.Message, error) {
	if _, err := s.convSvc.Authorize(ctx, convID, userID); err != nil {
		return nil, err
	}
	return s.msgs.History(ctx, convID, historyLimit)
}

// Send is the synchronous prelude to streaming: it authorizes the thread,
// moderates and durably persists the user's prompt, and assembles the prompt
// context. It returns the saved user message plus a channel of response chunks.
//
// The returned channel is driven by a background goroutine that persists the
// assistant reply and charges token burn when generation ends — including the
// partial reply produced if the client aborts (generation is cancelled by the
// caller's context, but persistence uses a detached context so nothing is lost).
func (s *Service) Send(ctx context.Context, p auth.Principal, convID uuid.UUID, content string) (models.Message, <-chan llm.Chunk, error) {
	conv, err := s.convSvc.Authorize(ctx, convID, p.UserID)
	if err != nil {
		return models.Message{}, nil, err
	}

	content = strings.TrimSpace(content)
	if res := s.mod.Check(content); !res.Allowed {
		return models.Message{}, nil, httpx.NewError(
			http.StatusUnprocessableEntity, "moderation_blocked",
			"prompt blocked by content policy: "+res.Reason)
	}

	// Durably persist the user's message before any generation begins.
	userMsg, err := s.msgs.Append(ctx, convID, models.RoleUser, content, llm.EstimateTokens(content))
	if err != nil {
		return models.Message{}, nil, err
	}

	history, err := s.msgs.History(ctx, convID, historyLimit)
	if err != nil {
		return models.Message{}, nil, err
	}

	// Cancelling genCtx (via the caller's context) aborts generation promptly
	// when the client hits stop or disconnects — this is the backpressure path.
	genCtx, cancel := context.WithCancel(ctx)
	upstream, err := s.gateway.Stream(genCtx, llm.Prompt{Model: "mini", Messages: history})
	if err != nil {
		cancel()
		return models.Message{}, nil, err
	}

	out := make(chan llm.Chunk)
	go s.pump(genCtx, cancel, p, conv, upstream, out)
	return userMsg, out, nil
}

// pump forwards chunks to the client while accumulating the assistant reply,
// then finalizes: persist the (possibly partial) reply, charge token burn, bump
// the thread's activity timestamp, and auto-title new threads.
func (s *Service) pump(
	genCtx context.Context,
	cancel context.CancelFunc,
	p auth.Principal,
	conv models.Conversation,
	upstream <-chan llm.Chunk,
	out chan<- llm.Chunk,
) {
	defer cancel()
	defer close(out)

	var b strings.Builder
	for chunk := range upstream {
		if chunk.Text != "" {
			b.WriteString(chunk.Text)
		}
		// Forward downstream, but stop if the client is gone.
		select {
		case out <- chunk:
		case <-genCtx.Done():
		}
	}

	reply := b.String()
	if reply == "" {
		return // nothing generated (e.g. immediate cancel) — nothing to save
	}

	// Detached context: persistence must complete even though genCtx may already
	// be cancelled by a client disconnect. This is the zero-message-loss guarantee.
	bg, bgCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer bgCancel()

	tokens := llm.EstimateTokens(reply)
	if _, err := s.msgs.Append(bg, conv.ID, models.RoleAssistant, reply, tokens); err != nil {
		return
	}
	_ = s.limiter.ChargeTokens(bg, p.UserID.String(), ratelimit.LimitsFor(p.Tier), tokens)
	_ = s.convos.Touch(bg, conv.ID)

	// Auto-title a fresh thread from its first prompt for the sidebar.
	if conv.Title == "" || conv.Title == "New Chat" {
		if title := deriveTitle(reply); title != "" {
			_, _ = s.convos.UpdateTitle(bg, conv.ID, p.UserID, title)
		}
	}
}

// deriveTitle builds a short thread title from generated text (first few words).
func deriveTitle(text string) string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return ""
	}
	if len(words) > 6 {
		words = words[:6]
	}
	title := strings.Join(words, " ")
	if len(title) > 80 {
		title = title[:80]
	}
	return title
}
