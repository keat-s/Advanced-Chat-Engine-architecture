//go:build integration

package archive_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/archive"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/store"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestSweepMigratesStaleThreads(t *testing.T) {
	if os.Getenv("INTEGRATION") == "" {
		t.Skip("set INTEGRATION=1 and run against live Postgres")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, os.Getenv("DATABASE_URL"), nil)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(db.Close)

	// Seed a user, a conversation, and two messages.
	user, err := db.Users().Create(ctx, "archiver-"+time.Now().Format("150405.000000")+"@example.com", "x", models.TierFree)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	conv, err := db.Conversations().Create(ctx, user.ID, "Stale Thread")
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	if _, err := db.Messages().Append(ctx, conv.ID, models.RoleUser, "old question", 3); err != nil {
		t.Fatalf("append: %v", err)
	}
	if _, err := db.Messages().Append(ctx, conv.ID, models.RoleAssistant, "old answer", 3); err != nil {
		t.Fatalf("append: %v", err)
	}

	// Backdate updated_at so the thread looks idle.
	if _, err := db.Write().Exec(ctx,
		`UPDATE conversations SET updated_at = $2 WHERE id = $1`,
		conv.ID, time.Now().Add(-90*24*time.Hour)); err != nil {
		t.Fatalf("backdate: %v", err)
	}

	dir := t.TempDir()
	sink, err := archive.NewFileStore(dir)
	if err != nil {
		t.Fatalf("file store: %v", err)
	}
	daemon := archive.NewDaemon(db.Conversations(), db.Messages(), sink, 30*24*time.Hour, time.Hour, testLogger())

	n, err := daemon.Sweep(ctx)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n < 1 {
		t.Fatalf("sweep archived %d threads, want >= 1", n)
	}

	// Cold object exists.
	if _, err := os.Stat(filepath.Join(dir, conv.ID.String()+".json")); err != nil {
		t.Fatalf("cold archive object missing: %v", err)
	}
	// Hot messages purged.
	msgs, err := db.Messages().History(ctx, conv.ID, 100)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("expected messages purged, found %d", len(msgs))
	}
	// Conversation flagged archived.
	got, err := db.Conversations().ByID(ctx, conv.ID)
	if err != nil {
		t.Fatalf("by id: %v", err)
	}
	if !got.Archived {
		t.Fatal("conversation not marked archived")
	}
}
