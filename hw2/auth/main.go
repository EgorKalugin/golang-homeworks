package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	authv1 "auth/auth/v1"
	"auth/internal/accounts"
	"auth/internal/postgres"
	"auth/internal/rpc"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatalf("auth: %v", err)
	}
}

func run(ctx context.Context) error {
	ttl := time.Hour
	if value := os.Getenv("JWT_TTL"); value != "" {
		var err error
		ttl, err = time.ParseDuration(value)
		if err != nil {
			return fmt.Errorf("JWT_TTL: %w", err)
		}
	}

	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("open PostgreSQL: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)

	dbCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = db.PingContext(dbCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	svc, err := accounts.New(postgres.NewUsers(db), []byte(os.Getenv("JWT_SECRET")), ttl)
	if err != nil {
		return err
	}

	port := os.Getenv("AUTH_PORT")
	if port == "" {
		port = "50052"
	}
	host := os.Getenv("AUTH_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	server := grpc.NewServer(grpc.MaxRecvMsgSize(8 << 10))
	authv1.RegisterAuthServiceServer(server, rpc.NewServer(svc))
	healthServer := health.NewServer()
	healthServer.SetServingStatus(authv1.AuthService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			healthServer.Shutdown()
			timer := time.AfterFunc(5*time.Second, server.Stop)
			defer timer.Stop()
			server.GracefulStop()
		case <-done:
		}
	}()

	log.Printf("auth: gRPC listening on %s", listener.Addr())
	return server.Serve(listener)
}
