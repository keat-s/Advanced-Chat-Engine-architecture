package auth

import (
	"errors"
	"testing"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/httpx"
)

func TestValidateCredentials(t *testing.T) {
	cases := []struct {
		name      string
		email     string
		password  string
		wantCode  string
		wantValid bool
	}{
		{"ok", "a@b.com", "longenough", "", true},
		{"no at-sign", "abc.com", "longenough", "invalid_email", false},
		{"short password", "a@b.com", "short", "invalid_password", false},
		{"too long password", "a@b.com", string(make([]byte, 73)), "invalid_password", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCredentials(tc.email, tc.password)
			if tc.wantValid {
				if err != nil {
					t.Fatalf("expected valid, got %v", err)
				}
				return
			}
			var de *httpx.Error
			if !errors.As(err, &de) || de.Code != tc.wantCode {
				t.Fatalf("got %v, want code %q", err, tc.wantCode)
			}
		})
	}
}

func TestNormalizeEmail(t *testing.T) {
	if got := normalizeEmail("  Foo@Bar.COM "); got != "foo@bar.com" {
		t.Errorf("got %q, want foo@bar.com", got)
	}
}
