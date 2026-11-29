package diagnostic

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"httpfin/internal/model"
)

const (
	maxStates = 4096
	stateTTL  = 10 * time.Minute
	redacted  = "[present]"
)

var observedHeaders = []string{
	"accept",
	"content-type",
	"sec-ch-ua",
	"sec-ch-ua-mobile",
	"sec-ch-ua-platform",
	"sec-ch-ua-model",
	"sec-ch-ua-form-factors",
	"host",
	"x-request-id",
	"x-forwarded-for",
	"x-forwarded-proto",
	"x-real-ip",
	"authorization",
	"cookie",
}

const maxSessionID = 128

// SessionID reads the optional diagnostic correlation header. It is an
// operator-chosen label, not an authentication credential.
func SessionID(input http.Header) string {
	values := input.Values("X-Httpfin-Session")
	if len(values) == 0 || values[0] == "" {
		return ""
	}
	return truncate(values[0], maxSessionID)
}

// Headers returns a safe, small view of request headers. Secret-bearing
// headers are represented by presence only; their values never enter Store.
func Headers(input http.Header) map[string]string {
	result := make(map[string]string)
	for _, name := range observedHeaders {
		values, ok := input[http.CanonicalHeaderKey(name)]
		if !ok {
			values, ok = input[name]
		}
		if !ok || len(values) == 0 {
			continue
		}
		key := strings.ToLower(name)
		if key == "authorization" || key == "cookie" {
			result[key] = redacted
			continue
		}
		result[key] = truncate(strings.Join(values, ","), 512)
	}
	return result
}

type state struct {
	connection model.Connection
	seen       time.Time
}

// Tracker compares observations from the same client, host and route. It is
// bounded and expires idle clients so diagnostic state cannot grow forever.
type Tracker struct {
	mu     sync.Mutex
	states map[string]state
}

func NewTracker() *Tracker {
	return &Tracker{states: make(map[string]state)}
}

func (t *Tracker) Apply(c *model.Connection) {
	if t == nil || c == nil {
		return
	}
	now := c.Timestamp
	if now.IsZero() {
		now = time.Now().UTC()
	}
	key := strings.Join([]string{c.SessionID, c.ClientIP, c.Host, c.URL, c.ObservationPoint}, "\x00")

	t.mu.Lock()
	defer t.mu.Unlock()
	for k, old := range t.states {
		if now.Sub(old.seen) > stateTTL {
			delete(t.states, k)
		}
	}
	if previous, ok := t.states[key]; ok {
		c.Diff = differences(previous.connection, *c)
	}
	if len(t.states) >= maxStates {
		var oldestKey string
		var oldest time.Time
		for k, old := range t.states {
			if oldestKey == "" || old.seen.Before(oldest) {
				oldestKey, oldest = k, old.seen
			}
		}
		delete(t.states, oldestKey)
	}
	t.states[key] = state{connection: *c, seen: now}
}

func differences(previous, current model.Connection) []model.Difference {
	var result []model.Difference
	compare := func(field, from, to string) {
		if from == to || (from == "" && to == "") {
			return
		}
		kind := "changed"
		if from == "" {
			kind = "added"
		} else if to == "" {
			kind = "missing"
		}
		result = append(result, model.Difference{Field: field, Kind: kind, From: from, To: to, Severity: "warning"})
	}
	compare("protocol", previous.Protocol, current.Protocol)
	compare("tls_version", previous.TLSVersion, current.TLSVersion)
	compare("sni", previous.SNI, current.SNI)
	compare("alpn", previous.ALPN, current.ALPN)
	compare("alpn_offered", previous.ALPNOffered, current.ALPNOffered)
	compare("detected_profile", previous.DetectedProfile, current.DetectedProfile)
	compare("device_class", previous.DeviceClass, current.DeviceClass)
	compare("platform", previous.Platform, current.Platform)
	compare("user_agent", previous.UserAgent, current.UserAgent)

	keys := make(map[string]struct{}, len(previous.Headers)+len(current.Headers))
	for key := range previous.Headers {
		keys[key] = struct{}{}
	}
	for key := range current.Headers {
		keys[key] = struct{}{}
	}
	for key := range keys {
		compare("headers."+key, previous.Headers[key], current.Headers[key])
	}
	return result
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	if max <= 3 {
		return value[:max]
	}
	return value[:max-3] + "..."
}
