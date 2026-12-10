package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Handlers struct {
	ledger ledgerv1.LedgerServiceClient
}

func NewHandlers(ledger ledgerv1.LedgerServiceClient) *Handlers {
	return &Handlers{ledger: ledger}
}

func (h *Handlers) CreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.ledger.AddTransaction(r.Context(), req.proto())
	if err != nil {
		writeRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, NewTransactionResponse(created))
}

func (h *Handlers) ListTransactions(w http.ResponseWriter, r *http.Request) {
	res, err := h.ledger.ListTransactions(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, NewTransactionResponses(res.GetTransactions()))
}

func (h *Handlers) CreateBudget(w http.ResponseWriter, r *http.Request) {
	var req CreateBudgetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	budget, err := h.ledger.SetBudget(r.Context(), &ledgerv1.CreateBudgetRequest{
		Category: req.Category,
		Limit:    int64(req.Limit),
	})
	if err != nil {
		writeRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, NewBudgetResponse(budget))
}

func (h *Handlers) ListBudgets(w http.ResponseWriter, r *http.Request) {
	res, err := h.ledger.ListBudgets(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, NewBudgetResponses(res.GetBudgets()))
}

func (h *Handlers) ReportSummary(w http.ResponseWriter, r *http.Request) {
	from, err := dateParam(r, "from")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	to, err := dateParam(r, "to")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	summary, err := h.ledger.GetReportSummary(r.Context(), &ledgerv1.ReportSummaryRequest{From: from, To: to})
	if err != nil {
		writeRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, NewReportSummaryResponse(summary))
}

func decodeJSON(r *http.Request, dst any) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %v", err)
	}
	return nil
}

func dateParam(r *http.Request, name string) (string, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return "", fmt.Errorf("query parameter %q is required (YYYY-MM-DD)", name)
	}
	date, err := time.Parse("2006-01-02", value)
	if err != nil || date.Year() < 1 {
		return "", fmt.Errorf("%s must be in format YYYY-MM-DD, got %q", name, value)
	}
	return value, nil
}

func writeRPCError(w http.ResponseWriter, err error) {
	switch status.Code(err) {
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, status.Convert(err).Message())
	case codes.FailedPrecondition, codes.Aborted:
		writeError(w, http.StatusConflict, "budget exceeded")
	case codes.DeadlineExceeded:
		writeError(w, http.StatusGatewayTimeout, timeoutMessage)
	default:
		log.Printf("ledger RPC: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}
