package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// ListStale returns conversations that are not yet archived and have been idle
// since before cutoff, oldest first. Backs the cold-storage daemon's sweep and
// uses idx_conversations_archive_scan. Served from the primary because the
// daemon immediately mutates these rows (avoids replica lag races).
func (r *ConversationRepo) ListStale(ctx context.Context, cutoff time.Time, limit int) ([]models.Conversation, error) {
	const q = `
		SELECT id, user_id, title, archived, created_at, updated_at
		FROM conversations
		WHERE archived = FALSE AND updated_at < $1
		ORDER BY updated_at ASC
		LIMIT $2`
	rows, err := r.db.Write().Query(ctx, q, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.Conversation, 0, limit)
	for rows.Next() {
		var c models.Conversation
		if err := rows.Scan(&c.ID, &c.UserID, &c.Title, &c.Archived, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PurgeMessagesAndMarkArchived removes a thread's messages from the hot tables
// and flips its archived flag, in one transaction. Called only AFTER the bundle
// is safely written to cold storage, so the data is never lost in between.
func (r *ConversationRepo) PurgeMessagesAndMarkArchived(ctx context.Context, convID uuid.UUID) error {
	tx, err := r.db.Write().Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE conversation_id = $1`, convID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE conversations SET archived = TRUE WHERE id = $1`, convID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
