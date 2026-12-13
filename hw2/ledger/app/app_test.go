package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ledger/domain"
	"ledger/internal/cache"
	"ledger/internal/repository/cached"
	"ledger/internal/repository/pg"
	"ledger/internal/testdb"
	"ledger/service"
)

func testConfig(t *testing.T) Config {
	t.Helper()
	redisDB := os.Getenv("TEST_REDIS_DB")
	if redisDB == "" {
		redisDB = "15"
	}
	t.Setenv("DATABASE_URL", testdb.DSN())
	t.Setenv("REDIS_DB", redisDB)
	cfg, err := ConfigFromEnv()
	require.NoError(t, err)
	return cfg
}

func newTestService(t *testing.T) (service.Service, *cache.Cache, *sql.DB) {
	t.Helper()
	cfg := testConfig(t)
	ctx := context.Background()

	conn := testdb.Open(t)
	kv, err := cache.Open(ctx, cfg.Redis)
	if err != nil && os.Getenv("REDIS_ADDR") != "" {
		t.Fatalf("configured test Redis unavailable: %v", err)
	}
	dropCache(t, kv)

	svc, closeFn, err := NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		closeFn()
		dropCache(t, kv)
		kv.Close()
	})
	return svc, kv, conn
}

func dropCache(t *testing.T, kv *cache.Cache) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, kv.DelPrefix(ctx, cached.ReportKeyPrefix))
	require.NoError(t, kv.DelPrefix(ctx, cached.BudgetKeyPrefix))
}

func TestNewFailsOnBadDSN(t *testing.T) {
	cfg := Config{DSN: "postgres://nobody:wrong@127.0.0.1:1/none?sslmode=disable", Redis: cache.Config{Addr: "127.0.0.1:1"}}
	svc, closeFn, err := NewWithConfig(context.Background(), cfg)
	require.Error(t, err)
	assert.Nil(t, svc)
	assert.Nil(t, closeFn)
}

func TestNewRespectsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := NewWithConfig(ctx, testConfig(t))
	require.ErrorIs(t, err, context.Canceled)
}

func TestLedgerOnPostgres(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	date := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)

	require.NoError(t, svc.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 5000}))

	first, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 3000, Category: "еда", Description: "продукты", Date: date})
	require.NoError(t, err)
	assert.Equal(t, 1, first.ID)

	_, err = svc.AddTransaction(ctx, domain.Transaction{Amount: 2500, Category: "еда", Date: date})
	require.ErrorIs(t, err, domain.ErrBudgetExceeded)

	second, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 2000, Category: "еда", Date: date})
	require.NoError(t, err, "exactly at limit")
	older, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 10000, Category: "транспорт", Date: date.AddDate(0, 0, -1)})
	require.NoError(t, err, "category without budget is not limited")

	txs, err := svc.ListTransactions(ctx)
	require.NoError(t, err)
	assert.Equal(t, []domain.Transaction{second, first, older}, txs)

	require.ErrorContains(t, svc.LoadBudgets(ctx, strings.NewReader(`[{"category":"a","limit":1},{"category":"","limit":1}]`)),
		"item 1: category must not be empty")
	require.NoError(t, svc.LoadBudgets(ctx, strings.NewReader(`[{"category":"транспорт","limit":20000},{"category":"еда","limit":6000}]`)))
	bs, err := svc.ListBudgets(ctx)
	require.NoError(t, err)
	assert.Equal(t, []domain.Budget{{Category: "еда", Limit: 6000}, {Category: "транспорт", Limit: 20000}}, bs)
}

func TestImportTransactionsOnPostgres(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := t.Context()
	require.NoError(t, svc.SetBudget(ctx, domain.Budget{Category: "food", Limit: 10}))

	txs := make([]domain.Transaction, 20)
	for i := range txs {
		txs[i] = domain.Transaction{Amount: 1, Category: "food", Date: time.Now()}
	}
	summary, err := svc.ImportTransactions(ctx, txs, 8)
	require.NoError(t, err)
	assert.EqualValues(t, 10, summary.Accepted)
	assert.EqualValues(t, 10, summary.Rejected)
	assert.Len(t, summary.Errors, 10)

	saved, err := svc.ListTransactions(ctx)
	require.NoError(t, err)
	assert.Len(t, saved, 10)
}

