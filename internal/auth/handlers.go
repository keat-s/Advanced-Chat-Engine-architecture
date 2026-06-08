package auth

import (
	"net/http"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// Handlers exposes the auth HTTP endpoints.
type Handlers struct{ svc *Service }

// NewHandlers wires the auth handlers.
func NewHandlers(svc *Service) *Handlers { return &Handlers{svc: svc} }

type credentials struct {
	Email    string      `json:"email"`
	Password string      `json:"password"`
	Tier     models.Tier `json:"tier,omitempty"`
}

type authResponse struct {
	Token string      `json:"token"`
	User  models.User `json:"user"`
}

// Register handles POST /api/auth/register.
func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	user, token, err := h.svc.Register(r.Context(), in.Email, in.Password, in.Tier)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, authResponse{Token: token, User: user})
}

// Login handles POST /api/auth/login.
func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	user, token, err := h.svc.Login(r.Context(), in.Email, in.Password)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, authResponse{Token: token, User: user})
}
