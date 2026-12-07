package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"proxy-configuration-translation/internal/config"
	"proxy-configuration-translation/internal/proxy"
	"proxy-configuration-translation/internal/tray"
)

const (
	EventProxyLog    = "proxy:log"
	EventProxyStatus = "proxy:status"

	ccSwitchProtocol = "Gemini Native (genai)"
	defaultAPIKey    = "local-proxy"
)

var defaultCCSwitchModels = []string{
	"gpt-4o",
	"gpt-4o-mini",
	"gpt-5",
	"claude-sonnet-4-5",
}

// CCSwitchInfo provides ready-to-copy fields for adding this proxy to CC Switch
// under Antigravity (agy) as a Gemini Native (genai) provider.
type CCSwitchInfo struct {
	Protocol      string              `json:"protocol"`
	BaseURL       string              `json:"baseUrl"`
	APIKey        string              `json:"apiKey"`
	Models        []string            `json:"models"`
	EffortAliases []proxy.EffortAlias `json:"effortAliases"`
	GatewayJSON   string              `json:"gatewayJson"`
}

// App is the Wails-bound desktop application controller.
type App struct {
	antigravityMu sync.Mutex
	mu            sync.RWMutex
	ctx           context.Context
	cfg           config.Config
	manager       *proxy.Manager
	trayCtrl      *tray.Controller
	cachedModels  []string

	quitting       atomic.Bool
	stopStatusCh   chan struct{}
	stopStatusOnce sync.Once
}

// NewApp constructs a new desktop App instance.
func NewApp() *App {
	return &App{
		cfg:          config.DefaultConfig(),
		manager:      proxy.NewManager(),
		stopStatusCh: make(chan struct{}),
	}
}

func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()

	cfg, err := config.Load()
	if err != nil {
		log.Printf("config load warning (using defaults): %v", err)
		cfg = config.DefaultConfig()
	}

	if enabled, regErr := tray.IsAutoStartEnabled(); regErr == nil {
		cfg.AutoStart = enabled
	} else {
		log.Printf("autostart registry check warning: %v", regErr)
	}

	a.mu.Lock()
	a.cfg = cfg
	a.mu.Unlock()
	a.manager.SetConfig(cfg)

	a.manager.SetOnLog(func(entry proxy.RequestLog) {
		a.emitEvent(EventProxyLog, entry)
	})

	if startErr := a.manager.Start(cfg); startErr != nil {
		log.Printf("proxy auto-start error on port %s: %v", cfg.Port, startErr)
	}

	trayCtrl := tray.New(tray.Callbacks{
		OnShowWindow:  a.showWindow,
		OnToggleProxy: a.toggleProxyFromTray,
		OnQuit:        a.requestQuit,
	})
	a.mu.Lock()
	a.trayCtrl = trayCtrl
	a.mu.Unlock()
	trayCtrl.Start(a.manager.Status().Running)

	a.emitStatus()
	go a.statusEmitterLoop()
	go a.antigravityImageRepairLoop()
}

func (a *App) beforeClose(ctx context.Context) bool {
	if !a.quitting.Load() && a.GetConfig().MinimizeToTray {
		if hasWailsFrontend(ctx) {
			wailsruntime.WindowHide(ctx)
		}
		return true
	}
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.quitting.Store(true)
	a.stopStatusEmitter()

	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.manager.Stop(stopCtx); err != nil {
		log.Printf("proxy shutdown error: %v", err)
	}

	a.mu.RLock()
	trayCtrl := a.trayCtrl
	a.mu.RUnlock()
	if trayCtrl != nil {
		trayCtrl.Quit()
	}
}

// GetStatus returns current proxy runtime status and aggregate metrics.
func (a *App) GetStatus() proxy.Stats {
	return a.manager.Status()
}

// StartProxy starts the local proxy server on the configured port.
func (a *App) StartProxy() (proxy.Stats, error) {
	if stats := a.manager.Status(); stats.Running {
		return stats, nil
	}
	cfg := a.GetConfig()
	if err := a.manager.Start(cfg); err != nil {
		return a.manager.Status(), err
	}
	return a.syncAndEmitStatus(), nil
}

