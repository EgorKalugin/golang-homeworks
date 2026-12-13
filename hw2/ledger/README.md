# Ledger

Ledger serves authenticated Gateway requests over gRPC and stores each user's
budgets and transactions in PostgreSQL. Gateway forwards the bearer token and
Ledger verifies it before using the subject as the account ID.
Keep the gRPC address private. For the full deployment see the
[repository README](../../README.md).

## Budget checks and reports

Ledger validates each new transaction and checks the category's cumulative
expenses against its limit. An expense that exactly reaches the limit is
accepted. PostgreSQL serializes the check and insert with budget changes via an
advisory lock held by the write transaction. The lock is scoped to the account
and category, including across Ledger processes. Bulk imports use the same path
in a bounded worker pool and honor the request context.

Reports aggregate expenses over an inclusive date range in a single PostgreSQL
query. A category's budget usage is the period total divided by its current
limit, expressed as a percentage. Reports include categories with a budget and
zero expenses in the period.

Ledger caches the category totals and budget figures in Redis by user, period
and PostgreSQL version for 30 seconds. PostgreSQL changes the version in the
same transaction as the write, so the next report uses a new Redis key. Ledger
logs `report cache miss` and `report cache hit` on cacheable requests and can
calculate reports from PostgreSQL when Redis is unavailable.

Budget lists use Redis keys of the form `budgets:all:<user_id>:<version>` with
a TTL of 20 seconds. Budget writes advance the same PostgreSQL version, so the
next list request uses a fresh key. If Redis is unavailable, Ledger lists budgets
from PostgreSQL.

## Local process

Set `DATABASE_URL` to the PostgreSQL DSN and apply Goose migrations before
starting Ledger. The latest migration scopes both tables by account and retains
older rows under the reserved owner ID `0`. It can be rolled back only before
any authenticated user's budgets or expenses have been stored.

```sh
goose -dir hw2/ledger/migrations postgres "$DATABASE_URL" up
go -C hw2/ledger run .
```

| Variable | Default | Purpose |
|---|---|---|
| `LEDGER_HOST` | `127.0.0.1` | Private gRPC bind address |
| `LEDGER_PORT` | `50051` | gRPC port |
| `JWT_SECRET` | Required | Same signing secret as Auth and Gateway, at least 32 bytes |
| `DATABASE_URL` | — | PostgreSQL DSN, takes priority over `DB_*` |
| `DB_HOST`, `DB_PORT` | `localhost`, `5432` | PostgreSQL address when `DATABASE_URL` is empty |
| `DB_USER`, `DB_PASS`, `DB_NAME` | `postgres`, `postgres`, `cashapp` | Local credentials and database when `DATABASE_URL` is empty |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD` | `localhost:6379`, `0`, empty | Redis connection |

The optional `-budgets` flag imports a JSON array of budgets for the reserved
legacy owner during startup.

## Code structure

| Package | Responsibility |
|---|---|
| `domain` | Models, validation, errors and repository interfaces |
| `service` | Budget checks, transaction import and reports |
| `internal/repository/pg` | PostgreSQL queries and transaction locking |
| `internal/repository/cached` | Redis read-through cache for reports and budget lists |
| `internal/repository/memory` | In-memory repositories for tests |
| `internal/rpc` | gRPC handlers, owner metadata and status mapping |
| `app` | Configuration and dependency wiring |

## Tests

Use a **separate database** for integration tests because the test suite
truncates the budgets, expenses, and report versions tables. Set
`TEST_DATABASE_URL` explicitly to fail if the database is unavailable.
For Redis coverage, set `REDIS_ADDR` to a test Redis instance. The tests use
`TEST_REDIS_DB`, which defaults to `15`, and delete report and budget list cache
keys in that database.

```sh
createdb -h localhost -U postgres cashapp_test
export TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable'
export REDIS_ADDR=127.0.0.1:6379
goose -dir hw2/ledger/migrations postgres "$TEST_DATABASE_URL" up
make cover
```
