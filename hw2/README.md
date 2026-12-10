# CashCraft

- [`ledger/`](ledger/README.md): business logic and storage, split into layers
  (domain → repository → service) plus a factory that assembles them. Data is stored in
  PostgreSQL (Goose migrations in `ledger/migrations/`), reports are cached in Redis for 30s.
- [`gateway/`](gateway/README.md): HTTP API on `:8080`. It gets a ready `service.Service`
  from the Ledger factory and knows nothing about the database.

## Layers

```
ledger/
  domain/                     entities (Transaction, Budget, ReportSummary), validation,
                              errors, repository interfaces. Depends on nothing.
  internal/repository/pg/     PostgreSQL implementation of the domain interfaces (SQL lives here)
  internal/repository/cached/ Redis decorators over the domain interfaces (budgets list, reports)
  internal/repository/memory/ in-memory implementation (tests, NewInMemory)
  internal/db, internal/cache low-level PostgreSQL / Redis clients
  service/                    Service interface + implementation: validation, budget rule,
                              conversions. Uses only domain interfaces.
  app/                        factory: env config -> DB/Redis -> repositories -> service
gateway/
  main.go                     svc, closeFn, err := app.New(ctx); defer closeFn()
  internal/api/               HTTP handlers, DTOs; depend on service.Service and domain only
```

Dependencies point inwards: `domain` ← `repository/*`, `domain` ← `service` ← `app` → `repository/*`;
Gateway imports only `ledger/app`, `ledger/service` and `ledger/domain`.
`service`, `app` and `domain` are not under `internal/` because Go forbids importing
another module's `internal` packages, and Gateway is a separate module.

## Quick start

```
docker run -d --name cashcraft-pg -p 5432:5432 \
  -e POSTGRES_USER=postgres -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=cashapp postgres:17-alpine
docker run -d --name cashcraft-redis -p 6379:6379 redis:7-alpine

export DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
export REDIS_ADDR=localhost:6379 REDIS_DB=0

goose -dir ./ledger/migrations postgres "$DATABASE_URL" up     # roll back: ... down

(cd ledger && go run .)     # checks the DB connection and prints stored data
(cd gateway && go run .)    # HTTP API on :8080
```

Environment variables, migrations, cURL examples and tests are described in
[ledger/README.md](ledger/README.md) and [gateway/README.md](gateway/README.md).

## Пакетный импорт транзакций

`POST /api/transactions/bulk` принимает JSON-массив объектов с теми же полями,
что и `POST /api/transactions`: `amount`, `category`, необязательное `description`
и `date` в формате `YYYY-MM-DD`. Параметр `workers` задаёт положительное целое
число воркеров. По умолчанию их 4.

```sh
curl -i 'http://localhost:8080/api/transactions/bulk?workers=4' \
  -H 'Content-Type: application/json' \
  -d '[
    {"amount":70,"category":"транспорт","description":"проезд","date":"2025-09-10"},
    {"amount":0,"category":"еда","date":"2025-09-10"}
  ]'

curl -i 'http://localhost:8080/api/transactions/bulk' \
  -H 'Content-Type: application/json' --data-binary @transactions.json
```

Для завершившегося импорта Gateway возвращает `200 OK`, даже если часть
транзакций или весь пакет отклонены. В `errors` указаны индексы элементов
исходного массива, начиная с нуля. Порядок сохранения транзакций зависит
от работы воркеров.

```json
{
  "accepted": 1,
  "rejected": 1,
  "errors": [{"index": 1, "error": "amount must be positive, got 0"}]
}
```

Пустой массив даёт ответ `{"accepted":0,"rejected":0,"errors":[]}`. Некорректный
JSON, тело другого типа или неверный `workers` дают `400 Bad Request`.
При таймауте или отмене Gateway использует ответ `504 Gateway Timeout` из ДЗ 9
с телом `{"error":"request timed out or was canceled"}`. Уже сохранённые
транзакции остаются в базе.

## Сводка расходов

`GET /api/reports/summary` принимает обязательные параметры `from` и `to` в формате
`YYYY-MM-DD`. Обе даты входят в период. При некорректной дате или `from > to`
API возвращает `400 Bad Request` с описанием ошибки в поле `error`.

```sh
curl 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
```

Успешный ответ `200 OK` содержит общий итог и суммы по категориям.

```json
{
  "from": "2025-09-01",
  "to": "2025-09-30",
  "total": 520,
  "categories": [
    {"category": "еда", "total": 450},
    {"category": "транспорт", "total": 70}
  ]
}
```

## Таймауты запросов

Gateway даёт каждому API-запросу **2 секунды** по умолчанию. Чтобы изменить лимит,
передайте положительную длительность Go через `REQUEST_TIMEOUT`, например
`REQUEST_TIMEOUT=50ms go run .` из каталога `gateway`. Без переменной действует
значение по умолчанию.

При истечении срока Gateway возвращает `504 Gateway Timeout` с JSON
`{"error":"request timed out or was canceled"}`. Отмена запроса передаётся в Ledger
и в SQL-запросы. Для отмены используется тот же ответ, если соединение ещё открыто.
