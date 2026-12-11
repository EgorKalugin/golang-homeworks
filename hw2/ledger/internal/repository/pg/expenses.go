package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"ledger/domain"
)

const dateLayout = "2006-01-02"

type ExpenseRepository struct {
	db *sql.DB
}

var _ domain.ExpenseRepository = (*ExpenseRepository)(nil)

func NewExpenseRepository(db *sql.DB) *ExpenseRepository {
	return &ExpenseRepository{db: db}
}

func (r *ExpenseRepository) Add(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	err := store(ctx, r.db).QueryRowContext(ctx,
		`INSERT INTO expenses (user_id, amount, category, description, date) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		domain.UserID(ctx), tx.Amount, tx.Category, tx.Description, tx.Date.Format(dateLayout)).Scan(&tx.ID)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("insert transaction: %w", err)
	}
	return tx, nil
}

func (r *ExpenseRepository) List(ctx context.Context) ([]domain.Transaction, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, amount::bigint, category, COALESCE(description, ''), date
		FROM expenses WHERE user_id = $1 ORDER BY date DESC, id DESC`, domain.UserID(ctx))
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	defer rows.Close()

	list := []domain.Transaction{}
	for rows.Next() {
		var tx domain.Transaction
		if err := rows.Scan(&tx.ID, &tx.Amount, &tx.Category, &tx.Description, &tx.Date); err != nil {
			return nil, fmt.Errorf("list transactions: scan: %w", err)
		}
		list = append(list, tx)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	return list, nil
}

func (r *ExpenseRepository) SumByCategory(ctx context.Context, category string) (int, error) {
	var spent int
	if err := store(ctx, r.db).QueryRowContext(ctx,
		`SELECT COALESCE(SUM(amount), 0)::bigint FROM expenses WHERE user_id = $1 AND category = $2`,
		domain.UserID(ctx), category).Scan(&spent); err != nil {
		return 0, fmt.Errorf("sum by category: %w", err)
	}
	return spent, nil
}

func (r *ExpenseRepository) TotalsByCategory(ctx context.Context, from, to time.Time) ([]domain.CategoryTotal, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH totals AS (
			SELECT category, SUM(amount) AS total
			FROM expenses
			WHERE user_id = $1 AND date BETWEEN $2::date AND $3::date
			GROUP BY category
		), limits AS (
			SELECT category, limit_amount FROM budgets WHERE user_id = $1
		)
		SELECT category, COALESCE(total, 0)::bigint, limit_amount::bigint
		FROM totals FULL JOIN limits USING (category)
		ORDER BY category`, domain.UserID(ctx), from.Format(dateLayout), to.Format(dateLayout))
	if err != nil {
		return nil, fmt.Errorf("list report categories: %w", err)
	}
	defer rows.Close()

	totals := []domain.CategoryTotal{}
	for rows.Next() {
		var total domain.CategoryTotal
		var limit sql.NullInt64
		if err := rows.Scan(&total.Category, &total.Total, &limit); err != nil {
			return nil, fmt.Errorf("list report categories: scan: %w", err)
		}
		if limit.Valid && limit.Int64 > 0 {
			total.SetBudget(int(limit.Int64))
		}
		totals = append(totals, total)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list report categories: %w", err)
	}
	return totals, nil
}

func (r *ExpenseRepository) ReportVersion(ctx context.Context) (string, error) {
	var version string
	err := r.db.QueryRowContext(ctx, `
		SELECT version::text FROM ledger_report_versions WHERE user_id = $1`,
		domain.UserID(ctx)).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read report cache version: %w", err)
	}
	return version, nil
}
