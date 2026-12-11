package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"auth/internal/accounts"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type Users struct {
	db *sql.DB
}

func NewUsers(db *sql.DB) *Users {
	return &Users{db: db}
}

func (r *Users) Create(ctx context.Context, email string, hash []byte) (int64, error) {
	var id int64
	err := r.db.QueryRowContext(ctx,
		"INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id",
		email, hash,
	).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_email_key" {
			return 0, accounts.ErrEmailInUse
		}
		return 0, fmt.Errorf("create user: %w", err)
	}
	return id, nil
}

func (r *Users) Find(ctx context.Context, email string) (int64, []byte, error) {
	var id int64
	var hash []byte
	err := r.db.QueryRowContext(ctx, "SELECT id, password_hash FROM users WHERE email = $1", email).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, accounts.ErrUserNotFound
	}
	if err != nil {
		return 0, nil, fmt.Errorf("find user: %w", err)
	}
	return id, hash, nil
}
