package rpc

import (
	"context"
	"errors"
	"testing"

	"ledger/app"
	"ledger/domain"
	ledgerv1 "ledger/ledger/v1"
	"ledger/service"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestLedgerService(t *testing.T) {
	s := NewServer(app.NewInMemory())
	ctx := t.Context()

	budget, err := s.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "food", Limit: 100})
	require.NoError(t, err)
	assert.EqualValues(t, 100, budget.GetLimit())

	_, err = s.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "food", Limit: 0})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))

	budgets, err := s.ListBudgets(ctx, &emptypb.Empty{})
	require.NoError(t, err)
	require.Len(t, budgets.GetBudgets(), 1)
	assert.EqualValues(t, 100, budgets.GetBudgets()[0].GetLimit())

	tx, err := s.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{
		Category: "food", Amount: 75, Date: "2025-09-10", Description: "lunch",
	})
	require.NoError(t, err)
	assert.Positive(t, tx.GetId())
	assert.Equal(t, "2025-09-10", tx.GetDate())
	assert.Equal(t, "lunch", tx.GetDescription())

	for _, test := range []struct {
		amount int64
		date   string
		code   codes.Code
		msg    string
	}{
		{30, "2025-09-10", codes.FailedPrecondition, "budget exceeded"},
		{0, "2025-09-10", codes.InvalidArgument, "amount must be positive"},
		{30, "", codes.InvalidArgument, "date must be set"},
		{30, "10.09.2025", codes.InvalidArgument, "YYYY-MM-DD"},
	} {
		_, err = s.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{
			Category: "food", Amount: test.amount, Date: test.date,
		})
		assert.Equal(t, test.code, status.Code(err))
		assert.Contains(t, status.Convert(err).Message(), test.msg)
	}

	summary, err := s.ImportTransactions(ctx, &ledgerv1.ImportTransactionsRequest{
		Workers: 2,
		Transactions: []*ledgerv1.CreateTransactionRequest{
			{Category: "food", Amount: 1, Date: "11.09.2025"},
			{Category: "food", Amount: 30, Date: "2025-09-11"},
			{Category: "transport", Amount: -2, Date: "2025-09-11"},
			{Category: "transport", Amount: 20, Date: "2025-09-11"},
		},
	})
	require.NoError(t, err)
	assert.EqualValues(t, 1, summary.GetAccepted())
	assert.EqualValues(t, 3, summary.GetRejected())
	require.Len(t, summary.GetErrors(), 3)
	for index, message := range []string{"YYYY-MM-DD", "budget exceeded", "amount must be positive"} {
		assert.EqualValues(t, index, summary.GetErrors()[index].GetIndex())
		assert.Contains(t, summary.GetErrors()[index].GetError(), message)
	}

	transactions, err := s.ListTransactions(ctx, &emptypb.Empty{})
	require.NoError(t, err)
	require.Len(t, transactions.GetTransactions(), 2)
	assert.Equal(t, "transport", transactions.GetTransactions()[0].GetCategory())

	report, err := s.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "2025-09-10", To: "2025-09-11"})
	require.NoError(t, err)
	assert.EqualValues(t, 95, report.GetTotal())
	require.Len(t, report.GetCategories(), 2)
	assert.Equal(t, "food", report.GetCategories()[0].GetCategory())
	assert.EqualValues(t, 75, report.GetCategories()[0].GetTotal())
	assert.EqualValues(t, 100, report.GetCategories()[0].GetBudgetLimit())
	assert.EqualValues(t, 75, report.GetCategories()[0].GetBudgetUsedPercent())
	assert.Equal(t, "transport", report.GetCategories()[1].GetCategory())
	assert.EqualValues(t, 20, report.GetCategories()[1].GetTotal())
	assert.Nil(t, report.GetCategories()[1].BudgetLimit)
	assert.Nil(t, report.GetCategories()[1].BudgetUsedPercent)

	_, err = s.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "2025-09-11", To: "2025-09-10"})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

type unavailableService struct {
	service.Service
	err error
}

func (s unavailableService) ListTransactions(context.Context) ([]domain.Transaction, error) {
	return nil, s.err
}

func TestListTransactionsRPCFailure(t *testing.T) {
	for _, test := range []struct {
		err  error
		code codes.Code
	}{
		{errors.New("database details"), codes.Internal},
		{context.DeadlineExceeded, codes.DeadlineExceeded},
		{context.Canceled, codes.Canceled},
	} {
		t.Run(test.code.String(), func(t *testing.T) {
			s := NewServer(unavailableService{err: test.err})
			_, err := s.ListTransactions(t.Context(), &emptypb.Empty{})
			assert.Equal(t, test.code, status.Code(err))
			assert.NotContains(t, status.Convert(err).Message(), "database details")
		})
	}
}
