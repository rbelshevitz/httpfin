package tests

import (
	"encoding/json"
	"fmt"
	"httpfin/internal/diagnostic"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"httpfin/internal/ingest"
	"httpfin/internal/model"
)

// TestNginxUnixDatagramFormat exercises the wire format documented by the
// native module without requiring NGINX to be compiled. Keep this payload
// byte-for-byte compatible with ngx_http_httpfin_emit.
func TestNginxUnixDatagramFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.sock")
	store := model.NewStore(nil)
	stop, _, err := ingest.StartUnixDatagram(path, store)
	if err != nil {
		if strings.Contains(err.Error(), "operation not permitted") {
			t.Skip("sandbox disallows Unix datagram sockets")
		}
		t.Fatal(err)
	}
	defer stop()

	addr, err := net.ResolveUnixAddr("unixgram", path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialUnix("unixgram", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	payload := []byte(`{"version":1,"request_id":"worker-17","method":"GET","uri":"/api/items?q=a%20b","host":"inspector.example.test","user_agent":"curl/8.10.1","remote_addr":"192.0.2.10","status":204,"request_length":"512","bytes_sent":"124","upstream_addr":"10.0.0.8:8080, 10.0.0.9:8080","upstream_status":"200, 204","upstream_response_time":"0.041, 0.081","upstream_connect_time":"0.002, 0.003","upstream_header_time":"0.020, 0.060","tls_version":"TLS 1.3","sni":"inspector.example.test","alpn":"h2","session_id":"incident-17","headers":{"authorization":"[present]","x-request-id":"req-17"}}` + "\n")
	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}

	var got model.Connection
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		items := store.List()
		if len(items) == 1 {
			got = items[0]
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got.ID == "" {
		t.Fatalf("event was not ingested: %#v", store.List())
	}
	if got.ID != "worker-17" || got.Method != "GET" || got.URL != "/api/items?q=a%20b" ||
		got.ClientIP != "192.0.2.10" || got.Status != 204 || got.UserAgent != "curl/8.10.1" ||
		got.TLSVersion != "TLS 1.3" || got.SNI != "inspector.example.test" || got.ALPN != "h2" ||
		got.SessionID != "incident-17" || got.UpstreamAddr != "10.0.0.9:8080" || got.UpstreamStatus != 204 || got.UpstreamElapsedMS != 81 || got.UpstreamConnectMS != 3 || got.UpstreamHeaderMS != 60 || got.UpstreamRetries != 1 || got.RequestBytes != 512 || got.Headers["authorization"] != "[present]" || got.Headers["x-request-id"] != "req-17" {
		t.Fatalf("decoded event does not match NGINX format: %+v", got)
	}
}

func TestNginxUnixDatagramRedactsSecretsAndTracksDifficultDiff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.sock")
	store := model.NewStore(nil)
	tracker := diagnostic.NewTracker()
	stop, _, err := ingest.StartUnixDatagramWithHandler(path, store, func(c model.Connection) {
		tracker.Apply(&c)
		store.Add(c)
	})
	if err != nil {
		if strings.Contains(err.Error(), "operation not permitted") {
			t.Skip("sandbox disallows Unix datagram sockets")
		}
		t.Fatal(err)
	}
	defer stop()
	addr, err := net.ResolveUnixAddr("unixgram", path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialUnix("unixgram", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	base := `{"version":1,"request_id":"%s","method":"GET","uri":"/v1","host":"api.test","user_agent":"curl/8","remote_addr":"203.0.113.7","status":200,"protocol":"HTTP/2","tls_version":"TLS 1.3","sni":"api.test","alpn":"h2","headers":%s}`
	first := fmt.Sprintf(base, "one", `{"authorization":"Bearer raw-secret","x-request-id":"incident-7"}`)
	second := fmt.Sprintf(base, "two", `{"x-request-id":"incident-7"}`)
	if _, err = conn.Write([]byte(first)); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Write([]byte(second)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(store.List()) < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	rows := store.List()
	if len(rows) != 2 {
		t.Fatalf("got %d observations, want 2", len(rows))
	}
	if strings.Contains(string(mustJSON(t, rows[0])), "secret") || strings.Contains(string(mustJSON(t, rows[1])), "secret") {
		t.Fatal("secret appeared in stored event")
	}
	if len(rows[0].Diff) != 1 || rows[0].Diff[0].Field != "headers.authorization" {
		t.Fatalf("unexpected cross-event diff: %#v", rows[0].Diff)
	}
}

func TestNginxUnixDatagramConcurrentBurstsRemainBoundedAndValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.sock")
	store := model.NewStore(nil)
	stop, _, err := ingest.StartUnixDatagram(path, store)
	if err != nil {
		if strings.Contains(err.Error(), "operation not permitted") {
			t.Skip("sandbox disallows Unix datagram sockets")
		}
		t.Fatal(err)
	}
	defer stop()
	addr, err := net.ResolveUnixAddr("unixgram", path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			conn, dialErr := net.DialUnix("unixgram", nil, addr)
			if dialErr != nil {
				return
			}
			defer conn.Close()
			_, _ = conn.Write([]byte(fmt.Sprintf(`{"version":1,"request_id":"burst-%d","method":"GET","uri":"/","remote_addr":"198.51.100.%d","status":200}`, i, i%250)))
		}(i)
	}
	wg.Wait()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(store.List()) < 64 {
		time.Sleep(5 * time.Millisecond)
	}
	if got := len(store.List()); got != 64 {
		t.Fatalf("got %d concurrent observations, want 64", got)
	}
}

func TestNginxUnixDatagramRejectsOversizedDiagnosticHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.sock")
	store := model.NewStore(nil)
	stop, _, err := ingest.StartUnixDatagram(path, store)
	if err != nil {
		if strings.Contains(err.Error(), "operation not permitted") {
			t.Skip("sandbox disallows Unix datagram sockets")
		}
		t.Fatal(err)
	}
	defer stop()
	addr, err := net.ResolveUnixAddr("unixgram", path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialUnix("unixgram", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	oversized := strings.Repeat("x", 16*1024+1)
	payload := fmt.Sprintf(`{"version":1,"request_id":"too-large","method":"GET","uri":"/","remote_addr":"192.0.2.1","status":200,"headers":{"x-request-id":%q}}`, oversized)
	if _, err := conn.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := store.List(); len(got) != 0 {
		t.Fatalf("oversized diagnostic header was accepted: %#v", got)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestNginxUnixDatagramFormatIgnoresMalformedJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.sock")
	store := model.NewStore(nil)
	stop, _, err := ingest.StartUnixDatagram(path, store)
	if err != nil {
		if strings.Contains(err.Error(), "operation not permitted") {
			t.Skip("sandbox disallows Unix datagram sockets")
		}
		t.Fatal(err)
	}
	defer stop()

	addr, err := net.ResolveUnixAddr("unixgram", path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialUnix("unixgram", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("not-json\n")); err != nil {
		t.Fatal(err)
	}

	time.Sleep(50 * time.Millisecond)
	if got := store.List(); len(got) != 0 {
		t.Fatalf("malformed datagram was accepted: %#v", got)
	}
}

func TestNginxUnixDatagramFormatPayloadIsValidJSON(t *testing.T) {
	var wire map[string]any
	payload := []byte(`{"version":1,"request_id":"worker-17","method":"GET","uri":"/healthz","host":"example.test","user_agent":"curl/8","remote_addr":"127.0.0.1","status":200}`)
	if err := json.Unmarshal(payload, &wire); err != nil {
		t.Fatalf("fixture is not valid JSON: %v", err)
	}
	if wire["version"] != float64(1) || wire["request_id"] != "worker-17" {
		t.Fatalf("unexpected format fields: %#v", wire)
	}
}
