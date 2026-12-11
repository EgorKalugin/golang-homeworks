package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ledger/app"
	"ledger/internal/rpc"
	ledgerv1 "ledger/ledger/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	budgetsFile := flag.String("budgets", "", "JSON file with budgets to upsert on start (e.g. budgets.json)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *budgetsFile); err != nil {
		log.Fatalf("ledger: %v", err)
	}
}

func run(ctx context.Context, budgetsFile string) error {
	secret := []byte(os.Getenv("JWT_SECRET"))
	if len(secret) < 32 {
		return errors.New("JWT_SECRET must be at least 32 bytes")
	}

	svc, closeFn, err := app.New(ctx)
	if err != nil {
		return fmt.Errorf("initialize service: %w", err)
	}
	defer closeFn()

	if budgetsFile != "" {
		file, err := os.Open(budgetsFile)
		if err != nil {
			return fmt.Errorf("open budgets file: %w", err)
		}
		defer file.Close()
		if err := svc.LoadBudgets(ctx, file); err != nil {
			return err
		}
		log.Printf("ledger: budgets loaded from %s", budgetsFile)
	}

	port := os.Getenv("LEDGER_PORT")
	if port == "" {
		port = "50051"
	}
	host := os.Getenv("LEDGER_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	addr := net.JoinHostPort(host, port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()

	server := grpc.NewServer(grpc.UnaryInterceptor(rpc.RequireOwner(secret)))
	ledgerv1.RegisterLedgerServiceServer(server, rpc.NewServer(svc))
	healthServer := health.NewServer()
	healthServer.SetServingStatus(ledgerv1.LedgerService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		healthServer.Shutdown()
		timer := time.AfterFunc(5*time.Second, server.Stop)
		defer timer.Stop()
		server.GracefulStop()
	}()

	log.Printf("ledger: gRPC listening on %s", listener.Addr())
	if err := server.Serve(listener); err != nil && ctx.Err() == nil {
		return fmt.Errorf("serve gRPC: %w", err)
	}
	<-stopped
	return nil
}
