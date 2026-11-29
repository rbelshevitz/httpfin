package diagnostic

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"httpfin/internal/model"
)

func TestHeadersRedactSecrets(t *testing.T) {
	h := Headers(http.Header{
		"Authorization":    []string{"Bearer secret"},
		"Cookie":           []string{"session=secret"},
		"X-Request-Id":     []string{"req-1"},
		"X-Ignored-Header": []string{"ignored"},
	})
	if h["authorization"] != redacted || h["cookie"] != redacted || h["x-request-id"] != "req-1" {
		t.Fatalf("unexpected sanitized headers: %#v", h)
	}
	if _, ok := h["x-ignored-header"]; ok {
		t.Fatal("unexpected non-allowlisted header")
	}
}

func TestSessionIDIsBounded(t *testing.T) {
	req := &http.Request{Header: http.Header{"X-Httpfin-Session": []string{strings.Repeat("s", 200)}}}
	if got := SessionID(req.Header); len(got) != maxSessionID {
		t.Fatalf("session id length = %d, want %d", len(got), maxSessionID)
	}
}

func TestTrackerReportsMissingHeaderAndTLSChange(t *testing.T) {
	tacker := NewTracker()
	first := model.Connection{Timestamp: time.Unix(1, 0), ClientIP: "203.0.113.1", Host: "api.test", URL: "/v1", ObservationPoint: "go-tls", TLSVersion: "TLS 1.3", Headers: map[string]string{"authorization": redacted}}
	second := first
	second.Timestamp = time.Unix(2, 0)
	second.TLSVersion = "TLS 1.2"
	second.Headers = map[string]string{}
	tacker.Apply(&first)
	tacker.Apply(&second)
	if len(second.Diff) != 2 {
		t.Fatalf("got diff %#v, want two changes", second.Diff)
	}
	if second.Diff[0].Field != "tls_version" || second.Diff[1].Kind != "missing" {
		t.Fatalf("unexpected diff %#v", second.Diff)
	}
}

func TestTrackerDoesNotMixDiagnosticSessions(t *testing.T) {
	tracker := NewTracker()
	first := model.Connection{Timestamp: time.Unix(1, 0), SessionID: "incident-a", ClientIP: "203.0.113.1", Host: "api.test", URL: "/v1", ObservationPoint: "go-tls", TLSVersion: "TLS 1.3"}
	second := first
	second.Timestamp = time.Unix(2, 0)
	second.SessionID = "incident-b"
	second.TLSVersion = "TLS 1.2"
	tracker.Apply(&first)
	tracker.Apply(&second)
	if len(second.Diff) != 0 {
		t.Fatalf("sessions were mixed: %#v", second.Diff)
	}
}
