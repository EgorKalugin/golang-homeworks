package rpc

import (
	"cmp"
	"context"
	"slices"

	"ledger/domain"
	ledgerv1 "ledger/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s *Server) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	workers := int(req.GetWorkers())
	if workers <= 0 || int64(workers) != req.GetWorkers() {
		return nil, status.Error(codes.InvalidArgument, "workers must be a positive integer")
	}

	items := req.GetTransactions()
	txs := make([]domain.Transaction, 0, len(items))
	indices := make([]int, 0, len(items))
	var failures []*ledgerv1.TransactionImportError
	for index, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, rpcError(err)
		}
		tx, err := transactionFromRequest(item)
		if err != nil {
			failures = append(failures, &ledgerv1.TransactionImportError{Index: int64(index), Error: err.Error()})
			continue
		}
		txs = append(txs, tx)
		indices = append(indices, index)
	}

	summary, err := s.service.ImportTransactions(ctx, txs, workers)
	if err != nil {
		return nil, rpcError(err)
	}
	rejected := summary.Rejected + int64(len(failures))
	for _, failure := range summary.Errors {
		failures = append(failures, &ledgerv1.TransactionImportError{
			Index: int64(indices[failure.Index]),
			Error: failure.Error,
		})
	}
	slices.SortFunc(failures, func(a, b *ledgerv1.TransactionImportError) int {
		return cmp.Compare(a.Index, b.Index)
	})
	return &ledgerv1.ImportTransactionsResponse{Accepted: summary.Accepted, Rejected: rejected, Errors: failures}, nil
}
