package api

import (
	"context"
	"net/http"
	"testing"

	ledgerv1 "gateway/ledger/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const bulkPath = "/api/transactions/bulk"

func TestBulkImportAPI(t *testing.T) {
	h := NewRouter(NewHandlers(testClient(t, testLedger{
		bulk: func(_ context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
			assert.EqualValues(t, 2, req.GetWorkers())
			assert.Len(t, req.GetTransactions(), 3)
			return &ledgerv1.ImportTransactionsResponse{
				Accepted: 1, Rejected: 2,
				Errors: []*ledgerv1.TransactionImportError{
					{Index: 1, Error: "date must be in format YYYY-MM-DD"},
					{Index: 2, Error: "budget exceeded"},
				},
			}, nil
		},
	})))

	rec := send(t, h, http.MethodPost, bulkPath+"?workers=2", `[
		{"amount":75,"category":"food","description":"lunch","date":"2025-09-10"},
		{"amount":"20","category":"food","date":"2025-09-10"},
		{"amount":20,"category":"food","date":"10.09.2025"},
		null,
		{"amount":101,"category":"food","date":"2025-09-10"}
	]`)
	require.Equal(t, http.StatusOK, rec.Code)
	summary := decode[importResponse](t, rec)
	assert.EqualValues(t, 1, summary.Accepted)
	assert.EqualValues(t, 4, summary.Rejected)
	messages := []string{"cannot unmarshal", "YYYY-MM-DD", "transaction object", "budget exceeded"}
	require.Len(t, summary.Errors, len(messages))
	for i, message := range messages {
		assert.Equal(t, i+1, summary.Errors[i].Index)
		assert.Contains(t, summary.Errors[i].Error, message)
	}
}

func TestBulkImportAPIEmptyAndInvalidRequests(t *testing.T) {
	h := NewRouter(NewHandlers(testClient(t, testLedger{
		bulk: func(_ context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
			assert.EqualValues(t, defaultImportWorkers, req.GetWorkers())
			assert.Empty(t, req.GetTransactions())
			return &ledgerv1.ImportTransactionsResponse{}, nil
		},
	})))
	rec := send(t, h, http.MethodPost, bulkPath, `[]`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"accepted":0,"rejected":0,"errors":[]}`, rec.Body.String())

	for _, body := range []string{`null`, `{}`, `[{`, `[] []`} {
		rec := send(t, h, http.MethodPost, bulkPath, body)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, decode[ErrorResponse](t, rec).Error, "expected")
	}
	for _, value := range []string{"", "0", "-1", "two"} {
		rec := send(t, h, http.MethodPost, bulkPath+"?workers="+value, `[]`)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, decode[ErrorResponse](t, rec).Error, "workers")
	}
}
