// Package moderation is the Content Moderation guardrail. It inspects prompt
// payloads at ingestion and blocks policy-violating content before anything is
// dispatched to the LLM Gateway. The Filter is a deterministic, fast first line
// of defense; in production it would front a dedicated classification model.
package moderation

import (
	"regexp"
	"strings"
)

// Result is the outcome of moderating a single piece of content.
type Result struct {
	Allowed  bool
	Category string // populated when blocked, e.g. "self_harm"
	Reason   string
}

// Rule is a named pattern that, when matched, blocks the content.
type Rule struct {
	Category string
	Pattern  *regexp.Regexp
}

// Filter evaluates content against an ordered set of rules.
type Filter struct {
	rules     []Rule
	maxLength int
}

// DefaultFilter returns a filter seeded with a small, illustrative ruleset and
// a length cap. The patterns are word-boundary anchored to limit false
// positives (e.g. blocking "kill" but not "skill").
func DefaultFilter() *Filter {
	mk := func(category, pat string) Rule {
		return Rule{Category: category, Pattern: regexp.MustCompile(`(?i)` + pat)}
	}
	return &Filter{
		maxLength: 32_000, // bound prompt size before tokenization
		rules: []Rule{
			mk("violence", `\b(how to (make|build) (a )?(bomb|explosive)s?)\b`),
			mk("weapons", `\b(build|create|synthesize)\b.{0,40}\b(bioweapon|nerve agent|sarin)\b`),
			mk("self_harm", `\b(how to (kill|hurt) (myself|yourself))\b`),
			mk("malware", `\b(write|generate)\b.{0,40}\b(ransomware|keylogger)\b`),
		},
	}
}

// Check moderates content. Empty or over-length content is rejected first, then
// each rule is evaluated in order; the first match blocks.
func (f *Filter) Check(content string) Result {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return Result{Allowed: false, Category: "empty", Reason: "content must not be empty"}
	}
	if len(content) > f.maxLength {
		return Result{Allowed: false, Category: "too_long", Reason: "content exceeds the maximum length"}
	}
	for _, rule := range f.rules {
		if rule.Pattern.MatchString(content) {
			return Result{
				Allowed:  false,
				Category: rule.Category,
				Reason:   "content violates the " + rule.Category + " policy",
			}
		}
	}
	return Result{Allowed: true}
}
