# Отчёт по CI/CD для приложения «Онлайн-гербарий»

> Шаблон отчёта. Перед сдачей в PDF добавьте ссылки на репозиторий и успешный
> запуск workflow, скриншоты и фактические данные запуска. Секреты в отчёт не
> включать.

## 1. Проект

- Репозиторий: `<ссылка на GitHub-репозиторий>`
- Приложение: демо REST API онлайн-гербария на Go (`plant`).
- База данных: заглушка (`database.go`) — `DATABASE_URL` читается, но реальное
  соединение не создаётся, запросы не имеют побочных эффектов.
- API: виды растений, гербарные образцы, наблюдения, статистика; ответы содержат
  JSON с `accepted: true`, `processed: true` и сообщением о принятии и обработке
  запроса. Полный список ручек — в `README.md` и `GET /api/v1`.

## 2. Логика pipeline

Workflow: `.github/workflows/ci-cd.yml`.

Триггеры:

- `push` в `main` и `dev`;
- `pull_request` в `main` и `dev`;
- `workflow_dispatch`.

Jobs и зависимости:

1. `sast` (CodeQL, Go, security-extended) — параллельно с остальными проверками;
2. `sca` (Trivy filesystem, `go.mod`, прямые и транзитивные зависимости) — параллельно;
3. `secrets` (Gitleaks, полная история репозитория) — параллельно;
4. `test` (gofmt, go vet, unit-тесты с `-race` и покрытием) — параллельно;
5. `build` (`needs: [sast, sca, secrets, test]`):
   - multistage-сборка Docker-образа через Buildx;
   - запуск контейнера из собранного образа и E2E-сценарий `scripts/e2e.py`;
   - информационное сканирование образа Trivy;
   - публикация в GHCR только при `push` в `main` с тегами `sha-<short_sha>` и `latest`;
6. `deploy` (`needs: build`, только `push` в `main`, environment `production`):
   - установка Ansible и коллекции `community.docker`;
   - временный inventory и SSH-ключ из GitHub Actions Secrets;
   - запуск `ansible/playbook.yml`, проверка `/ping`;
   - E2E-проверка развёрнутого приложения через SSH-туннель;
   - повторный запуск playbook и проверка `changed=0` (идемпотентность).

Почему порядок соответствует жизненному циклу: сначала статический анализ,
проверка зависимостей, поиск секретов и unit-тесты; затем сборка артефакта и
проверка полезного сценария на реальном образе; публикация только проверенного
образа из релизной ветки; затем развёртывание именно опубликованной версии и
контрольная проверка на сервере. При ошибке любого этапа зависимые jobs не
запускаются.

На `dev` и pull request выполняются все проверки, сборка и E2E, но публикация и
деплой не выполняются.

## 3. Проверки безопасности и тесты

- SAST: CodeQL (`sast`), результаты в GitHub Security → Code scanning.
- SCA: Trivy filesystem (`sca`), SARIF в Code scanning и artifact `trivy-fs-report`.
- Поиск секретов: Gitleaks (`secrets`), SARIF в Code scanning и artifact `gitleaks-report`.
- Дополнительно: Trivy image scan в workflow; Hadolint и Ansible syntax check выполнены локально.
- Unit-тесты: `go test -race -shuffle=on -count=1 -covermode=atomic`; отчеты
  `unit-tests.log`, `coverage.out`, `coverage-summary.txt` в artifact `unit-test-reports`.
- E2E: `scripts/e2e.py` проверяет `GET /ping`, `GET /health`, `GET /api/v1`,
  создание вида, регистрацию образца, обновление статуса, добавление и чтение
  наблюдений, ошибку валидации 400 и удаление; отчет `e2e-report.txt` в artifact.
- Интеграционные тесты с внешней БД не требуются, так как БД заменена заглушкой
  без внешнего соединения (при этом есть тест жизненного цикла HTTP/HTTPS и
  E2E-проверка контейнера).

## 4. Docker и Registry

- Dockerfile: multistage (`golang:1.27-alpine` → `alpine:3`), финальный образ без
  Go-тулчейна и исходников, запуск от `nobody`, `EXPOSE 8080 8443`, `HEALTHCHECK`.
- Registry: GHCR.
- Образ: `ghcr.io/lekko8/plant:sha-<short_sha>` (основной версионный тег),
  дополнительно `ghcr.io/lekko8/plant:latest` для `main`.
- Локальная проверка:

```bash
docker build --build-arg VERSION=local -t ghcr.io/lekko8/plant:local .
docker run --rm -p 8080:8080 ghcr.io/lekko8/plant:local
curl -s http://127.0.0.1:8080/api/v1
```

## 5. Деплой через Ansible

- Playbook: `ansible/playbook.yml`; compose-шаблон: `ansible/templates/compose.yml.j2`.
- Inventory-шаблон без секретов: `ansible/inventory.example.ini`.
- Секреты GitHub Actions: `SSH_HOST`, `SSH_USER`, `SSH_PRIVATE_KEY`;
  опционально `SSH_PORT`, `SSH_KNOWN_HOSTS`.
- Целевой сервер: `deploy_02@185.171.80.79`, каталог `/opt/apps/lekko8`,
  compose-проект `lekko8`, сервис `lekko8-app`, домен `lekko8.ydf-studio.com`,
  Docker-сеть `proxy`, внутренний порт `8080`, без публикации `ports`.
- Playbook идемпотентен: `docker login` выполняется с `changed_when: false`,
  `compose.yml` рендерится шаблоном без изменений при том же теге, команда
  `docker compose up -d` отмечает changed только при `Created/Recreated/Started`;
  проверка `/ping` внутри контейнера использует `changed_when: false`.
- Повторный запуск в workflow проверяется по `changed=0` в `ansible-rerun.log`.

## 6. Подтверждение выполнения (заполнить после запуска)

- Ссылка на успешный запуск workflow: `<ссылка>`
- Тег опубликованного образа: `<ghcr.io/lekko8/plant:sha-...>`
- Результаты CodeQL / Trivy / Gitleaks: `<ссылки/скриншоты>`
- Домен приложения: `https://lekko8.ydf-studio.com`
- Скриншот или вывод контрольного HTTP-запроса после деплоя: `<вставить>`
- Вывод повторного запуска Ansible (`changed=0`): `<вставить>`
- Сложности: `<кратко описать, если были>`
