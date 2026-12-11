package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authv1 "gateway/auth/v1"
	ledgerv1 "gateway/ledger/v1"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func testRouter(h *Handlers) http.Handler {
	return testRouterWithTimeout(h, DefaultRequestTimeout)
}

func testRouterWithTimeout(h *Handlers, timeout time.Duration) http.Handler {
	return newRouter(h, nil, timeout, func(next http.Handler) http.Handler { return next })
}

func TestProtectedRouteAuthenticatesAndScopesRequests(t *testing.T) {
	secret := []byte("a-signing-key-only-used-for-tests")
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Subject: "42", Issuer: "cashcraft-auth", Audience: jwt.ClaimStrings{"cashcraft-api"},
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}
	sign := func(method jwt.SigningMethod, claims jwt.RegisteredClaims, key []byte) string {
		t.Helper()
		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		require.NoError(t, err)
		return token
	}
	expired := claims
	expired.ExpiresAt = jwt.NewNumericDate(now.Add(-time.Hour))
	noExpiration := claims
	noExpiration.ExpiresAt = nil
	zeroSubject := claims
	zeroSubject.Subject = "0"
	badAudience := claims
	badAudience.Audience = jwt.ClaimStrings{"another-service"}

	client := &authCapturingLedger{}
	router := NewRouter(NewHandlers(client), nil, secret, DefaultRequestTimeout)
	for _, tc := range []struct {
		name, authorization string
		want                int
	}{
		{name: "missing", want: 401},
		{name: "malformed", authorization: "Bearer not-a-token", want: 401},
		{name: "unsigned by Auth", authorization: "Bearer " + sign(jwt.SigningMethodHS256, claims, []byte("wrong secret")), want: 401},
		{name: "wrong algorithm", authorization: "Bearer " + sign(jwt.SigningMethodHS384, claims, secret), want: 401},
		{name: "expired", authorization: "Bearer " + sign(jwt.SigningMethodHS256, expired, secret), want: 401},
		{name: "missing expiration", authorization: "Bearer " + sign(jwt.SigningMethodHS256, noExpiration, secret), want: 401},
		{name: "invalid owner", authorization: "Bearer " + sign(jwt.SigningMethodHS256, zeroSubject, secret), want: 401},
		{name: "wrong audience", authorization: "Bearer " + sign(jwt.SigningMethodHS256, badAudience, secret), want: 401},
		{name: "authorized", authorization: "bearer " + sign(jwt.SigningMethodHS256, claims, secret), want: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client.authorization = nil
			request := httptest.NewRequest(http.MethodGet, "/api/transactions", nil)
			request.Header.Set("X-User-Id", "7")
			if tc.authorization != "" {
				request.Header.Set("Authorization", tc.authorization)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, tc.want, response.Code)
			if tc.want == http.StatusOK {
				require.Equal(t, []string{"Bearer " + strings.Fields(tc.authorization)[1]}, client.authorization)
			} else {
				require.Empty(t, client.authorization)
				require.Equal(t, "Bearer", response.Header().Get("WWW-Authenticate"))
			}
		})
	}
}

type authCapturingLedger struct {
	ledgerv1.LedgerServiceClient
	authorization []string
}

func (l *authCapturingLedger) ListTransactions(ctx context.Context, _ *emptypb.Empty, _ ...grpc.CallOption) (*ledgerv1.ListTransactionsResponse, error) {
	md, _ := metadata.FromOutgoingContext(ctx)
	l.authorization = md.Get("authorization")
	return &ledgerv1.ListTransactionsResponse{}, nil
}

func TestAuthRoutes(t *testing.T) {
	router := NewRouter(NewHandlers(nil), authStub{}, []byte("a-signing-key-only-used-for-tests"), DefaultRequestTimeout)
	tests := []struct {
		path, input string
		status      int
		body        string
	}{
		{"/api/auth/register", `{"email":"new@example.org","password":"demo-password"}`, 201, `{"token":"test","token_type":"Bearer","expires_in":3600}`},
		{"/api/auth/login", `{"email":"new@example.org","password":"demo-password"}`, 200, `{"token":"test","token_type":"Bearer","expires_in":3600}`},
		{"/api/auth/login", `{"email":"new@example.org","password":"wrong-password"}`, 401, `{"error":"invalid email or password"}`},
	}
	for _, tc := range tests {
		request := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.input))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, tc.status, response.Code)
		require.JSONEq(t, tc.body, response.Body.String())
		if tc.status != http.StatusUnauthorized {
			require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
		}
	}
}

type authStub struct{}

func (authStub) Register(_ context.Context, _ *authv1.Credentials, _ ...grpc.CallOption) (*authv1.Token, error) {
	return &authv1.Token{Token: "test", ExpiresIn: 3600}, nil
}

func (stub authStub) Login(ctx context.Context, input *authv1.Credentials, opts ...grpc.CallOption) (*authv1.Token, error) {
	if input.GetPassword() != "demo-password" {
		return nil, status.Error(codes.Unauthenticated, "invalid email or password")
	}
	return stub.Register(ctx, input, opts...)
}
