#!/usr/bin/env python3
"""Сквозной E2E-сценарий онлайн-гербария через публичное HTTP API.

Скрипт не использует сторонние зависимости и проверяет полезный пользовательский
сценарий: добавление вида, регистрация образца, наблюдение и валидацию ошибок.
"""

import json
import sys
import time
import urllib.error
import urllib.request

BASE_URL = sys.argv[1].rstrip("/") if len(sys.argv) > 1 else "http://127.0.0.1:8080"


def request(method, path, payload=None, expected_status=200):
    data = None
    headers = {"Accept": "application/json"}
    if payload is not None:
        data = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(BASE_URL + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:
            status = resp.status
            content_type = resp.headers.get("Content-Type", "")
            raw = resp.read().decode("utf-8")
    except urllib.error.HTTPError as err:
        status = err.code
        content_type = err.headers.get("Content-Type", "")
        raw = err.read().decode("utf-8")

    body = {}
    if raw and content_type.startswith("application/json"):
        body = json.loads(raw)

    if status != expected_status:
        raise AssertionError(f"{method} {path}: статус {status}, ожидался {expected_status}; тело={raw}")
    return body


def assert_processed(body, method, path):
    assert body.get("status") == "ok", f"{method} {path}: status={body.get('status')}"
    assert body.get("accepted") is True, f"{method} {path}: accepted != true"
    assert body.get("processed") is True, f"{method} {path}: processed != true"
    assert "принят и обработан" in body.get("message", ""), f"{method} {path}: message={body.get('message')}"
    req = body.get("request", {})
    assert req.get("method") == method and req.get("path") == path, f"request={req}"
    assert req.get("request_id"), "request_id пустой"


def wait_ready(timeout=120):
    deadline = time.time() + timeout
    last_error = None
    while time.time() < deadline:
        try:
            body = request("GET", "/ping")
            if body.get("status") == "ok":
                return
        except Exception as err:  # noqa: BLE001 - ждём, пока контейнер поднимется
            last_error = err
        time.sleep(1)
    raise RuntimeError(f"сервис не поднялся за {timeout}с: {last_error}")


def main():
    wait_ready()
    print(f"[PASS] GET /ping ({BASE_URL})")

    health = request("GET", "/health")
    assert health.get("status") == "ok" and health.get("database") == "stub", health
    print("[PASS] GET /health: приложение готово, БД в режиме заглушки")

    api_info = request("GET", "/api/v1")
    assert_processed(api_info, "GET", "/api/v1")
    endpoints = api_info["data"]["endpoints"]
    assert any(e["method"] == "POST" and e["path"] == "/api/v1/specimens" for e in endpoints)
    print(f"[PASS] GET /api/v1: описано {len(endpoints)} ручек")

    species_body = request(
        "POST",
        "/api/v1/species",
        {"latin_name": "Betula pendula", "family": "Betulaceae", "common_name": "Берёза повислая"},
    )
    assert_processed(species_body, "POST", "/api/v1/species")
    species_id = species_body["data"].get("id", "")
    assert species_id.startswith("sp_"), species_body
    assert species_body["data"]["latin_name"] == "Betula pendula"
    assert species_body["data"]["persisted"] is False
    print(f"[PASS] POST /api/v1/species: создан демо-вид {species_id}")

    species_list = request("GET", "/api/v1/species?q=Betula")
    assert_processed(species_list, "GET", "/api/v1/species")
    assert species_list["data"]["filters"]["q"] == "Betula"
    print("[PASS] GET /api/v1/species: запрос списка обработан")

    specimen_body = request(
        "POST",
        "/api/v1/specimens",
        {
            "species_id": species_id,
            "collector": "И. Иванов",
            "location": "Лесопарк, квартал 12",
            "collected_at": "2026-06-01",
        },
    )
    assert_processed(specimen_body, "POST", "/api/v1/specimens")
    specimen_id = specimen_body["data"].get("id", "")
    assert specimen_id.startswith("spec_"), specimen_body
    assert specimen_body["data"]["collector"] == "И. Иванов"
    assert specimen_body["data"]["status"] == "draft"
    print(f"[PASS] POST /api/v1/specimens: зарегистрирован образец {specimen_id}")

    updated = request("PATCH", f"/api/v1/specimens/{specimen_id}", {"status": "identified"})
    assert_processed(updated, "PATCH", f"/api/v1/specimens/{specimen_id}")
    assert updated["data"]["status"] == "identified"
    print("[PASS] PATCH /api/v1/specimens/{id}: статус образца обновлён")

    observation = request(
        "POST",
        f"/api/v1/specimens/{specimen_id}/observations",
        {"author": "П. Петров", "note": "Листья с характерным опушением", "observed_at": "2026-06-02"},
    )
    assert_processed(observation, "POST", f"/api/v1/specimens/{specimen_id}/observations")
    obs_id = observation["data"].get("id", "")
    assert obs_id.startswith("obs_"), observation
    assert observation["data"]["specimen_id"] == specimen_id
    print(f"[PASS] POST /api/v1/specimens/{{id}}/observations: добавлено наблюдение {obs_id}")

    obs_list = request("GET", f"/api/v1/specimens/{specimen_id}/observations")
    assert_processed(obs_list, "GET", f"/api/v1/specimens/{specimen_id}/observations")
    assert obs_list["data"]["specimen_id"] == specimen_id
    print("[PASS] GET /api/v1/specimens/{id}/observations: список наблюдений получен")

    invalid = request(
        "POST",
        "/api/v1/specimens",
        {"species_id": species_id},
        expected_status=400,
    )
    assert invalid.get("status") == "error", invalid
    assert invalid.get("accepted") is False and invalid.get("processed") is False, invalid
    assert "collector" in invalid.get("error", ""), invalid
    print("[PASS] POST /api/v1/specimens без collector: получена ожидаемая ошибка 400")

    deleted = request("DELETE", f"/api/v1/specimens/{specimen_id}")
    assert_processed(deleted, "DELETE", f"/api/v1/specimens/{specimen_id}")
    print("[PASS] DELETE /api/v1/specimens/{id}: запрос обработан")

    print("E2E SCENARIO PASSED")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:  # noqa: BLE001
        print(f"[FAIL] {exc}", file=sys.stderr)
        sys.exit(1)
