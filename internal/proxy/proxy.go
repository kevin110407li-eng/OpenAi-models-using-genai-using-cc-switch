package proxy

import (
	"bufio"
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"proxy-configuration-translation/internal/config"
)

// ProxyServer translates incoming Gemini Native (genai) HTTP/SSE requests
// to an upstream OpenAI-compatible Chat Completions server.
type ProxyServer struct {
	cfg     config.Config
	client  *http.Client
	mux     *http.ServeMux
	metrics *Metrics
}

// NewOptimizedHTTPClient returns a persistent HTTP/2 + Keep-Alive HTTP client
// tuned with 32KB read/write buffers for low-latency SSE streaming.
func NewOptimizedHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ReadBufferSize:        32 * 1024,
		WriteBufferSize:       32 * 1024,
	}
	return &http.Client{
		Transport: transport,
	}
}

// NewProxyServer creates a standalone ProxyServer with its own HTTP client and Metrics.
func NewProxyServer(cfg config.Config) *ProxyServer {
	return NewProxyServerWithMetrics(cfg, NewMetrics(), NewOptimizedHTTPClient())
}

// NewProxyServerWithMetrics creates a ProxyServer using shared Metrics and HTTP client.
func NewProxyServerWithMetrics(cfg config.Config, metrics *Metrics, client *http.Client) *ProxyServer {
	cfg = config.Normalize(cfg)
	if metrics == nil {
		metrics = NewMetrics()
	}
	if client == nil {
		client = NewOptimizedHTTPClient()
	}
	p := &ProxyServer{
		cfg:     cfg,
		client:  client,
		mux:     http.NewServeMux(),
		metrics: metrics,
	}
	p.mux.HandleFunc("/health", p.handleHealth)
	p.mux.HandleFunc("/v1beta/models", p.handleListModels)
	p.mux.HandleFunc("/v1beta/models/", p.handleModelsRoute)
	return p
}

// Metrics returns the proxy's in-memory observability collector.
func (p *ProxyServer) Metrics() *Metrics {
	return p.metrics
}

func (p *ProxyServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mux.ServeHTTP(w, r)
}

func (p *ProxyServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (p *ProxyServer) authorize(r *http.Request) (string, bool) {
	incomingKey := strings.TrimSpace(r.Header.Get("x-goog-api-key"))
	if incomingKey == "" {
		incomingKey = strings.TrimSpace(r.URL.Query().Get("key"))
	}
	if incomingKey == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			incomingKey = strings.TrimSpace(auth[7:])
		}
	}

	if p.cfg.ProxyAPIKey != "" {
		if len(incomingKey) != len(p.cfg.ProxyAPIKey) ||
			subtle.ConstantTimeCompare([]byte(incomingKey), []byte(p.cfg.ProxyAPIKey)) != 1 {
			return "", false
		}
	}

	upstreamKey := p.cfg.OpenAIAPIKey
	if upstreamKey == "" {
		upstreamKey = incomingKey
	}
	return upstreamKey, true
}

func (p *ProxyServer) handleListModels(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	p.metrics.BeginRequest()
	defer p.metrics.EndRequest()

	record := func(status int, errMsg string) {
		p.metrics.Record(RequestLog{
			Endpoint:   "models",
			StatusCode: status,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      errMsg,
		})
	}

	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		record(http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	upstreamKey, ok := p.authorize(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "invalid API key")
		record(http.StatusUnauthorized, "invalid API key")
		return
	}

	if p.cfg.UpstreamBaseURL == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "upstream base URL is not configured")
		record(http.StatusServiceUnavailable, "upstream base URL is not configured")
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, p.cfg.UpstreamBaseURL+"/models", nil)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to build upstream request")
		record(http.StatusInternalServerError, err.Error())
		return
	}
	if upstreamKey != "" {
		req.Header.Set("Authorization", "Bearer "+upstreamKey)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		msg := "upstream request failed: " + err.Error()
		writeJSONError(w, http.StatusBadGateway, msg)
		record(http.StatusBadGateway, msg)
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "failed to read upstream response")
		record(http.StatusBadGateway, err.Error())
		return
	}
	if resp.StatusCode >= 400 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(body)
		record(resp.StatusCode, truncateError(string(body)))
		return
	}

	var oaiModels struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &oaiModels); err != nil {
		writeJSONError(w, http.StatusBadGateway, "invalid upstream models response")
		record(http.StatusBadGateway, err.Error())
		return
	}

	ids := make([]string, 0, len(oaiModels.Data))
	for _, m := range oaiModels.Data {
		ids = append(ids, m.ID)
	}
	models := PublishedModels(ids, p.cfg)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
	record(http.StatusOK, "")
}

