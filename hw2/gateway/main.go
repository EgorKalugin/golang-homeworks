package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateway/internal/api"
	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatalf("gateway: %v", err)
	}
}

func run(ctx context.Context) error {
	timeout := api.DefaultRequestTimeout
	if value, ok := os.LookupEnv("REQUEST_TIMEOUT"); ok {
		var err error
		timeout, err = time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return fmt.Errorf("REQUEST_TIMEOUT must be a positive Go duration, got %q", value)
		}
	}

	ledgerAddr := os.Getenv("LEDGER_ADDR")
	if ledgerAddr == "" {
		ledgerAddr = "localhost:50051"
	}
	conn, err := grpc.NewClient(ledgerAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		// Transaction lists can exceed gRPC's default receive limit.
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(math.MaxInt32)),
	)
	if err != nil {
		return fmt.Errorf("create Ledger client for %s: %w", ledgerAddr, err)
	}
	defer conn.Close()

	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	health, err := healthpb.NewHealthClient(conn).Check(connectCtx, &healthpb.HealthCheckRequest{
		Service: ledgerv1.LedgerService_ServiceDesc.ServiceName,
	}, grpc.WaitForReady(true))
	cancel()
	if err != nil {
		return fmt.Errorf("connect to Ledger at %s: %w", ledgerAddr, err)
	}
	if health.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("Ledger at %s is %s", ledgerAddr, health.GetStatus())
	}
	log.Printf("gateway: connected to Ledger at %s", ledgerAddr)

	port := os.Getenv("GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}
	server := &http.Server{
		Addr:    net.JoinHostPort("", port),
		Handler: api.NewRouterWithTimeout(api.NewHandlers(ledgerv1.NewLedgerServiceClient(conn)), timeout),
	}

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("gateway: shutdown: %v", err)
		}
	}()

	log.Printf("Gateway service started on %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	log.Println("Gateway service stopped")
	return nil
}