// StopProxy gracefully stops the local proxy server.
func (a *App) StopProxy() (proxy.Stats, error) {
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.manager.Stop(stopCtx); err != nil {
		return a.manager.Status(), err
	}
	return a.syncAndEmitStatus(), nil
}

// RestartProxy gracefully restarts the local proxy server with the current configuration.
func (a *App) RestartProxy() (proxy.Stats, error) {
	cfg := a.GetConfig()
	if err := a.manager.Restart(cfg); err != nil {
		a.syncAndEmitStatus()
		return a.manager.Status(), err
	}
	return a.syncAndEmitStatus(), nil
}

// GetConfig returns the current persisted proxy and desktop configuration.
func (a *App) GetConfig() config.Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg
}

// SaveConfig validates, saves config to disk, applies Windows auto-start state,
// and hot-reloads the proxy listener without closing the app.
func (a *App) SaveConfig(cfg config.Config) (proxy.Stats, error) {
	normalized := config.Normalize(cfg)
	if err := config.Save(normalized); err != nil {
		return a.manager.Status(), fmt.Errorf("failed to save config: %w", err)
	}

	a.mu.Lock()
	a.cfg = normalized
	a.mu.Unlock()
	a.manager.SetConfig(normalized)

	autoStartErr := tray.SetAutoStart(normalized.AutoStart)

	if err := a.manager.Restart(normalized); err != nil {
		stats := a.syncAndEmitStatus()
		return stats, fmt.Errorf("config saved, but failed to restart proxy: %w", err)
	}

	stats := a.syncAndEmitStatus()
	if autoStartErr != nil {
		return stats, fmt.Errorf("config saved and proxy reloaded, but failed to update Windows startup: %w", autoStartErr)
	}
	return stats, nil
}

// FetchModels queries the upstream /models endpoint and caches the result for CC Switch info.
func (a *App) FetchModels() ([]string, error) {
	ctx, cancel := context.WithTimeout(a.baseContext(), 15*time.Second)
	defer cancel()

	models, err := a.manager.FetchModels(ctx)
	if err != nil {
		return nil, err
	}
	if models == nil {
		models = []string{}
	}

	cached := make([]string, len(models))
	copy(cached, models)
	a.mu.Lock()
	a.cachedModels = cached
	a.mu.Unlock()

	return models, nil
}

// TestModel runs a live end-to-end translation & latency check against the selected upstream model.
func (a *App) TestModel(model string) (proxy.TestResult, error) {
	ctx, cancel := context.WithTimeout(a.baseContext(), 30*time.Second)
	defer cancel()
	return a.manager.TestModel(ctx, model)
}

// GetLogs returns up to 200 recent proxied requests (newest first).
func (a *App) GetLogs() []proxy.RequestLog {
	logs := a.manager.GetLogs()
	if logs == nil {
		return []proxy.RequestLog{}
	}
	return logs
}

// ClearLogs clears the in-memory request log ring buffer.
func (a *App) ClearLogs() {
	a.manager.ClearLogs()
}