func (p *ProxyServer) handleModelsRoute(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1beta/models/")
	if rest == "" {
		p.handleListModels(w, r)
		return
	}

	start := time.Now()
	p.metrics.BeginRequest()
	defer p.metrics.EndRequest()

	var model string
	var stream bool
	endpoint := "unary"
	switch {
	case strings.HasSuffix(rest, ":generateContent"):
		model = strings.TrimSuffix(rest, ":generateContent")
		stream = false
		endpoint = "unary"
	case strings.HasSuffix(rest, ":streamGenerateContent"):
		model = strings.TrimSuffix(rest, ":streamGenerateContent")
		stream = true
		endpoint = "stream"
	default:
		writeJSONError(w, http.StatusNotFound, "unsupported endpoint")
		p.metrics.Record(RequestLog{
			Endpoint:   endpoint,
			StatusCode: http.StatusNotFound,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      "unsupported endpoint",
		})
		return
	}

	model = strings.TrimPrefix(model, "models/")
	var upstreamModel, reasoningEffort string
	var images *RequestImages

	recordErr := func(status int, errMsg string) {
		p.metrics.Record(RequestLog{
			Endpoint:        endpoint,
			Model:           model,
			UpstreamModel:   upstreamModel,
			ReasoningEffort: reasoningEffort,
			StatusCode:      status,
			DurationMs:      time.Since(start).Milliseconds(),
			Error:           errMsg,
			Images:          images,
		})
	}

	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		recordErr(http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if model == "" {
		writeJSONError(w, http.StatusBadRequest, "missing model name")
		recordErr(http.StatusBadRequest, "missing model name")
		return
	}

	upstreamKey, ok := p.authorize(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "invalid API key")
		recordErr(http.StatusUnauthorized, "invalid API key")
		return
	}

	var genaiReq GenerateContentRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&genaiReq); err != nil {
		msg := "invalid JSON request: " + err.Error()
		writeJSONError(w, http.StatusBadRequest, msg)
		recordErr(http.StatusBadRequest, msg)
		return
	}
	images = &RequestImages{}
	for _, content := range genaiReq.Contents {
		for _, part := range content.Parts {
			if part.InlineData != nil && strings.HasPrefix(part.InlineData.MimeType, "image/") {
				images.Inline++
			}
			if part.FunctionResponse != nil {
				for _, attachment := range part.FunctionResponse.Parts {
					if attachment.InlineData != nil && strings.HasPrefix(attachment.InlineData.MimeType, "image/") {
						images.Tool++
					}
				}
			}
		}
	}

	oaiReq, err := buildConfiguredRequest(p.cfg, model, &genaiReq)
	if err != nil {
		msg := "request translation failed: " + err.Error()
		writeJSONError(w, http.StatusBadRequest, msg)
		recordErr(http.StatusBadRequest, msg)
		return
	}

	upstreamModel, reasoningEffort = oaiReq.Model, oaiReq.ReasoningEffort
	upstreamPath, oaiPayload, err := generationPayload(p.cfg.UpstreamAPI, oaiReq, stream)
	if err != nil {
		status, message := http.StatusInternalServerError, "failed to marshal upstream request"
		if errors.Is(err, errResponsesStopSequences) {
			status, message = http.StatusBadRequest, err.Error()
		}
		writeJSONError(w, status, message)
		recordErr(status, err.Error())
		return
	}

	if p.cfg.UpstreamBaseURL == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "upstream base URL is not configured")
		recordErr(http.StatusServiceUnavailable, "upstream base URL is not configured")
		return
	}

	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, p.cfg.UpstreamBaseURL+upstreamPath, bytes.NewReader(oaiPayload))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to build upstream request")
		recordErr(http.StatusInternalServerError, err.Error())
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	if stream {
		upReq.Header.Set("Accept", "text/event-stream")
	} else {
		upReq.Header.Set("Accept", "application/json")
	}
	if upstreamKey != "" {
		upReq.Header.Set("Authorization", "Bearer "+upstreamKey)
	}

	for _, message := range oaiReq.Messages {
		parts, _ := message.Content.([]OpenAIContentPart)
		for _, part := range parts {
			if part.ImageURL != nil && strings.HasPrefix(part.ImageURL.URL, "data:image/") {
				images.Forwarded++
			}
		}
	}
	upResp, err := p.client.Do(upReq)
	if err != nil {
		msg := "upstream request failed: " + err.Error()
		writeJSONError(w, http.StatusBadGateway, msg)
		recordErr(http.StatusBadGateway, msg)
		return
	}
	defer upResp.Body.Close()

	if upResp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(upResp.Body, 4<<20))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(upResp.StatusCode)
		_, _ = w.Write(errBody)
		recordErr(upResp.StatusCode, truncateError(string(errBody)))
		return
	}

	if !stream {
		ttftMs := time.Since(start).Milliseconds()
		upBody, err := io.ReadAll(io.LimitReader(upResp.Body, 32<<20))
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, "failed to read upstream response")
			recordErr(http.StatusBadGateway, err.Error())
			return
		}
		genaiBody, promptTok, compTok, err := translateGenerationResponse(p.cfg.UpstreamAPI, upBody)
		if err != nil {
			msg := "response translation failed: " + err.Error()
			writeJSONError(w, http.StatusBadGateway, msg)
			recordErr(http.StatusBadGateway, msg)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(genaiBody)
		p.metrics.Record(RequestLog{
			Endpoint:         endpoint,
			Model:            model,
			UpstreamModel:    upstreamModel,
			ReasoningEffort:  reasoningEffort,
			StatusCode:       http.StatusOK,
			TTFTMs:           ttftMs,
			DurationMs:       time.Since(start).Milliseconds(),
			PromptTokens:     promptTok,
			CompletionTokens: compTok,
			Images:           images,
		})
		return
	}

	ttftMs, promptTok, compTok, streamErr := p.streamSSE(w, upResp.Body, start)
	p.metrics.Record(RequestLog{
		Endpoint:         endpoint,
		Model:            model,
		UpstreamModel:    upstreamModel,
		ReasoningEffort:  reasoningEffort,
		StatusCode:       http.StatusOK,
		TTFTMs:           ttftMs,
		DurationMs:       time.Since(start).Milliseconds(),
		PromptTokens:     promptTok,
		CompletionTokens: compTok,
		Error:            streamErr,
		Images:           images,
	})
}

