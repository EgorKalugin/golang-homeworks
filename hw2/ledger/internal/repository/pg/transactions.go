package pg

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"

	"ledger/domain"
)

type transactionKey struct{}

type sqlStore interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func store(ctx context.Context, db *sql.DB) sqlStore {
	if tx, ok := ctx.Value(transactionKey{}).(*sql.Tx); ok {
		return tx
	}
	return db
}

type CategoryWriter struct {
	db *sql.DB
}

func NewCategoryWriter(db *sql.DB) *CategoryWriter {
	return &CategoryWriter{db: db}
}

func (w *CategoryWriter) WithCategories(ctx context.Context, categories []string, write func(context.Context) error) error {
	tx, err := w.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin ledger write: %w", err)
	}
	defer tx.Rollback()

	owner := strconv.FormatInt(domain.UserID(ctx), 10)
	locks := make([]int64, 0, len(categories))
	for _, category := range categories {
		hash := fnv.New64a()
		fmt.Fprintf(hash, "cashcraft:category:%s:%s", owner, category)
		locks = append(locks, int64(hash.Sum64()))
	}
	slices.Sort(locks)
	for _, lockID := range slices.Compact(locks) {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, lockID); err != nil {
			return fmt.Errorf("lock ledger category: %w", err)
		}
	}
	if err := write(context.WithValue(ctx, transactionKey{}, tx)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit ledger write: %w", err)
	}
	return nil
}
