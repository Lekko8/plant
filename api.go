package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/render"
)

const maxBodyBytes = 1 << 20 // 1 MiB

type requestInfo struct {
	Method    string `json:"method"`
	Path      string `json:"path"`
	RequestID string `json:"request_id"`
}

type apiEnvelope struct {
	Status    string      `json:"status"`
	Accepted  bool        `json:"accepted"`
	Processed bool        `json:"processed"`
	Message   string      `json:"message"`
	Request   requestInfo `json:"request"`
	Data      any         `json:"data,omitempty"`
	Error     string      `json:"error,omitempty"`
}

func newRequestInfo(r *http.Request) requestInfo {
	return requestInfo{
		Method:    r.Method,
		Path:      r.URL.Path,
		RequestID: middleware.GetReqID(r.Context()),
	}
}

func respondProcessed(w http.ResponseWriter, r *http.Request, data any) {
	info := newRequestInfo(r)
	render.JSON(w, r, apiEnvelope{
		Status:    "ok",
		Accepted:  true,
		Processed: true,
		Message:   fmt.Sprintf("Запрос %s %s принят и обработан (демо-режим, БД-заглушка)", info.Method, info.Path),
		Request:   info,
		Data:      data,
	})
}

func respondError(w http.ResponseWriter, r *http.Request, status int, message string) {
	info := newRequestInfo(r)
	render.Status(r, status)
	render.JSON(w, r, apiEnvelope{
		Status:    "error",
		Accepted:  false,
		Processed: false,
		Message:   fmt.Sprintf("Запрос %s %s отклонён: %s", info.Method, info.Path, message),
		Request:   info,
		Error:     message,
	})
}

func rootHandler(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, map[string]any{
		"service":  "online-herbarium-demo",
		"version":  version,
		"status":   "ok",
		"demo":     true,
		"database": "stub",
		"api":      "/api/v1",
	})
}

func pingHandler(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, map[string]string{"status": "ok"})
}

func healthHandler(db *databaseStub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			render.Status(r, http.StatusServiceUnavailable)
			render.JSON(w, r, map[string]string{"status": "error", "database": "stub", "error": err.Error()})
			return
		}
		render.JSON(w, r, map[string]string{"status": "ok", "database": "stub", "version": version})
	}
}

func registerAPI(r chi.Router) {
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/", apiInfoHandler)
		r.Get("/stats", statsHandler)

		r.Get("/species", listSpeciesHandler)
		r.Post("/species", createSpeciesHandler)
		r.Get("/species/{id}", getSpeciesHandler)
		r.Patch("/species/{id}", updateSpeciesHandler)
		r.Delete("/species/{id}", deleteSpeciesHandler)

		r.Get("/specimens", listSpecimensHandler)
		r.Post("/specimens", createSpecimenHandler)
		r.Get("/specimens/{id}", getSpecimenHandler)
		r.Patch("/specimens/{id}", updateSpecimenHandler)
		r.Delete("/specimens/{id}", deleteSpecimenHandler)

		r.Get("/specimens/{id}/observations", listObservationsHandler)
		r.Post("/specimens/{id}/observations", createObservationHandler)
		r.Get("/specimens/{id}/observations/{obsID}", getObservationHandler)
	})
}

