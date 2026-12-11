package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ledgerv1 "gateway/ledger/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

type testLedger struct {
	ledgerv1.UnimplementedLedgerServiceServer
	add    func(context.Context, *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error)
	list   func(context.Context, *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error)
	set    func(context.Context, *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error)
	report func(context.Context, *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error)
	bulk   func(context.Context, *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error)
}

func (s testLedger) AddTransaction(ctx context.Context, req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	return s.add(ctx, req)
}

func (s testLedger) ListTransactions(ctx context.Context, req *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	return s.list(ctx, req)
}

func (s testLedger) SetBudget(ctx context.Context, req *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
	return s.set(ctx, req)
}

func (s testLedger) ListBudgets(context.Context, *emptypb.Empty) (*ledgerv1.ListBudgetsResponse, error) {
	return &ledgerv1.ListBudgetsResponse{}, nil
}

func (s testLedger) GetReportSummary(ctx context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
	return s.report(ctx, req)
}

func (s testLedger) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	return s.bulk(ctx, req)
}

func testClient(t *testing.T, ledger ledgerv1.LedgerServiceServer) ledgerv1.LedgerServiceClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	ledgerv1.RegisterLedgerServiceServer(server, ledger)
	go server.Serve(listener)
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///ledger",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	return ledgerv1.NewLedgerServiceClient(conn)
}

func send(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, contentTypeJSON, rec.Header().Get("Content-Type"))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v), "body: %s", rec.Body)
	return v
}

func TestLedgerAPI(t *testing.T) {
	tx := &ledgerv1.Transaction{Id: 7, Amount: 300, Category: "еда", Description: "обед", Date: "2025-09-10"}
	h := testRouter(NewHandlers(testClient(t, testLedger{
		set: func(_ context.Context, req *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
			assert.Equal(t, "еда", req.GetCategory())
			assert.EqualValues(t, 500, req.GetLimit())
			return &ledgerv1.Budget{Category: req.GetCategory(), Limit: req.GetLimit()}, nil
		},
		add: func(_ context.Context, req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
			assert.Equal(t, tx.GetDate(), req.GetDate())
			assert.Equal(t, tx.GetAmount(), req.GetAmount())
			assert.Equal(t, tx.GetCategory(), req.GetCategory())
			assert.Equal(t, tx.GetDescription(), req.GetDescription())
			return tx, nil
		},
		list: func(context.Context, *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
			return &ledgerv1.ListTransactionsResponse{Transactions: []*ledgerv1.Transaction{tx}}, nil
		},
		report: func(_ context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
			assert.Equal(t, "2025-09-01", req.GetFrom())
			assert.Equal(t, "2025-09-30", req.GetTo())
			return &ledgerv1.ReportSummaryResponse{
				From: req.GetFrom(), To: req.GetTo(), Total: 300,
				Categories: []*ledgerv1.CategoryTotal{
					{Category: "еда", Total: 300, BudgetLimit: proto.Int64(500), BudgetUsedPercent: proto.Float64(60)},
					{Category: "транспорт", BudgetLimit: proto.Int64(200), BudgetUsedPercent: proto.Float64(0)},
					{Category: "досуг", Total: 0},
				},
			}, nil
		},
	})))

	const wantTx = `{"id":7,"amount":300,"category":"еда","description":"обед","date":"2025-09-10"}`
	for _, test := range []struct {
		method, path, body string
		code               int
		wantJSON           string
	}{
		{http.MethodPost, "/api/budgets", `{"category":"еда","limit":500}`, http.StatusCreated, `{"category":"еда","limit":500}`},
		{http.MethodGet, "/api/budgets", "", http.StatusOK, `[]`},
		{http.MethodPost, "/api/transactions", `{"amount":300,"category":"еда","description":"обед","date":"2025-09-10"}`, http.StatusCreated, wantTx},
		{http.MethodGet, "/api/transactions", "", http.StatusOK, "[" + wantTx + "]"},
		{http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30", "", http.StatusOK,
			`{"from":"2025-09-01","to":"2025-09-30","total":300,"categories":[
				{"category":"еда","total":300,"budget_limit":500,"budget_used_percent":60},
				{"category":"транспорт","total":0,"budget_limit":200,"budget_used_percent":0},
				{"category":"досуг","total":0}]}`},
	} {
		rec := send(t, h, test.method, test.path, test.body)
		assert.Equal(t, test.code, rec.Code, test.path)
		assert.JSONEq(t, test.wantJSON, rec.Body.String(), test.path)
	}
}

