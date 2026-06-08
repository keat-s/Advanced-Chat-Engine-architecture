package archive

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

func TestFileStorePutRoundTrip(t *testing.T) {
	dir := t.TempDir()
	fs, err := NewFileStore(dir)
	if err != nil {
		t.Fatalf("new file store: %v", err)
	}

	id := uuid.New()
	want := Bundle{
		Conversation: models.Conversation{ID: id, Title: "Test"},
		Messages: []models.Message{
			{Role: models.RoleUser, Content: "hi"},
			{Role: models.RoleAssistant, Content: "hello"},
		},
	}
	if err := fs.Put(context.Background(), key(id), want); err != nil {
		t.Fatalf("put: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, id.String()+".json"))
	if err != nil {
		t.Fatalf("read archived object: %v", err)
	}
	var got Bundle
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Conversation.ID != id || len(got.Messages) != 2 {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	// No stale temp file should remain after an atomic write.
	if _, err := os.Stat(filepath.Join(dir, id.String()+".json.tmp")); !os.IsNotExist(err) {
		t.Error("temp file was not cleaned up")
	}
}
