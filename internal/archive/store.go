// Package archive implements Milestone 4's tiered storage: a background daemon
// migrates stale conversations out of the hot PostgreSQL tables into cheap cold
// object storage, keeping the active relational footprint small under load.
package archive

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// Bundle is the self-contained cold-storage representation of one thread: the
// conversation row plus its full message history, serialized as a single object.
type Bundle struct {
	Conversation models.Conversation `json:"conversation"`
	Messages     []models.Message    `json:"messages"`
}

// ObjectStore is the cold archive sink. In production this is S3/GCS; the
// interface keeps the daemon decoupled from any specific provider.
type ObjectStore interface {
	Put(ctx context.Context, key string, bundle Bundle) error
}

// FileStore is a filesystem-backed ObjectStore used for local development and
// tests. Each thread is written as <dir>/<conversation-id>.json.
type FileStore struct{ dir string }

// NewFileStore creates the target directory and returns a FileStore.
func NewFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create archive dir: %w", err)
	}
	return &FileStore{dir: dir}, nil
}

// Put writes a bundle atomically (write-temp-then-rename) so a crash mid-write
// never leaves a partial archive object behind.
func (s *FileStore) Put(_ context.Context, key string, bundle Bundle) error {
	data, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return err
	}
	final := filepath.Join(s.dir, key+".json")
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, final)
}

// key returns the object key for a conversation.
func key(id uuid.UUID) string { return id.String() }
