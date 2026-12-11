package rpc

import (
	"context"
	"strconv"
	"strings"

	"ledger/domain"
	ledgerv1 "ledger/ledger/v1"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func RequireOwner(secret []byte) grpc.UnaryServerInterceptor {
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer("cashcraft-auth"),
		jwt.WithAudience("cashcraft-api"),
		jwt.WithExpirationRequired(),
	)
	key := func(*jwt.Token) (any, error) { return secret, nil }
	unauthenticated := status.Error(codes.Unauthenticated, "valid bearer token required")

	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		if !strings.HasPrefix(info.FullMethod, "/"+ledgerv1.LedgerService_ServiceDesc.ServiceName+"/") {
			return next(ctx, req)
		}

		headers := metadata.ValueFromIncomingContext(ctx, "authorization")
		if len(headers) != 1 {
			return nil, unauthenticated
		}
		parts := strings.Fields(headers[0])
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			return nil, unauthenticated
		}
		var claims jwt.RegisteredClaims
		if _, err := parser.ParseWithClaims(parts[1], &claims, key); err != nil {
			return nil, unauthenticated
		}
		id, err := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil || id < 1 {
			return nil, unauthenticated
		}
		return next(domain.WithUserID(ctx, id), req)
	}
}