func apiInfoHandler(w http.ResponseWriter, r *http.Request) {
	respondProcessed(w, r, map[string]any{
		"name": "Online Herbarium API (demo)",
		"mode": "stub",
		"endpoints": []map[string]string{
			{"method": "GET",
				"path":        "/ping",
				"description": "Проверка доступности сервиса"},
			{"method": "GET",
				"path":        "/health",
				"description": "Проверка сервиса и заглушки БД"},
			{"method": "GET",
				"path":        "/api/v1",
				"description": "Описание API"},
			{"method": "GET",
				"path":        "/api/v1/stats",
				"description": "Сводная статистика гербария (заглушка)"},
			{"method": "GET",
				"path":        "/api/v1/species",
				"description": "Список видов растений"},
			{"method": "POST",
				"path":        "/api/v1/species",
				"description": "Добавить вид растения"},
			{"method": "GET",
				"path":        "/api/v1/species/{id}",
				"description": "Карточка вида"},
			{"method": "PATCH",
				"path":        "/api/v1/species/{id}",
				"description": "Обновить вид"},
			{"method": "DELETE",
				"path":        "/api/v1/species/{id}",
				"description": "Удалить вид"},
			{"method": "GET",
				"path":        "/api/v1/specimens",
				"description": "Список гербарных образцов"},
			{"method": "POST",
				"path":        "/api/v1/specimens",
				"description": "Зарегистрировать гербарный образец"},
			{"method": "GET",
				"path":        "/api/v1/specimens/{id}",
				"description": "Карточка образца"},
			{"method": "PATCH",
				"path":        "/api/v1/specimens/{id}",
				"description": "Обновить образец"},
			{"method": "DELETE",
				"path":        "/api/v1/specimens/{id}",
				"description": "Удалить образец"},
			{"method": "GET",
				"path":        "/api/v1/specimens/{id}/observations",
				"description": "Наблюдения по образцу"},
			{"method": "POST",
				"path":        "/api/v1/specimens/{id}/observations",
				"description": "Добавить наблюдение к образцу"},
			{"method": "GET",
				"path":        "/api/v1/specimens/{id}/observations/{obsID}",
				"description": "Карточка наблюдения"},
		},
	})
}

func statsHandler(w http.ResponseWriter, r *http.Request) {
	respondProcessed(w, r, map[string]any{
		"species":      0,
		"specimens":    0,
		"observations": 0,
		"stub":         true,
		"persisted":    false,
		"note":         "База данных не подключена, статистика демонстрационная",
	})
}

func listSpeciesHandler(w http.ResponseWriter, r *http.Request) {
	respondProcessed(w, r, map[string]any{
		"items":     []any{},
		"total":     0,
		"filters":   map[string]string{"q": r.URL.Query().Get("q")},
		"stub":      true,
		"persisted": false,
		"note":      "Список пуст: используется заглушка БД без хранения",
	})
}

func createSpeciesHandler(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeJSONBody(w, r)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := requireString(payload, "latin_name"); err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	data := copyPayload(payload)
	data["id"] = newDemoID("sp")
	data["stub"] = true
	data["persisted"] = false
	respondProcessed(w, r, data)
}

func getSpeciesHandler(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	respondProcessed(w, r, map[string]any{
		"id":        id,
		"found":     false,
		"stub":      true,
		"persisted": false,
		"note":      "Чтение выполнено заглушкой БД без обращения к хранилищу",
	})
}

func updateSpeciesHandler(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeJSONBody(w, r)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if len(payload) == 0 {
		respondError(w, r, http.StatusBadRequest, "тело запроса не должно быть пустым")
		return
	}
	if v, ok := payload["latin_name"]; ok {
		if s, _ := v.(string); strings.TrimSpace(s) == "" {
			respondError(w, r, http.StatusBadRequest, "поле latin_name должно быть непустой строкой")
			return
		}
	}
	data := copyPayload(payload)
	data["id"] = chi.URLParam(r, "id")
	data["stub"] = true
	data["persisted"] = false
	respondProcessed(w, r, data)
}

func deleteSpeciesHandler(w http.ResponseWriter, r *http.Request) {
	respondProcessed(w, r, map[string]any{
		"id":        chi.URLParam(r, "id"),
		"deleted":   false,
		"stub":      true,
		"persisted": false,
		"note":      "Удаление имитировано заглушкой и не изменяет данные",
	})
}

