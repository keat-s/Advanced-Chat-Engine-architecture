package store

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/models"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// ErrEmailTaken is returned when registering an email that already exists.
var ErrEmailTaken = errors.New("email already registered")

// UserRepo persists and retrieves users.
type UserRepo struct{ db *DB }

// Users returns the user repository.
func (db *DB) Users() *UserRepo { return &UserRepo{db: db} }

// Create inserts a new user. Writes go to the primary. A unique-violation on
// email is translated to ErrEmailTaken so the handler can return 409.
func (r *UserRepo) Create(ctx context.Context, email, passwordHash string, tier models.Tier) (models.User, error) {
	const q = `
		INSERT INTO users (email, password_hash, tier)
		VALUES ($1, $2, $3)
		RETURNING id, email, password_hash, tier, created_at, updated_at`
	var u models.User
	err := r.db.Write().QueryRow(ctx, q, email, passwordHash, tier).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Tier, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return models.User{}, ErrEmailTaken
		}
		return models.User{}, err
	}
	return u, nil
}

// ByEmail fetches a user by email. This hits the idx_users_email index and is
// served from a read replica (login is a read-mostly path).
func (r *UserRepo) ByEmail(ctx context.Context, email string) (models.User, error) {
	const q = `
		SELECT id, email, password_hash, tier, created_at, updated_at
		FROM users WHERE email = $1`
	return scanUser(r.db.Read().QueryRow(ctx, q, email))
}

// ByID fetches a user by primary key, served from a replica.
func (r *UserRepo) ByID(ctx context.Context, id uuid.UUID) (models.User, error) {
	const q = `
		SELECT id, email, password_hash, tier, created_at, updated_at
		FROM users WHERE id = $1`
	return scanUser(r.db.Read().QueryRow(ctx, q, id))
}

func scanUser(row pgx.Row) (models.User, error) {
	var u models.User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Tier, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	return u, err
}
