# Gateway

Gateway listens on HTTP port `8080` by default. On startup it checks Ledger's
gRPC health at `LEDGER_ADDR` and logs the address once Ledger is ready.
Handlers call the generated client with the HTTP request context and its deadline.
See the [repository README](../../README.md) for startup and environment settings.

## Endpoints

| Method | Path                   | Body / query                                              | Success |
|--------|------------------------|-----------------------------------------------------------|---------|
| GET    | `/ping`                | —                                                         | `200` with plain text `pong` |
| POST   | `/api/transactions`    | `{"amount","category","description","date":"YYYY-MM-DD"}` | `201` transaction with DB `id` |
| POST   | `/api/transactions/bulk` | JSON array of transactions, optional `?workers=4` | `200` with `accepted`, `rejected` and indexed `errors` |
| GET    | `/api/transactions`    | —                                                         | `200` array, newest first |
| POST   | `/api/budgets`         | `{"category","limit"}` (creates or updates)               | `201` budget |
| GET    | `/api/budgets`         | —                                                         | `200` array sorted by category |
| GET    | `/api/reports/summary` | `?from=YYYY-MM-DD&to=YYYY-MM-DD`                          | `200` `{"from","to","total","categories":[{"category","total"}]}` |

Errors include `400` for invalid JSON or validation, `409` for exceeding a budget,
`404`/`405`, `500` for internal errors and `504` for timeout or cancellation.
See the [report example and request timeout configuration](../README.md#сводка-расходов).
The [bulk import examples](../README.md#пакетный-импорт-транзакций) show the request and response.

See the [cURL checks](../README.md#проверка-в-docker-compose) for the running stack.

## Tests

The HTTP handler tests use a gRPC test server over an in-memory connection.
Run from the repository root.

```sh
go -C hw2/gateway test ./... -cover
```
