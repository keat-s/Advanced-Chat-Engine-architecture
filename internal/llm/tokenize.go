package llm

import "unicode/utf8"

// EstimateTokens approximates the token count of a string. Real tokenization is
// model-specific (BPE); for budgeting and persistence we use the well-known
// ~4-characters-per-token heuristic, which is fast and close enough to drive the
// token-burn rate limiter. A non-empty string always costs at least one token.
func EstimateTokens(s string) int {
	if s == "" {
		return 0
	}
	if n := utf8.RuneCountInString(s) / 4; n > 0 {
		return n
	}
	return 1
}
