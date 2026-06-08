package llm

import (
	"context"
	"strings"
	"testing"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

func collect(t *testing.T, ch <-chan Chunk) (string, bool) {
	t.Helper()
	var b strings.Builder
	var done bool
	for c := range ch {
		if c.Error != nil {
			t.Fatalf("unexpected stream error: %v", c.Error)
		}
		if c.Done {
			done = true
			continue
		}
		b.WriteString(c.Text)
	}
	return b.String(), done
}

func TestMockGatewayStreamsAllWords(t *testing.T) {
	g := NewMockGateway(0)
	p := Prompt{Messages: []models.Message{{Role: models.RoleUser, Content: "ping"}}}

	ch, err := g.Stream(context.Background(), p)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	text, done := collect(t, ch)
	if !done {
		t.Error("stream did not emit a Done chunk")
	}
	if !strings.Contains(text, "ping") {
		t.Errorf("reply %q did not echo the prompt", text)
	}
}

func TestMockGatewayHonorsCancellation(t *testing.T) {
	g := NewMockGateway(0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before consuming

	ch, err := g.Stream(ctx, Prompt{Messages: []models.Message{{Role: models.RoleUser, Content: "hi there friend"}}})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	// Channel must close promptly without blocking; we may get zero chunks.
	for range ch {
	}
}
