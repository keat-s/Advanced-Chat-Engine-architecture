// Package conversation is the Conversation Service: CRUD over chat threads,
// always scoped to the authenticated owner to enforce multi-tenant isolation.
package conversation

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/store"
)

// Service holds the conversation repository.
type Service struct {
	convos *store.ConversationRepo
}

// NewService wires the conversation service.
func NewService(convos *store.ConversationRepo) *Service {
	return &Service{convos: convos}
}

const defaultListLimit = 50

// Create starts a new thread. An empty title falls back to "New Chat".
func (s *Service) Create(ctx context.Context, userID uuid.UUID, title string) (models.Conversation, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "New Chat"
	}
	return s.convos.Create(ctx, userID, clampTitle(title))
}

// List returns the user's recent threads for the sidebar.
func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]models.Conversation, error) {
	return s.convos.ListByUser(ctx, userID, defaultListLimit)
}

// Rename updates a thread title, verifying ownership.
func (s *Service) Rename(ctx context.Context, id, userID uuid.UUID, title string) (models.Conversation, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return models.Conversation{}, httpx.NewError(http.StatusBadRequest, "invalid_title", "title must not be empty")
	}
	c, err := s.convos.UpdateTitle(ctx, id, userID, clampTitle(title))
	if errors.Is(err, store.ErrNotFound) {
		return models.Conversation{}, httpx.ErrNotFound
	}
	return c, err
}

// Delete removes a thread and its messages, verifying ownership.
func (s *Service) Delete(ctx context.Context, id, userID uuid.UUID) error {
	err := s.convos.Delete(ctx, id, userID)
	if errors.Is(err, store.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}

// Authorize loads a thread and confirms it belongs to the user. It is the single
// gate other services (e.g. messaging) call before operating on a thread.
func (s *Service) Authorize(ctx context.Context, id, userID uuid.UUID) (models.Conversation, error) {
	c, err := s.convos.ByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return models.Conversation{}, httpx.ErrNotFound
	}
	if err != nil {
		return models.Conversation{}, err
	}
	if c.UserID != userID {
		// 404 rather than 403 so a thread's existence is not disclosed.
		return models.Conversation{}, httpx.ErrNotFound
	}
	return c, nil
}

func clampTitle(title string) string {
	const max = 255
	if len(title) > max {
		return title[:max]
	}
	return title
}
