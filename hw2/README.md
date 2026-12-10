# CashCraft HTTP API

Gateway обслуживает HTTP, Ledger выполняет бизнес-операции через gRPC.
Подготовка `.env`, миграции и запуск сервисов описаны в [README репозитория](../README.md).

## Проверка в Docker Compose

Выполняйте команды из корня репозитория после запуска стенда. Создайте бюджет
и транзакцию, импортируйте ещё одну транзакцию и запросите списки и сводку.

```sh
curl -fsS http://localhost:8080/ping
curl -fsS http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' -d '{"category":"hw12-smoke","limit":1000}'
curl -fsS http://localhost:8080/api/budgets

curl -fsS http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":450,"category":"hw12-smoke","date":"2025-09-10"}'
curl -fsS http://localhost:8080/api/transactions/bulk \
  -H 'Content-Type: application/json' \
  -d '[{"amount":70,"category":"hw12-smoke","date":"2025-09-11"}]'
curl -fsS http://localhost:8080/api/transactions
curl -fsS 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
```

Сопоставление ошибок Ledger и ответов Gateway.

| gRPC | HTTP |
|---|---|
| `InvalidArgument` | `400 Bad Request` |
| `FailedPrecondition`, `Aborted` | `409 Conflict` |
| `DeadlineExceeded` | `504 Gateway Timeout` |
| Остальные ошибки RPC | `500 Internal Server Error` |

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
