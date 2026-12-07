package proxy

import (
	"sync"
	"sync/atomic"
	"time"
)

const maxLogEntries = 200

// RequestLog represents a single proxied request captured in the in-memory ring buffer.
type RequestLog struct {
	ID               int64          `json:"id"`
	Timestamp        string         `json:"timestamp"`
	Endpoint         string         `json:"endpoint"`
	Model            string         `json:"model"`
	UpstreamModel    string         `json:"upstreamModel,omitempty"`
	ReasoningEffort  string         `json:"reasoningEffort,omitempty"`
	StatusCode       int            `json:"statusCode"`
	TTFTMs           int64          `json:"ttftMs"`
	DurationMs       int64          `json:"durationMs"`
	PromptTokens     int            `json:"promptTokens"`
	CompletionTokens int            `json:"completionTokens"`
	Error            string         `json:"error,omitempty"`
	Images           *RequestImages `json:"images,omitempty"`
}

// RequestImages records only image part counts, without retaining image data.
type RequestImages struct {
	Inline    int `json:"inline"`
	Tool      int `json:"tool"`
	Forwarded int `json:"forwarded"`
}

// Stats represents aggregate runtime telemetry for the proxy server.
type Stats struct {
	Running        bool   `json:"running"`
	ListenAddr     string `json:"listenAddr"`
	UptimeSec      int64  `json:"uptimeSec"`
	TotalRequests  int64  `json:"totalRequests"`
	ActiveRequests int64  `json:"activeRequests"`
	AvgTTFTMs      int64  `json:"avgTtftMs"`
}

// Metrics provides thread-safe, zero-overhead in-memory observability.
type Metrics struct {
	nextID         atomic.Int64
	totalRequests  atomic.Int64
	activeRequests atomic.Int64
	ttftSumMs      atomic.Int64
	ttftCount      atomic.Int64

	mu    sync.Mutex
	ring  [maxLogEntries]RequestLog
	head  int
	count int

	onLogMu sync.RWMutex
	onLog   func(RequestLog)
}

// NewMetrics creates a new Metrics collector.
func NewMetrics() *Metrics {
	return &Metrics{}
}

// SetOnLog registers an optional callback invoked asynchronously whenever a request is logged.
func (m *Metrics) SetOnLog(fn func(RequestLog)) {
	m.onLogMu.Lock()
	m.onLog = fn
	m.onLogMu.Unlock()
}

// BeginRequest increments the active request counter.
func (m *Metrics) BeginRequest() {
	m.activeRequests.Add(1)
}

// EndRequest decrements the active request counter.
func (m *Metrics) EndRequest() {
	m.activeRequests.Add(-1)
}

// Record stores a RequestLog in the 200-entry ring buffer, updates aggregates,
// and invokes OnLog asynchronously so it never blocks streaming.
func (m *Metrics) Record(entry RequestLog) RequestLog {
	entry.ID = m.nextID.Add(1)
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	m.totalRequests.Add(1)
	if entry.TTFTMs > 0 || (entry.TTFTMs == 0 && (entry.Endpoint == "stream" || entry.Endpoint == "unary") && entry.StatusCode >= 200 && entry.StatusCode < 400) {
		m.ttftSumMs.Add(entry.TTFTMs)
		m.ttftCount.Add(1)
	}

	m.mu.Lock()
	m.ring[m.head] = entry
	m.head = (m.head + 1) % maxLogEntries
	if m.count < maxLogEntries {
		m.count++
	}
	m.mu.Unlock()

	m.onLogMu.RLock()
	fn := m.onLog
	m.onLogMu.RUnlock()
	if fn != nil {
		go fn(entry)
	}

	return entry
}

// GetLogs returns up to 200 recorded request logs, newest first.
func (m *Metrics) GetLogs() []RequestLog {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]RequestLog, 0, m.count)
	for i := 0; i < m.count; i++ {
		idx := (m.head - 1 - i + maxLogEntries) % maxLogEntries
		out = append(out, m.ring[idx])
	}
	return out
}

// ClearLogs clears the in-memory log ring buffer.
func (m *Metrics) ClearLogs() {
	m.mu.Lock()
	m.head = 0
	m.count = 0
	m.mu.Unlock()
}

// Snapshot returns the current aggregate Stats.
func (m *Metrics) Snapshot(running bool, listenAddr string, startedAt time.Time) Stats {
	var uptimeSec int64
	if running && !startedAt.IsZero() {
		uptimeSec = int64(time.Since(startedAt).Seconds())
		if uptimeSec < 0 {
			uptimeSec = 0
		}
	}
	var avgTTFT int64
	if cnt := m.ttftCount.Load(); cnt > 0 {
		avgTTFT = m.ttftSumMs.Load() / cnt
	}
	return Stats{
		Running:        running,
		ListenAddr:     listenAddr,
		UptimeSec:      uptimeSec,
		TotalRequests:  m.totalRequests.Load(),
		ActiveRequests: m.activeRequests.Load(),
		AvgTTFTMs:      avgTTFT,
	}
}
