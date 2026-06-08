package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

func TestTokenizerRoundTrip(t *testing.T) {
	tok := NewTokenizer("test-secret", time.Hour)
	id := uuid.New()

	signed, err := tok.Issue(id, models.TierPaid)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	claims, err := tok.Verify(signed)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Subject != id.String() {
		t.Errorf("subject = %q, want %q", claims.Subject, id.String())
	}
	if claims.Tier != models.TierPaid {
		t.Errorf("tier = %q, want paid", claims.Tier)
	}
}

func TestTokenizerRejectsWrongSecret(t *testing.T) {
	signer := NewTokenizer("secret-a", time.Hour)
	verifier := NewTokenizer("secret-b", time.Hour)

	signed, _ := signer.Issue(uuid.New(), models.TierFree)
	if _, err := verifier.Verify(signed); err == nil {
		t.Fatal("expected verification to fail with a different secret")
	}
}

func TestTokenizerRejectsExpired(t *testing.T) {
	tok := NewTokenizer("secret", -time.Minute) // already expired
	signed, _ := tok.Issue(uuid.New(), models.TierFree)
	if _, err := tok.Verify(signed); err == nil {
		t.Fatal("expected expired token to be rejected")
	}
}

// TestTokenizerRejectsAlgNone guards against the classic JWT "alg: none" /
// algorithm-confusion attack: a token forged with a non-HMAC method must fail.
func TestTokenizerRejectsAlgNone(t *testing.T) {
	tok := NewTokenizer("secret", time.Hour)
	forged := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: uuid.New().String()},
	})
	signed, err := forged.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("forge: %v", err)
	}
	if _, err := tok.Verify(signed); err == nil {
		t.Fatal("expected alg=none token to be rejected")
	}
}
