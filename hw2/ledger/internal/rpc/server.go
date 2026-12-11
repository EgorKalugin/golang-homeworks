package rpc

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"ledger/domain"
	ledgerv1 "ledger/ledger/v1"
	"ledger/service"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

const dateLayout = "2006-01-02"

type Server struct {
	ledgerv1.UnimplementedLedgerServiceServer
	service service.Service
}

func NewServer(svc service.Service) *Server {
	return &Server{service: svc}
}

func (s *Server) AddTransaction(ctx context.Context, req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	tx, err := transactionFromRequest(req)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	created, err := s.service.AddTransaction(ctx, tx)
	if err != nil {
		return nil, rpcError(err)
	}
	return transactionMessage(created), nil
}

func (s *Server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	txs, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	res := &ledgerv1.ListTransactionsResponse{Transactions: make([]*ledgerv1.Transaction, 0, len(txs))}
	for _, tx := range txs {
		res.Transactions = append(res.Transactions, transactionMessage(tx))
	}
	return res, nil
}

func (s *Server) SetBudget(ctx context.Context, req *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
	limit := int(req.GetLimit())
	if int64(limit) != req.GetLimit() {
		return nil, status.Error(codes.InvalidArgument, "limit is out of range")
	}
	b := domain.Budget{Category: req.GetCategory(), Limit: limit}
	if err := s.service.SetBudget(ctx, b); err != nil {
		return nil, rpcError(err)
	}
	return budgetMessage(b), nil
}

func (s *Server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListBudgetsResponse, error) {
	budgets, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	res := &ledgerv1.ListBudgetsResponse{Budgets: make([]*ledgerv1.Budget, 0, len(budgets))}
	for _, budget := range budgets {
		res.Budgets = append(res.Budgets, budgetMessage(budget))
	}
	return res, nil
}

func (s *Server) GetReportSummary(ctx context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
	from, err := parseDate("from", req.GetFrom())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	to, err := parseDate("to", req.GetTo())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	summary, err := s.service.ReportSummary(ctx, from, to)
	if err != nil {
		return nil, rpcError(err)
	}
	res := &ledgerv1.ReportSummaryResponse{
		From:       summary.From,
		To:         summary.To,
		Total:      int64(summary.Total),
		Categories: make([]*ledgerv1.CategoryTotal, 0, len(summary.Categories)),
	}
	for _, category := range summary.Categories {
		entry := &ledgerv1.CategoryTotal{
			Category:          category.Category,
			Total:             int64(category.Total),
			BudgetUsedPercent: category.BudgetUsedPercent,
		}
		if category.BudgetLimit != nil {
			limit := int64(*category.BudgetLimit)
			entry.BudgetLimit = &limit
		}
		res.Categories = append(res.Categories, entry)
	}
	return res, nil
}

func transactionFromRequest(req *ledgerv1.CreateTransactionRequest) (domain.Transaction, error) {
	tx := domain.Transaction{
		Amount:      int(req.GetAmount()),
		Category:    req.GetCategory(),
		Description: req.GetDescription(),
	}
	if int64(tx.Amount) != req.GetAmount() {
		return domain.Transaction{}, errors.New("amount is out of range")
	}
	if req.GetDate() != "" {
		date, err := parseDate("date", req.GetDate())
		if err != nil {
			return domain.Transaction{}, err
		}
		tx.Date = date
	}
	return tx, nil
}

func parseDate(field, value string) (time.Time, error) {
	date, err := time.Parse(dateLayout, value)
	if err != nil || date.Year() < 1 {
		return time.Time{}, fmt.Errorf("%s must be in format YYYY-MM-DD, got %q", field, value)
	}
	return date, nil
}

func transactionMessage(tx domain.Transaction) *ledgerv1.Transaction {
	return &ledgerv1.Transaction{
		Id:          int64(tx.ID),
		Amount:      int64(tx.Amount),
		Category:    tx.Category,
		Description: tx.Description,
		Date:        tx.Date.Format(dateLayout),
	}
}

func budgetMessage(b domain.Budget) *ledgerv1.Budget {
	return &ledgerv1.Budget{Category: b.Category, Limit: int64(b.Limit)}
}

func rpcError(err error) error {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	case domain.IsValidationError(err):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		log.Printf("ledger: %v", err)
		return status.Error(codes.Internal, "internal server error")
	}
}
