package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ledger/domain"
	"ledger/internal/repository/memory"
	"ledger/service"
)

func TestImportTransactionsRespectsBudget(t *testing.T) {
	svc := newService()
	ctx := t.Context()
	require.NoError(t, svc.SetBudget(ctx, domain.Budget{Category: "food", Limit: 5}))

	txs := make([]domain.Transaction, 20)
	for i := range txs {
		txs[i] = domain.Transaction{Amount: 1, Category: "food", Date: time.Now()}
	}
	txs[0].Amount = 0

	summary, err := svc.ImportTransactions(ctx, txs, 8)
	require.NoError(t, err)
	assert.EqualValues(t, 5, summary.Accepted)
	assert.EqualValues(t, 15, summary.Rejected)
	require.Len(t, summary.Errors, 15)
	assert.Equal(t, 0, summary.Errors[0].Index)
	assert.Contains(t, summary.Errors[0].Error, "amount must be positive")
	for _, failure := range summary.Errors[1:] {
		assert.Contains(t, failure.Error, "budget exceeded")
	}
	assert.Len(t, mustList(t, svc), 5)
}

type blockingImportRepo struct {
	domain.ExpenseRepository
	started chan string
}

func (r blockingImportRepo) Add(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	if tx.Category == "food" {
		return r.ExpenseRepository.Add(ctx, tx)
	}
	r.started <- tx.Category
	<-ctx.Done()
	return domain.Transaction{}, ctx.Err()
}

func TestImportTransactionsCancelsConcurrentWorkers(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	repo := blockingImportRepo{ExpenseRepository: memory.NewExpenseRepository(), started: make(chan string, 2)}
	svc := service.New(memory.NewBudgetRepository(), repo)
	now := time.Now()
	txs := []domain.Transaction{
		{Amount: 1, Category: "food", Date: now},
		{Amount: 1, Category: "transport", Date: now},
		{Amount: 1, Category: "books", Date: now},
		{Amount: 1, Category: "food", Date: now},
	}
	type outcome struct {
		summary domain.TransactionImportSummary
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		summary, err := svc.ImportTransactions(ctx, txs, 2)
		done <- outcome{summary: summary, err: err}
	}()

	// Both categories must enter storage while the other write is blocked.
	started := make([]string, 0, 2)
	for range 2 {
		select {
		case category := <-repo.started:
			started = append(started, category)
		case <-time.After(time.Second):
			t.Fatal("workers did not reach concurrent writes")
		}
	}
	assert.ElementsMatch(t, []string{"transport", "books"}, started)
	cancel()
	select {
	case result := <-done:
		require.ErrorIs(t, result.err, context.Canceled)
		assert.EqualValues(t, 1, result.summary.Accepted)
		assert.Zero(t, result.summary.Rejected)
		assert.Empty(t, result.summary.Errors)
		assert.Len(t, mustList(t, svc), 1)
	case <-time.After(time.Second):
		t.Fatal("import did not stop after cancellation")
	}
}

type failingImportRepo struct {
	domain.ExpenseRepository
	err error
}

func (r failingImportRepo) Add(context.Context, domain.Transaction) (domain.Transaction, error) {
	return domain.Transaction{}, r.err
}

func TestImportStorageFailureStopsWorkers(t *testing.T) {
	storageErr := errors.New("private database details")
	repo := failingImportRepo{ExpenseRepository: memory.NewExpenseRepository(), err: storageErr}
	svc := service.New(memory.NewBudgetRepository(), repo)
	summary, err := svc.ImportTransactions(t.Context(), []domain.Transaction{
		{Amount: 1, Category: "food", Date: time.Now()},
		{Amount: 1, Category: "transport", Date: time.Now()},
	}, 2)
	require.ErrorIs(t, err, storageErr)
	assert.Zero(t, summary.Accepted)
	assert.Zero(t, summary.Rejected)
	assert.Empty(t, summary.Errors)
}
