package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func newTestRouter() chi.Router {
	return NewRouter(false, newDatabaseStub(""))
}

func doJSONRequest(t *testing.T, router http.Handler, method, path, body string) (*http.Response, map[string]any) {
	t.Helper()

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	res := rec.Result()
	res.Body.Close()

	var payload map[string]any
	raw := rec.Body.Bytes()
	if len(raw) > 0 && strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("%s %s: ответ не является JSON: %v; body=%s", method, path, err, raw)
		}
	}
	return res, payload
}

func assertProcessed(t *testing.T, res *http.Response, payload map[string]any, method, path string) {
	t.Helper()

	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: status = %d, want 200; payload=%v", method, path, res.StatusCode, payload)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("%s %s: Content-Type = %q, want application/json", method, path, ct)
	}
	if payload["status"] != "ok" || payload["accepted"] != true || payload["processed"] != true {
		t.Errorf("%s %s: неожиданный конверт ответа: %v", method, path, payload)
	}
	message, _ := payload["message"].(string)
	if !strings.Contains(message, method+" "+path) || !strings.Contains(message, "принят и обработан") {
		t.Errorf("%s %s: message = %q", method, path, message)
	}
	reqInfo, ok := payload["request"].(map[string]any)
	if !ok {
		t.Fatalf("%s %s: нет объекта request: %v", method, path, payload)
	}
	if reqInfo["method"] != method || reqInfo["path"] != path || reqInfo["request_id"] == "" {
		t.Errorf("%s %s: request = %v", method, path, reqInfo)
	}
}

func TestRootAndHealthRoutes(t *testing.T) {
	t.Parallel()
	router := newTestRouter()

	tests := []struct {
		path     string
		wantKey  string
		wantVal  string
		wantCode int
	}{
		{path: "/", wantKey: "service", wantVal: "online-herbarium-demo", wantCode: http.StatusOK},
		{path: "/ping", wantKey: "status", wantVal: "ok", wantCode: http.StatusOK},
		{path: "/health", wantKey: "database", wantVal: "stub", wantCode: http.StatusOK},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			res, payload := doJSONRequest(t, router, http.MethodGet, tt.path, "")
			if res.StatusCode != tt.wantCode {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantCode)
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("Content-Type = %q", ct)
			}
			if payload[tt.wantKey] != tt.wantVal {
				t.Errorf("%s = %v, want %q", tt.wantKey, payload[tt.wantKey], tt.wantVal)
			}
		})
	}
}

