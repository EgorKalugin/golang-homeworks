package api

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"

	ledgerv1 "gateway/ledger/v1"
)

const defaultImportWorkers = 4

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

	req := &ledgerv1.ImportTransactionsRequest{
		Workers:      int64(workers),
		Transactions: make([]*ledgerv1.CreateTransactionRequest, 0, len(items)),
	}
	indices := make([]int, 0, len(items))
	failures := []importError{}
	for index, item := range items {
		if writeTimeoutError(w, r.Context().Err()) {
			return
		}
		var tx *CreateTransactionRequest
		if err := json.Unmarshal(item, &tx); err != nil {
			failures = append(failures, importError{Index: index, Error: err.Error()})
			continue
		}
		if tx == nil {
			failures = append(failures, importError{Index: index, Error: "expected a transaction object"})
			continue
		}
		req.Transactions = append(req.Transactions, tx.proto())
		indices = append(indices, index)
	}

	summary, err := h.ledger.ImportTransactions(r.Context(), req)
	if err != nil {
		writeRPCError(w, err)
		return
	}

	rejected := summary.GetRejected() + int64(len(failures))
	for _, failure := range summary.GetErrors() {
		index := failure.GetIndex()
		if index < 0 || index >= int64(len(indices)) {
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		failures = append(failures, importError{Index: indices[index], Error: failure.GetError()})
	}
	slices.SortFunc(failures, func(a, b importError) int {
		return cmp.Compare(a.Index, b.Index)
	})
	writeJSON(w, http.StatusOK, importResponse{Accepted: summary.GetAccepted(), Rejected: rejected, Errors: failures})
}
