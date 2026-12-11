package rpc

import (
	"context"
	"strconv"
	"strings"

	"ledger/domain"
	ledgerv1 "ledger/ledger/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func RequireOwner(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	if !strings.HasPrefix(info.FullMethod, "/"+ledgerv1.LedgerService_ServiceDesc.ServiceName+"/") {
		return next(ctx, req)
	}

	ids := metadata.ValueFromIncomingContext(ctx, "x-user-id")
	if len(ids) == 1 {
		id, err := strconv.ParseInt(ids[0], 10, 64)
		if err == nil && id > 0 {
			return next(domain.WithUserID(ctx, id), req)
		}
	}
	return nil, status.Error(codes.Unauthenticated, "authenticated user required")
}
