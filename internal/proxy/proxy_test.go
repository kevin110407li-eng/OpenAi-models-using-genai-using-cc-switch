package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"proxy-configuration-translation/internal/config"
)

func getFreePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return strconv.Itoa(port)
}

func TestProxy_HealthAndModels(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer upstream-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4o"},{"id":"o3-mini"}]}`))
	}))
	defer upstream.Close()

	srv := NewProxyServer(config.Config{
		UpstreamBaseURL: upstream.URL,
		OpenAIAPIKey:    "upstream-key",
		ProxyAPIKey:     "proxy-secret",
	})

	// Health check requires no auth.
	hReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	hRec := httptest.NewRecorder()
	srv.ServeHTTP(hRec, hReq)
	if hRec.Code != http.StatusOK || !strings.Contains(hRec.Body.String(), `"ok"`) {
		t.Fatalf("unexpected /health response: %d %s", hRec.Code, hRec.Body.String())
	}

	// Models without key -> 401.
	mUnauth := httptest.NewRequest(http.MethodGet, "/v1beta/models", nil)
	mUnauthRec := httptest.NewRecorder()
	srv.ServeHTTP(mUnauthRec, mUnauth)
	if mUnauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without key, got %d", mUnauthRec.Code)
	}

	// Models with valid x-goog-api-key -> 200.
	mReq := httptest.NewRequest(http.MethodGet, "/v1beta/models", nil)
	mReq.Header.Set("x-goog-api-key", "proxy-secret")
	mRec := httptest.NewRecorder()
	srv.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /v1beta/models, got %d: %s", mRec.Code, mRec.Body.String())
	}
	var modelsResp struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(mRec.Body.Bytes(), &modelsResp); err != nil {
		t.Fatalf("unmarshal models: %v", err)
	}
	if len(modelsResp.Models) != 2 || modelsResp.Models[0].Name != "models/gpt-4o" {
		t.Fatalf("unexpected models list: %+v", modelsResp.Models)
	}

	// Verify observability logged both /v1beta/models requests (401 + 200), not /health.
	logs := srv.Metrics().GetLogs()
	if len(logs) != 2 {
		t.Fatalf("expected 2 logged requests, got %d", len(logs))
	}
	if logs[0].Endpoint != "models" || logs[0].StatusCode != http.StatusOK {
		t.Fatalf("unexpected newest log: %+v", logs[0])
	}
}

func TestProxy_GenerateContent(t *testing.T) {
	var capturedAuth string
	var capturedReq OpenAIRequest

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		capturedAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &capturedReq)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(OpenAIResponse{
			ID:    "resp-1",
			Model: "gpt-4o",
			Choices: []OpenAIChoice{
				{
					Index:        0,
					Message:      &OpenAIResponseMessage{Role: "assistant", Content: strPtr("42")},
					FinishReason: strPtr("stop"),
				},
			},
			Usage: &OpenAIUsage{PromptTokens: 4, CompletionTokens: 2, TotalTokens: 6},
		})
	}))
	defer upstream.Close()

	srv := NewProxyServer(config.Config{
		UpstreamBaseURL: upstream.URL,
		OpenAIAPIKey:    "upstream-secret",
		ProxyAPIKey:     "proxy-secret",
	})

	genaiReq := GenerateContentRequest{
		SystemInstruction: &Content{Parts: []Part{{Text: "Be brief."}}},
		Contents:          []Content{{Role: "user", Parts: []Part{{Text: "Answer?"}}}},
	}
	payload, _ := json.Marshal(genaiReq)

	req := httptest.NewRequest(http.MethodPost, "/v1beta/models/gpt-4o:generateContent?key=proxy-secret", bytes.NewReader(payload))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if capturedAuth != "Bearer upstream-secret" {
		t.Fatalf("unexpected upstream auth: %q", capturedAuth)
	}
	if capturedReq.Model != "gpt-4o" || capturedReq.Stream {
		t.Fatalf("unexpected upstream request: model=%q stream=%v", capturedReq.Model, capturedReq.Stream)
	}
	if len(capturedReq.Messages) != 2 || capturedReq.Messages[0].Role != "system" {
		t.Fatalf("unexpected upstream messages: %+v", capturedReq.Messages)
	}

	var genaiResp GenerateContentResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &genaiResp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(genaiResp.Candidates) != 1 || genaiResp.Candidates[0].Content.Parts[0].Text != "42" {
		t.Fatalf("unexpected genai response: %+v", genaiResp)
	}
	if genaiResp.UsageMetadata == nil || genaiResp.UsageMetadata.TotalTokenCount != 6 {
		t.Fatalf("unexpected usage metadata: %+v", genaiResp.UsageMetadata)
	}

	logs := srv.Metrics().GetLogs()
	if len(logs) != 1 || logs[0].Endpoint != "unary" || logs[0].PromptTokens != 4 || logs[0].CompletionTokens != 2 {
		t.Fatalf("unexpected unary log: %+v", logs)
	}
}

