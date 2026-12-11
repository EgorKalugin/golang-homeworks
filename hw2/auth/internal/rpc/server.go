package rpc

import (
	"context"
	"errors"
	"log"

	authv1 "auth/auth/v1"
	"auth/internal/accounts"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	authv1.UnimplementedAuthServiceServer
	accounts *accounts.Service
}

func NewServer(accounts *accounts.Service) *Server {
	return &Server{accounts: accounts}
}

func (s *Server) Register(ctx context.Context, req *authv1.Credentials) (*authv1.Token, error) {
	return tokenResponse(s.accounts.Register(ctx, req.GetEmail(), req.GetPassword()))
}

func (s *Server) Login(ctx context.Context, req *authv1.Credentials) (*authv1.Token, error) {
	return tokenResponse(s.accounts.Login(ctx, req.GetEmail(), req.GetPassword()))
}

func tokenResponse(token string, expiresIn int64, err error) (*authv1.Token, error) {
	switch {
	case err == nil:
		return &authv1.Token{Token: token, ExpiresIn: expiresIn}, nil
	case errors.Is(err, accounts.ErrInvalidEmail), errors.Is(err, accounts.ErrInvalidPassword):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, accounts.ErrInvalidCredentials):
		return nil, status.Error(codes.Unauthenticated, err.Error())
	case errors.Is(err, accounts.ErrEmailInUse):
		return nil, status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(err).Err()
	default:
		log.Printf("auth: %v", err)
		return nil, status.Error(codes.Internal, "internal server error")
	}
}