func listSpecimensHandler(w http.ResponseWriter, r *http.Request) {
	respondProcessed(w, r, map[string]any{
		"items": []any{},
		"total": 0,
		"filters": map[string]string{
			"species_id": r.URL.Query().Get("species_id"),
			"status":     r.URL.Query().Get("status"),
			"q":          r.URL.Query().Get("q"),
		},
		"stub":      true,
		"persisted": false,
		"note":      "Список пуст: используется заглушка БД без хранения",
	})
}

func createSpecimenHandler(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeJSONBody(w, r)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := requireString(payload, "species_id"); err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := requireString(payload, "collector"); err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	data := copyPayload(payload)
	data["id"] = newDemoID("spec")
	if _, ok := data["status"]; !ok {
		data["status"] = "draft"
	}
	data["stub"] = true
	data["persisted"] = false
	respondProcessed(w, r, data)
}

func getSpecimenHandler(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	respondProcessed(w, r, map[string]any{
		"id":        id,
		"found":     false,
		"stub":      true,
		"persisted": false,
		"note":      "Чтение выполнено заглушкой БД без обращения к хранилищу",
	})
}

func updateSpecimenHandler(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeJSONBody(w, r)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if len(payload) == 0 {
		respondError(w, r, http.StatusBadRequest, "тело запроса не должно быть пустым")
		return
	}
	data := copyPayload(payload)
	data["id"] = chi.URLParam(r, "id")
	data["stub"] = true
	data["persisted"] = false
	respondProcessed(w, r, data)
}

func deleteSpecimenHandler(w http.ResponseWriter, r *http.Request) {
	respondProcessed(w, r, map[string]any{
		"id":        chi.URLParam(r, "id"),
		"deleted":   false,
		"stub":      true,
		"persisted": false,
		"note":      "Удаление имитировано заглушкой и не изменяет данные",
	})
}

func listObservationsHandler(w http.ResponseWriter, r *http.Request) {
	respondProcessed(w, r, map[string]any{
		"specimen_id": chi.URLParam(r, "id"),
		"items":       []any{},
		"total":       0,
		"stub":        true,
		"persisted":   false,
		"note":        "Список пуст: используется заглушка БД без хранения",
	})
}

func createObservationHandler(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeJSONBody(w, r)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := requireString(payload, "author"); err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := requireString(payload, "note"); err != nil {
		respondError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	data := copyPayload(payload)
	data["id"] = newDemoID("obs")
	data["specimen_id"] = chi.URLParam(r, "id")
	data["stub"] = true
	data["persisted"] = false
	respondProcessed(w, r, data)
}

func getObservationHandler(w http.ResponseWriter, r *http.Request) {
	respondProcessed(w, r, map[string]any{
		"id":          chi.URLParam(r, "obsID"),
		"specimen_id": chi.URLParam(r, "id"),
		"found":       false,
		"stub":        true,
		"persisted":   false,
		"note":        "Чтение выполнено заглушкой БД без обращения к хранилищу",
	})
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request) (map[string]any, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	var payload map[string]any
	if err := dec.Decode(&payload); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("ожидается JSON-объект в теле запроса")
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, fmt.Errorf("тело запроса превышает %d байт", maxBodyBytes)
		}
		return nil, errors.New("некорректный JSON в теле запроса")
	}
	if payload == nil {
		return nil, errors.New("ожидается JSON-объект в теле запроса")
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("в теле запроса должен быть ровно один JSON-объект")
	}
	return payload, nil
}

func requireString(payload map[string]any, field string) (string, error) {
	raw, ok := payload[field]
	if !ok {
		return "", fmt.Errorf("обязательное поле %q не передано", field)
	}
	value, ok := raw.(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("поле %q должно быть непустой строкой", field)
	}
	return strings.TrimSpace(value), nil
}

func copyPayload(payload map[string]any) map[string]any {
	result := make(map[string]any, len(payload)+3)
	for k, v := range payload {
		result[k] = v
	}
	return result
}

func newDemoID(prefix string) string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return prefix + "_" + hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
}