func TestRPCStatusMapping(t *testing.T) {
	for _, test := range []struct {
		rpc  codes.Code
		http int
		body string
	}{
		{codes.InvalidArgument, http.StatusBadRequest, `{"error":"ledger rejected request"}`},
		{codes.FailedPrecondition, http.StatusConflict, `{"error":"budget exceeded"}`},
		{codes.Aborted, http.StatusConflict, `{"error":"request conflict"}`},
		{codes.Canceled, http.StatusGatewayTimeout, `{"error":"request timed out or was canceled"}`},
		{codes.DeadlineExceeded, http.StatusGatewayTimeout, `{"error":"request timed out or was canceled"}`},
		{codes.Internal, http.StatusInternalServerError, `{"error":"internal server error"}`},
		{codes.Unavailable, http.StatusServiceUnavailable, `{"error":"service unavailable"}`},
	} {
		t.Run(test.rpc.String(), func(t *testing.T) {
			h := testRouter(NewHandlers(testClient(t, testLedger{
				add: func(context.Context, *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
					return nil, status.Error(test.rpc, "ledger rejected request")
				},
			})))
			rec := send(t, h, http.MethodPost, "/api/transactions", `{"amount":1,"category":"food","date":"2025-09-10"}`)
			assert.Equal(t, test.http, rec.Code)
			assert.JSONEq(t, test.body, rec.Body.String())
		})
	}
}

func TestAPIRequestTimeout(t *testing.T) {
	finished := make(chan error, 1)
	client := testClient(t, testLedger{
		report: func(ctx context.Context, _ *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
			_, hasDeadline := ctx.Deadline()
			assert.True(t, hasDeadline)
			<-ctx.Done()
			finished <- ctx.Err()
			return nil, status.FromContextError(ctx.Err()).Err()
		},
	})
	h := testRouterWithTimeout(NewHandlers(client), 200*time.Millisecond)
	rec := send(t, h, http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
	require.Equal(t, http.StatusGatewayTimeout, rec.Code)
	assert.JSONEq(t, `{"error":"request timed out or was canceled"}`, rec.Body.String())
	select {
	case err := <-finished:
		assert.Error(t, err)
	case <-time.After(time.Second):
		t.Fatal("RPC server did not observe the deadline")
	}
}

func TestHTTPJSONCannotHideInvalidData(t *testing.T) {
	h := testRouter(NewHandlers(nil))
	for _, tc := range []struct {
		name, path, body, want string
		code                   int
	}{
		{"trailing object", "/api/budgets", `{"category":"еда","limit":1} {}`, "single object", http.StatusBadRequest},
		{"null", "/api/budgets", `null`, "expected an object", http.StatusBadRequest},
		{"unknown property", "/api/budgets", `{"category":"еда","limit":1,"user_id":2}`, "unknown field", http.StatusBadRequest},
		{"numeric overflow", "/api/budgets", `{"category":"еда","limit":1000000000000}`, "at most", http.StatusBadRequest},
		{"noncanonical date", "/api/transactions", `{"category":"еда","amount":1,"date":"2025-09-1"}`, "YYYY-MM-DD", http.StatusBadRequest},
		{"invalid encoding", "/api/budgets", "{\"category\":\"\xff\",\"limit\":1}", "valid UTF-8", http.StatusBadRequest},
		{"oversized category", "/api/budgets", `{"category":"` + strings.Repeat("ё", maxCategoryBytes/2+1) + `","limit":1}`, "256 bytes", http.StatusBadRequest},
		{"oversized object", "/api/budgets", strings.Repeat(" ", maxRequestBytes+1), "1 MiB", http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := send(t, h, http.MethodPost, tc.path, tc.body)
			require.Equal(t, tc.code, rec.Code)
			assert.Contains(t, decode[ErrorResponse](t, rec).Error, tc.want)
		})
	}
}
