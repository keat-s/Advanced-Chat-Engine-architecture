package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// SSEWriter streams Server-Sent Events to a standard browser EventSource client.
// We use SSE over HTTP/2 rather than WebSockets: token delivery is unidirectional
// (server -> client), so we avoid the overhead of a bi-directional socket.
type SSEWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// NewSSEWriter sets the SSE response headers and returns a writer. It errors if
// the underlying ResponseWriter cannot flush, since streaming is impossible then.
func NewSSEWriter(w http.ResponseWriter) (*SSEWriter, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, NewError(http.StatusInternalServerError, "no_flush", "streaming unsupported")
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	// Disable proxy buffering (e.g. nginx) so tokens are not held back.
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	return &SSEWriter{w: w, flusher: flusher}, nil
}

// Event writes a single named SSE event whose data is the JSON encoding of v,
// then flushes so the client receives it immediately (word-by-word streaming).
func (s *SSEWriter) Event(event string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}
