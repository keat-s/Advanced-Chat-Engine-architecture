// Package auth is the stateless Auth Service: registration, login, JWT issuance
// and verification, and the middleware that guards protected routes.
package auth

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// Claims is the JWT payload. Tier is embedded so downstream services (rate
// limiter, gateway) can make budget decisions without a database round-trip.
type Claims struct {
	Tier models.Tier `json:"tier"`
	jwt.RegisteredClaims
}

// Tokenizer signs and verifies JWTs with a symmetric (HS256) secret. Stateless
// verification lets any service in the fleet validate a token independently.
type Tokenizer struct {
	secret []byte
	ttl    time.Duration
}

// NewTokenizer builds a tokenizer.
func NewTokenizer(secret string, ttl time.Duration) *Tokenizer {
	return &Tokenizer{secret: []byte(secret), ttl: ttl}
}

// Issue mints a signed token for a user.
func (t *Tokenizer) Issue(userID uuid.UUID, tier models.Tier) (string, error) {
	now := time.Now()
	claims := Claims{
		Tier: tier,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(t.ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
}

// Verify parses and validates a token, returning its claims. It rejects any
// token whose signing method is not HMAC to prevent algorithm-confusion attacks.
func (t *Tokenizer) Verify(tokenString string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return t.secret, nil
	})
	if err != nil {
		return nil, err
	}
	return claims, nil
}
