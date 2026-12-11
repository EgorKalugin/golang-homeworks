package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPing(t *testing.T) {
	h := testRouter(NewHandlers(nil))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "pong", rec.Body.String())
	assert.Equal(t, "text/plain; charset=utf-8", rec.Header().Get("Content-Type"))
}

func TestRouting(t *testing.T) {
	h := testRouter(NewHandlers(nil))
	for _, test := range []struct {
		method, path string
		code         int
		want         string
	}{
		{http.MethodDelete, "/api/transactions", http.StatusMethodNotAllowed, "method not allowed"},
		{http.MethodGet, bulkPath, http.StatusMethodNotAllowed, "method not allowed"},
		{http.MethodPut, "/api/budgets", http.StatusMethodNotAllowed, "method not allowed"},
		{http.MethodPost, "/api/reports/summary", http.StatusMethodNotAllowed, "method not allowed"},
		{http.MethodGet, "/api/unknown", http.StatusNotFound, "not found"},
		{http.MethodGet, "/health", http.StatusNotFound, "not found"},
	} {
		rec := send(t, h, test.method, test.path, "")
		assert.Equal(t, test.code, rec.Code)
		assert.Equal(t, test.want, decode[ErrorResponse](t, rec).Error)
	}
}

func TestInvalidHTTPInputs(t *testing.T) {
	h := testRouter(NewHandlers(nil))
	for _, test := range []struct{ method, path, body, want string }{
		{http.MethodPost, "/api/budgets", `{"limit":"wrong"}`, "invalid JSON body"},
		{http.MethodPost, "/api/transactions", "{", "invalid JSON body"},
		{http.MethodGet, "/api/reports/summary?to=2025-09-30", "", `"from" is required`},
		{http.MethodGet, "/api/reports/summary?from=2025-09-01", "", `"to" is required`},
		{http.MethodGet, "/api/reports/summary?from=0000-01-01&to=2025-09-30", "", "YYYY-MM-DD"},
	} {
		rec := send(t, h, test.method, test.path, test.body)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, decode[ErrorResponse](t, rec).Error, test.want)
	}
}