func TestReportCacheRefreshesAndIsolatesUsers(t *testing.T) {
	svc, kv, conn := newTestService(t)
	if kv == nil {
		t.Skip("redis unavailable")
	}
	first := domain.WithUserID(t.Context(), 42)
	other := domain.WithUserID(t.Context(), 43)
	day := func(d int) time.Time { return time.Date(2025, 9, d, 0, 0, 0, 0, time.UTC) }

	empty, err := svc.ReportSummary(other, day(1), day(10))
	require.NoError(t, err)
	require.Empty(t, empty.Categories)
	var emptyTotals []domain.CategoryTotal
	found, err := kv.GetJSON(other, cached.ReportKeyPrefix+"43:initial:2025-09-01:2025-09-10", &emptyTotals)
	require.NoError(t, err)
	require.True(t, found)
	require.Empty(t, emptyTotals)

	require.NoError(t, svc.SetBudget(first, domain.Budget{Category: "food", Limit: 200}))
	require.NoError(t, svc.SetBudget(first, domain.Budget{Category: "books", Limit: 500}))
	for _, tx := range []domain.Transaction{
		{Amount: 100, Category: "food", Date: day(1)},
		{Amount: 40, Category: "transport", Date: day(10)},
		{Amount: 50, Category: "food", Date: day(20)},
	} {
		_, err := svc.AddTransaction(first, tx)
		require.NoError(t, err)
	}

	want := domain.ReportSummary{
		From: "2025-09-01", To: "2025-09-10", Total: 140,
		Categories: []domain.CategoryTotal{{Category: "books"}, {Category: "food", Total: 100}, {Category: "transport", Total: 40}},
	}
	want.Categories[0].SetBudget(500)
	want.Categories[1].SetBudget(200)

	got, err := svc.ReportSummary(first, day(1), day(10))
	require.NoError(t, err)
	assert.Equal(t, want, got)

	version, err := pg.NewExpenseRepository(conn).ReportVersion(first)
	require.NoError(t, err)
	key := fmt.Sprintf("%s42:%s:2025-09-01:2025-09-10", cached.ReportKeyPrefix, version)
	var cachedTotals []domain.CategoryTotal
	found, err = kv.GetJSON(first, key, &cachedTotals)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, want.Categories, cachedTotals)
	got, err = svc.ReportSummary(first, day(1), day(10))
	require.NoError(t, err)
	assert.Equal(t, want, got)

	got, err = svc.ReportSummary(other, day(1), day(10))
	require.NoError(t, err)
	assert.Empty(t, got.Categories)
	require.NoError(t, svc.SetBudget(other, domain.Budget{Category: "food", Limit: 5}))
	got, err = svc.ReportSummary(other, day(1), day(10))
	require.NoError(t, err)
	require.Len(t, got.Categories, 1)
	assert.Equal(t, 5, *got.Categories[0].BudgetLimit)

	_, err = svc.AddTransaction(first, domain.Transaction{Amount: 1, Category: "food", Date: day(5)})
	require.NoError(t, err)
	got, err = svc.ReportSummary(first, day(1), day(10))
	require.NoError(t, err)
	assert.Equal(t, 141, got.Total)
	assert.Equal(t, 101, got.Categories[1].Total)
	assert.InDelta(t, 50.5, *got.Categories[1].BudgetUsedPercent, 0.00001)

	require.NoError(t, svc.SetBudget(first, domain.Budget{Category: "food", Limit: 250}))
	got, err = svc.ReportSummary(first, day(1), day(10))
	require.NoError(t, err)
	assert.Equal(t, 250, *got.Categories[1].BudgetLimit)
	assert.InDelta(t, 40.4, *got.Categories[1].BudgetUsedPercent, 0.00001)
}

func TestBudgetListCacheRefreshesAndIsolatesUsers(t *testing.T) {
	svc, kv, conn := newTestService(t)
	if kv == nil {
		t.Skip("redis unavailable")
	}
	first := domain.WithUserID(t.Context(), 42)
	other := domain.WithUserID(t.Context(), 43)
	budget := domain.Budget{Category: "food", Limit: 200}
	require.NoError(t, svc.SetBudget(first, budget))

	got, err := svc.ListBudgets(first)
	require.NoError(t, err)
	require.Equal(t, []domain.Budget{budget}, got)

	version, err := pg.NewExpenseRepository(conn).ReportVersion(first)
	require.NoError(t, err)
	key := fmt.Sprintf("%s42:%s", cached.BudgetKeyPrefix, version)
	var cachedBudgets []domain.Budget
	found, err := kv.GetJSON(first, key, &cachedBudgets)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, got, cachedBudgets)

	// A Redis-only value distinguishes a cache hit from another database read.
	cachedBudgets[0].Limit = 100
	require.NoError(t, kv.SetJSON(first, key, cachedBudgets, 20*time.Second))
	got, err = svc.ListBudgets(first)
	require.NoError(t, err)
	require.Equal(t, cachedBudgets, got)

	got, err = svc.ListBudgets(other)
	require.NoError(t, err)
	require.Empty(t, got)

	budget.Limit = 300
	require.NoError(t, svc.SetBudget(first, budget))
	got, err = svc.ListBudgets(first)
	require.NoError(t, err)
	require.Equal(t, []domain.Budget{budget}, got)

	require.NoError(t, svc.LoadBudgets(first, strings.NewReader(`[{"category":"books","limit":50}]`)))
	got, err = svc.ListBudgets(first)
	require.NoError(t, err)
	require.Equal(t, []domain.Budget{{Category: "books", Limit: 50}, budget}, got)
}

func TestBudgetIsAtomicAcrossLedgerInstances(t *testing.T) {
	first, _, conn := newTestService(t)
	expenses := pg.NewExpenseRepository(conn)
	second := service.NewWithStorage(pg.NewBudgetRepository(conn), expenses, expenses, pg.NewCategoryWriter(conn))
	ctx := domain.WithUserID(t.Context(), 42)
	other := domain.WithUserID(t.Context(), 43)
	require.NoError(t, first.SetBudget(ctx, domain.Budget{Category: "food", Limit: 5}))

	services := []service.Service{first, second}
	errs := make(chan error, 20)
	start := make(chan struct{})
	var group sync.WaitGroup
	for i := range cap(errs) {
		group.Go(func() {
			<-start
			_, err := services[i%len(services)].AddTransaction(ctx, domain.Transaction{Category: "food", Amount: 1, Date: time.Now()})
			errs <- err
		})
	}
	close(start)
	group.Wait()
	close(errs)
	var accepted int
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, domain.ErrBudgetExceeded):
		default:
			t.Fatal(err)
		}
	}
	assert.Equal(t, 5, accepted)
	saved, err := second.ListTransactions(ctx)
	require.NoError(t, err)
	assert.Len(t, saved, 5)

	_, err = second.AddTransaction(other, domain.Transaction{Category: "food", Amount: 6, Date: time.Now()})
	require.NoError(t, err)
	saved, err = first.ListTransactions(other)
	require.NoError(t, err)
	require.Len(t, saved, 1)
	assert.Equal(t, 6, saved[0].Amount)
	budgets, err := first.ListBudgets(other)
	require.NoError(t, err)
	assert.Empty(t, budgets)
}