// GetCCSwitchInfo returns ready-to-copy settings for CC Switch (Antigravity Gemini Native provider).
func (a *App) GetCCSwitchInfo() CCSwitchInfo {
	a.mu.RLock()
	cfg := a.cfg
	cached := make([]string, len(a.cachedModels))
	copy(cached, a.cachedModels)
	a.mu.RUnlock()

	stats := a.manager.Status()
	listenAddr := strings.TrimSpace(stats.ListenAddr)
	if listenAddr == "" {
		port := strings.TrimSpace(cfg.Port)
		if port == "" {
			port = config.DefaultPort
		}
		listenAddr = "127.0.0.1:" + port
	}

	apiKey := strings.TrimSpace(cfg.ProxyAPIKey)
	if apiKey == "" {
		apiKey = defaultAPIKey
	}

	models := cached
	if len(models) == 0 {
		models = make([]string, len(defaultCCSwitchModels))
		copy(models, defaultCCSwitchModels)
	}

	aliases := proxy.EffortAliases(cfg)
	// Publish all five as ordinary gateway model entries, not effortVariants:
	// CC Switch deliberately filters GenAI effortVariants to three levels.
	gatewayModels := models
	if cfg.EffortAliasesEnabled {
		gatewayModels = cfg.EffortAliasModels
		for _, model := range cfg.EffortAliasModels {
			found := false
			for _, existing := range models {
				found = found || existing == model
			}
			if !found {
				models = append(models, model)
			}
		}
	}
	published := proxy.PublishedModels(gatewayModels, cfg)
	ids := make([]string, 0, len(published))
	options := make(map[string]any)
	for _, model := range published {
		id := strings.TrimPrefix(model.Name, "models/")
		ids = append(ids, id)
		options[id] = map[string]string{"displayName": model.DisplayName}
	}
	defaultModel := ""
	if len(ids) > 0 {
		defaultModel = ids[0]
	}
	if len(aliases) > 0 {
		defaultModel = aliases[1].ID // Medium, not an unintended default Ultra.
	}
	gateway, _ := json.MarshalIndent(map[string]any{
		"wireProtocol": "genai", "models": ids, "defaultModel": defaultModel,
		"modelOptions": options,
	}, "", "  ")
	return CCSwitchInfo{
		Protocol:      ccSwitchProtocol,
		BaseURL:       "http://" + listenAddr,
		APIKey:        apiKey,
		Models:        models,
		EffortAliases: aliases,
		GatewayJSON:   string(gateway),
	}
}

func (a *App) showWindow() {
	ctx := a.wailsContext()
	if !hasWailsFrontend(ctx) {
		return
	}
	wailsruntime.WindowUnminimise(ctx)
	wailsruntime.WindowShow(ctx)
}

func (a *App) toggleProxyFromTray() {
	if a.manager.Status().Running {
		if _, err := a.StopProxy(); err != nil {
			log.Printf("tray stop proxy error: %v", err)
		}
		return
	}
	if _, err := a.StartProxy(); err != nil {
		log.Printf("tray start proxy error: %v", err)
	}
}

func (a *App) requestQuit() {
	a.quitting.Store(true)
	a.stopStatusEmitter()

	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.manager.Stop(stopCtx); err != nil {
		log.Printf("tray quit proxy stop error: %v", err)
	}

	a.mu.RLock()
	trayCtrl := a.trayCtrl
	a.mu.RUnlock()
	if trayCtrl != nil {
		trayCtrl.Quit()
	}

	ctx := a.wailsContext()
	if hasWailsFrontend(ctx) {
		wailsruntime.Quit(ctx)
	}
}

func (a *App) statusEmitterLoop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-a.stopStatusCh:
			return
		case <-ticker.C:
			a.syncAndEmitStatus()
		}
	}
}

func (a *App) stopStatusEmitter() {
	a.stopStatusOnce.Do(func() {
		close(a.stopStatusCh)
	})
}

func (a *App) syncAndEmitStatus() proxy.Stats {
	stats := a.manager.Status()
	a.mu.RLock()
	trayCtrl := a.trayCtrl
	a.mu.RUnlock()
	if trayCtrl != nil {
		trayCtrl.SetProxyRunning(stats.Running)
	}
	a.emitEvent(EventProxyStatus, stats)
	return stats
}

func (a *App) emitStatus() {
	a.syncAndEmitStatus()
}

func (a *App) wailsContext() context.Context {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.ctx
}

func (a *App) baseContext() context.Context {
	if ctx := a.wailsContext(); ctx != nil {
		return ctx
	}
	return context.Background()
}

func (a *App) emitEvent(eventName string, data ...interface{}) {
	ctx := a.wailsContext()
	if ctx == nil || ctx.Value("events") == nil {
		return
	}
	wailsruntime.EventsEmit(ctx, eventName, data...)
}

func hasWailsFrontend(ctx context.Context) bool {
	return ctx != nil && ctx.Value("frontend") != nil
}
