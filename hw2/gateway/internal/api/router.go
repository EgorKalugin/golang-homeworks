package api

import (
	"io"
	"net/http"
	"time"
)

func NewRouter(h *Handlers) http.Handler {
	return NewRouterWithTimeout(h, DefaultRequestTimeout)
}

func NewRouterWithTimeout(h *Handlers, timeout time.Duration) http.Handler {
	api := http.NewServeMux()

	api.HandleFunc("POST /transactions", h.CreateTransaction)
	api.HandleFunc("GET /transactions", h.ListTransactions)
	api.HandleFunc("/transactions", methodNotAllowed)

	api.HandleFunc("POST /transactions/bulk", h.ImportTransactions)
	api.HandleFunc("/transactions/bulk", methodNotAllowed)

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
	root.Handle("/api/", http.StripPrefix("/api", api))
	root.HandleFunc("/", notFound)

	return Logging(RequestTimeout(timeout, JSONContentType(root)))
}

func notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}
