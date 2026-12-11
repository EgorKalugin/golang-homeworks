package service

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"ledger/domain"
)

type importResult struct {
	finished bool
	err      error
}

func (s *ledger) ImportTransactions(ctx context.Context, txs []domain.Transaction, workers int) (domain.TransactionImportSummary, error) {
	if err := domain.ValidateImport(len(txs), int64(workers)); err != nil {
		return domain.TransactionImportSummary{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	workCtx, stopWork := context.WithCancel(ctx)
	defer stopWork()

	jobs := make(chan int)
	results := make([]importResult, len(txs))
	var group sync.WaitGroup
	var firstError sync.Once
	var workerErr error
	for range min(workers, len(txs)) {
		group.Go(func() {
			for index := range jobs {
				if workCtx.Err() != nil {
					return
				}
				_, err := s.addTransaction(workCtx, txs[index])
				if err != nil && !domain.IsValidationError(err) && !errors.Is(err, domain.ErrBudgetExceeded) {
					if workCtx.Err() == nil {
						firstError.Do(func() {
							workerErr = err
							stopWork()
						})
					}
					return
				}
				// Each job writes its own index. The caller waits before reading results.
				results[index] = importResult{finished: true, err: err}
			}
		})
	}

sendJobs:
	for index := range txs {
		select {
		case <-workCtx.Done():
			break sendJobs
		case jobs <- index:
		}
	}
	close(jobs)
	group.Wait()

	report := summarizeImport(results)
	if err := ctx.Err(); err != nil {
		return report, fmt.Errorf("import transactions: %w", err)
	}
	if workerErr != nil {
		return report, fmt.Errorf("import transactions: %w", workerErr)
	}
	return report, nil
}

func summarizeImport(results []importResult) domain.TransactionImportSummary {
	report := domain.TransactionImportSummary{Errors: []domain.TransactionImportError{}}
	for index, result := range results {
		if !result.finished {
			continue
		}
		if result.err == nil {
			report.Accepted++
			continue
		}
		report.Rejected++
		report.Errors = append(report.Errors, domain.TransactionImportError{Index: index, Error: result.err.Error()})
	}
	return report
}
