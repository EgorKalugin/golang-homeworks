package memory

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"ledger/domain"
	"ledger/internal/repository"
)

type BudgetRepository struct {
	mu      sync.RWMutex
	budgets map[int64]map[string]int
}

var _ domain.BudgetRepository = (*BudgetRepository)(nil)

func NewBudgetRepository() *BudgetRepository {
	return &BudgetRepository{budgets: make(map[int64]map[string]int)}
}

func (r *BudgetRepository) Upsert(ctx context.Context, budgets ...domain.Budget) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	owner := domain.UserID(ctx)
	if r.budgets[owner] == nil {
		r.budgets[owner] = make(map[string]int)
	}
	for _, b := range budgets {
		r.budgets[owner][b.Category] = b.Limit
	}
	return nil
}

func (r *BudgetRepository) GetByCategory(ctx context.Context, category string) (domain.Budget, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return domain.Budget{}, err
	}
	limit, ok := r.budgets[domain.UserID(ctx)][category]
	if !ok {
		return domain.Budget{}, domain.ErrBudgetNotFound
	}
	return domain.Budget{Category: category, Limit: limit}, nil
}

func (r *BudgetRepository) List(ctx context.Context) ([]domain.Budget, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	budgets := r.budgets[domain.UserID(ctx)]
	list := make([]domain.Budget, 0, len(budgets))
	for c, l := range budgets {
		list = append(list, domain.Budget{Category: c, Limit: l})
	}
	slices.SortFunc(list, func(a, b domain.Budget) int { return cmp.Compare(a.Category, b.Category) })
	return list, nil
}

type ExpenseRepository struct {
	mu     sync.RWMutex
	txs    map[int64][]domain.Transaction
	nextID int
}

var _ domain.ExpenseRepository = (*ExpenseRepository)(nil)

func NewExpenseRepository() *ExpenseRepository {
	return &ExpenseRepository{nextID: 1, txs: make(map[int64][]domain.Transaction)}
}

func (r *ExpenseRepository) Add(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Transaction{}, err
	}
	tx.ID = r.nextID
	r.nextID++
	owner := domain.UserID(ctx)
	r.txs[owner] = append(r.txs[owner], tx)
	return tx, nil
}

func (r *ExpenseRepository) List(ctx context.Context) ([]domain.Transaction, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	list := slices.Clone(r.txs[domain.UserID(ctx)])
	if list == nil {
		list = []domain.Transaction{}
	}
	slices.SortFunc(list, func(a, b domain.Transaction) int {
		if c := b.Date.Compare(a.Date); c != 0 {
			return c
		}
		return cmp.Compare(b.ID, a.ID)
	})
	return list, nil
}

func (r *ExpenseRepository) SumByCategory(ctx context.Context, category string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sum := 0
	for _, tx := range r.txs[domain.UserID(ctx)] {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if tx.Category == category {
			sum += tx.Amount
		}
	}
	return sum, ctx.Err()
}

func (r *ExpenseRepository) TotalsByCategory(ctx context.Context, from, to time.Time) ([]domain.CategoryTotal, error) {
	amounts, err := r.reportAmounts(ctx, truncateDay(from), truncateDay(to))
	if err != nil {
		return nil, err
	}
	categories := slices.Sorted(maps.Keys(amounts))
	return repository.CategoryTotals(ctx, categories, func(ctx context.Context, category string) (int, error) {
		total := 0
		for _, amount := range amounts[category] {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			total += amount
		}
		return total, nil
	})
}

func (r *ExpenseRepository) reportAmounts(ctx context.Context, from, to time.Time) (map[string][]int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	amounts := make(map[string][]int)
	for _, tx := range r.txs[domain.UserID(ctx)] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if d := truncateDay(tx.Date); !d.Before(from) && !d.After(to) {
			amounts[tx.Category] = append(amounts[tx.Category], tx.Amount)
		}
	}
	return amounts, ctx.Err()
}

func truncateDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
