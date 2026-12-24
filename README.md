# Online Herbarium (демо-приложение)

Демонстрационное REST API онлайн-гербария на Go. Проект подготовлен для выполнения
CI/CD-задания: в нём есть unit-тесты, E2E-сценарий через API, multistage Dockerfile,
GitHub Actions workflow с проверками безопасности, публикацией образа в GHCR и
идемпотентным деплоем через Ansible на удалённый Linux-сервер.

## Грустная новость, которую мы узнали слишком поздно

К сожалению этот сервер не доступен из РФ напрямую, мы этого не заметили при покупке и
в процессе выполнения задания. Сервер работает и доступен по указанному домену, но
как мне кажется вся подсеть IP попала под блокировку, когда банили VPN пачками.

## Что реализовано

- REST API гербария: виды растений, гербарные образцы, наблюдения, статистика.
- Заглушка БД (`database.go`): конфигурация `DATABASE_URL` читается, но реальное
  соединение не открывается, запросы `Exec`/`Query` не имеют побочных эффектов.
- Заглушки API-ручек: каждый корректный запрос возвращает JSON-конверт с
  `accepted: true`, `processed: true` и сообщением «Запрос ... принят и обработан».
  Данные не сохраняются — это демо-режим без реальной БД.
- Валидация входных данных (обязательные поля, размер тела, корректность JSON).
- Сохранена исходная инфраструктурная часть: `/ping`, `/health`, дополнительный
  HTTPS-listener, ACME HTTP-01 webroot, graceful shutdown.

## API

Базовый префикс: `/api/v1`. Все успешные ответы имеют вид:

```json
{
  "status": "ok",
  "accepted": true,
  "processed": true,
  "message": "Запрос POST /api/v1/species принят и обработан (демо-режим, БД-заглушка)",
  "request": {
    "method": "POST",
    "path": "/api/v1/species",
    "request_id": "..."
  },
  "data": {
    "id": "sp_939672c934de",
    "latin_name": "Betula pendula",
    "stub": true,
    "persisted": false
  }
}
```

Ошибки валидации возвращают HTTP `400` и конверт с `status: "error"`,
`accepted: false`, `processed: false`, полем `error` и `request`.

| Метод | Путь | Назначение | Обязательные поля тела |
|---|---|---|---|
| GET | `/` | Информация о сервисе | — |
| GET | `/ping` | Проверка доступности | — |
| GET | `/health` | Проверка сервиса и заглушки БД | — |
| GET | `/api/v1` | Описание API и список ручек | — |
| GET | `/api/v1/stats` | Статистика гербария (заглушка) | — |
| GET | `/api/v1/species` | Список видов (`?q=`) | — |
| POST | `/api/v1/species` | Добавить вид | `latin_name` |
| GET | `/api/v1/species/{id}` | Карточка вида | — |
| PATCH | `/api/v1/species/{id}` | Обновить вид | непустой JSON-объект |
| DELETE | `/api/v1/species/{id}` | Удалить вид | — |
| GET | `/api/v1/specimens` | Список образцов (`?species_id=&status=&q=`) | — |
| POST | `/api/v1/specimens` | Зарегистрировать образец | `species_id`, `collector` |
| GET | `/api/v1/specimens/{id}` | Карточка образца | — |
| PATCH | `/api/v1/specimens/{id}` | Обновить образец | непустой JSON-объект |
| DELETE | `/api/v1/specimens/{id}` | Удалить образец | — |
| GET | `/api/v1/specimens/{id}/observations` | Наблюдения по образцу | — |
| POST | `/api/v1/specimens/{id}/observations` | Добавить наблюдение | `author`, `note` |
| GET | `/api/v1/specimens/{id}/observations/{obsID}` | Карточка наблюдения | — |

Пример:

```bash
curl -s http://127.0.0.1:8080/api/v1/species \
  -H 'Content-Type: application/json' \
  -d '{"latin_name":"Betula pendula","family":"Betulaceae"}'
```

## Переменные окружения

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Адрес HTTP-listener |
| `HTTPS_ADDR` | `:8443` | Адрес HTTPS-listener (если заданы сертификаты) |
| `TLS_CERT_FILE` | — | Путь к сертификату; задаётся вместе с ключом |
| `TLS_KEY_FILE` | — | Путь к приватному ключу |
| `ACME_WEBROOT` | — | Каталог для HTTP-01 челленджей |
| `DATABASE_URL` | заглушка | Читается заглушкой БД, соединение не создаётся |

## Локальный запуск и тесты

```bash
gofmt -l .
go vet ./...
go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./...
go tool cover -func=coverage.out

go run .                       # сервер на :8080
python3 scripts/e2e.py http://127.0.0.1:8080   # E2E-сценарий через API
```

Или через Docker Compose:

```bash
docker compose up -d --build
curl -s http://127.0.0.1:8080/health
python3 scripts/e2e.py http://127.0.0.1:8080
```

## Docker-образ

`Dockerfile` использует multistage build:

