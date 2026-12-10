package repository

import (
	"context"
	"sync"

	"ledger/domain"
)

// CategoryTotals keeps the input order and returns only a complete report.
func CategoryTotals(ctx context.Context, categories []string, sum func(context.Context, string) (int, error)) ([]domain.CategoryTotal, error) {
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	totals := make([]domain.CategoryTotal, len(categories))
	var workers sync.WaitGroup
	var firstError sync.Once
	var workerErr error
	for i, category := range categories {
		if workCtx.Err() != nil {
			break
		}
		workers.Go(func() {
			if workCtx.Err() != nil {
				return
			}
			total, err := sum(workCtx, category)
			if err != nil {
				firstError.Do(func() {
					workerErr = err
					cancel()
				})
				return
			}
			totals[i] = domain.CategoryTotal{Category: category, Total: total}
		})
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if workerErr != nil {
		return nil, workerErr
	}
	return totals, nil
}
