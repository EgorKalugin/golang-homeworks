package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

const (
	maxRequestBytes  = 1 << 20
	maxCategoryBytes = 256
	maxAmount        = 999_999_999_999
	dateLayout       = "2006-01-02"
)

type Handlers struct {
	ledger ledgerv1.LedgerServiceClient
}

func NewHandlers(ledger ledgerv1.LedgerServiceClient) *Handlers {
	return &Handlers{ledger: ledger}
}

func (h *Handlers) CreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if err := readJSON(w, r, &req); err != nil {
		writeInputError(w, err)
		return
	}
	if err := validateTransaction(req); err != nil {
		writeInputError(w, err)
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
	if err := readJSON(w, r, &req); err != nil {
		writeInputError(w, err)
		return
	}
	if err := validateCategory(req.Category); err != nil {
		writeInputError(w, err)
		return
	}
	if err := validateAmount("limit", req.Limit); err != nil {
		writeInputError(w, err)
		return
	}

	budget, err := h.ledger.SetBudget(r.Context(), &ledgerv1.CreateBudgetRequest{
		Category: req.Category,
		Limit:    req.Limit,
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
	if from > to {
		writeError(w, http.StatusBadRequest, "from must be on or before to")
		return
	}

	summary, err := h.ledger.GetReportSummary(r.Context(), &ledgerv1.ReportSummaryRequest{From: from, To: to})
	if err != nil {
		writeRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, NewReportSummaryResponse(summary))
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	body := http.MaxBytesReader(w, r.Body, maxRequestBytes)
	decoder := json.NewDecoder(body)
	var object json.RawMessage
	if err := decoder.Decode(&object); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		if err != nil {
			return fmt.Errorf("invalid JSON body: %w", err)
		}
		return errors.New("invalid JSON body: expected a single object")
	}
	if err := decodeObject(object, dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func decodeObject(object json.RawMessage, dst any) error {
	if !bytes.HasPrefix(bytes.TrimSpace(object), []byte("{")) {
		return errors.New("expected an object")
	}
	if !utf8.Valid(object) {
		return errors.New("expected valid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(object))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst)
}

func writeInputError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body exceeds 1 MiB")
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

func validateTransaction(tx CreateTransactionRequest) error {
	if err := validateAmount("amount", tx.Amount); err != nil {
		return err
	}
	if err := validateCategory(tx.Category); err != nil {
		return err
	}
	if !validText(tx.Description) {
		return errors.New("description must contain valid UTF-8 without NUL")
	}
	if !validDate(tx.Date) || tx.Date == "0001-01-01" {
		return fmt.Errorf("date must be in format YYYY-MM-DD, got %q", tx.Date)
	}
	return nil
}

func validateAmount(field string, value int64) error {
	if value <= 0 {
		return fmt.Errorf("%s must be positive, got %d", field, value)
	}
	if value > maxAmount {
		return fmt.Errorf("%s must be at most %d", field, maxAmount)
	}
	return nil
}

func validateCategory(category string) error {
	if strings.TrimSpace(category) == "" {
		return errors.New("category must not be empty")
	}
	if !validText(category) {
		return errors.New("category must contain valid UTF-8 without NUL")
	}
	if len(category) > maxCategoryBytes {
		return fmt.Errorf("category must be at most %d bytes", maxCategoryBytes)
	}
	return nil
}

func validText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func validDate(value string) bool {
	date, err := time.Parse(dateLayout, value)
	return err == nil && date.Year() >= 1 && date.Format(dateLayout) == value
}

func dateParam(r *http.Request, name string) (string, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return "", fmt.Errorf("query parameter %q is required (YYYY-MM-DD)", name)
	}
	if !validDate(value) {
		return "", fmt.Errorf("%s must be in format YYYY-MM-DD, got %q", name, value)
	}
	return value, nil
}

func writeRPCError(w http.ResponseWriter, err error) {
	switch status.Code(err) {
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, status.Convert(err).Message())
	case codes.FailedPrecondition:
		writeError(w, http.StatusConflict, "budget exceeded")
	case codes.Aborted:
		writeError(w, http.StatusConflict, "request conflict")
	case codes.AlreadyExists:
		writeError(w, http.StatusConflict, status.Convert(err).Message())
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, "authentication required")
	case codes.PermissionDenied:
		writeError(w, http.StatusForbidden, "access denied")
	case codes.Canceled, codes.DeadlineExceeded:
		writeError(w, http.StatusGatewayTimeout, timeoutMessage)
	case codes.Unavailable:
		writeError(w, http.StatusServiceUnavailable, "service unavailable")
	default:
		log.Printf("RPC: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}
