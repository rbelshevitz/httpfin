package ingest

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseAccessLogNormalizesIngressNginxJSON(t *testing.T) {
	line := `{"time":"2026-11-29T12:04:05.123Z","remote_addr":"10.0.0.4","proxy_protocol_addr":"203.0.113.8","x_forwarded_for":"203.0.113.8, 10.0.0.4","request_id":"req-17","method":"GET","path":"/v1/orders?token=%5Bredacted%5D","host":"api.example.com","status":502,"request_time":0.842,"request_length":512,"bytes_sent":321,"request_proto":"HTTP/2.0","http_user_agent":"curl/8.7.1","namespace":"payments","ingress_name":"api-ingress","service_name":"orders-api","service_port":"8080","proxy_upstream_name":"upstream-payments-orders-api-8080","upstream_addr":"10.42.1.8:8080, 10.42.1.9:8080","upstream_status":"200, 502","upstream_response_time":"0.041, 0.841","upstream_connect_time":"0.002, 0.003","upstream_header_time":"0.020, 0.800","ssl_protocol":"TLSv1.3","ssl_server_name":"api.example.com","ssl_alpn_protocol":"h2"}`
	got, err := ParseAccessLog([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	if got.ClientIP != "10.0.0.4" || got.RemoteAddr != "10.0.0.4" || got.ForwardedFor != "203.0.113.8, 10.0.0.4" {
		t.Fatalf("unexpected client chain: %#v", got)
	}
	if got.RequestID != "req-17" || got.Namespace != "payments" || got.IngressName != "api-ingress" || got.ServiceName != "orders-api" {
		t.Fatalf("missing ingress identity: %#v", got)
	}
	if got.UpstreamAddr != "10.42.1.9:8080" || got.UpstreamStatus != 502 || got.UpstreamElapsedMS != 841 || got.UpstreamConnectMS != 3 || got.UpstreamHeaderMS != 800 || got.UpstreamRetries != 1 || got.RequestBytes != 512 || got.ElapsedMS != 842 {
		t.Fatalf("unexpected upstream values: %#v", got)
	}
	if got.Status != 502 || got.ObservationPoint != "ingress-access-log" || got.TLSVersion != "TLSv1.3" || got.ALPN != "h2" {
		t.Fatalf("unexpected normalized event: %#v", got)
	}
}

func TestParseAccessLogAcceptsOrdinaryNginxAliases(t *testing.T) {
	got, err := ParseAccessLog([]byte(`{"timestamp":"2026-11-29T12:04:05Z","client_ip":"198.51.100.7","request_method":"POST","uri":"/v1/items","vhost":"api.test","status":"201","request_time_seconds":"0.005","upstream_response_time_seconds":"0.004","body_bytes_sent":"17","user_agent":"sdk/1.2"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.ClientIP != "198.51.100.7" || got.Method != "POST" || got.Status != 201 || got.ElapsedMS != 5 || got.UpstreamElapsedMS != 4 || got.Bytes != 17 {
		t.Fatalf("unexpected aliases: %#v", got)
	}
}

func TestParseAccessLogRejectsInvalidAndOversizedLines(t *testing.T) {
	for _, line := range []string{`{"status":}`, strings.Repeat("x", maxAccessLogLine+1)} {
		if _, err := ParseAccessLog([]byte(line)); err == nil {
			t.Fatalf("line was accepted: %q", line[:min(len(line), 32)])
		}
	}
}

func TestParseAccessLogBoundsRetainedFields(t *testing.T) {
	large := strings.Repeat("x", maxAccessField+100)
	requestID := strings.Repeat("r", maxRequestID+100)
	line := fmt.Sprintf(`{"status":200,"request_id":%q,"path":%q,"user_agent":%q}`, requestID, large, large)

	got, err := ParseAccessLog([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.RequestID) != maxRequestID {
		t.Fatalf("request id length = %d, want %d", len(got.RequestID), maxRequestID)
	}
	if len(got.URL) != maxAccessField || len(got.UserAgent) != maxAccessField {
		t.Fatalf("retained fields were not bounded: url=%d ua=%d", len(got.URL), len(got.UserAgent))
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
