# CashCraft HTTP API

[Спецификация OpenAPI](openapi.yaml) · [Запуск Docker Compose](../README.md#локальный-запуск) · [Google Таблицы](sheets/README.md)

## Регистрация и вход

Публичны `GET /ping`, `POST /api/auth/register` и `POST /api/auth/login`.
При регистрации и входе Auth возвращает JWT в поле `token`. Для остальных
эндпоинтов передавайте его в заголовке `Authorization: Bearer …`. В командных
примерах используются `curl` и `jq`.
Для JSON-запросов указывайте `Content-Type: application/json`. Gateway
проверяет формат тела и принимает корректный JSON при любом значении этого
заголовка.

```sh
BASE=http://127.0.0.1:8080
ACCOUNT='{"email":"demo@example.org","password":"demo-password-123"}'

curl -fsS "$BASE/ping"
curl -fsS "$BASE/api/auth/register" \
  -H 'Content-Type: application/json' --data "$ACCOUNT" | jq '{token_type,expires_in}'

TOKEN=$(curl -fsS "$BASE/api/auth/login" \
  -H 'Content-Type: application/json' --data "$ACCOUNT" | jq -er .token)
```

Регистрация возвращает `201`, вход — `200`, повторная регистрация с тем же
email — `409`. Неверные данные для входа, отсутствующий или недействительный
токен дают `401`. Каждый аккаунт работает со своими транзакциями и бюджетами.

## Транзакции и бюджеты

Суммы и лимиты передаются как положительные целые числа в выбранной денежной
единице. Дата транзакции указывается в формате `YYYY-MM-DD`. Установка бюджета
для существующей категории обновляет её лимит. Лимит сравнивается с накопленной
суммой расходов владельца в этой категории.

```sh
curl -fsS "$BASE/api/budgets" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' --data '{"category":"Продукты","limit":1000}'
curl -fsS "$BASE/api/budgets" -H "Authorization: Bearer $TOKEN"

curl -fsS "$BASE/api/transactions" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  --data '{"amount":380,"category":"Продукты","description":"Покупка","date":"2025-09-12"}'
curl -fsS "$BASE/api/transactions" -H "Authorization: Bearer $TOKEN"
```

Попытка записать в ту же категорию ещё 700 вернёт `409` с
`{"error":"budget exceeded"}`. Запись отклоняется целиком.

## Сводка и кеш Redis

```sh
curl -fsS "$BASE/api/reports/summary?from=2025-09-12&to=2025-09-12" \
  -H "Authorization: Bearer $TOKEN"
```

Обе даты входят в период. Суммы отчёта включают расходы за период. Процент
для категории с бюджетом — её расходы за период, делённые на текущий лимит
и умноженные на 100. Категории с бюджетом и без трат имеют нулевой итог
и процент. Категории без установленного бюджета содержат поля `category`
и `total`.

```json
{
  "from": "2025-09-12",
  "to": "2025-09-12",
  "total": 380,
  "categories": [
    {"category": "Продукты", "total": 380, "budget_limit": 1000, "budget_used_percent": 38}
  ]
}
```

Повторите запрос дважды в течение 30 секунд и посмотрите журнал из корня
репозитория.

```sh
docker compose logs ledger | grep 'report cache'
```

Первый расчёт даёт `report cache miss`, повтор — `report cache hit`. Изменение
бюджета или успешная запись транзакции меняет версию кеша владельца.

## CSV и пакетный импорт

CSV импортируется в UTF-8. Первая строка использует заголовки
`amount,category,description,date`. Пример смешанного результата:

```sh
curl -fsS "$BASE/api/transactions/import.csv?workers=4" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: text/csv' --data-binary @- <<'CSV'
amount,category,description,date
200,Транспорт,Проезд,2025-09-12
0,Транспорт,Нулевая сумма,2025-09-12
CSV

curl -fsS "$BASE/api/transactions/export.csv" \
  -H "Authorization: Bearer $TOKEN" -o transactions.csv
```

Пример ответа импорта: `{"accepted":1,"rejected":1,"errors":[{"index":3,"error":"amount must be positive, got 0"}]}`.
`index` для CSV — номер физической строки с единицы. Ошибка в кавычках
возвращает `400` с номером строки до записи транзакций из файла. В экспорте к тексту,
похожему на формулу таблицы, добавляется апостроф. При повторном импорте он
читается как часть текста.

JSON-вариант импорта принимает массив транзакций. В его ответе `index` —
индекс элемента массива с нуля.

```sh
curl -fsS "$BASE/api/transactions/bulk?workers=4" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data '[{"amount":75,"category":"Транспорт","date":"2025-09-12"}]'
```

Импорт поддерживает от 1 до 32 воркеров, по умолчанию 4. Пакет может содержать
до 1000 транзакций, максимальный размер тела — 1 МиБ. Завершившийся импорт
возвращает `200` со сводкой принятых и отклонённых строк. Если запрос прерван,
уже подтверждённые в PostgreSQL записи сохраняются.
Воркеры обрабатывают строки параллельно, поэтому при конкуренции за остаток
одного бюджета порядок принятия транзакций может отличаться от порядка
во входном файле.

## Ошибки

Ответы с ошибкой имеют формат `{"error":"описание"}`.

| gRPC | HTTP |
|---|---|
| `InvalidArgument` | `400 Bad Request` |
| `Unauthenticated` | `401 Unauthorized` |
| `PermissionDenied` | `403 Forbidden` |
| `FailedPrecondition`, `Aborted`, `AlreadyExists` | `409 Conflict` |
| `Unavailable` | `503 Service Unavailable` |
| `DeadlineExceeded`, `Canceled` | `504 Gateway Timeout` |
| Другие ошибки RPC | `500 Internal Server Error` |
