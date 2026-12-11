package rpc

import (
	"context"
	"testing"

	"ledger/domain"
	ledgerv1 "ledger/ledger/v1"

	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestRequireOwner(t *testing.T) {
	for _, test := range []struct {
		name   string
		method string
		ids    []string
		status codes.Code
		owner  int64
	}{
		{name: "health", method: "/grpc.health.v1.Health/Check", status: codes.OK},
		{name: "missing", method: ledgerv1.LedgerService_ListBudgets_FullMethodName, status: codes.Unauthenticated},
		{name: "legacy", method: ledgerv1.LedgerService_ListBudgets_FullMethodName, ids: []string{"0"}, status: codes.Unauthenticated},
		{name: "invalid", method: ledgerv1.LedgerService_ListBudgets_FullMethodName, ids: []string{"foo"}, status: codes.Unauthenticated},
		{name: "ambiguous", method: ledgerv1.LedgerService_ListBudgets_FullMethodName, ids: []string{"1", "2"}, status: codes.Unauthenticated},
		{name: "authenticated", method: ledgerv1.LedgerService_ListBudgets_FullMethodName, ids: []string{"7"}, status: codes.OK, owner: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := metadata.NewIncomingContext(t.Context(), metadata.MD{"x-user-id": test.ids})
			_, err := RequireOwner(ctx, nil, &grpc.UnaryServerInfo{FullMethod: test.method}, func(ctx context.Context, req any) (any, error) {
				assert.Equal(t, test.owner, domain.UserID(ctx))
				return nil, nil
			})
			assert.Equal(t, test.status, status.Code(err))
		})
	}
}
