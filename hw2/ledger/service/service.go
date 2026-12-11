package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"slices"
	"time"

	"ledger/domain"
)

const (
	operationTimeout = 5 * time.Second
	reportHeartbeat  = 400 * time.Millisecond
	dateLayout       = "2006-01-02"
)

type Service interface {
	SetBudget(ctx context.Context, b domain.Budget) error
	LoadBudgets(ctx context.Context, r io.Reader) error
	ListBudgets(ctx context.Context) ([]domain.Budget, error)

	AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error)
	ImportTransactions(ctx context.Context, txs []domain.Transaction, workers int) (domain.TransactionImportSummary, error)
	ListTransactions(ctx context.Context) ([]domain.Transaction, error)

	ReportSummary(ctx context.Context, from, to time.Time) (domain.ReportSummary, error)
}

type ledger struct {
	budgets  domain.BudgetRepository
	expenses domain.ExpenseRepository
	reports  domain.CategoryTotalsReader
	writer   domain.CategoryWriter

	categories categoryLocks
}

func New(budgets domain.BudgetRepository, expenses domain.ExpenseRepository) Service {
	return NewWithStorage(budgets, expenses, nil, nil)
}

func NewWithStorage(budgets domain.BudgetRepository, expenses domain.ExpenseRepository, reports domain.CategoryTotalsReader, writer domain.CategoryWriter) Service {
	return &ledger{
		budgets:    budgets,
		expenses:   expenses,
		reports:    reports,
		writer:     writer,
		categories: categoryLocks{held: make(map[categoryLockKey]chan struct{})},
	}
}

func (s *ledger) SetBudget(ctx context.Context, b domain.Budget) error {
	if err := b.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	return s.withCategories(ctx, []string{b.Category}, func(ctx context.Context) error {
		if err := s.budgets.Upsert(ctx, b); err != nil {
			return fmt.Errorf("set budget: %w", err)
		}
		return nil
	})
}

func (s *ledger) LoadBudgets(ctx context.Context, r io.Reader) error {
	var loaded []domain.Budget
	if err := json.NewDecoder(r).Decode(&loaded); err != nil {
		return fmt.Errorf("load budgets: decode json: %w", err)
	}
	for i, b := range loaded {
		if err := b.Validate(); err != nil {
			return fmt.Errorf("load budgets: item %d: %w", i, err)
		}
	}
	if len(loaded) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	categories := make([]string, 0, len(loaded))
	for _, b := range loaded {
		categories = append(categories, b.Category)
	}
	return s.withCategories(ctx, categories, func(ctx context.Context) error {
		if err := s.budgets.Upsert(ctx, loaded...); err != nil {
			return fmt.Errorf("load budgets: %w", err)
		}
		return nil
	})
}

func (s *ledger) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return s.budgets.List(ctx)
}

func (s *ledger) AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return s.addTransaction(ctx, tx)
}

func (s *ledger) addTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	if err := tx.Validate(); err != nil {
		return domain.Transaction{}, err
	}

	var created domain.Transaction
	err := s.withCategories(ctx, []string{tx.Category}, func(ctx context.Context) error {
		if err := s.checkBudget(ctx, tx); err != nil {
			return err
		}
		var err error
		created, err = s.expenses.Add(ctx, tx)
		if err != nil {
			return fmt.Errorf("add transaction: %w", err)
		}
		return nil
	})
	if err != nil {
		return domain.Transaction{}, err
	}
	return created, nil
}

func (s *ledger) withCategories(ctx context.Context, categories []string, write func(context.Context) error) error {
	// Acquire overlapping sets of local category locks in the same order.
	slices.Sort(categories)
	categories = slices.Compact(categories)
	for _, category := range categories {
		unlock, err := s.categories.lock(ctx, categoryLockKey{userID: domain.UserID(ctx), category: category})
		if err != nil {
			return err
		}
		defer unlock()
	}
	if s.writer != nil {
		return s.writer.WithCategories(ctx, categories, write)
	}
	return write(ctx)
}

func (s *ledger) checkBudget(ctx context.Context, tx domain.Transaction) error {
	b, err := s.budgets.GetByCategory(ctx, tx.Category)
	switch {
	case errors.Is(err, domain.ErrBudgetNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("get budget: %w", err)
	}
	spent, err := s.expenses.SumByCategory(ctx, tx.Category)
	if err != nil {
		return fmt.Errorf("get spent: %w", err)
	}
	if spent > b.Limit-tx.Amount {
		return fmt.Errorf("%w: category %q: spent %d + %d > limit %d",
			domain.ErrBudgetExceeded, tx.Category, spent, tx.Amount, b.Limit)
	}
	return nil
}

func (s *ledger) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return s.expenses.List(ctx)
}

func (s *ledger) ReportSummary(ctx context.Context, from, to time.Time) (domain.ReportSummary, error) {
	if from.After(to) {
		return domain.ReportSummary{}, domain.ErrInvalidPeriod
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(reportHeartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				log.Print("report summary: calculating")
			}
		}
	}()
	defer func() {
		err := ctx.Err()
		cancel()
		<-heartbeatDone
		if err != nil {
			log.Printf("report summary: canceled: %v; heartbeat stopped", err)
		}
	}()

	totals, err := s.reportTotals(ctx, from, to)
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
	}
	if err != nil {
		return domain.ReportSummary{}, fmt.Errorf("report summary: %w", err)
	}
	summary := domain.ReportSummary{
		From:       from.Format(dateLayout),
		To:         to.Format(dateLayout),
		Categories: totals,
	}
	if summary.Categories == nil {
		summary.Categories = []domain.CategoryTotal{}
	}
	for _, ct := range totals {
		if (ct.Total > 0 && summary.Total > math.MaxInt-ct.Total) ||
			(ct.Total < 0 && summary.Total < math.MinInt-ct.Total) {
			return domain.ReportSummary{}, errors.New("report total exceeds integer range")
		}
		summary.Total += ct.Total
	}
	if err := ctx.Err(); err != nil {
		return domain.ReportSummary{}, fmt.Errorf("report summary: %w", err)
	}
	return summary, nil
}

func (s *ledger) reportTotals(ctx context.Context, from, to time.Time) ([]domain.CategoryTotal, error) {
	if s.reports != nil {
		return s.reports.TotalsByCategory(ctx, from, to)
	}
	totals, err := s.expenses.TotalsByCategory(ctx, from, to)
	if err != nil {
		return nil, err
	}
	budgets, err := s.budgets.List(ctx)
	if err != nil {
		return nil, err
	}
	index := make(map[string]int, len(totals))
	for i, total := range totals {
		index[total.Category] = i
	}
	for _, budget := range budgets {
		i, exists := index[budget.Category]
		if !exists {
			i = len(totals)
			totals = append(totals, domain.CategoryTotal{Category: budget.Category})
		}
		totals[i].SetBudget(budget.Limit)
	}
	slices.SortFunc(totals, func(a, b domain.CategoryTotal) int { return cmp.Compare(a.Category, b.Category) })
	return totals, nil
}
