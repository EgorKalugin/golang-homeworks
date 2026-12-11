# CashCraft — система аналитики личных трат

CashCraft хранит бюджеты и транзакции, проверяет лимиты и рассчитывает расходы
за выбранный период. Основной интерфейс — Google Таблицы.

| Компонент | Назначение |
|---|---|
| [Gateway](hw2/gateway) | Принимает HTTP-запросы, проверяет JWT и вызывает Auth или Ledger по gRPC. Обрабатывает JSON и CSV. |
| [Auth](hw2/auth) | Регистрирует пользователей, хранит хеши паролей в PostgreSQL и выдаёт JWT. |
| [Ledger](hw2/ledger) | Хранит бюджеты и транзакции в PostgreSQL, применяет бизнес-правила и кеширует отчёты в Redis. |
| [Google Таблицы](hw2/sheets) | Отправляют бюджеты и транзакции по флажку и выводят отчёт на отдельном листе. |

[Спецификация OpenAPI](hw2/openapi.yaml) · [Примеры HTTP-запросов](hw2/README.md) · [Подключение Google Таблиц и демонстрация](hw2/sheets/README.md)

## Локальный запуск

Из корня репозитория выполните `cp -n .env.example .env`. Если `JWT_SECRET`
ещё пуст, сгенерируйте ключ командой `openssl rand -hex 32` и впишите его
в `.env`. Compose применяет миграции Goose до запуска сервисов.

```sh
docker compose up -d --build --wait
curl -fsS http://127.0.0.1:8080/ping
```

Ответ проверки готовности — `pong`. Данные PostgreSQL сохраняются в
именованном томе. Остановить сервисы можно командой `docker compose down`.
На хосте Gateway и PostgreSQL доступны через loopback. Порты Auth, Ledger
и Redis доступны внутри сети Compose.

## Публичный HTTPS для Google Таблиц

На сервере с Docker направьте DNS-запись своего домена на сервер и откройте
входящие порты 80 и 443. В `.env` задайте `CASHCRAFT_DOMAIN` именем хоста
без протокола и установите пароль PostgreSQL для этого развёртывания.

```sh
docker compose -f docker-compose.yml -f docker-compose.https.yml up -d --build --wait
curl -fsS https://api.example.org/ping
```

В примере замените `api.example.org` своим доменом. Caddy получает сертификат
и проксирует запросы в Gateway. Введите этот HTTPS-адрес в меню CashCraft
в Google Таблице. [Документация Caddy об Automatic HTTPS](https://caddyserver.com/docs/automatic-https)

## Конфигурация

Compose читает `.env` в корне. Значения из окружения имеют приоритет.

| Переменная | Назначение |
|---|---|
| `JWT_SECRET`, `JWT_TTL` | Общий секрет Auth, Gateway и Ledger, минимум 32 байта. Срок токена по умолчанию — 1 час. |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, `POSTGRES_PORT` | Настройки PostgreSQL в Compose, по умолчанию `postgres`, `postgres`, `cashcraft`, `5432`. |
| `DATABASE_URL` | DSN для запуска Auth, Ledger и Goose на хосте. |
| `LEDGER_DATABASE_URL` | DSN для Auth, Ledger и миграций в контейнерах. Пустое значение использует PostgreSQL из Compose. |
| `LEDGER_PORT`, `AUTH_PORT`, `GATEWAY_PORT` | Порты Ledger, Auth и Gateway. По умолчанию `50051`, `50052`, `8080`. |
| `LEDGER_ADDR`, `AUTH_ADDR` | Адреса gRPC для Gateway. Compose вычисляет адреса из имён сервисов и портов. |
| `REQUEST_TIMEOUT` | Таймаут HTTP-запроса, по умолчанию `2s`. |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD` | Redis для отчётов, по умолчанию `redis:6379` и база `0` в Compose. Пароль задаётся при подключении к Redis с аутентификацией. |
| `CASHCRAFT_DOMAIN` | Публичное имя хоста для конфигурации HTTPS. |

## Проверки и разработка

```sh
make test
make cover
```

`make cover` запускает тесты с `-race` и собирает `hw2/cover.out`. Для
интеграционных тестов подготовьте отдельную [тестовую базу и Redis](hw2/ledger/README.md#tests).
Отдельные отчёты по модулям сохраняются в `hw2/{auth,ledger,gateway}/cover.out`.
Сводный профиль можно прочитать из корня репозитория командой
`go tool cover -func=hw2/cover.out`.

`make build` собирает три сервиса в `bin/`. Для регенерации контрактов
установите `protoc`, `protoc-gen-go` и `protoc-gen-go-grpc` и вызовите
`make proto`. Исходные контракты лежат в [proto](proto/).

Для запуска с хоста примените `make migrate-up` и `make migrate-auth-up`
с установленным Goose и хостовым `DATABASE_URL`. Загрузите `.env` через
`set -a; . ./.env; set +a` в каждом терминале. Запустите
`go -C hw2/ledger run .`, `go -C hw2/auth run .` и `go -C hw2/gateway run .`
в отдельных терминалах. Адреса gRPC на хосте по умолчанию используют loopback
и стандартные порты. Для подключения к Redis укажите его хостовый адрес.

При обновлении со схемы до JWT Goose сохраняет прежние строки с `user_id = 0`.
Администратор может перенести их на определённую учётную запись в транзакции
PostgreSQL, указав её `users.id` в обеих таблицах. Сначала разрешите возможные
совпадения категорий в `budgets`. Обычные API-запросы работают с владельцем
из проверенного JWT.
