package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"proxy-configuration-translation/internal/config"
)

// TestResult holds the result of an end-to-end model connectivity and latency test.
type TestResult struct {
	OK              bool   `json:"ok"`
	Model           string `json:"model"`
	Reply           string `json:"reply"`
	TTFTMs          int64  `json:"ttftMs"`
	DurationMs      int64  `json:"durationMs"`
	Error           string `json:"error,omitempty"`
	UpstreamModel   string `json:"upstreamModel,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
}

// Manager controls the lifecycle of the local HTTP proxy server, hot-reloads
// configuration without exiting the process, and exposes observability & diagnostics.
type Manager struct {
	mu         sync.Mutex
	cfg        config.Config
	client     *http.Client
	metrics    *Metrics
	server     *http.Server
	listener   net.Listener
	running    bool
	listenAddr string
	startedAt  time.Time
}

// NewManager creates a new Manager with a shared persistent HTTP/2 client and Metrics.
func NewManager() *Manager {
	return &Manager{
		cfg:     config.DefaultConfig(),
		client:  NewOptimizedHTTPClient(),
		metrics: NewMetrics(),
	}
}

// SetOnLog registers an optional non-blocking callback invoked whenever a proxied request finishes.
func (m *Manager) SetOnLog(fn func(RequestLog)) {
	m.metrics.SetOnLog(fn)
}

// SetConfig updates the stored configuration (used by FetchModels/TestModel even when stopped).
func (m *Manager) SetConfig(cfg config.Config) {
	m.mu.Lock()
	m.cfg = config.Normalize(cfg)
	m.mu.Unlock()
}

// Config returns a copy of the current configuration.
func (m *Manager) Config() config.Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// Start binds and starts the local HTTP proxy server using cfg.
// Returns an error if the server is already running or if the port cannot be bound.
func (m *Manager) Start(cfg config.Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cfg = config.Normalize(cfg)
	m.cfg = cfg

	if m.running {
		return errors.New("proxy server is already running")
	}

	addr := "127.0.0.1:" + cfg.Port
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}

	proxySrv := NewProxyServerWithMetrics(cfg, m.metrics, m.client)
	srv := &http.Server{
		Handler:           proxySrv,
		ReadHeaderTimeout: 30 * time.Second,
	}

	m.server = srv
	m.listener = ln
	m.running = true
	m.listenAddr = ln.Addr().String()
	m.startedAt = time.Now()

	go func(s *http.Server, l net.Listener) {
		_ = s.Serve(l)
		m.mu.Lock()
		if m.server == s {
			m.running = false
			m.server = nil
			m.listener = nil
			m.startedAt = time.Time{}
		}
		m.mu.Unlock()
	}(srv, ln)

	return nil
}

// Stop gracefully shuts down the running HTTP proxy server.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	srv := m.server
	if !m.running || srv == nil {
		m.running = false
		m.server = nil
		m.listener = nil
		m.startedAt = time.Time{}
		m.mu.Unlock()
		return nil
	}
	m.running = false
	m.server = nil
	m.listener = nil
	m.startedAt = time.Time{}
	m.mu.Unlock()

	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}
	return srv.Shutdown(ctx)
}

// Restart gracefully stops any running proxy server and starts a new one with cfg.
func (m *Manager) Restart(cfg config.Config) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = m.Stop(ctx)
	return m.Start(cfg)
}

// Status returns the current aggregate Stats of the proxy.
func (m *Manager) Status() Stats {
	m.mu.Lock()
	running := m.running
	listenAddr := m.listenAddr
	if listenAddr == "" {
		listenAddr = "127.0.0.1:" + m.cfg.Port
	}
	startedAt := m.startedAt
	m.mu.Unlock()
	return m.metrics.Snapshot(running, listenAddr, startedAt)
}

// GetLogs returns up to 200 recent request logs, newest first.
func (m *Manager) GetLogs() []RequestLog {
	return m.metrics.GetLogs()
}

// ClearLogs clears the in-memory request log ring buffer.
func (m *Manager) ClearLogs() {
	m.metrics.ClearLogs()
}

// FetchModels queries the configured upstream OpenAI-compatible /models endpoint
// and returns the list of available model IDs.
func (m *Manager) FetchModels(ctx context.Context) ([]string, error) {
	cfg := m.Config()
	if cfg.UpstreamBaseURL == "" {
		return nil, errors.New("upstream base URL is not configured")
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.UpstreamBaseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	if cfg.OpenAIAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.OpenAIAPIKey)
	}

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, fmt.Errorf("failed to read upstream response: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("upstream returned HTTP %d: %s", resp.StatusCode, truncateError(string(body)))
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("invalid upstream models JSON: %w", err)
	}

	models := make([]string, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			models = append(models, id)
		}
	}
	return models, nil
}

// TestModel runs a small streaming chat completion through the GenAI<->OpenAI translator
// against the configured upstream to verify key validity and measure real TTFT & duration.
func (m *Manager) TestModel(ctx context.Context, model string) (result TestResult, resultErr error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return TestResult{OK: false, Error: "model name is required"}, nil
	}
	cfg := m.Config()
	if cfg.UpstreamBaseURL == "" {
		return TestResult{OK: false, Model: model, Error: "upstream base URL is not configured"}, nil
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
	}

	start := time.Now()
	maxTokens := 32
	genaiReq := &GenerateContentRequest{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "Reply with OK."}}},
		},
		GenerationConfig: &GenerationConfig{
			MaxOutputTokens: &maxTokens,
		},
	}

	oaiReq, err := buildConfiguredRequest(cfg, model, genaiReq)
	if err != nil {
		return TestResult{OK: false, Model: model, DurationMs: time.Since(start).Milliseconds(), Error: err.Error()}, nil
	}
	defer func() {
		result.UpstreamModel = oaiReq.Model
		result.ReasoningEffort = oaiReq.ReasoningEffort
	}()
	upstreamPath, oaiPayload, err := generationPayload(cfg.UpstreamAPI, oaiReq, true)
	if err != nil {
		return TestResult{OK: false, Model: model, DurationMs: time.Since(start).Milliseconds(), Error: err.Error()}, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.UpstreamBaseURL+upstreamPath, bytes.NewReader(oaiPayload))
	if err != nil {
		return TestResult{OK: false, Model: model, DurationMs: time.Since(start).Milliseconds(), Error: err.Error()}, nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if cfg.OpenAIAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.OpenAIAPIKey)
	}

	resp, err := m.client.Do(req)
	if err != nil {
		return TestResult{
			OK:         false,
			Model:      model,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      "upstream request failed: " + err.Error(),
		}, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return TestResult{
			OK:         false,
			Model:      model,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncateError(string(errBody))),
		}, nil
	}

	// Handle non-SSE JSON fallback if an upstream ignores stream=true.
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "application/json") && !strings.Contains(contentType, "text/event-stream") {
		ttftMs := time.Since(start).Milliseconds()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return TestResult{OK: false, Model: model, DurationMs: time.Since(start).Milliseconds(), Error: err.Error()}, nil
		}
		genaiBody, _, _, err := translateGenerationResponse(cfg.UpstreamAPI, body)
		if err != nil {
			return TestResult{OK: false, Model: model, DurationMs: time.Since(start).Milliseconds(), Error: err.Error()}, nil
		}
		var gResp GenerateContentResponse
		_ = json.Unmarshal(genaiBody, &gResp)
		var reply strings.Builder
		if len(gResp.Candidates) > 0 && gResp.Candidates[0].Content != nil {
			for _, p := range gResp.Candidates[0].Content.Parts {
				if !p.Thought && p.Text != "" {
					reply.WriteString(p.Text)
				}
			}
		}
		return TestResult{
			OK:         true,
			Model:      model,
			Reply:      strings.TrimSpace(reply.String()),
			TTFTMs:     ttftMs,
			DurationMs: time.Since(start).Milliseconds(),
		}, nil
	}

	translator := newGenerationStream(cfg.UpstreamAPI)
	reader := bufio.NewReaderSize(resp.Body, 32*1024)
	var reply strings.Builder
	var thought strings.Builder
	var ttftMs int64
	firstTokenSeen := false

	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if bytes.HasPrefix(trimmed, []byte("data:")) {
				payload := bytes.TrimSpace(trimmed[5:])
				if bytes.Equal(payload, []byte("[DONE]")) {
					break
				}
				events, tErr := translator.TranslateChunk(payload)
				if tErr != nil && cfg.UpstreamAPI == config.APIResponses {
					return TestResult{Model: model, TTFTMs: ttftMs, DurationMs: time.Since(start).Milliseconds(), Error: tErr.Error()}, nil
				}
				if tErr == nil {
					for _, ev := range events {
						if !firstTokenSeen {
							firstTokenSeen = true
							ttftMs = time.Since(start).Milliseconds()
						}
						var gResp GenerateContentResponse
						if json.Unmarshal(ev, &gResp) == nil && len(gResp.Candidates) > 0 && gResp.Candidates[0].Content != nil {
							for _, p := range gResp.Candidates[0].Content.Parts {
								if p.Thought {
									thought.WriteString(p.Text)
								} else if p.Text != "" {
									reply.WriteString(p.Text)
								}
							}
						}
					}
				}
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return TestResult{
					OK:         false,
					Model:      model,
					TTFTMs:     ttftMs,
					DurationMs: time.Since(start).Milliseconds(),
					Error:      readErr.Error(),
				}, nil
			}
			break
		}
	}

	if err := checkGenerationStreamEnd(translator); err != nil {
		return TestResult{Model: model, TTFTMs: ttftMs, DurationMs: time.Since(start).Milliseconds(), Error: err.Error()}, nil
	}
	text := strings.TrimSpace(reply.String())
	if text == "" {
		text = strings.TrimSpace(thought.String())
	}
	return TestResult{
		OK:         true,
		Model:      model,
		Reply:      text,
		TTFTMs:     ttftMs,
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}
