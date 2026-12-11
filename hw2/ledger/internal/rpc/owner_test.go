package rpc

import (
	"context"
	"testing"
	"time"

	"ledger/domain"
	ledgerv1 "ledger/ledger/v1"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestRequireOwner(t *testing.T) {
	secret := []byte("a-signing-key-only-used-for-tests")
	now := time.Now()
	sign := func(subject string, expiresAt time.Time, key []byte) string {
		t.Helper()
		claims := jwt.RegisteredClaims{
			Subject: subject, Issuer: "cashcraft-auth", Audience: jwt.ClaimStrings{"cashcraft-api"},
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		}
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(key)
		require.NoError(t, err)
		return "Bearer " + token
	}
	future := now.Add(time.Hour)
	valid := sign("7", future, secret)
	method := ledgerv1.LedgerService_ListBudgets_FullMethodName
	intercept := RequireOwner(secret)

	for _, test := range []struct {
		name          string
		method        string
		authorization []string
		status        codes.Code
		owner         int64
	}{
		{name: "health", method: "/grpc.health.v1.Health/Check", status: codes.OK},
		{name: "unsigned owner metadata", method: method, status: codes.Unauthenticated},
		{name: "legacy owner", method: method, authorization: []string{sign("0", future, secret)}, status: codes.Unauthenticated},
		{name: "bad signature", method: method, authorization: []string{sign("7", future, []byte("another signing key"))}, status: codes.Unauthenticated},
		{name: "expired", method: method, authorization: []string{sign("7", now.Add(-time.Hour), secret)}, status: codes.Unauthenticated},
		{name: "ambiguous", method: method, authorization: []string{valid, valid}, status: codes.Unauthenticated},
		{name: "authenticated", method: method, authorization: []string{valid}, status: codes.OK, owner: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := metadata.NewIncomingContext(t.Context(), metadata.MD{
				"authorization": test.authorization,
				"x-user-id":     {"42"},
			})
			_, err := intercept(ctx, nil, &grpc.UnaryServerInfo{FullMethod: test.method}, func(ctx context.Context, req any) (any, error) {
				assert.Equal(t, test.owner, domain.UserID(ctx))
				return nil, nil
			})
			assert.Equal(t, test.status, status.Code(err))
		})
	}
}
