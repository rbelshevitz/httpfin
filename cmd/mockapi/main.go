package main

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	addr := os.Getenv("MOCKAPI_ADDR")
	if addr == "" {
		addr = "127.0.0.1:9000"
	}
	log.Printf("httpfin mock API listening on http://%s", addr)
	if err := http.ListenAndServe(addr, newMux()); err != nil {
		log.Fatal(err)
	}
}

func newMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/app/api/catalog", jsonHandler(http.StatusOK, map[string]any{
		"service": "httpfin-mock-api",
		"items":   []string{"alpha", "beta", "gamma"},
	}))
	mux.HandleFunc("/app/api/orders", jsonHandler(http.StatusOK, map[string]any{
		"service": "httpfin-mock-api",
		"orders":  []string{"demo-1001", "demo-1002"},
	}))
	mux.HandleFunc("/app/api/slow", slowHandler)
	mux.HandleFunc("/app/api/error", errorHandler)
	mux.HandleFunc("/app/api/rate-limit", jsonHandler(http.StatusTooManyRequests, map[string]any{
		"service": "httpfin-mock-api",
		"error":   "rate limited",
	}))
	mux.HandleFunc("/app/api/large", largeHandler)
	mux.HandleFunc("/app/api/redirect", redirectHandler)
	mux.HandleFunc("/app/api/echo", echoHandler)
	mux.HandleFunc("/app/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonHandler(http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})(w, r)
			return
		}
		jsonHandler(http.StatusUnauthorized, map[string]string{"error": "demo credentials rejected"})(w, r)
	})
	mux.HandleFunc("/app/", jsonHandler(http.StatusNotFound, map[string]string{"error": "mock route not found"}))
	return mux
}

func slowHandler(w http.ResponseWriter, r *http.Request) {
	delay := boundedInt(r.URL.Query(), "delay_ms", 250, 0, 5000)
	status := boundedInt(r.URL.Query(), "status", http.StatusOK, 200, 599)
	timer := time.NewTimer(time.Duration(delay) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		w.Header().Set("Server-Timing", "mock;dur="+strconv.Itoa(delay))
		w.Header().Set("X-Mock-Scenario", "slow")
		jsonHandler(status, map[string]any{"service": "httpfin-mock-api", "delay_ms": delay, "status": status})(w, r)
	case <-r.Context().Done():
		return
	}
}

func errorHandler(w http.ResponseWriter, r *http.Request) {
	status := boundedInt(r.URL.Query(), "status", http.StatusBadGateway, 400, 599)
	w.Header().Set("X-Mock-Scenario", "error")
	jsonHandler(status, map[string]any{"service": "httpfin-mock-api", "error": http.StatusText(status), "status": status})(w, r)
}

func largeHandler(w http.ResponseWriter, r *http.Request) {
	size := boundedInt(r.URL.Query(), "bytes", 4096, 0, 1<<20)
	jsonHandler(http.StatusOK, map[string]any{"service": "httpfin-mock-api", "bytes": size, "payload": strings.Repeat("x", size)})(w, r)
}

func redirectHandler(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("to")
	if len(target) < 1 || target[0] != '/' || (len(target) > 1 && target[1] == '/') {
		target = "/app/api/catalog"
	}
	http.Redirect(w, r, target, http.StatusTemporaryRedirect)
}

func echoHandler(w http.ResponseWriter, r *http.Request) {
	jsonHandler(http.StatusOK, map[string]any{
		"service":         "httpfin-mock-api",
		"method":          r.Method,
		"path":            r.URL.Path,
		"host":            r.Host,
		"user_agent":      r.UserAgent(),
		"request_id":      r.Header.Get("X-Request-ID"),
		"forwarded_for":   r.Header.Get("X-Forwarded-For"),
		"forwarded_proto": r.Header.Get("X-Forwarded-Proto"),
	})(w, r)
}

func boundedInt(values url.Values, name string, fallback, min, max int) int {
	value, err := strconv.Atoi(values.Get(name))
	if err != nil || value < min || value > max {
		return fallback
	}
	return value
}

func jsonHandler(status int, value any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Mock-API", "httpfin")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(value); err != nil {
			log.Printf("mock response: %v", err)
		}
	}
}
