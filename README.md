# Task Service

Сервис для управления задачами с HTTP API на Go.

## Требования

- Go `1.23+`
- Docker и Docker Compose

## Быстрый запуск через Docker Compose

```bash
docker compose up --build
```

После запуска сервис будет доступен по адресу `http://localhost:8080`.

Миграции применяются приложением автоматически при старте.

По умолчанию используется директория `migrations/` (можно переопределить через `MIGRATIONS_DIR`).

В репозитории есть `up` и `down` миграции (`*.up.sql`, `*.down.sql`).
Приложение автоматически выполняет только `up` миграции.

Периодический генератор задач запускается с интервалом `RECURRENCE_GENERATION_INTERVAL` (по умолчанию `1h`).

При запуске нескольких инстансов используется PostgreSQL advisory lock: одновременно генерирует только один инстанс.

## Тесты

Запуск всех тестов и сборки:

```bash
go test ./...
go build ./...
```

Проверка с detector гонок:

```bash
go test -race ./...
```

Линт:

```bash
golangci-lint run --config .golangci.yml
```

Интеграционные тесты используют PostgreSQL и берут DSN из:

- `TEST_DATABASE_DSN` (приоритетный)
- `DATABASE_DSN`
- или значение по умолчанию `postgres://postgres:postgres@localhost:5432/taskservice?sslmode=disable`

Пример явного запуска с DSN:

```bash
TEST_DATABASE_DSN='postgres://postgres:postgres@localhost:5432/taskservice?sslmode=disable' go test ./...
```

Нагрузочный сценарий для генератора:

```bash
go test ./internal/usecase/task -run TestServiceGenerateRecurringTasksLargeVolumeBatching
```

## Swagger

Swagger UI:

```text
http://localhost:8080/swagger/
```

OpenAPI JSON:

```text
http://localhost:8080/swagger/openapi.json
```

Health endpoint фонового генератора:

```text
http://localhost:8080/health/recurrence
```

## API

Базовый префикс API:

```text
/api/v1
```

Основные маршруты:

- `POST /api/v1/tasks`
- `GET /api/v1/tasks`
- `GET /api/v1/tasks/{id}`
- `PUT /api/v1/tasks/{id}`
- `DELETE /api/v1/tasks/{id}`

### Периодические задачи

`POST /api/v1/tasks` поддерживает опциональный объект `recurrence`:

- `daily` (`every_n_days`)
- `monthly_day` (`day_of_month`, 1..30)
- `specific_dates` (`specific_dates` в формате `YYYY-MM-DD`)
- `month_parity` (`month_parity`: `even`/`odd`)
- `timezone` (IANA timezone, например `Europe/Moscow`; по умолчанию `UTC`)

Для периодических задач сервис создает экземпляры задач автоматически и периодически догенерирует новые в фоне.

`PUT /api/v1/tasks/{id}` поддерживает обновление `recurrence` для периодических задач:
- обновляются настройки серии;
- пересчитываются только будущие экземпляры (прошлые не меняются).

`DELETE /api/v1/tasks/{id}?scope=series` удаляет всю серию периодической задачи.

`PATCH /api/v1/tasks/{id}/series/pause` приостанавливает серию (новые экземпляры не генерируются).

`PATCH /api/v1/tasks/{id}/series/resume` возобновляет серию и догенерирует будущие экземпляры.
