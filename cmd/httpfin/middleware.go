package main

import (
	"bufio"
	"fmt"
	"httpfin/internal/diagnostic"
	"httpfin/internal/fingerprint"
	"httpfin/internal/model"
	"httpfin/internal/tlsinspect"
	"net"
	"net/http"
	"strings"
	"time"
)

func requestLogger(next http.Handler, store *model.Store, tracker *diagnostic.Tracker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/healthz" || r.URL.Path == "/" || r.URL.Path == "/report" {
			return
		}
		ua := r.UserAgent()
		device := fingerprint.DeviceFromRequest(ua, r.Header)
		c := model.Connection{ID: fmt.Sprintf("http-%d", time.Now().UnixNano()), Timestamp: started.UTC(), ElapsedMS: time.Since(started).Milliseconds(), ClientIP: fingerprint.ClientIP(r), Method: r.Method, URL: r.URL.RequestURI(), Host: r.Host, Status: recorder.status, Bytes: int64(recorder.bytes), UserAgent: ua, Protocol: r.Proto, ObservationPoint: "go-http", SessionID: diagnostic.SessionID(r.Header), DetectedProfile: fingerprint.ProfileFromUA(ua), DeviceClass: device.Class, Platform: device.Platform, DeviceSignal: device.Signal, DeviceConfidence: device.Confidence, UAConsistency: "Unknown", Headers: diagnostic.Headers(r.Header)}
		tracker.Apply(&c)
		store.Add(c)
	})
}

// NewTLSHandler is the integration point for an HTTPS listener that terminates TLS in Go.
func NewTLSHandler(next http.Handler, store *model.Store, observer *tlsinspect.Observer, tracker *diagnostic.Tracker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		ua := r.UserAgent()
		device := fingerprint.DeviceFromRequest(ua, r.Header)
		c := model.Connection{ID: fmt.Sprintf("tls-%d", time.Now().UnixNano()), Timestamp: started.UTC(), ClientIP: fingerprint.ClientIP(r), Method: r.Method, URL: r.URL.RequestURI(), Host: r.Host, UserAgent: ua, Protocol: r.Proto, ObservationPoint: "go-tls", SessionID: diagnostic.SessionID(r.Header), DetectedProfile: fingerprint.ProfileFromUA(ua), DeviceClass: device.Class, Platform: device.Platform, DeviceSignal: device.Signal, DeviceConfidence: device.Confidence, UAConsistency: "Unknown", Headers: diagnostic.Headers(r.Header)}
		if r.TLS != nil {
			c.TLSVersion = fingerprint.TLSVersionName(r.TLS.Version)
			c.ALPN = r.TLS.NegotiatedProtocol
			c.SNI = r.TLS.ServerName
			if observer != nil {
				hello := observer.Take(r.RemoteAddr)
				c.ALPNOffered = hello.OfferedALPN
				c.ClientHelloSig = hello.Signature
			}
		}
		tracker.Apply(&c)
		writer := &captureWriter{ResponseWriter: w, c: &c}
		next.ServeHTTP(writer, r)
		if c.Status == 0 {
			c.Status = http.StatusOK
		}
		c.ElapsedMS = time.Since(started).Milliseconds()
		store.Add(c)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status, bytes int
	wroteHeader   bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
func (w *statusWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return h.Hijack()
}
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type captureWriter struct {
	http.ResponseWriter
	c *model.Connection
}

func (w *captureWriter) WriteHeader(status int) {
	if w.c.Status != 0 {
		return
	}
	w.c.Status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *captureWriter) Write(p []byte) (int, error) {
	if w.c.Status == 0 {
		w.c.Status = 200
	}
	n, err := w.ResponseWriter.Write(p)
	w.c.Bytes += int64(n)
	return n, err
}
func (w *captureWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *captureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return h.Hijack()
}
func (w *captureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
