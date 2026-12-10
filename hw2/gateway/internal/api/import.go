package api

import (
	"cmp"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"

	"ledger/domain"
)

const defaultImportWorkers = 4

func (h *Handlers) ImportTransactions(w http.ResponseWriter, r *http.Request) {
	workers := defaultImportWorkers
	if query := r.URL.Query(); query.Has("workers") {
		value, err := strconv.Atoi(query.Get("workers"))
		if err != nil || value <= 0 {
			writeError(w, http.StatusBadRequest, "workers must be a positive integer")
			return
		}
		workers = value
	}

	decoder := json.NewDecoder(r.Body)
	var items []json.RawMessage
	if err := decoder.Decode(&items); err != nil || items == nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: expected an array of transactions")
		return
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid JSON body: expected a single array of transactions")
		return
	}

	txs := make([]domain.Transaction, 0, len(items))
	indices := make([]int, 0, len(items))
	failures := []domain.TransactionImportError{}
	for index, item := range items {
		if writeTimeoutError(w, r.Context().Err()) {
			return
		}
		var request *CreateTransactionRequest
		if err := json.Unmarshal(item, &request); err != nil {
			failures = append(failures, domain.TransactionImportError{Index: index, Error: err.Error()})
			continue
		}
		if request == nil {
			failures = append(failures, domain.TransactionImportError{Index: index, Error: "expected a transaction object"})
			continue
		}
		tx, err := request.ToTransaction()
		if err != nil {
			failures = append(failures, domain.TransactionImportError{Index: index, Error: err.Error()})
			continue
		}
		txs = append(txs, tx)
		indices = append(indices, index)
	}

	summary, err := h.svc.ImportTransactions(r.Context(), txs, workers)
	if writeTimeoutError(w, err) {
		return
	}
	if err != nil {
		log.Printf("import transactions: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	summary.Rejected += int64(len(failures))
	for _, failure := range summary.Errors {
		failure.Index = indices[failure.Index]
		failures = append(failures, failure)
	}
	slices.SortFunc(failures, func(a, b domain.TransactionImportError) int {
		return cmp.Compare(a.Index, b.Index)
	})
	summary.Errors = failures
	writeJSON(w, http.StatusOK, summary)
}
