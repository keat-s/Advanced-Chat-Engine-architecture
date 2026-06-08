package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/store"
)

// Service implements registration and login on top of the user repository.
type Service struct {
	users *store.UserRepo
	tok   *Tokenizer
}

// NewService wires the auth service.
func NewService(users *store.UserRepo, tok *Tokenizer) *Service {
	return &Service{users: users, tok: tok}
}

// invalidCreds is intentionally identical for "no such user" and "bad password"
// so callers cannot enumerate registered emails.
var invalidCreds = httpx.NewError(http.StatusUnauthorized, "invalid_credentials", "invalid email or password")

// Register creates an account and returns a freshly-issued token.
func (s *Service) Register(ctx context.Context, email, password string, tier models.Tier) (models.User, string, error) {
	email = normalizeEmail(email)
	if err := validateCredentials(email, password); err != nil {
		return models.User{}, "", err
	}
	if tier != models.TierFree && tier != models.TierPaid {
		tier = models.TierFree
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return models.User{}, "", err
	}

	user, err := s.users.Create(ctx, email, string(hash), tier)
	if err != nil {
		if errors.Is(err, store.ErrEmailTaken) {
			return models.User{}, "", httpx.NewError(http.StatusConflict, "email_taken", "email already registered")
		}
		return models.User{}, "", err
	}

	token, err := s.tok.Issue(user.ID, user.Tier)
	if err != nil {
		return models.User{}, "", err
	}
	return user, token, nil
}

// Login verifies credentials and returns a token. bcrypt's comparison is
// constant-time, so timing does not leak whether the password was close.
func (s *Service) Login(ctx context.Context, email, password string) (models.User, string, error) {
	email = normalizeEmail(email)
	user, err := s.users.ByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return models.User{}, "", invalidCreds
		}
		return models.User{}, "", err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return models.User{}, "", invalidCreds
	}

	token, err := s.tok.Issue(user.ID, user.Tier)
	if err != nil {
		return models.User{}, "", err
	}
	return user, token, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validateCredentials(email, password string) error {
	if !strings.Contains(email, "@") || len(email) > 255 {
		return httpx.NewError(http.StatusBadRequest, "invalid_email", "a valid email is required")
	}
	// 8-char floor for usability; 72-byte ceiling because bcrypt silently
	// truncates beyond 72 bytes, which would otherwise weaken long passwords.
	if len(password) < 8 || len(password) > 72 {
		return httpx.NewError(http.StatusBadRequest, "invalid_password", "password must be 8–72 characters")
	}
	return nil
}
