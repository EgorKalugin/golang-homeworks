package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"ledger/domain"
)

type importJob struct {
	index int
	tx    domain.Transaction
}

type importResult struct {
	index int
	err   error
}

func (s *ledger) ImportTransactions(ctx context.Context, txs []domain.Transaction, workers int) (domain.TransactionImportSummary, error) {
	if workers <= 0 {
		return domain.TransactionImportSummary{}, errors.New("workers must be a positive integer")
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	jobs := make(chan importJob)
	results := make(chan importResult)
	summary := make(chan domain.TransactionImportSummary)
	go collectImportResults(results, summary)

	var group sync.WaitGroup
	for range min(workers, len(txs)) {
		group.Add(1)
		go func() {
			defer group.Done()
			for job := range jobs {
				if ctx.Err() != nil {
					return
				}
				_, err := s.addTransaction(ctx, job.tx)
				if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
					return
				}
				results <- importResult{index: job.index, err: err}
			}
		}()
	}

sendJobs:
	for index, tx := range txs {
		select {
		case <-ctx.Done():
			break sendJobs
		case jobs <- importJob{index: index, tx: tx}:
		}
	}
	close(jobs)
	group.Wait()
	close(results)

	report := <-summary
	if err := ctx.Err(); err != nil {
		return report, fmt.Errorf("import transactions: %w", err)
	}
	return report, nil
}

func collectImportResults(results <-chan importResult, summary chan<- domain.TransactionImportSummary) {
	var accepted, rejected atomic.Int64
	failures := []domain.TransactionImportError{}
	for result := range results {
		if result.err == nil {
			accepted.Add(1)
			continue
		}
		rejected.Add(1)
		failures = append(failures, domain.TransactionImportError{Index: result.index, Error: result.err.Error()})
	}
	slices.SortFunc(failures, func(a, b domain.TransactionImportError) int {
		return cmp.Compare(a.Index, b.Index)
	})
	summary <- domain.TransactionImportSummary{
		Accepted: accepted.Load(),
		Rejected: rejected.Load(),
		Errors:   failures,
	}
}
