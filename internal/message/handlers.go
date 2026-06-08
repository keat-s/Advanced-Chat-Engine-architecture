package message

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/auth"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
)

// Handlers exposes the message HTTP endpoints.
type Handlers struct{ svc *Service }

// NewHandlers wires the message handlers.
func NewHandlers(svc *Service) *Handlers { return &Handlers{svc: svc} }

type sendBody struct {
	Content string `json:"content"`
}

// History handles GET /api/conversations/{id}/messages.
func (h *Handlers) History(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	convID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, "invalid_id", "invalid conversation id"))
		return
	}
	msgs, err := h.svc.History(r.Context(), p.UserID, convID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

// Stream handles POST /api/conversations/{id}/messages and streams the reply as
// Server-Sent Events. Event types: "user_message" (the persisted prompt),
// "token" (each incremental chunk), "done", and "error".
func (h *Handlers) Stream(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	convID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, "invalid_id", "invalid conversation id"))
		return
	}

	var in sendBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}

	// Setup (auth, moderation, persistence) happens before we switch the
	// response into SSE mode, so failures are returned as normal JSON errors.
	userMsg, chunks, err := h.svc.Send(r.Context(), p, convID, in.Content)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	sse, err := httpx.NewSSEWriter(w)
	if err != nil {
		// Generation already started; drain it so the reply is still persisted.
		go func() {
			for range chunks {
			}
		}()
		httpx.WriteError(w, err)
		return
	}

	_ = sse.Event("user_message", userMsg)
	for chunk := range chunks {
		switch {
		case chunk.Error != nil:
			_ = sse.Event("error", map[string]string{"message": chunk.Error.Error()})
			return
		case chunk.Done:
			_ = sse.Event("done", map[string]bool{"done": true})
			return
		default:
			// A write failure here means the client disconnected. We stop
			// forwarding; the service goroutine still persists the partial reply.
			if err := sse.Event("token", map[string]string{"text": chunk.Text}); err != nil {
				return
			}
		}
	}
}
