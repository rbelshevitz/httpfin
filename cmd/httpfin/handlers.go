package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"httpfin/internal/ingest"
	"httpfin/internal/model"
	"httpfin/internal/report"
	"net/http"
	"strings"
	"time"
)

const (
	maxSSEClients  = 64
	maxSSELifetime = 30 * time.Minute
	maxSSEWrite    = 10 * time.Second
)

var sseSlots = make(chan struct{}, maxSSEClients)

func accessLogIngestHandler(record func(model.Connection), healthy func() bool, counters *ingest.Counters) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			ingestStatsHandler(healthy, counters).ServeHTTP(w, r)
			return
		}
		if record == nil {
			http.Error(w, "ingest unavailable", http.StatusServiceUnavailable)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		scanner := bufio.NewScanner(r.Body)
		scanner.Buffer(make([]byte, 64<<10), 256<<10)
		accepted, rejected := 0, 0
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			if counters != nil {
				counters.Received()
			}
			event, err := ingest.ParseAccessLog([]byte(line))
			if err != nil {
				rejected++
				if counters != nil {
					counters.Dropped()
				}
				continue
			}
			if counters != nil {
				counters.Decoded()
			}
			record(event)
			accepted++
			if counters != nil {
				counters.Stored()
			}
		}
		if err := scanner.Err(); err != nil {
			http.Error(w, "request body too large or unreadable", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if rejected > 0 && accepted == 0 {
			w.WriteHeader(http.StatusBadRequest)
		}
		_ = json.NewEncoder(w).Encode(struct {
			Accepted int `json:"accepted"`
			Rejected int `json:"rejected"`
		}{accepted, rejected})
	}
}

func connectionsHandler(store *model.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, store.List())
	}
}

func connectionHandler(store *model.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/connections/")
		if connection, ok := store.FindByID(id); ok {
			writeJSON(w, connection)
			return
		}
		http.Error(w, "observation not found", http.StatusNotFound)
	}
}
func reportHandler(store *model.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		report.Write(w, store.List())
	}
}
func snapshotHandler(store *model.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, report.BuildSnapshot(store.List(), time.Now()))
	}
}
func htmlReportHandler(store *model.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		report.WriteHTML(w, report.BuildSnapshot(store.List(), time.Now()), false)
	}
}

func materialSymbolsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(report.MaterialSymbolsData())
}

func eventsHandler(store *model.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case sseSlots <- struct{}{}:
			defer func() { <-sseSlots }()
		default:
			http.Error(w, "too many event streams", http.StatusServiceUnavailable)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		stream, cancel := store.Subscribe()
		defer cancel()
		ctx, stop := context.WithTimeout(r.Context(), maxSSELifetime)
		defer stop()
		controller := http.NewResponseController(w)
		write := func(payload string) bool {
			_ = controller.SetWriteDeadline(time.Now().Add(maxSSEWrite))
			_, err := fmt.Fprint(w, payload)
			_ = controller.SetWriteDeadline(time.Time{})
			if err != nil {
				return false
			}
			flusher.Flush()
			return true
		}
		if !write("event: ready\ndata: {}\n\n") {
			return
		}
		heartbeat := time.NewTicker(20 * time.Second)
		defer heartbeat.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case c, ok := <-stream:
				if !ok {
					return
				}
				payload, err := json.Marshal(c)
				if err != nil {
					continue
				}
				if !write(fmt.Sprintf("event: observation\ndata: %s\n\n", payload)) {
					return
				}
			case <-heartbeat.C:
				if !write(": heartbeat\n\n") {
					return
				}
			}
		}
	}
}
func healthHandler(ingestHealthy func() bool) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if ingestHealthy != nil && !ingestHealthy() {
			http.Error(w, "ingest unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func ingestStatsHandler(ingestHealthy func() bool, counters *ingest.Counters) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		status := "ok"
		code := http.StatusOK
		healthy := ingestHealthy == nil || ingestHealthy()
		if !healthy {
			status = "unavailable"
			code = http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(struct {
			Status  string                 `json:"status"`
			Healthy bool                   `json:"healthy"`
			Events  ingest.CounterSnapshot `json:"events"`
		}{status, healthy, counters.Snapshot()})
	}
}
func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
