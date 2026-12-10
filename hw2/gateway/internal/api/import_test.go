package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ledger/domain"
)

const bulkPath = "/api/transactions/bulk"

func TestBulkImportAPI(t *testing.T) {
	h := newTestRouter(t)
	require.Equal(t, http.StatusCreated,
		send(t, h, http.MethodPost, "/api/budgets", `{"category":"food","limit":100}`).Code)

	rec := send(t, h, http.MethodPost, bulkPath+"?workers=2", `[
		{"amount":75,"category":"food","description":"lunch","date":"2025-09-10"},
		{"amount":20,"category":"food","date":"10.09.2025"},
		{"amount":101,"category":"food","date":"2025-09-10"},
		{"amount":-20,"category":"transport","date":"2025-09-10"},
		{"amount":"20","category":"transport","date":"2025-09-10"},
		null,
		{"amount":20,"category":"transport","date":"2025-09-10"}
	]`)
	require.Equal(t, http.StatusOK, rec.Code)
	summary := decode[domain.TransactionImportSummary](t, rec)
	assert.EqualValues(t, 2, summary.Accepted)
	assert.EqualValues(t, 5, summary.Rejected)
	messages := []string{"YYYY-MM-DD", "budget exceeded", "amount must be positive", "cannot unmarshal", "transaction object"}
	require.Len(t, summary.Errors, len(messages))
	for i, message := range messages {
		assert.Equal(t, i+1, summary.Errors[i].Index)
		assert.Contains(t, summary.Errors[i].Error, message)
	}

	rec = send(t, h, http.MethodGet, "/api/transactions", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decode[[]TransactionResponse](t, rec), 2)
}

func TestBulkImportAPIEmptyAndInvalidRequests(t *testing.T) {
	h := newTestRouter(t)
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
