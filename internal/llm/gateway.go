// Package llm is the LLM Proxy Gateway: an abstraction over the inference
// backend. In production this fronts an internal GPU-cluster inference queue
// over the service mesh, bypassing slower public endpoints. The interface keeps
// the rest of the platform decoupled from any specific model provider.
package llm

import (
	"context"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// Chunk is one streamed unit of a model response (typically a token or word).
type Chunk struct {
	Text  string // the incremental text
	Done  bool   // true on the final chunk
	Error error  // non-nil if generation failed mid-stream
}

// Prompt is the context handed to the model: the prior turns plus the new user
// message, already assembled by the message service.
type Prompt struct {
	Model    string
	Messages []models.Message
}

// Gateway streams a model completion. Implementations MUST honor ctx
// cancellation and stop producing chunks promptly when the caller aborts
// (client disconnect / stop button), and MUST close the returned channel when
// the stream ends so consumers can range over it safely.
type Gateway interface {
	Stream(ctx context.Context, p Prompt) (<-chan Chunk, error)
}
