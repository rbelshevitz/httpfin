package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMockAPIProvidesTrainingScenarios(t *testing.T) {
	handler := newMux()

	tests := []struct {
		path       string
		status     int
		bodyString string
	}{
		{"/app/api/catalog", http.StatusOK, "httpfin-mock-api"},
		{"/app/api/error?status=503", http.StatusServiceUnavailable, "Service Unavailable"},
		{"/app/api/rate-limit", http.StatusTooManyRequests, "rate limited"},
		{"/app/api/large?bytes=32", http.StatusOK, `"bytes":32`},
		{"/app/api/redirect?to=/app/api/catalog", http.StatusTemporaryRedirect, ""},
		{"/app/missing", http.StatusNotFound, "mock route not found"},
	}
	for _, tc := range tests {
		response, data := serve(handler, http.MethodGet, tc.path, nil)
		if response.StatusCode != tc.status || (tc.bodyString != "" && !strings.Contains(string(data), tc.bodyString)) {
			t.Fatalf("%s: status=%d body=%s", tc.path, response.StatusCode, data)
		}
	}
}

func TestMockAPISlowRouteIsBoundedAndEchoIsSafe(t *testing.T) {
	handler := newMux()
	start := time.Now()
	response, _ := serve(handler, http.MethodGet, "/app/api/slow?delay_ms=20", nil)
	if response.StatusCode != http.StatusOK || time.Since(start) < 20*time.Millisecond {
		t.Fatalf("slow route did not delay: status=%d elapsed=%s", response.StatusCode, time.Since(start))
	}

	req := httptest.NewRequest(http.MethodGet, "/app/api/echo", nil)
	req.Header.Set("User-Agent", "training-client/1")
	req.Header.Set("X-Request-ID", "training-17")
	req.Header.Set("Authorization", "Bearer should-not-be-echoed")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	result := recorder.Result()
	defer result.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(result.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["request_id"] != "training-17" || body["user_agent"] != "training-client/1" {
		t.Fatalf("unexpected echo response: %#v", body)
	}
	if _, ok := body["authorization"]; ok {
		t.Fatal("echo leaked authorization")
	}
}

func serve(handler http.Handler, method, target string, headers http.Header) (*http.Response, []byte) {
	req := httptest.NewRequest(method, target, nil)
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	response := recorder.Result()
	data, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	return response, data
}

func TestMockAPIRejectsExternalRedirectTargets(t *testing.T) {
	response, _ := serve(newMux(), http.MethodGet, "/app/api/redirect?to="+url.QueryEscape("https://example.com"), nil)
	if response.StatusCode != http.StatusTemporaryRedirect || response.Header.Get("Location") != "/app/api/catalog" {
		t.Fatalf("unexpected redirect: status=%d location=%q", response.StatusCode, response.Header.Get("Location"))
	}
}
