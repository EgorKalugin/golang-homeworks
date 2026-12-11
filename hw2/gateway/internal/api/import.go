package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"

	ledgerv1 "gateway/ledger/v1"
)

const (
	defaultImportWorkers = 4
	maxImportWorkers     = 32
	maxImportItems       = 1_000
)

type importError struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type importResponse struct {
	Accepted int64         `json:"accepted"`
	Rejected int64         `json:"rejected"`
	Errors   []importError `json:"errors"`
}

func (h *Handlers) ImportTransactions(w http.ResponseWriter, r *http.Request) {
	workers, err := importWorkers(r)
	if err != nil {
		writeInputError(w, err)
		return
	}

	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	var items []json.RawMessage
	if err := decoder.Decode(&items); err != nil || items == nil {
		writeInvalidImportJSON(w, "expected an array of transactions", err)
		return
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		writeInvalidImportJSON(w, "expected a single array of transactions", err)
		return
	}
	if len(items) > maxImportItems {
		writeImportTooManyItems(w)
		return
	}

	batch := importBatch{workers: workers, failures: []importError{}}
	for index, item := range items {
		if writeTimeoutError(w, r.Context().Err()) {
			return
		}
		var tx CreateTransactionRequest
		if err := decodeObject(item, &tx); err != nil {
			batch.reject(index, err)
			continue
		}
		batch.add(index, tx)
	}
	h.writeImportResult(w, r, batch)
}

func writeInvalidImportJSON(w http.ResponseWriter, message string, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeInputError(w, err)
		return
	}
	writeError(w, http.StatusBadRequest, "invalid JSON body: "+message)
}

func importWorkers(r *http.Request) (int64, error) {
	query := r.URL.Query()
	if !query.Has("workers") {
		return defaultImportWorkers, nil
	}
	value, err := strconv.ParseInt(query.Get("workers"), 10, 64)
	if err != nil || value <= 0 || value > maxImportWorkers {
		return 0, fmt.Errorf("workers must be an integer between 1 and %d", maxImportWorkers)
	}
	return value, nil
}

func writeImportTooManyItems(w http.ResponseWriter) {
	writeError(w, http.StatusBadRequest, fmt.Sprintf("import must contain at most %d transactions", maxImportItems))
}

type importBatch struct {
	workers      int64
	transactions []*ledgerv1.CreateTransactionRequest
	indices      []int
	failures     []importError
}

func (b *importBatch) add(index int, tx CreateTransactionRequest) {
	if err := validateTransaction(tx); err != nil {
		b.reject(index, err)
		return
	}
	b.transactions = append(b.transactions, tx.proto())
	b.indices = append(b.indices, index)
}

func (b *importBatch) reject(index int, err error) {
	b.failures = append(b.failures, importError{Index: index, Error: err.Error()})
}

func (h *Handlers) writeImportResult(w http.ResponseWriter, r *http.Request, batch importBatch) {
	summary, err := h.ledger.ImportTransactions(r.Context(), &ledgerv1.ImportTransactionsRequest{
		Workers:      batch.workers,
		Transactions: batch.transactions,
	})
	if err != nil {
		writeRPCError(w, err)
		return
	}

	rejected := summary.GetRejected() + int64(len(batch.failures))
	for _, failure := range summary.GetErrors() {
		index := failure.GetIndex()
		if index < 0 || index >= int64(len(batch.indices)) {
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		batch.failures = append(batch.failures, importError{Index: batch.indices[index], Error: failure.GetError()})
	}
	slices.SortFunc(batch.failures, func(a, b importError) int {
		return cmp.Compare(a.Index, b.Index)
	})
	writeJSON(w, http.StatusOK, importResponse{Accepted: summary.GetAccepted(), Rejected: rejected, Errors: batch.failures})
}
