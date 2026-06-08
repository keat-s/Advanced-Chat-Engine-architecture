package store

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// ConversationRepo persists and retrieves conversation threads.
type ConversationRepo struct{ db *DB }

// Conversations returns the conversation repository.
func (db *DB) Conversations() *ConversationRepo { return &ConversationRepo{db: db} }

// Create starts a new thread for a user.
func (r *ConversationRepo) Create(ctx context.Context, userID uuid.UUID, title string) (models.Conversation, error) {
	const q = `
		INSERT INTO conversations (user_id, title)
		VALUES ($1, $2)
		RETURNING id, user_id, title, archived, created_at, updated_at`
	return scanConversation(r.db.Write().QueryRow(ctx, q, userID, title))
}

// ListByUser fetches a user's recent threads newest-first for the sidebar.
// Uses idx_conversations_user_timeline and is served from a read replica.
func (r *ConversationRepo) ListByUser(ctx context.Context, userID uuid.UUID, limit int) ([]models.Conversation, error) {
	const q = `
		SELECT id, user_id, title, archived, created_at, updated_at
		FROM conversations
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2`
	rows, err := r.db.Read().Query(ctx, q, userID, limit)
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

// ByID fetches a single thread, served from a replica.
func (r *ConversationRepo) ByID(ctx context.Context, id uuid.UUID) (models.Conversation, error) {
	const q = `
		SELECT id, user_id, title, archived, created_at, updated_at
		FROM conversations WHERE id = $1`
	return scanConversation(r.db.Read().QueryRow(ctx, q, id))
}

// UpdateTitle renames a thread, scoped to its owner to prevent cross-tenant edits.
func (r *ConversationRepo) UpdateTitle(ctx context.Context, id, userID uuid.UUID, title string) (models.Conversation, error) {
	const q = `
		UPDATE conversations
		SET title = $3, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, title, archived, created_at, updated_at`
	return scanConversation(r.db.Write().QueryRow(ctx, q, id, userID, title))
}

// Touch bumps updated_at, marking the thread as active so the archiver leaves
// it alone. Called whenever a new message lands.
func (r *ConversationRepo) Touch(ctx context.Context, id uuid.UUID) error {
	const q = `UPDATE conversations SET updated_at = CURRENT_TIMESTAMP WHERE id = $1`
	_, err := r.db.Write().Exec(ctx, q, id)
	return err
}

// Delete removes a thread and (via ON DELETE CASCADE) its messages. Scoped to
// the owner. Returns ErrNotFound if nothing was deleted.
func (r *ConversationRepo) Delete(ctx context.Context, id, userID uuid.UUID) error {
	const q = `DELETE FROM conversations WHERE id = $1 AND user_id = $2`
	tag, err := r.db.Write().Exec(ctx, q, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func scanConversation(row pgx.Row) (models.Conversation, error) {
	var c models.Conversation
	err := row.Scan(&c.ID, &c.UserID, &c.Title, &c.Archived, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Conversation{}, ErrNotFound
	}
	return c, err
}