func (p *ProxyServer) streamSSE(w http.ResponseWriter, body io.Reader, start time.Time) (ttftMs int64, promptTokens int, completionTokens int, streamErr string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, canFlush := w.(http.Flusher)
	if canFlush {
		flusher.Flush()
	}

	translator := newGenerationStream(p.cfg.UpstreamAPI)
	reader := bufio.NewReaderSize(body, 32*1024)
	doneSeen := false
	firstTokenSeen := false

	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if bytes.HasPrefix(trimmed, []byte("data:")) {
				payload := bytes.TrimSpace(trimmed[5:])
				if bytes.Equal(payload, []byte("[DONE]")) {
					doneSeen = true
					for _, ev := range translator.Flush() {
						if !firstTokenSeen {
							firstTokenSeen = true
							ttftMs = time.Since(start).Milliseconds()
						}
						writeSSEEvent(w, ev)
					}
					if canFlush {
						flusher.Flush()
					}
					break
				}
				events, tErr := translator.TranslateChunk(payload)
				if tErr != nil && p.cfg.UpstreamAPI == config.APIResponses {
					streamErr = tErr.Error()
					break
				}
				if tErr == nil && len(events) > 0 {
					if !firstTokenSeen {
						firstTokenSeen = true
						ttftMs = time.Since(start).Milliseconds()
					}
					for _, ev := range events {
						writeSSEEvent(w, ev)
					}
					if canFlush {
						flusher.Flush()
					}
				}
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				streamErr = err.Error()
			}
			break
		}
	}

	if streamErr == "" {
		if err := checkGenerationStreamEnd(translator); err != nil {
			streamErr = err.Error()
		}
	}
	if streamErr != "" && p.cfg.UpstreamAPI == config.APIResponses {
		payload, _ := json.Marshal(map[string]any{"error": map[string]any{
			"code": http.StatusBadGateway, "status": "UNAVAILABLE", "message": "upstream OpenAI Responses stream failed",
		}})
		writeSSEEvent(w, payload)
		if canFlush {
			flusher.Flush()
		}
	}

	if !doneSeen {
		for _, ev := range translator.Flush() {
			if !firstTokenSeen {
				firstTokenSeen = true
				ttftMs = time.Since(start).Milliseconds()
			}
			writeSSEEvent(w, ev)
		}
		if canFlush {
			flusher.Flush()
		}
	}

	promptTokens, completionTokens = translator.Usage()
	return ttftMs, promptTokens, completionTokens, streamErr
}

func writeSSEEvent(w io.Writer, payload []byte) {
	_, _ = w.Write([]byte("data: "))
	_, _ = w.Write(payload)
	_, _ = w.Write([]byte("\n\n"))
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    status,
			"message": msg,
			"status":  http.StatusText(status),
		},
	})
}

func truncateError(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 256 {
		return s[:256] + "..."
	}
	return s
}
