package ingest

import (
	"encoding/json"
	"fmt"
	"httpfin/internal/model"
	"strconv"
	"strings"
	"time"
)

const (
	maxAccessLogLine = 256 << 10
	maxAccessField   = 8 << 10
)

// ParseAccessLog accepts the JSON object produced by ingress-nginx's
// log-format-upstream. A few common aliases are accepted so the same endpoint
// also works with ordinary Nginx JSON access logs.
func ParseAccessLog(line []byte) (model.Connection, error) {
	if len(line) == 0 || len(line) > maxAccessLogLine {
		return model.Connection{}, fmt.Errorf("access log line size is invalid")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(line, &fields); err != nil {
		return model.Connection{}, fmt.Errorf("invalid access log JSON: %w", err)
	}
	get := func(names ...string) string {
		for _, name := range names {
			if raw, ok := fields[name]; ok {
				if value := truncateValue(jsonString(raw), maxAccessField); value != "" {
					return value
				}
			}
		}
		return ""
	}
	status := jsonInt(fields, "status")
	if status < 0 || status > 999 {
		return model.Connection{}, fmt.Errorf("invalid status")
	}
	requestTime := jsonFloat(fields, "request_time", "request_time_seconds")
	upstreamTime := jsonFloat(fields, "upstream_response_time", "upstream_response_time_seconds")
	upstreamConnectTime := jsonFloat(fields, "upstream_connect_time", "upstream_connect_time_seconds")
	upstreamHeaderTime := jsonFloat(fields, "upstream_header_time", "upstream_header_time_seconds")
	upstreamAddr := get("upstream_addr")
	clientIP := get("client_ip", "remote_addr", "proxy_protocol_addr")
	remoteAddr := get("remote_addr")
	if clientIP == "" {
		clientIP = "unknown"
	}
	uri := get("path", "uri", "request_uri", "url")
	if uri == "" {
		uri = "/"
	}
	timestamp := parseTimestamp(get("time", "timestamp", "time_iso8601"))
	upstreamStatus := jsonInt(fields, "upstream_status")
	if upstreamStatus < 0 {
		upstreamStatus = lastStatus(get("upstream_status"))
	}
	requestID := truncateValue(get("request_id", "req_id"), maxRequestID)
	headers := map[string]string{}
	for name, aliases := range map[string][]string{
		"sec-ch-ua":              {"sec_ch_ua", "http_sec_ch_ua"},
		"sec-ch-ua-mobile":       {"sec_ch_ua_mobile", "http_sec_ch_ua_mobile"},
		"sec-ch-ua-platform":     {"sec_ch_ua_platform", "http_sec_ch_ua_platform"},
		"sec-ch-ua-model":        {"sec_ch_ua_model", "http_sec_ch_ua_model"},
		"sec-ch-ua-form-factors": {"sec_ch_ua_form_factors", "http_sec_ch_ua_form_factors"},
	} {
		if value := get(aliases...); value != "" {
			headers[name] = value
		}
	}
	return model.Connection{
		ID:                requestID,
		Timestamp:         timestamp,
		ElapsedMS:         secondsToMillis(requestTime),
		ClientIP:          clientIP,
		RemoteAddr:        remoteAddr,
		ForwardedFor:      get("forwarded_for", "x_forwarded_for"),
		RequestID:         requestID,
		Method:            get("method", "request_method"),
		URL:               uri,
		Host:              get("host", "vhost"),
		Namespace:         get("namespace"),
		IngressName:       get("ingress_name"),
		ServiceName:       get("service_name"),
		ServicePort:       get("service_port"),
		UpstreamName:      get("proxy_upstream_name", "upstream_name"),
		UpstreamAddr:      lastCSV(upstreamAddr),
		UpstreamStatus:    upstreamStatus,
		UpstreamElapsedMS: secondsToMillis(upstreamTime),
		UpstreamConnectMS: secondsToMillis(upstreamConnectTime),
		UpstreamHeaderMS:  secondsToMillis(upstreamHeaderTime),
		UpstreamRetries:   csvRetries(upstreamAddr),
		Status:            status,
		Bytes:             jsonInt64(fields, "bytes_sent", "body_bytes_sent", "upstream_response_length"),
		RequestBytes:      jsonInt64(fields, "request_length", "request_size"),
		UserAgent:         get("user_agent", "http_user_agent"),
		Protocol:          get("protocol", "request_proto", "server_protocol"),
		TLSVersion:        get("tls_version", "ssl_protocol"),
		SNI:               get("sni", "ssl_server_name"),
		ALPN:              get("alpn", "ssl_alpn_protocol"),
		ObservationPoint:  "ingress-access-log",
		DetectedProfile:   "Unknown",
		UAConsistency:     "Unknown",
		Headers:           headers,
	}, nil
}

func jsonString(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(string(raw))
}

func jsonInt(fields map[string]json.RawMessage, name string) int {
	value := jsonString(fields[name])
	if value == "" || value == "-" {
		return -1
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return -1
	}
	return n
}

func jsonInt64(fields map[string]json.RawMessage, names ...string) int64 {
	for _, name := range names {
		value := jsonString(fields[name])
		if value == "" || value == "-" {
			continue
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(value, 64); err == nil {
			return int64(f)
		}
	}
	return 0
}

func jsonFloat(fields map[string]json.RawMessage, names ...string) float64 {
	for _, name := range names {
		value := jsonString(fields[name])
		if value == "" || value == "-" {
			continue
		}
		if f, err := strconv.ParseFloat(lastCSV(value), 64); err == nil {
			return f
		}
	}
	return 0
}

func secondsToMillis(seconds float64) int64 {
	if seconds <= 0 {
		return 0
	}
	return int64(seconds*1000 + 0.5)
}

func lastCSV(value string) string {
	parts := strings.Split(value, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		if value := strings.TrimSpace(parts[i]); value != "" && value != "-" {
			return value
		}
	}
	return ""
}

func csvRetries(value string) int {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(value) == "-" {
		return 0
	}
	parts := strings.Split(value, ",")
	count := 0
	for _, part := range parts {
		if strings.TrimSpace(part) != "" && strings.TrimSpace(part) != "-" {
			count++
		}
	}
	if count > 0 {
		return count - 1
	}
	return 0
}

func lastStatus(value string) int {
	n, err := strconv.Atoi(lastCSV(value))
	if err != nil {
		return -1
	}
	return n
}

func parseTimestamp(value string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "02/Jan/2006:15:04:05 -0700"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC()
		}
	}
	return time.Now().UTC()
}