1. `golang:1.27-alpine` — компиляция статического бинарника с `-trimpath`;
2. `alpine:3` — только бинарник, CA-сертификаты, tzdata, запуск от `nobody`,
   `EXPOSE 8080 8443`, `HEALTHCHECK` на `/ping`.

Локальная сборка:

```bash
docker build --build-arg VERSION=local -t plant:local .
docker run --rm -p 8080:8080 plant:local
curl -s http://127.0.0.1:8080/ping
```

## CI/CD pipeline (`.github/workflows/ci-cd.yml`)

Триггеры: `push` в `main`/`dev`, `pull_request` в `main`/`dev`, `workflow_dispatch`.

Порядок jobs:

1. **Параллельные проверки безопасности и unit-тесты** (запускаются сразу после push/PR):
   - `sast` — CodeQL (Go, `security-extended`), результат в GitHub Security → Code scanning;
   - `sca` — Trivy filesystem scan (`go.mod`, прямые и транзитивные зависимости),
     SARIF загружается в Security и сохраняется artifact `trivy-fs-report`;
   - `secrets` — Gitleaks по всей истории репозитория (`fetch-depth: 0`),
     отчет `gitleaks.sarif` в Security и artifact `gitleaks-report`;
   - `test` — `gofmt`, `go vet`, `go test -race -shuffle=on` с покрытием;
     отчеты `unit-tests.log`, `coverage.out`, `coverage-summary.txt` в artifact
     `unit-test-reports`.
2. **`build`** (после успешных `sast`, `sca`, `secrets`, `test`):
   - Buildx собирает multistage Docker-образ и загружает его локально;
   - запускается контейнер и E2E-сценарий `scripts/e2e.py` против реального
     собранного образа; отчет `e2e-report.txt` сохраняется artifact;
   - Trivy сканирует собранный образ (информационно), SARIF — в Security и artifact;
   - только для `push` в `main`: логин в GHCR и публикация образа с тегами
     `sha-<короткий SHA коммита>` и `latest` (версионный тег — основной,
     `latest` — дополнительный).
3. **`deploy`** (после `build`, только `push` в `main`, environment `production`):
   - генерируется временный inventory из GitHub Actions Secrets;
   - Ansible Playbook `ansible/playbook.yml` логинится в GHCR, рендерит
     `/opt/apps/lekko8/compose.yml` (сервис `lekko8-app`, сеть `proxy`, только
     `expose: 8080`, без `ports`) и идемпотентно применяет его через
     `docker compose up -d`;
   - приложение проверяется внутри контейнера и сквозным E2E-сценарием по
     публичному домену `https://lekko8.ydf-studio.com`;
   - Playbook запускается повторно с теми же параметрами, workflow проверяет
     `changed=0` (идемпотентность) и сохраняет логи в artifact `deploy-reports`.

На `dev` и PR выполняются все проверки, сборка и E2E, но публикация и деплой не
происходят. При ошибке любого job следующие зависимые jobs не запускаются.

### Необходимые GitHub Actions Secrets

| Secret | Обязателен | Назначение |
|---|---|---|
| `SSH_HOST` | да | IP/домен удалённого Linux-сервера (`185.171.80.79`) |
| `SSH_USER` | да | Индивидуальный SSH-пользователь (`deploy_02` для проекта `lekko8`) |
| `SSH_PRIVATE_KEY` | да | Индивидуальный приватный SSH-ключ для деплоя |
| `SSH_PORT` | нет | SSH-порт (по умолчанию 22) |
| `SSH_KNOWN_HOSTS` | нет | Заранее известный `known_hosts`; если не задан, используется `ssh-keyscan` |

`GITHUB_TOKEN` используется автоматически для публикации в GHCR и для `docker login`
на удалённом сервере. Секреты не хранятся в репозитории, не попадают в образ,
inventory, логи и артефакты.

Параметры целевого сервера: пользователь `deploy_02`, каталог `/opt/apps/lekko8`,
compose-проект `lekko8`, сервис `lekko8-app`, домен `lekko8.ydf-studio.com`,
внутренний порт приложения `8080`, внешняя Docker-сеть `proxy`. На сервере
должны быть Docker Engine с плагином `docker compose`, Python 3 (для модулей
Ansible), доступ пользователя к Docker и запись в `/opt/apps/lekko8`; порты
наружу приложение не публикует — трафик идёт через reverse proxy в сети `proxy`.

### Ручной запуск Ansible

```bash
export GHCR_TOKEN='...'
ansible-playbook -i <ваш_inventory> --private-key <ssh_key> ansible/playbook.yml \
  -e app_image_repository=lekko8/plant \
  -e app_image_tag=sha-<short_sha> \
  -e registry_username=<github_actor>
```

Образ в Registry: `ghcr.io/lekko8/plant:sha-<short_sha>` (плюс `latest` на `main`).
После деплоя приложение доступно через `https://lekko8.ydf-studio.com`.
Проверка:

```bash
curl -s https://lekko8.ydf-studio.com/health
curl -s https://lekko8.ydf-studio.com/api/v1
python3 scripts/e2e.py https://lekko8.ydf-studio.com
```

Повторный запуск playbook с теми же параметрами должен завершиться с `changed=0`.
