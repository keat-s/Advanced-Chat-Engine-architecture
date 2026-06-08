package store

import (
	"context"

	"github.com/google/uuid"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// MessageRepo persists and retrieves conversation messages.
type MessageRepo struct{ db *DB }

// Messages returns the message repository.
func (db *DB) Messages() *MessageRepo { return &MessageRepo{db: db} }

// Append writes a message to a thread. This is the hot write path (≈70k/sec at
// peak) and always targets the primary for durability and sequential ordering.
func (r *MessageRepo) Append(ctx context.Context, convID uuid.UUID, role models.Role, content string, tokens int) (models.Message, error) {
	const q = `
		INSERT INTO messages (conversation_id, role, content, token_count)
		VALUES ($1, $2, $3, $4)
		RETURNING id, conversation_id, role, content, token_count, created_at`
	var m models.Message
	err := r.db.Write().QueryRow(ctx, q, convID, role, content, tokens).Scan(
		&m.ID, &m.ConversationID, &m.Role, &m.Content, &m.TokenCount, &m.CreatedAt)
	return m, err
}

// History returns a thread's messages in chronological order to rebuild context.
// Uses idx_messages_sequence and is served from a read replica.
func (r *MessageRepo) History(ctx context.Context, convID uuid.UUID, limit int) ([]models.Message, error) {
	const q = `
		SELECT id, conversation_id, role, content, token_count, created_at
		FROM messages
		WHERE conversation_id = $1
		ORDER BY created_at ASC
		LIMIT $2`
	rows, err := r.db.Read().Query(ctx, q, convID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.Message, 0, limit)
	for rows.Next() {
		var m models.Message
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &m.TokenCount, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
