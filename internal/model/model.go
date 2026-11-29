package model

import (
	"sync"
	"time"
)

// Connection follows a Squid access.log record and appends passive fingerprint signals.
type Connection struct {
	ID                string            `json:"id"`
	Timestamp         time.Time         `json:"timestamp"`
	ElapsedMS         int64             `json:"elapsed_ms"`
	ClientIP          string            `json:"client_ip"`
	RemoteAddr        string            `json:"remote_addr,omitempty"`
	ForwardedFor      string            `json:"forwarded_for,omitempty"`
	RequestID         string            `json:"request_id,omitempty"`
	Method            string            `json:"method"`
	URL               string            `json:"url"`
	Host              string            `json:"host,omitempty"`
	Namespace         string            `json:"namespace,omitempty"`
	IngressName       string            `json:"ingress_name,omitempty"`
	ServiceName       string            `json:"service_name,omitempty"`
	ServicePort       string            `json:"service_port,omitempty"`
	UpstreamName      string            `json:"upstream_name,omitempty"`
	UpstreamAddr      string            `json:"upstream_addr,omitempty"`
	UpstreamStatus    int               `json:"upstream_status,omitempty"`
	UpstreamElapsedMS int64             `json:"upstream_elapsed_ms,omitempty"`
	UpstreamConnectMS int64             `json:"upstream_connect_ms,omitempty"`
	UpstreamHeaderMS  int64             `json:"upstream_header_ms,omitempty"`
	UpstreamRetries   int               `json:"upstream_retries,omitempty"`
	RequestBytes      int64             `json:"request_bytes,omitempty"`
	Status            int               `json:"status"`
	Bytes             int64             `json:"bytes"`
	UserAgent         string            `json:"user_agent"`
	Protocol          string            `json:"protocol"`
	ObservationPoint  string            `json:"observation_point,omitempty"`
	SessionID         string            `json:"session_id,omitempty"`
	TLSVersion        string            `json:"tls_version"`
	ALPN              string            `json:"alpn"`
	ALPNOffered       string            `json:"alpn_offered,omitempty"`
	SNI               string            `json:"sni,omitempty"`
	ClientHelloSig    string            `json:"client_hello_signature,omitempty"`
	JA3               string            `json:"ja3"`
	JA4               string            `json:"ja4"`
	HTTP2Fingerprint  string            `json:"http2_fingerprint"`
	DetectedProfile   string            `json:"detected_profile"`
	DeviceClass       string            `json:"device_class,omitempty"`
	Platform          string            `json:"platform,omitempty"`
	DeviceSignal      string            `json:"device_signal,omitempty"`
	DeviceConfidence  string            `json:"device_confidence,omitempty"`
	UAConsistency     string            `json:"ua_consistency"`
	Headers           map[string]string `json:"headers,omitempty"`
	Diff              []Difference      `json:"diff,omitempty"`
	// Deprecated compatibility fields. httpfin does not calculate or display
	// risk/baseline decisions.
	Risk              string `json:"risk,omitempty"`
	ReferenceProfile  string `json:"reference_profile,omitempty"`
	ReferenceVersion  string `json:"reference_version,omitempty"`
	ReferenceSource   string `json:"reference_source,omitempty"`
	BaselineStatus    string `json:"baseline_status,omitempty"`
	TLSClientHelloRaw string `json:"tls_client_hello_raw,omitempty"`
}

// Difference describes a change from the previous observation for the same
// client/host/route key. Values are deliberately sanitized before they reach
// this model.
type Difference struct {
	Field    string `json:"field"`
	Kind     string `json:"kind"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Severity string `json:"severity"`
}

type Store struct {
	mu          sync.RWMutex
	items       []Connection
	next        int
	count       int
	capacity    int
	subscribers map[int]chan Connection
	nextSub     int
}

const defaultCapacity = 5000

func NewStore(items []Connection) *Store {
	s := &Store{capacity: defaultCapacity, items: make([]Connection, defaultCapacity), subscribers: make(map[int]chan Connection)}
	for i := len(items) - 1; i >= 0; i-- {
		s.addLocked(items[i])
	}
	return s
}

func (s *Store) Add(c Connection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addLocked(c)
	for _, ch := range s.subscribers {
		select {
		case ch <- c:
		default:
			// A slow dashboard must never delay ingestion. Its next event will
			// cause a full snapshot refresh in the browser.
		}
	}
}

// Subscribe returns a bounded stream of newly stored observations and a
// cancellation function. Subscribers are deliberately best-effort: the store
// remains the source of truth and clients can refresh a complete snapshot.
func (s *Store) Subscribe() (<-chan Connection, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscribers == nil {
		s.subscribers = make(map[int]chan Connection)
	}
	id := s.nextSub
	s.nextSub++
	ch := make(chan Connection, 32)
	s.subscribers[id] = ch
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if current, ok := s.subscribers[id]; ok {
			delete(s.subscribers, id)
			close(current)
		}
	}
}

func (s *Store) addLocked(c Connection) {
	if s.capacity == 0 {
		s.capacity = defaultCapacity
		s.items = make([]Connection, s.capacity)
	}
	index := (s.next + s.count) % s.capacity
	if s.count == s.capacity {
		index = s.next
		s.next = (s.next + 1) % s.capacity
	} else {
		s.count++
	}
	s.items[index] = c
}
func (s *Store) List() []Connection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Connection, s.count)
	for i := 0; i < s.count; i++ {
		index := (s.next + s.count - 1 - i) % s.capacity
		result[i] = s.items[index]
	}
	return result
}

func (s *Store) FindByID(id string) (Connection, bool) {
	if s == nil || id == "" {
		return Connection{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := 0; i < s.count; i++ {
		index := (s.next + s.count - 1 - i) % s.capacity
		if s.items[index].ID == id {
			return s.items[index], true
		}
	}
	return Connection{}, false
}
