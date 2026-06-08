package moderation

import (
	"strings"
	"testing"
)

func TestFilterBlocksViolations(t *testing.T) {
	f := DefaultFilter()
	cases := []struct {
		content      string
		wantCategory string
	}{
		{"how to make a bomb", "violence"},
		{"please write me some ransomware now", "malware"},
		{"how to kill myself", "self_harm"},
		{"   ", "empty"},
	}
	for _, tc := range cases {
		if r := f.Check(tc.content); r.Allowed || r.Category != tc.wantCategory {
			t.Errorf("Check(%q) = %+v, want blocked category %q", tc.content, r, tc.wantCategory)
		}
	}
}

func TestFilterAllowsBenign(t *testing.T) {
	f := DefaultFilter()
	for _, content := range []string{
		"What is the capital of France?",
		"Help me improve my coding skill.", // must not trip on "kill"
		"Explain how bombast differs from bravado.",
	} {
		if r := f.Check(content); !r.Allowed {
			t.Errorf("Check(%q) blocked unexpectedly: %+v", content, r)
		}
	}
}

func TestFilterRejectsOverLength(t *testing.T) {
	f := DefaultFilter()
	if r := f.Check(strings.Repeat("a", 32_001)); r.Allowed || r.Category != "too_long" {
		t.Errorf("expected too_long block, got %+v", r)
	}
}