func TestProxy_StreamGenerateContentSSE(t *testing.T) {
	var capturedReq OpenAIRequest

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &capturedReq)

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)

		chunks := []string{
			`{"id":"s1","model":"o3-mini","choices":[{"index":0,"delta":{"reasoning_content":"think"}}]}`,
			`{"id":"s1","model":"o3-mini","choices":[{"index":0,"delta":{"content":"Hello "}}]}`,
			`{"id":"s1","model":"o3-mini","choices":[{"index":0,"delta":{"content":"world"}}]}`,
			`{"id":"s1","model":"o3-mini","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`{"id":"s1","model":"o3-mini","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`,
			`[DONE]`,
		}
		for _, c := range chunks {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", c)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer upstream.Close()

	srv := NewProxyServer(config.Config{
		UpstreamBaseURL: upstream.URL,
		OpenAIAPIKey:    "upstream-secret",
		ProxyAPIKey:     "proxy-secret",
	})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	genaiReq := GenerateContentRequest{
		Contents: []Content{{Role: "user", Parts: []Part{{Text: "Hi"}}}},
	}
	payload, _ := json.Marshal(genaiReq)

	httpReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1beta/models/o3-mini:streamGenerateContent?alt=sse", bytes.NewReader(payload))
	httpReq.Header.Set("x-goog-api-key", "proxy-secret")
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := ts.Client().Do(httpReq)
	if err != nil {
		t.Fatalf("stream request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", resp.Header.Get("Content-Type"))
	}
	if !capturedReq.Stream || capturedReq.StreamOptions == nil || !capturedReq.StreamOptions.IncludeUsage {
		t.Fatalf("expected upstream stream=true and include_usage=true, got %+v", capturedReq)
	}

	var events []GenerateContentResponse
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		jsonPart := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		var ev GenerateContentResponse
		if err := json.Unmarshal([]byte(jsonPart), &ev); err != nil {
			t.Fatalf("unmarshal SSE event %q: %v", jsonPart, err)
		}
		events = append(events, ev)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan SSE stream: %v", err)
	}

	if len(events) != 5 {
		t.Fatalf("expected 5 SSE events, got %d", len(events))
	}
	if !events[0].Candidates[0].Content.Parts[0].Thought || events[0].Candidates[0].Content.Parts[0].Text != "think" {
		t.Fatalf("unexpected first SSE event: %+v", events[0])
	}
	if events[1].Candidates[0].Content.Parts[0].Text != "Hello " || events[2].Candidates[0].Content.Parts[0].Text != "world" {
		t.Fatalf("unexpected text SSE events: %+v, %+v", events[1], events[2])
	}
	if events[3].Candidates[0].FinishReason != "STOP" {
		t.Fatalf("expected STOP finishReason in 4th event, got %+v", events[3])
	}
	if events[4].UsageMetadata == nil || events[4].UsageMetadata.TotalTokenCount != 7 {
		t.Fatalf("expected usage metadata in 5th event, got %+v", events[4])
	}

	logs := srv.Metrics().GetLogs()
	if len(logs) != 1 || logs[0].Endpoint != "stream" || logs[0].Model != "o3-mini" || logs[0].PromptTokens != 3 || logs[0].CompletionTokens != 4 {
		t.Fatalf("unexpected stream log: %+v", logs)
	}
}

