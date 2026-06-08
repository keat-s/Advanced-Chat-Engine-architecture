// Package httpx provides small HTTP helpers shared by every service handler:
// uniform JSON envelopes, error mapping, and the SSE streaming writer.
package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Error is a domain error carrying an HTTP status and a stable machine code.
// Services return these so handlers can map failures to responses uniformly.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// NewError builds a domain error.
func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Common reusable errors.
var (
	ErrUnauthorized = NewError(http.StatusUnauthorized, "unauthorized", "authentication required")
	ErrForbidden    = NewError(http.StatusForbidden, "forbidden", "you do not have access to this resource")
	ErrNotFound     = NewError(http.StatusNotFound, "not_found", "resource not found")
)

// JSON writes v as a JSON response with the given status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// WriteError maps any error to a JSON error envelope. Unknown errors collapse
// to a 500 so internal details never leak to clients.
func WriteError(w http.ResponseWriter, err error) {
	var de *Error
	if errors.As(err, &de) {
		JSON(w, de.Status, map[string]any{"error": de})
		return
	}
	JSON(w, http.StatusInternalServerError, map[string]any{
		"error": &Error{Code: "internal", Message: "internal server error"},
	})
}

// DecodeJSON decodes a request body into v, rejecting unknown fields and
// oversized payloads. The 1 MiB cap bounds memory under the 70k writes/sec load.
func DecodeJSON(r *http.Request, v any) error {
	const maxBody = 1 << 20
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return NewError(http.StatusBadRequest, "invalid_body", "request body is not valid JSON")
	}
	return nil
}
