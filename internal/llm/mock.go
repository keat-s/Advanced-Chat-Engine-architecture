package llm

import (
	"context"
	"strings"
	"time"
)

// MockGateway is a deterministic stand-in for the real inference backend. It
// echoes a canned reply word-by-word so the full SSE pipeline can be exercised
// end-to-end without a GPU cluster. Swapping in a real Gateway requires no
// changes elsewhere in the platform.
type MockGateway struct {
	// PerWordDelay simulates inter-token latency. Zero means stream as fast as
	// possible (used in tests).
	PerWordDelay time.Duration
}

// NewMockGateway builds a mock gateway.
func NewMockGateway(perWordDelay time.Duration) *MockGateway {
	return &MockGateway{PerWordDelay: perWordDelay}
}

// Stream produces a reply derived from the last user message, one word per
// chunk, and stops immediately if ctx is cancelled (client abort).
func (g *MockGateway) Stream(ctx context.Context, p Prompt) (<-chan Chunk, error) {
	reply := g.reply(p)
	out := make(chan Chunk)

	go func() {
		defer close(out)
		words := strings.Fields(reply)
		for i, word := range words {
			text := word
			if i < len(words)-1 {
				text += " "
			}
			select {
			case <-ctx.Done():
				// Backpressure / cancellation: caller aborted, stop streaming.
				return
			case out <- Chunk{Text: text}:
			}
			if g.PerWordDelay > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(g.PerWordDelay):
				}
			}
		}
		select {
		case <-ctx.Done():
		case out <- Chunk{Done: true}:
		}
	}()

	return out, nil
}

func (g *MockGateway) reply(p Prompt) string {
	var last string
	for i := len(p.Messages) - 1; i >= 0; i-- {
		if p.Messages[i].Role == "user" {
			last = p.Messages[i].Content
			break
		}
	}
	if last == "" {
		return "Hello! How can I help you today?"
	}
	return "You said: " + last + ". Here is a helpful, streamed response."
}