func TestHerbariumAPIScenario(t *testing.T) {
	t.Parallel()
	router := newTestRouter()

	// 1. Описание API и статистика.
	res, payload := doJSONRequest(t, router, http.MethodGet, "/api/v1", "")
	assertProcessed(t, res, payload, http.MethodGet, "/api/v1")
	endpoints, ok := payload["data"].(map[string]any)["endpoints"].([]any)
	if !ok || len(endpoints) < 10 {
		t.Errorf("описание API должно содержать список ручек, получено: %v", payload["data"])
	}

	res, payload = doJSONRequest(t, router, http.MethodGet, "/api/v1/stats", "")
	assertProcessed(t, res, payload, http.MethodGet, "/api/v1/stats")
	if payload["data"].(map[string]any)["stub"] != true {
		t.Error("stats должен явно сообщать о заглушке")
	}

	// 2. Вид растения: создание, список, карточка, обновление, удаление.
	speciesBody := `{"latin_name":"Betula pendula","family":"Betulaceae","common_name":"Берёза повислая"}`
	res, payload = doJSONRequest(t, router, http.MethodPost, "/api/v1/species", speciesBody)
	assertProcessed(t, res, payload, http.MethodPost, "/api/v1/species")
	speciesData := payload["data"].(map[string]any)
	speciesID, _ := speciesData["id"].(string)
	if !strings.HasPrefix(speciesID, "sp_") {
		t.Errorf("id вида = %q, want prefix sp_", speciesID)
	}
	if speciesData["latin_name"] != "Betula pendula" || speciesData["persisted"] != false {
		t.Errorf("данные вида = %v", speciesData)
	}

	res, payload = doJSONRequest(t, router, http.MethodGet, "/api/v1/species?q=betula", "")
	assertProcessed(t, res, payload, http.MethodGet, "/api/v1/species")
	speciesList := payload["data"].(map[string]any)
	if speciesList["items"] == nil || speciesList["filters"].(map[string]any)["q"] != "betula" {
		t.Errorf("список видов = %v", speciesList)
	}

	res, payload = doJSONRequest(t, router, http.MethodGet, "/api/v1/species/"+speciesID, "")
	assertProcessed(t, res, payload, http.MethodGet, "/api/v1/species/"+speciesID)
	if payload["data"].(map[string]any)["id"] != speciesID {
		t.Errorf("карточка вида = %v", payload["data"])
	}

	res, payload = doJSONRequest(t, router, http.MethodPatch, "/api/v1/species/"+speciesID, `{"description":"Демо-описание"}`)
	assertProcessed(t, res, payload, http.MethodPatch, "/api/v1/species/"+speciesID)
	if payload["data"].(map[string]any)["description"] != "Демо-описание" {
		t.Errorf("обновление вида = %v", payload["data"])
	}

	res, payload = doJSONRequest(t, router, http.MethodDelete, "/api/v1/species/"+speciesID, "")
	assertProcessed(t, res, payload, http.MethodDelete, "/api/v1/species/"+speciesID)

	// 3. Образец: создание, список, карточка, обновление.
	specimenBody := `{"species_id":"` + speciesID + `","collector":"И. Иванов","location":"Лесопарк","status":"collected"}`
	res, payload = doJSONRequest(t, router, http.MethodPost, "/api/v1/specimens", specimenBody)
	assertProcessed(t, res, payload, http.MethodPost, "/api/v1/specimens")
	specimenData := payload["data"].(map[string]any)
	specimenID, _ := specimenData["id"].(string)
	if !strings.HasPrefix(specimenID, "spec_") {
		t.Errorf("id образца = %q, want prefix spec_", specimenID)
	}
	if specimenData["collector"] != "И. Иванов" || specimenData["species_id"] != speciesID {
		t.Errorf("данные образца = %v", specimenData)
	}

	res, payload = doJSONRequest(t, router, http.MethodGet, "/api/v1/specimens?species_id="+speciesID+"&status=collected", "")
	assertProcessed(t, res, payload, http.MethodGet, "/api/v1/specimens")
	filters := payload["data"].(map[string]any)["filters"].(map[string]any)
	if filters["species_id"] != speciesID || filters["status"] != "collected" {
		t.Errorf("фильтры образцов = %v", filters)
	}

	res, payload = doJSONRequest(t, router, http.MethodGet, "/api/v1/specimens/"+specimenID, "")
	assertProcessed(t, res, payload, http.MethodGet, "/api/v1/specimens/"+specimenID)

	res, payload = doJSONRequest(t, router, http.MethodPatch, "/api/v1/specimens/"+specimenID, `{"status":"identified"}`)
	assertProcessed(t, res, payload, http.MethodPatch, "/api/v1/specimens/"+specimenID)
	if payload["data"].(map[string]any)["status"] != "identified" {
		t.Errorf("обновление образца = %v", payload["data"])
	}

	// 4. Наблюдения по образцу.
	obsBody := `{"author":"П. Петров","note":"Листья с характерным опушением","observed_at":"2026-06-01"}`
	res, payload = doJSONRequest(t, router, http.MethodPost, "/api/v1/specimens/"+specimenID+"/observations", obsBody)
	assertProcessed(t, res, payload, http.MethodPost, "/api/v1/specimens/"+specimenID+"/observations")
	obsData := payload["data"].(map[string]any)
	obsID, _ := obsData["id"].(string)
	if !strings.HasPrefix(obsID, "obs_") || obsData["specimen_id"] != specimenID {
		t.Errorf("данные наблюдения = %v", obsData)
	}

	res, payload = doJSONRequest(t, router, http.MethodGet, "/api/v1/specimens/"+specimenID+"/observations", "")
	assertProcessed(t, res, payload, http.MethodGet, "/api/v1/specimens/"+specimenID+"/observations")

	res, payload = doJSONRequest(t, router, http.MethodGet, "/api/v1/specimens/"+specimenID+"/observations/"+obsID, "")
	assertProcessed(t, res, payload, http.MethodGet, "/api/v1/specimens/"+specimenID+"/observations/"+obsID)

	res, payload = doJSONRequest(t, router, http.MethodDelete, "/api/v1/specimens/"+specimenID, "")
	assertProcessed(t, res, payload, http.MethodDelete, "/api/v1/specimens/"+specimenID)
}

