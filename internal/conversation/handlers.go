package conversation

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/auth"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
)

// Handlers exposes the conversation HTTP endpoints.
type Handlers struct{ svc *Service }

// NewHandlers wires the conversation handlers.
func NewHandlers(svc *Service) *Handlers { return &Handlers{svc: svc} }

type titleBody struct {
	Title string `json:"title"`
}

// Create handles POST /api/conversations.
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in titleBody
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
	}
	c, err := h.svc.Create(r.Context(), p.UserID, in.Title)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, c)
}

// List handles GET /api/conversations.
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	convos, err := h.svc.List(r.Context(), p.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"conversations": convos})
}

// Rename handles PATCH /api/conversations/{id}.
func (h *Handlers) Rename(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, "invalid_id", "invalid conversation id"))
		return
	}
	var in titleBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.Rename(r.Context(), id, p.UserID, in.Title)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, c)
}

// Delete handles DELETE /api/conversations/{id}.
func (h *Handlers) Delete(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, "invalid_id", "invalid conversation id"))
		return
	}
	if err := h.svc.Delete(r.Context(), id, p.UserID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
