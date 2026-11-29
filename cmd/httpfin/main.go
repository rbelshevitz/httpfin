package main

import (
	"context"
	"crypto/tls"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"httpfin/internal/demo"
	"httpfin/internal/diagnostic"
	"httpfin/internal/fingerprint"
	"httpfin/internal/ingest"
	"httpfin/internal/model"
	"httpfin/internal/tlsinspect"
)

func main() {
	config := parseConfig()
	// Demo data is opt-in. A production collector must never present synthetic
	// observations as if they came from the edge.
	var initial []model.Connection
	if config.demo {
		initial = demo.Connections()
	}
	store := model.NewStore(initial)
	diagnosticTracker := diagnostic.NewTracker()
	ingestCounters := ingest.NewCounters()
	nginxEventHandler := func(c model.Connection) {
		c.DetectedProfile = fingerprint.ProfileFromUA(c.UserAgent)
		device := fingerprint.DeviceFromSignals(c.UserAgent, c.Headers)
		c.DeviceClass = device.Class
		c.Platform = device.Platform
		c.DeviceSignal = device.Signal
		c.DeviceConfidence = device.Confidence
		diagnosticTracker.Apply(&c)
		store.Add(c)
	}
	stopIngest, ingestHealthy, err := ingest.StartUnixDatagramWithCounters(config.socket, store, nginxEventHandler, ingestCounters)
	if err != nil {
		log.Printf("cannot start ingest: %v", err)
		return
	}
	defer stopIngest()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/connections", connectionsHandler(store))
	mux.HandleFunc("/api/connections/", connectionHandler(store))
	mux.HandleFunc("/api/report", reportHandler(store))
	mux.HandleFunc("/api/report.html", htmlReportHandler(store))
	mux.HandleFunc("/events", eventsHandler(store))
	mux.HandleFunc("/api/snapshot", snapshotHandler(store))
	mux.HandleFunc("/report", htmlReportHandler(store))
	mux.HandleFunc("/report/material-symbols.woff2", materialSymbolsHandler)
	mux.HandleFunc("/healthz", healthHandler(ingestHealthy))
	mux.HandleFunc("/api/ingest", accessLogIngestHandler(nginxEventHandler, ingestHealthy, ingestCounters))
	if config.testEndpoint {
		mux.HandleFunc("/__httpfin_test/unauthorized", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
	}
	mux.Handle("/", webHandler(store))
	protected := dashboardAuth(mux, config.authUser, config.authPassword)
	if config.authUser != "" || config.authPassword != "" {
		log.Printf("dashboard authentication enabled")
	}

	// The collector API is intended to be reached through Nginx or a private
	// control plane. Bind loopback by default; explicitly opt into a wider bind.
	addr := config.addr
	log.Printf("httpfin inspector listening on http://%s", addr)
	errCh := make(chan error, 2)
	plainServer := &http.Server{
		Addr:              addr,
		Handler:           requestLogger(protected, store, diagnosticTracker),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// The dashboard SSE stream is intentionally long-lived. Per-client
		// delivery is bounded in Store, so a slow browser cannot block ingest.
		WriteTimeout:   0,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 64 << 10,
	}
	go func() { errCh <- plainServer.ListenAndServe() }()
	var tlsServer *http.Server
	var tlsListener net.Listener
	if config.tlsCert != "" && config.tlsKey != "" {
		cert, key := config.tlsCert, config.tlsKey
		observer := tlsinspect.NewObserver()
		tlsConfig, err := tlsinspect.Config(cert, key, observer)
		if err != nil {
			log.Printf("TLS disabled: cannot load certificate: %v", err)
		} else {
			tlsAddr := config.tlsAddr
			log.Printf("httpfin inspector listening on https://%s (SNI + ALPN capture enabled)", tlsAddr)
			tlsServer = &http.Server{
				Addr:              tlsAddr,
				Handler:           NewTLSHandler(protected, store, observer, diagnosticTracker),
				TLSConfig:         tlsConfig,
				ReadHeaderTimeout: 5 * time.Second,
				ReadTimeout:       15 * time.Second,
				WriteTimeout:      0,
				IdleTimeout:       60 * time.Second,
				MaxHeaderBytes:    64 << 10,
			}
			tlsListener, err = tls.Listen("tcp", tlsAddr, tlsConfig)
			if err != nil {
				log.Printf("TLS listener failed: %v", err)
				tlsServer = nil
			} else {
				go func() { errCh <- tlsServer.Serve(tlsListener) }()
			}
		}
	} else {
		log.Printf("TLS disabled: set httpfin_tls_cert and httpfin_tls_key to enable HTTPS/SNI capture")
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	select {
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server stopped: %v", err)
		}
	case sig := <-signals:
		log.Printf("received %s, shutting down", sig)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = plainServer.Shutdown(ctx)
	if tlsServer != nil {
		_ = tlsServer.Shutdown(ctx)
	}
	if tlsListener != nil {
		_ = tlsListener.Close()
	}
}

type config struct {
	addr         string
	tlsAddr      string
	tlsCert      string
	tlsKey       string
	socket       string
	authUser     string
	authPassword string
	demo         bool
	testEndpoint bool
}

func parseConfig() config {
	var (
		addr         = flag.String("addr", "", "HTTP address (env: httpfin_addr)")
		tlsAddr      = flag.String("tls-addr", "", "HTTPS address (env: httpfin_tls_addr)")
		tlsCert      = flag.String("tls-cert", "", "TLS certificate path (env: httpfin_tls_cert)")
		tlsKey       = flag.String("tls-key", "", "TLS private key path (env: httpfin_tls_key)")
		socket       = flag.String("socket", "", "Nginx Unix datagram socket (env: httpfin_socket)")
		authUser     = flag.String("auth-user", "", "dashboard username (env: httpfin_auth_user)")
		authPassword = flag.String("auth-password", "", "dashboard password (env: httpfin_auth_password)")
		demo         = flag.Bool("demo", false, "load synthetic demo observations (env: httpfin_demo=1)")
		testEndpoint = flag.Bool("test-endpoint", false, "enable the test-only endpoint (env: httpfin_test_endpoint=1)")
	)
	flag.Parse()
	return config{
		addr:         valueOrFlag(*addr, "httpfin_addr", "127.0.0.1:8080"),
		tlsAddr:      valueOrFlag(*tlsAddr, "httpfin_tls_addr", ":8443"),
		tlsCert:      valueOrFlag(*tlsCert, "httpfin_tls_cert", ""),
		tlsKey:       valueOrFlag(*tlsKey, "httpfin_tls_key", ""),
		socket:       valueOrFlag(*socket, "httpfin_socket", ""),
		authUser:     valueOrFlag(*authUser, "httpfin_auth_user", ""),
		authPassword: valueOrFlag(*authPassword, "httpfin_auth_password", ""),
		demo:         *demo || envBool("httpfin_demo"),
		testEndpoint: *testEndpoint || envBool("httpfin_test_endpoint"),
	}
}

func valueOrFlag(flagValue, envName, fallback string) string {
	if flagValue != "" {
		return flagValue
	}
	if value := os.Getenv(envName); value != "" {
		return value
	}
	return fallback
}

func envBool(name string) bool {
	switch os.Getenv(name) {
	case "1", "true", "TRUE", "yes", "on":
		return true
	default:
		return false
	}
}