func TestAPIValidationAndErrors(t *testing.T) {
	t.Parallel()
	router := newTestRouter()

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{name: "species без тела", method: http.MethodPost, path: "/api/v1/species", wantStatus: http.StatusBadRequest},
		{name: "species битый JSON", method: http.MethodPost, path: "/api/v1/species", body: `{"latin_name":`, wantStatus: http.StatusBadRequest},
		{name: "species пустой объект", method: http.MethodPost, path: "/api/v1/species", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "species пустое имя", method: http.MethodPost, path: "/api/v1/species", body: `{"latin_name":"   "}`, wantStatus: http.StatusBadRequest},
		{name: "species два объекта", method: http.MethodPost, path: "/api/v1/species", body: `{"latin_name":"A"}{"latin_name":"B"}`, wantStatus: http.StatusBadRequest},
		{name: "species null", method: http.MethodPost, path: "/api/v1/species", body: `null`, wantStatus: http.StatusBadRequest},
		{name: "patch species пустой", method: http.MethodPatch, path: "/api/v1/species/sp_1", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "patch species пустое имя", method: http.MethodPatch, path: "/api/v1/species/sp_1", body: `{"latin_name":""}`, wantStatus: http.StatusBadRequest},
		{name: "specimen без species_id", method: http.MethodPost, path: "/api/v1/specimens", body: `{"collector":"A"}`, wantStatus: http.StatusBadRequest},
		{name: "specimen без collector", method: http.MethodPost, path: "/api/v1/specimens", body: `{"species_id":"sp_1"}`, wantStatus: http.StatusBadRequest},
		{name: "patch specimen пустой", method: http.MethodPatch, path: "/api/v1/specimens/spec_1", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "observation без author", method: http.MethodPost, path: "/api/v1/specimens/spec_1/observations", body: `{"note":"x"}`, wantStatus: http.StatusBadRequest},
		{name: "observation без note", method: http.MethodPost, path: "/api/v1/specimens/spec_1/observations", body: `{"author":"x"}`, wantStatus: http.StatusBadRequest},
		{name: "неизвестный путь", method: http.MethodGet, path: "/api/v1/unknown", wantStatus: http.StatusNotFound},
		{name: "метод не разрешён", method: http.MethodPut, path: "/api/v1/species", wantStatus: http.StatusMethodNotAllowed},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res, payload := doJSONRequest(t, router, tt.method, tt.path, tt.body)
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d; payload=%v", res.StatusCode, tt.wantStatus, payload)
			}
			if tt.wantStatus != http.StatusNotFound && tt.wantStatus != http.StatusMethodNotAllowed {
				if payload["status"] != "error" || payload["accepted"] != false || payload["processed"] != false {
					t.Errorf("ошибка должна возвращать error-конверт: %v", payload)
				}
				if payload["error"] == "" || payload["error"] == nil {
					t.Errorf("нет текста ошибки: %v", payload)
				}
			}
		})
	}
}

func TestRequestIDHeader(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	newTestRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))

	if got := rec.Header().Get("X-Request-Id"); got == "" {
		t.Error("X-Request-Id header is empty, middleware.RequestID is not wired")
	}
}

func TestDatabaseStubHasNoEffect(t *testing.T) {
	t.Parallel()

	db := newDatabaseStub("postgres://user:pass@example/db")
	if err := db.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := db.Ping(ctx); err == nil {
		t.Error("Ping отменённого контекста должен вернуть ошибку")
	}

	n, err := db.Exec(context.Background(), "INSERT INTO specimens VALUES (1)")
	if err != nil || n != 0 {
		t.Errorf("Exec = (%d, %v), want (0, nil)", n, err)
	}
	rows, err := db.Query(context.Background(), "SELECT * FROM specimens")
	if err != nil || len(rows) != 0 {
		t.Errorf("Query = (%v, %v), want пустой результат", rows, err)
	}
	if err := db.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestNewDemoID(t *testing.T) {
	t.Parallel()
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		id := newDemoID("sp")
		if !strings.HasPrefix(id, "sp_") {
			t.Fatalf("id = %q, want prefix sp_", id)
		}
		if seen[id] {
			t.Fatalf("дубликат id: %q", id)
		}
		seen[id] = true
	}
}

