# CashCraft

Gateway принимает HTTP-запросы и передаёт операции в Ledger по gRPC. Ledger
проверяет данные и лимиты, сохраняет транзакции в PostgreSQL и рассчитывает отчёты.
HTTP-контракты и примеры запросов описаны в [документации API](hw2/README.md).

## Запуск в Docker Compose

Команды выполняются из корня репозитория. Нужны Docker с Compose, Go и Goose.

```sh
go install github.com/pressly/goose/v3/cmd/goose@latest
cp .env.example .env
docker compose up -d --wait db
make migrate-up
make compose-up
curl -fsS http://localhost:8080/ping
curl -fsS http://localhost:8080/api/transactions
```

Если сервис `db` уже запущен, переходите к `make migrate-up`. Для внешней базы
задайте DSN для хоста в `DATABASE_URL` и DSN для контейнера Ledger в
`LEDGER_DATABASE_URL`. Если внешний PostgreSQL занимает порт `5432` на хосте,
задайте свободный `POSTGRES_PORT` для сервиса `db`.

Ledger пишет в лог `gRPC listening on 0.0.0.0:50051`. Gateway проверяет
готовность Ledger по gRPC и пишет `connected to Ledger at ledger:50051`.
`GET /ping` возвращает `pong` и используется для проверки Gateway.

## Переменные окружения

Compose читает `.env` из корня. Значения из окружения имеют приоритет.
`make migrate-up` и `make migrate-down` также берут `DATABASE_URL` из окружения
или `.env`. Для `.env` используйте синтаксис присваиваний POSIX shell, как в примере.

| Переменная | Назначение и значение по умолчанию |
|---|---|
| `DATABASE_URL` | DSN для Goose с хоста и для Ledger при запуске на хосте. В `.env.example` указан `localhost:5432`. |
| `LEDGER_DATABASE_URL` | DSN для Ledger в Compose. Пустое значение использует `db:5432` и настройки `POSTGRES_*`. |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | Пользователь, пароль и база в Compose. Значения по умолчанию — `postgres`, `postgres`, `cashcraft`. При их изменении обновите `DATABASE_URL`. |
| `POSTGRES_PORT` | Порт PostgreSQL на хосте, по умолчанию `5432`. При смене обновите порт в `DATABASE_URL`. |
| `LEDGER_PORT` | Порт gRPC Ledger, по умолчанию `50051`. Доступен внутри сети Compose. |
| `LEDGER_ADDR` | Адрес Ledger для Gateway, `ledger:50051` в Compose и `localhost:50051` при запуске на хосте. При смене `LEDGER_PORT` обновите адрес в `.env`. |
| `GATEWAY_PORT` | Порт HTTP Gateway внутри контейнера и на хосте, по умолчанию `8080`. |
| `REQUEST_TIMEOUT` | Таймаут HTTP-запроса и связанного RPC в формате длительности Go, по умолчанию `2s`. |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD` | Опциональный кеш Ledger. По умолчанию Ledger использует `localhost:6379`, базу `0` и пустой пароль. При недоступном Redis Ledger продолжает работу с PostgreSQL. |

Gateway при запуске ждёт ответа на gRPC-проверку до 10 секунд.
Операции бизнес-логики Ledger ограничены 5 секундами или более ранним сроком из запроса.

## Makefile

| Цель | Действие |
|---|---|
| `make build` | Собирает `bin/ledger` и `bin/gateway`. |
| `make test` | Запускает `go test ./...` в обоих модулях. Интеграционные тесты используют отдельную БД. [Настройка тестовой БД](hw2/ledger/README.md#tests). |
| `make migrate-up` | Применяет миграции Goose. |
| `make migrate-down` | Откатывает последнюю применённую миграцию Goose. |
| `make compose-up` | Собирает образы, запускает три сервиса и ждёт готовности. |
| `make compose-down` | Останавливает стенд. |
| `make logs` | Показывает поток логов Gateway и PostgreSQL. Логи Ledger доступны через `docker compose logs -f ledger`. |
| `make proto` | Генерирует Go-код из общего `ledger.proto` в каждый модуль. |

Для генерации установите `protoc` и плагины Go, затем выполните `make proto`.
Makefile добавляет каталог Go-бинарников в `PATH` для Goose и плагинов.

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
make proto
```

Команды передают `paths=source_relative` обоим плагинам. Исходный контракт
хранится в [proto/ledger/v1/ledger.proto](proto/ledger/v1/ledger.proto).
Сгенерированные пакеты расположены в `hw2/ledger/ledger/v1` и `hw2/gateway/ledger/v1`.

## Запуск процессов на хосте

Для запуска на хосте поднимите PostgreSQL и примените миграции. Откройте два
терминала в корне и запустите Ledger и Gateway.

```sh
set -a
. ./.env
set +a
go -C hw2/ledger run .
```

```sh
LEDGER_ADDR=localhost:50051 go -C hw2/gateway run .
```
