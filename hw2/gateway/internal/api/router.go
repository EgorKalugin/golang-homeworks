package api

import (
	"io"
	"net/http"
	"time"

	authv1 "gateway/auth/v1"
)

func NewRouter(h *Handlers, auth authv1.AuthServiceClient, secret []byte, timeout time.Duration) http.Handler {
	return newRouter(h, auth, timeout, func(next http.Handler) http.Handler {
		return requireJWT(secret, next)
	})
}

func newRouter(h *Handlers, auth authv1.AuthServiceClient, timeout time.Duration, protect func(http.Handler) http.Handler) http.Handler {
	api := http.NewServeMux()

	api.HandleFunc("POST /transactions", h.CreateTransaction)
	api.HandleFunc("GET /transactions", h.ListTransactions)
	api.HandleFunc("/transactions", methodNotAllowed)

	api.HandleFunc("POST /transactions/bulk", h.ImportTransactions)
	api.HandleFunc("/transactions/bulk", methodNotAllowed)

	api.HandleFunc("POST /transactions/import.csv", h.ImportCSV)
	api.HandleFunc("/transactions/import.csv", methodNotAllowed)
	api.HandleFunc("GET /transactions/export.csv", h.ExportCSV)
	api.HandleFunc("/transactions/export.csv", methodNotAllowed)

	api.HandleFunc("POST /budgets", h.CreateBudget)
	api.HandleFunc("GET /budgets", h.ListBudgets)
	api.HandleFunc("/budgets", methodNotAllowed)

	api.HandleFunc("GET /reports/summary", h.ReportSummary)
	api.HandleFunc("/reports/summary", methodNotAllowed)
	api.HandleFunc("/", notFound)

	root := http.NewServeMux()
	root.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "pong")
	})
	root.HandleFunc("/ping", methodNotAllowed)
	if auth != nil {
		root.HandleFunc("POST /api/auth/register", authHandler(auth.Register, http.StatusCreated))
		root.HandleFunc("POST /api/auth/login", authHandler(auth.Login, http.StatusOK))
		root.HandleFunc("/api/auth/register", methodNotAllowed)
		root.HandleFunc("/api/auth/login", methodNotAllowed)
	}
	root.Handle("/api/", protect(http.StripPrefix("/api", api)))
	root.HandleFunc("/", notFound)

	return Logging(RequestTimeout(timeout, JSONContentType(root)))
}

func notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}