func TestMetrics_RingBufferAndOnLog(t *testing.T) {
	m := NewMetrics()
	var mu sync.Mutex
	var received int
	done := make(chan struct{}, 250)
	m.SetOnLog(func(entry RequestLog) {
		mu.Lock()
		received++
		mu.Unlock()
		done <- struct{}{}
	})

	for i := 1; i <= 250; i++ {
		m.Record(RequestLog{
			Endpoint:   "stream",
			Model:      fmt.Sprintf("m-%d", i),
			StatusCode: http.StatusOK,
			TTFTMs:     int64(i),
			DurationMs: int64(i * 2),
		})
	}

	for i := 0; i < 250; i++ {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for async OnLog callbacks")
		}
	}

	logs := m.GetLogs()
	if len(logs) != 200 {
		t.Fatalf("expected ring buffer capped at 200, got %d", len(logs))
	}
	if logs[0].Model != "m-250" || logs[199].Model != "m-51" {
		t.Fatalf("unexpected ring order: newest=%q oldest=%q", logs[0].Model, logs[199].Model)
	}

	stats := m.Snapshot(true, "127.0.0.1:8318", time.Now().Add(-5*time.Second))
	if stats.TotalRequests != 250 || stats.AvgTTFTMs != 125 || stats.UptimeSec < 4 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	m.ClearLogs()
	if len(m.GetLogs()) != 0 {
		t.Fatalf("expected 0 logs after ClearLogs")
	}
}

func TestManager_LifecycleFetchAndTestModel(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4o"},{"id":"o3-mini"}]}`))
		case "/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", `{"id":"t1","model":"gpt-4o","choices":[{"index":0,"delta":{"content":"OK"}}]}`)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", `{"id":"t1","model":"gpt-4o","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)
			_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	mgr := NewManager()
	port1 := getFreePort(t)
	cfg1 := config.Config{
		Port:            port1,
		UpstreamBaseURL: upstream.URL,
		OpenAIAPIKey:    "test-key",
	}

	if err := mgr.Start(cfg1); err != nil {
		t.Fatalf("Manager.Start failed: %v", err)
	}
	defer func() { _ = mgr.Stop(context.Background()) }()

	st := mgr.Status()
	if !st.Running || st.ListenAddr != "127.0.0.1:"+port1 {
		t.Fatalf("unexpected status after Start: %+v", st)
	}

	// Verify live HTTP /health on port1.
	hResp, err := http.Get("http://" + st.ListenAddr + "/health")
	if err != nil || hResp.StatusCode != http.StatusOK {
		t.Fatalf("health check failed: resp=%v err=%v", hResp, err)
	}
	_ = hResp.Body.Close()

	// Test FetchModels.
	models, err := mgr.FetchModels(context.Background())
	if err != nil {
		t.Fatalf("FetchModels failed: %v", err)
	}
	if len(models) != 2 || models[0] != "gpt-4o" || models[1] != "o3-mini" {
		t.Fatalf("unexpected models: %+v", models)
	}

	// Test TestModel.
	res, err := mgr.TestModel(context.Background(), "gpt-4o")
	if err != nil {
		t.Fatalf("TestModel returned error: %v", err)
	}
	if !res.OK || res.Reply != "OK" || res.Model != "gpt-4o" {
		t.Fatalf("unexpected TestResult: %+v", res)
	}

	// Hot-reload Restart on a new port.
	port2 := getFreePort(t)
	cfg2 := cfg1
	cfg2.Port = port2
	if err := mgr.Restart(cfg2); err != nil {
		t.Fatalf("Manager.Restart failed: %v", err)
	}
	st2 := mgr.Status()
	if !st2.Running || st2.ListenAddr != "127.0.0.1:"+port2 {
		t.Fatalf("unexpected status after Restart: %+v", st2)
	}

	hResp2, err := http.Get("http://" + st2.ListenAddr + "/health")
	if err != nil || hResp2.StatusCode != http.StatusOK {
		t.Fatalf("health check after restart failed: resp=%v err=%v", hResp2, err)
	}
	_ = hResp2.Body.Close()

	if err := mgr.Stop(context.Background()); err != nil {
		t.Fatalf("Manager.Stop failed: %v", err)
	}
	if mgr.Status().Running {
		t.Fatalf("expected Running=false after Stop")
	}
}
