package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ledgerv1 "gateway/ledger/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
)

const csvImportPath = "/api/transactions/import.csv"

func TestCSVImport(t *testing.T) {
	h := testRouter(NewHandlers(testClient(t, testLedger{
		bulk: func(_ context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
			assert.EqualValues(t, 3, req.GetWorkers())
			txs := req.GetTransactions()
			if assert.Len(t, txs, 2) {
				assert.Equal(t, "чай,\nобед", txs[0].GetDescription())
				assert.EqualValues(t, 50, txs[0].GetAmount())
				assert.EqualValues(t, 200, txs[1].GetAmount())
			}
			return &ledgerv1.ImportTransactionsResponse{
				Accepted: 1, Rejected: 1,
				Errors: []*ledgerv1.TransactionImportError{{Index: 1, Error: "budget exceeded"}},
			}, nil
		},
	})))
	body := "\uFEFFamount,category,description,date\r\n" +
		"50,еда,\"чай,\r\nобед\",2025-09-10\r\n" +
		"not-a-number,еда,,2025-09-10\r\n" +
		"80,еда,2025-09-10\r\n" +
		"200,еда,,2025-09-10\r\n" +
		"0,еда,,2025-09-10\r\n"
	req := httptest.NewRequest(http.MethodPost, csvImportPath+"?workers=3", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/csv; charset=utf-8")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, contentTypeJSON, rec.Header().Get("Content-Type"))
	result := decode[importResponse](t, rec)
	assert.EqualValues(t, 1, result.Accepted)
	assert.EqualValues(t, 4, result.Rejected)
	require.Len(t, result.Errors, 4)
	for i, want := range []importError{
		{Index: 4, Error: "amount must be an integer"},
		{Index: 5, Error: "wrong number of fields"},
		{Index: 6, Error: "budget exceeded"},
		{Index: 7, Error: "amount must be positive"},
	} {
		assert.Equal(t, want.Index, result.Errors[i].Index)
		assert.Contains(t, result.Errors[i].Error, want.Error)
	}
}

func TestCSVImportInvalidRequest(t *testing.T) {
	h := testRouter(NewHandlers(nil))
	for _, tc := range []struct {
		name, mediaType, body string
		code                  int
		want                  string
	}{
		{"wrong media type", "application/json", "[]", http.StatusUnsupportedMediaType, "text/csv"},
		{"wrong header", "text/csv", "amount,date\n1,2025-09-10", http.StatusBadRequest, "invalid CSV header"},
		{"unclosed quote", "text/csv", "amount,category,description,date\n1,еда,,2025-09-10\n2,еда,\"open\n3,еда,,2025-09-10",
			http.StatusBadRequest, "line 3"},
		{"oversized body", "text/csv", strings.Repeat("x", maxRequestBytes+1), http.StatusRequestEntityTooLarge, "1 MiB"},
		{"too many rows", "text/csv", "amount,category,description,date\n" + strings.Repeat("1,еда,,2025-09-10\n", maxImportItems+1),
			http.StatusBadRequest, "at most 1000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, csvImportPath, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.mediaType)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			require.Equal(t, tc.code, rec.Code)
			assert.Contains(t, decode[ErrorResponse](t, rec).Error, tc.want)
		})
	}
}

func TestCSVExport(t *testing.T) {
	h := testRouter(NewHandlers(testClient(t, testLedger{
		list: func(context.Context, *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
			return &ledgerv1.ListTransactionsResponse{Transactions: []*ledgerv1.Transaction{
				{Id: 1, Amount: 5, Category: "еда, напитки", Description: "\"чай\"\nобед", Date: "2025-09-10"},
				{Id: 2, Amount: 20, Category: " =SUM(A1)", Description: "\t@SUM(A1)", Date: "2025-09-11"},
			}}, nil
		},
	})))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transactions/export.csv", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "text/csv; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="transactions.csv"`, rec.Header().Get("Content-Disposition"))
	rows, err := csv.NewReader(rec.Body).ReadAll()
	require.NoError(t, err)
	assert.Equal(t, [][]string{
		{"amount", "category", "description", "date"},
		{"5", "еда, напитки", "\"чай\"\nобед", "2025-09-10"},
		{"20", "' =SUM(A1)", "'\t@SUM(A1)", "2025-09-11"},
	}, rows)
}
