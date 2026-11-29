package main

import (
	"bytes"
	"encoding/json"
	"httpfin/internal/diagnostic"
	"httpfin/internal/ingest"
	"httpfin/internal/model"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccessLogIngestHandlerAcceptsNDJSON(t *testing.T) {
	var got []model.Connection
	handler := accessLogIngestHandler(func(c model.Connection) { got = append(got, c) }, func() bool { return true }, ingest.NewCounters())
	body := bytes.NewBufferString(`{"time":"2026-11-29T12:04:05Z","remote_addr":"203.0.113.8","request_id":"one","method":"GET","uri":"/v1/orders","host":"api.test","status":200}` + "\n" + `{"time":"2026-11-29T12:04:06Z","remote_addr":"203.0.113.9","request_id":"two","method":"GET","uri":"/v1/orders","host":"api.test","status":200}` + "\n")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/api/ingest", body))
	if res.Code != http.StatusOK || len(got) != 2 || got[1].RequestID != "two" {
		t.Fatalf("status=%d events=%#v body=%s", res.Code, got, res.Body.String())
	}
}

func TestRequestLoggerCapturesSafeHeadersAndDiff(t *testing.T) {
	store := model.NewStore(nil)
	tracker := diagnostic.NewTracker()
	handler := requestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), store, tracker)
	for _, auth := range []string{"Bearer one", ""} {
		req := httptest.NewRequest(http.MethodGet, "http://api.test/v1", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		req.Header.Set("X-Request-Id", "req-1")
		req.RemoteAddr = "203.0.113.1:1234"
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
	}
	rows := store.List()
	if len(rows) != 2 || rows[1].Headers["authorization"] != "[present]" {
		t.Fatalf("unexpected observations: %#v", rows)
	}
	if len(rows[0].Diff) != 1 || rows[0].Diff[0].Field != "headers.authorization" || rows[0].Diff[0].Kind != "missing" {
		t.Fatalf("unexpected second-request diff: %#v", rows[0].Diff)
	}
}

func TestRequestLoggerKeepsFirstResponseStatus(t *testing.T) {
	store := model.NewStore(nil)
	handler := requestLogger(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		w.WriteHeader(http.StatusBadGateway)
	}), store, diagnostic.NewTracker())

	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "http://api.test/v1", nil))
	rows := store.List()
	if res.Code != http.StatusNoContent || len(rows) != 1 || rows[0].Status != http.StatusNoContent {
		t.Fatalf("status=%d rows=%#v", res.Code, rows)
	}
}

func TestConnectionHandlerReturnsSelectedObservation(t *testing.T) {
	store := model.NewStore([]model.Connection{{ID: "req-17", ClientIP: "203.0.113.8", ServiceName: "orders-api", UpstreamStatus: 502}})
	handler := connectionHandler(store)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/connections/req-17", nil))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"service_name":"orders-api"`) {
		t.Fatalf("unexpected response: %d %s", res.Code, res.Body.String())
	}
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/connections/missing", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing observation status = %d", missing.Code)
	}
}

func TestDashboardAuthProtectsInspectorButNotHealth(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := dashboardAuth(inner, "operator", "correct horse")

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/connections", nil))
	if unauthorized.Code != http.StatusUnauthorized || unauthorized.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("unexpected unauthorized response: %d %v", unauthorized.Code, unauthorized.Header())
	}

	wrong := httptest.NewRecorder()
	wrongReq := httptest.NewRequest(http.MethodGet, "/report", nil)
	wrongReq.SetBasicAuth("operator", "wrong")
	handler.ServeHTTP(wrong, wrongReq)
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong credentials returned %d", wrong.Code)
	}

	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusNoContent {
		t.Fatalf("healthcheck returned %d", health.Code)
	}

	authorized := httptest.NewRecorder()
	authorizedReq := httptest.NewRequest(http.MethodGet, "/api/connections", nil)
	authorizedReq.SetBasicAuth("operator", "correct horse")
	handler.ServeHTTP(authorized, authorizedReq)
	if authorized.Code != http.StatusNoContent {
		t.Fatalf("correct credentials returned %d", authorized.Code)
	}
}

func TestIngestStatsHandler(t *testing.T) {
	counters := ingest.NewCounters()
	stop, healthy, err := ingest.StartUnixDatagramWithCounters("", nil, nil, counters)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	// Exercise the public JSON shape without depending on a socket in this
	// handler-level test.
	req := httptest.NewRequest(http.MethodGet, "/api/ingest", nil)
	res := httptest.NewRecorder()
	ingestStatsHandler(healthy, counters).ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	var got struct {
		Status  string                 `json:"status"`
		Healthy bool                   `json:"healthy"`
		Events  ingest.CounterSnapshot `json:"events"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "ok" || !got.Healthy || got.Events != (ingest.CounterSnapshot{}) {
		t.Fatalf("unexpected response: %+v", got)
	}
}

func TestIngestStatsHandlerReturnsUnavailable(t *testing.T) {
	res := httptest.NewRecorder()
	ingestStatsHandler(func() bool { return false }, ingest.NewCounters()).ServeHTTP(
		res, httptest.NewRequest(http.MethodGet, "/api/ingest", nil),
	)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", res.Code)
	}
}