// TestServeGracefulShutdown проверяет реальный lifecycle:
// listener -> Serve -> отмена ctx -> Shutdown -> порт больше не принимает соединения.
func TestServeGracefulShutdown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") // :0 — свободный порт от ОС
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, newHTTPServer(newTestRouter()), ln)
	}()

	// Без keep-alive, чтобы Shutdown не ждал простаивающие соединения клиента.
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   2 * time.Second,
	}

	baseURL := "http://" + ln.Addr().String()
	waitForServer(t, client, baseURL+"/ping")

	resp, err := client.Get(baseURL + "/ping")
	if err != nil {
		t.Fatalf("GET /ping: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /ping status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve() = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve() did not return after context cancellation")
	}

	if conn, err := net.DialTimeout("tcp", ln.Addr().String(), 100*time.Millisecond); err == nil {
		conn.Close()
		t.Error("listener still accepts connections after shutdown")
	}
}

func TestRunBadAddr(t *testing.T) {
	t.Parallel()

	if err := run(context.Background(), config{httpAddr: "127.0.0.1:not-a-port"}); err == nil {
		t.Fatal("run() = nil, want listen error")
	}
}

// TestRunTLSBadCert проверяет, что при нечитаемом сертификате run()
// не виснет на втором listener'е, а возвращает ошибку.
func TestRunTLSBadCert(t *testing.T) {
	t.Parallel()

	cfg := config{
		httpAddr:  freeAddr(t),
		httpsAddr: freeAddr(t),
		certFile:  filepath.Join(t.TempDir(), "missing-cert.pem"),
		keyFile:   filepath.Join(t.TempDir(), "missing-key.pem"),
	}

	done := make(chan error, 1)
	go func() { done <- run(context.Background(), cfg) }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("run() = nil, want TLS error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() не вернулся: второй listener не был остановлен")
	}
}

// TestRunServesHTTPAndHTTPS — интеграционный тест: оба listener'а реально
// принимают запросы, HTTPS отдаёт тот же роутер, что и HTTP.
func TestRunServesHTTPAndHTTPS(t *testing.T) {
	t.Parallel()

	certFile, keyFile := writeSelfSignedCert(t, t.TempDir())

	cfg := config{
		httpAddr:  freeAddr(t),
		httpsAddr: freeAddr(t),
		certFile:  certFile,
		keyFile:   keyFile,
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg) }()

	httpClient := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   2 * time.Second,
	}
	httpsClient := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			// Сертификат самоподписанный, проверять его в тесте нечем.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		},
		Timeout: 2 * time.Second,
	}

	waitForServer(t, httpClient, "http://"+cfg.httpAddr+"/ping")
	waitForServer(t, httpsClient, "https://"+cfg.httpsAddr+"/ping")

	resp, err := httpsClient.Post("https://"+cfg.httpsAddr+"/api/v1/species", "application/json", bytes.NewBufferString(`{"latin_name":"Quercus robur"}`))
	if err != nil {
		t.Fatalf("POST https /api/v1/species: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if resp.TLS == nil {
		t.Error("соединение не по TLS: resp.TLS == nil")
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `"processed":true`) {
		t.Errorf("ответ по HTTPS не содержит processed=true: %s", body)
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() did not return after context cancellation")
	}
}

// TestACMEChallenge проверяет отдачу файла челленджа Let's Encrypt:
// именно этот путь certbot дергает при выпуске и продлении сертификата.
func TestACMEChallenge(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	const token = "test-token-123"

	if err := os.WriteFile(filepath.Join(dir, token), []byte("challenge-content"), 0o644); err != nil {
		t.Fatalf("write challenge: %v", err)
	}

	rec := httptest.NewRecorder()
	withACME(newTestRouter(), dir).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, acmePathPrefix+token, nil))

	res := rec.Result()
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", res.StatusCode, http.StatusOK)
	}

	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "challenge-content" {
		t.Errorf("body = %q, want %q", body, "challenge-content")
	}
}

