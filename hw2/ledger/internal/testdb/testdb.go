package testdb

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"ledger/internal/db"
)

const (
	DefaultDSN = "postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable"
	lockID     = 7_000_001
)

func DSN() string {
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		return dsn
	}
	return DefaultDSN
}

func Open(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Open(ctx, DSN())
	if err != nil {
		if os.Getenv("TEST_DATABASE_URL") != "" {
			t.Fatalf("configured test database unavailable: %v", err)
		}
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	lock, err := conn.Conn(ctx)
	if err != nil {
		t.Fatalf("testdb: %v", err)
	}
	if _, err := lock.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, lockID); err != nil {
		t.Fatalf("testdb: lock: %v", err)
	}

	Truncate(t, conn)
	t.Cleanup(func() {
		Truncate(t, conn)
		lock.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, lockID)
		lock.Close()
		conn.Close()
	})
	return conn
}

func Truncate(t *testing.T, conn *sql.DB) {
	t.Helper()
	if _, err := conn.ExecContext(context.Background(), `TRUNCATE budgets, expenses, ledger_report_versions RESTART IDENTITY`); err != nil {
		t.Fatalf("testdb: truncate: %v", err)
	}
}