// TestACMEDisabled: без ACME_WEBROOT маршрут не регистрируется и путь отдаёт 404.
func TestACMEDisabled(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	withACME(newTestRouter(), "").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, acmePathPrefix+"token", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestLoadConfig(t *testing.T) {
	// t.Setenv несовместим с t.Parallel
	t.Run("defaults", func(t *testing.T) {
		for _, key := range []string{"HTTP_ADDR", "HTTPS_ADDR", "TLS_CERT_FILE", "TLS_KEY_FILE", "ACME_WEBROOT", "DATABASE_URL"} {
			t.Setenv(key, "")
		}

		cfg := loadConfig()
		if cfg.httpAddr != defaultAddr {
			t.Errorf("httpAddr = %q, want %q", cfg.httpAddr, defaultAddr)
		}
		if cfg.httpsAddr != defaultTLSAddr {
			t.Errorf("httpsAddr = %q, want %q", cfg.httpsAddr, defaultTLSAddr)
		}
		if cfg.acmeWebroot != "" {
			t.Errorf("acmeWebroot = %q, want empty", cfg.acmeWebroot)
		}
		if cfg.tlsEnabled() {
			t.Error("tlsEnabled() = true без сертификата")
		}
	})

	t.Run("env overrides", func(t *testing.T) {
		t.Setenv("HTTP_ADDR", ":9088")
		t.Setenv("HTTPS_ADDR", ":9443")
		t.Setenv("TLS_CERT_FILE", "/certs/cert.pem")
		t.Setenv("TLS_KEY_FILE", "/certs/key.pem")
		t.Setenv("ACME_WEBROOT", "/acme")
		t.Setenv("DATABASE_URL", "postgres://stub/db")

		cfg := loadConfig()
		if cfg.httpAddr != ":9088" || cfg.httpsAddr != ":9443" {
			t.Errorf("адреса = %q, %q", cfg.httpAddr, cfg.httpsAddr)
		}
		if cfg.acmeWebroot != "/acme" {
			t.Errorf("acmeWebroot = %q, want %q", cfg.acmeWebroot, "/acme")
		}
		if cfg.databaseURL != "postgres://stub/db" {
			t.Errorf("databaseURL = %q", cfg.databaseURL)
		}
		if !cfg.tlsEnabled() {
			t.Error("tlsEnabled() = false, хотя сертификат и ключ заданы")
		}
	})
}

func TestConfigValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		cfg     config
		wantErr bool
	}{
		{name: "оба пустые", cfg: config{}},
		{name: "оба заданы", cfg: config{certFile: "c.pem", keyFile: "k.pem"}},
		{name: "только сертификат", cfg: config{certFile: "c.pem"}, wantErr: true},
		{name: "только ключ", cfg: config{keyFile: "k.pem"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.cfg.validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("validate() = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestEnvOr(t *testing.T) {
	t.Setenv("PLANT_TEST_ADDR", ":9090") // t.Setenv нельзя сочетать с t.Parallel

	if got := envOr("PLANT_TEST_ADDR", ":8080"); got != ":9090" {
		t.Errorf("envOr(set) = %q, want %q", got, ":9090")
	}
	if got := envOr("PLANT_TEST_UNSET", ":8080"); got != ":8080" {
		t.Errorf("envOr(unset) = %q, want %q", got, ":8080")
	}
}

func waitForServer(t *testing.T, client *http.Client, url string) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server at %s is not ready", url)
}

// freeAddr занимает свободный порт у ОС и сразу освобождает его.
// Небольшая гонка с другими процессами здесь приемлема: тест локальный.
func freeAddr(t *testing.T) string {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	return ln.Addr().String()
}

// writeSelfSignedCert создаёт пару cert/key для тестового HTTPS-listener'а.
func writeSelfSignedCert(t *testing.T, dir string) (certFile, keyFile string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	return certFile, keyFile
}
