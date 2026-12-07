import "./style.css";
import { setupGuide } from "./guide";
import { api, copyToClipboard, formatError, isWailsEnv, onWailsEvent } from "./api";
import type { AntigravityImageStatus, CCSwitchInfo, Config, RequestLog, Stats, TestResult, ViewId } from "./types";

const MAX_LOGS = 200;

const VIEW_META: Record<ViewId, { label: string; index: number }> = {
  dashboard: { label: "Dashboard", index: 0 },
  settings: { label: "Settings", index: 1 },
  ccswitch: { label: "Connections & Tester", index: 2 },
  logs: { label: "Live Request Log", index: 3 },
  guide: { label: "Setup Guide", index: 4 },
};

interface AppState {
  activeView: ViewId;
  hydrating: boolean;
  stats: Stats;
  config: Config;
  ccSwitch: CCSwitchInfo;
  logs: RequestLog[];
  freshLogId: number | null;
  logFilter: string;
  models: string[];
  modelFilter: string;
  selectedModel: string;
  testResult: TestResult | null;
  busyAction: string | null;
  fetchingModels: boolean;
  testingModel: boolean;
  savingConfig: boolean;
}

const state: AppState = {
  activeView: "dashboard",
  hydrating: isWailsEnv(),
  stats: {
    running: false,
    listenAddr: "127.0.0.1:8318",
    uptimeSec: 0,
    totalRequests: 0,
    activeRequests: 0,
    avgTtftMs: 0,
  },
  config: {
    port: "8318",
    upstreamBaseUrl: "",
    upstreamApi: "chat_completions",
    openaiApiKey: "",
    proxyApiKey: "",
    autoStart: false,
    minimizeToTray: true,
    effortAliasesEnabled: false,
    effortAliasModels: [],
    autoRepairAntigravityImages: false,
  },
  ccSwitch: {
    protocol: "Gemini Native (genai)",
    baseUrl: "http://127.0.0.1:8318",
    apiKey: "local-proxy",
    models: [],
    effortAliases: [],
    gatewayJson: "",
  },
  logs: [],
  freshLogId: null,
  logFilter: "",
  models: [],
  modelFilter: "",
  selectedModel: "",
  testResult: null,
  busyAction: null,
  fetchingModels: false,
  testingModel: false,
  savingConfig: false,
};

const copyTimers = new WeakMap<HTMLButtonElement, number>();
let logRenderPending = false;

// Coalesce bursts of completed requests into a single visible-table update.
function scheduleLogRender(): void {
  if (logRenderPending) return;
  logRenderPending = true;
  window.requestAnimationFrame(() => {
    logRenderPending = false;
    renderLogs();
  });
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function formatUptime(sec: number): string {
  if (!sec || sec < 0) return "0s";
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  if (d > 0) return `${d}d ${h}h ${m}m`;
  if (h > 0) return `${h}h ${m}m ${s}s`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

function formatTimestamp(ts: string): string {
  if (!ts) return "-";
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });
}

function listenUrl(): string {
  const addr = state.stats.listenAddr?.trim();
  if (addr) {
    if (addr.startsWith("http://") || addr.startsWith("https://")) return addr;
    if (addr.startsWith(":")) return `http://127.0.0.1${addr}`;
    return `http://${addr}`;
  }
  const port = state.config.port?.trim() || "8318";
  return `http://127.0.0.1:${port}`;
}

function statusBadgeClass(code: number): string {
  if (code >= 200 && code < 300) return "badge-ok";
  if (code >= 400 && code < 500) return "badge-warn";
  if (code >= 500) return "badge-err";
  return "badge-neutral";
}

function endpointBadgeClass(ep: string): string {
  const norm = ep.toLowerCase();
  if (norm === "stream") return "badge-info";
  if (norm === "unary") return "badge-ok";
  return "badge-neutral";
}

function byId<T extends HTMLElement>(id: string): T {
  const el = document.getElementById(id);
  if (!el) {
    throw new Error(`Missing element #${id}`);
  }
  return el as T;
}

function showToast(message: string, kind: "success" | "error" | "info" = "info"): void {
  const container = document.getElementById("toast-container");
  if (!container) return;
  const el = document.createElement("div");
  el.className = `toast ${kind}`;
  el.innerHTML = `<span class="toast-dot"></span><span>${escapeHtml(message)}</span>`;
  container.appendChild(el);
  window.setTimeout(() => {
    el.classList.add("toast-leaving");
    window.setTimeout(() => el.remove(), 220);
  }, 3000);
}

function flashCopied(btn: HTMLButtonElement): void {
  const prevTimer = copyTimers.get(btn);
  if (prevTimer) window.clearTimeout(prevTimer);
  if (!btn.dataset.origLabel) {
    btn.dataset.origLabel = btn.textContent?.trim() || "Copy";
  }
  btn.classList.add("btn-copied");
  btn.textContent = "Copied ✓";
  const timer = window.setTimeout(() => {
    btn.classList.remove("btn-copied");
    btn.textContent = btn.dataset.origLabel || "Copy";
    copyTimers.delete(btn);
  }, 1400);
  copyTimers.set(btn, timer);
}

function renderShell(): void {
  const root = byId<HTMLDivElement>("app");
  root.innerHTML = `
    <div class="app-shell">
      <aside class="sidebar">
        <div class="brand">
          <img class="brand-mark" src="./icon.png" width="32" height="32" alt="" />
          <div class="brand-text">
            <div class="brand-title">GenAI OpenAI Bridge</div>
            <div class="brand-subtitle">Local protocol proxy</div>
          </div>
        </div>

        <div class="nav-section-label">Workspace</div>
        <nav class="nav-list" id="nav-list" aria-label="Main navigation">
          <div class="nav-indicator" id="nav-indicator" aria-hidden="true"></div>
          <button class="nav-btn active" data-view="dashboard" type="button">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
              <rect x="3" y="3" width="7" height="9" rx="1.5" />
              <rect x="14" y="3" width="7" height="5" rx="1.5" />
              <rect x="14" y="12" width="7" height="9" rx="1.5" />
              <rect x="3" y="16" width="7" height="5" rx="1.5" />
            </svg>
            <span>Dashboard</span>
            <span class="nav-right"><span class="kbd">^1</span></span>
          </button>
          <button class="nav-btn" data-view="settings" type="button">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
              <circle cx="12" cy="12" r="3" />
              <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.604.852.997 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
            </svg>
            <span>Settings</span>
            <span class="nav-right"><span class="kbd">^2</span></span>
          </button>
          <button class="nav-btn" data-view="ccswitch" type="button">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
              <path d="M16 3h5v5" />
              <path d="M4 20L21 3" />
              <path d="M21 16v5h-5" />
              <path d="M15 15l6 6" />
              <path d="M4 4l5 5" />
            </svg>
            <span>Connections</span>
            <span class="nav-right"><span class="kbd">^3</span></span>
          </button>
          <button class="nav-btn" data-view="logs" type="button">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
              <path d="M4 6h16" />
              <path d="M4 12h16" />
              <path d="M4 18h10" />
            </svg>
            <span>Live Logs</span>
            <span class="nav-right">
              <span class="nav-badge" id="nav-log-count">0</span>
              <span class="kbd">^4</span>
            </span>
          </button>
          <button class="nav-btn" data-view="guide" type="button">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 6c-3-2-6-2-9-1v15c3-1 6-1 9 1 3-2 6-2 9-1V5c-3-1-6-1-9 1Zm0 0v15" /></svg>
            <span>Setup Guide</span><span class="nav-right"><span class="kbd">^5</span></span>
          </button>
        </nav>

        <div class="sidebar-footer">
          <div class="sidebar-status-card">
            <div class="sidebar-status-left">
              <span class="status-dot stopped" id="sidebar-status-dot"></span>
              <span id="sidebar-status-text">Stopped</span>
            </div>
            <span class="sidebar-port" id="sidebar-port">:8318</span>
          </div>
        </div>
      </aside>

      <div class="workspace">
        <header class="topbar">
          <div class="topbar-left">
            <span class="topbar-crumb-root">GenAI OpenAI Bridge</span>
            <span class="topbar-crumb-sep">/</span>
            <span class="topbar-crumb-current" id="topbar-view-name">Dashboard</span>
          </div>
          <div class="topbar-right">
            <span class="topbar-pill">
              <span class="status-dot stopped" id="topbar-status-dot"></span>
              <span class="selectable" id="topbar-listen-url">http://127.0.0.1:8318</span>
            </span>
            <span class="topbar-hint" title="Keyboard shortcuts: Ctrl+1 to Ctrl+4">
              <span class="kbd">Ctrl+1–4</span>
            </span>
          </div>
        </header>

        <main class="main-content">
          <!-- Dashboard View -->
          <section class="view active" id="view-dashboard">
            <div class="page-header">
              <div>
                <h1 class="page-title">Dashboard</h1>
                <p class="page-subtitle">Local Gemini Native (genai) → OpenAI translation proxy monitor</p>
              </div>
            </div>

            <div class="card hero-card">
              <div class="hero-left">
                <div class="hero-badges">
                  <span class="live-badge stopped" id="hero-live-badge">
                    <span class="status-dot stopped" id="hero-live-dot"></span>
                    <span id="hero-live-label">Stopped</span>
                  </span>
                  <div class="url-pill">
                    <span class="selectable" id="hero-listen-url">http://127.0.0.1:8318</span>
                    <button class="btn btn-ghost btn-sm" id="btn-copy-listen-url" title="Copy Listening URL" type="button">Copy</button>
                  </div>
                </div>
                <div class="card-desc" id="hero-upstream-line">Upstream: Not configured</div>
              </div>

              <div class="hero-actions">
                <button class="btn btn-emerald" id="btn-start-proxy" type="button">Start</button>
                <button class="btn btn-rose" id="btn-stop-proxy" type="button">Stop</button>
                <button class="btn btn-amber" id="btn-restart-proxy" type="button">Restart</button>
              </div>
            </div>

            <div class="metrics-grid">
              <div class="metric-card" style="--stagger: 0">
                <div class="metric-label">Uptime</div>
                <div class="metric-value tabular" id="metric-uptime">0s</div>
                <div class="metric-sub" id="metric-uptime-sub">Listener idle</div>
              </div>
              <div class="metric-card" style="--stagger: 1">
                <div class="metric-label">Active Connections</div>
                <div class="metric-value tabular" id="metric-active">0</div>
                <div class="metric-sub">In-flight streams &amp; unary</div>
              </div>
              <div class="metric-card" style="--stagger: 2">
                <div class="metric-label">Total Requests</div>
                <div class="metric-value tabular" id="metric-total">0</div>
                <div class="metric-sub">Since last start</div>
              </div>
              <div class="metric-card" style="--stagger: 3">
                <div class="metric-label">Average TTFT</div>
                <div class="metric-value tabular" id="metric-ttft">0 ms</div>
                <div class="metric-sub">Time to first token</div>
              </div>
            </div>

            <div class="card">
              <div class="card-header">
                <div>
                  <div class="card-title">Recent Requests</div>
                  <div class="card-desc">Latest 5 proxied calls</div>
                </div>
                <button class="link-btn" id="btn-goto-logs" type="button">View full Live Logs →</button>
              </div>
              <div class="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Time</th>
                      <th>Endpoint</th>
                      <th>Model</th>
                      <th>Status</th>
                      <th>TTFT</th>
                      <th>Duration</th>
                      <th>Tokens (in/out)</th>
                    </tr>
                  </thead>
                  <tbody id="recent-logs-tbody"></tbody>
                </table>
              </div>
            </div>
          </section>

          <!-- Settings View -->
          <section class="view" id="view-settings">
            <div class="page-header">
              <div>
                <h1 class="page-title">Settings</h1>
                <p class="page-subtitle">Configure upstream credentials, local listener port, and Windows behavior</p>
              </div>
            </div>

            <form class="card" id="settings-form">
              <div class="form-grid">
                <div class="field full">
                  <label for="cfg-upstream">Upstream Base URL</label>
                  <input id="cfg-upstream" class="input" type="text" placeholder="https://api.openai.com/v1" required />
                  <span class="field-hint">Include the API prefix, such as https://api.openai.com/v1</span>
                </div>
                <div class="field">
                  <label for="cfg-upstream-api">Upstream API</label>
                  <select id="cfg-upstream-api" class="input">
                    <option value="chat_completions">OpenAI Compatible (Chat Completions)</option>
                    <option value="responses">OpenAI Responses</option>
                  </select>
                </div>

                <div class="field full">
                  <label for="cfg-openai-key">OpenAI API Key</label>
                  <div class="input-group">
                    <input id="cfg-openai-key" class="input input-with-action" type="password" placeholder="sk-..." autocomplete="off" />
                    <button class="input-action-btn" type="button" data-toggle-secret="cfg-openai-key" title="Show/Hide API Key">Show</button>
                  </div>
                  <span class="field-hint">Sent as Bearer token to your upstream OpenAI-compatible provider</span>
                </div>

                <div class="field">
                  <label for="cfg-port">Listen Port</label>
                  <input id="cfg-port" class="input" type="text" placeholder="8318" required />
                  <span class="field-hint">Localhost port bound on 127.0.0.1 (default: 8318)</span>
                </div>

                <div class="field">
                  <label for="cfg-proxy-key">Proxy API Key (Optional)</label>
                  <div class="input-group">
                    <input id="cfg-proxy-key" class="input input-with-action" type="password" placeholder="Leave blank for open local access" autocomplete="off" />
                    <button class="input-action-btn" type="button" data-toggle-secret="cfg-proxy-key" title="Show/Hide Proxy Key">Show</button>
                  </div>
                  <span class="field-hint">Optional key required via x-goog-api-key, ?key=, or Bearer</span>
                </div>

                <div class="field full">
                  <label for="cfg-effort-models">Reasoning Effort Aliases — Model IDs (Optional)</label>
                  <textarea id="cfg-effort-models" class="input" rows="3" placeholder="Original upstream model IDs, one per line"></textarea>
                  <span class="field-hint">Original upstream IDs, one per line. Opt in only models whose provider accepts low, medium, high, xhigh and max. No support is inferred from model names.</span>
                </div>
              </div>

              <div class="toggle-list">
                <div class="toggle-row">
                  <div>
                    <div class="toggle-title">Enable Reasoning Effort Aliases</div>
                    <div class="toggle-desc">Expose five effort variants for the selected models while preserving their upstream IDs. Client setup and compatibility notes are in Setup Guide.</div>
                  </div>
                  <label class="switch">
                    <input id="cfg-effort-aliases" type="checkbox" aria-label="Enable Reasoning Effort Aliases" />
                    <span class="slider"></span>
                  </label>
                </div>
                <div class="toggle-row">
                  <div>
                    <div class="toggle-title">Automatically Restore Antigravity Image Input</div>
                    <div class="toggle-desc">While the bridge is running, back up and repair GPT image settings if CC Switch rewrites your regular profile. Applies to the local GenAI gateway.</div>
                  </div>
                  <label class="switch">
                    <input id="cfg-auto-repair-vision" type="checkbox" aria-label="Automatically Restore Antigravity Image Input" />
                    <span class="slider"></span>
                  </label>
                </div>
                <div class="toggle-row">
                  <div>
                    <div class="toggle-title">Minimize to System Tray on Close</div>
                    <div class="toggle-desc">Keep the proxy running silently in the Windows tray when closing the window</div>
                  </div>
                  <label class="switch">
                    <input id="cfg-minimize-tray" type="checkbox" />
                    <span class="slider"></span>
                  </label>
                </div>

                <div class="toggle-row">
                  <div>
                    <div class="toggle-title">Start with Windows</div>
                    <div class="toggle-desc">Register under HKCU Run so the proxy launches automatically at login</div>
                  </div>
                  <label class="switch">
                    <input id="cfg-auto-start" type="checkbox" />
                    <span class="slider"></span>
                  </label>
                </div>
              </div>

              <div class="form-actions">
                <span class="topbar-hint">
                  <span class="kbd">Ctrl+S</span>
                  <span>Save &amp; Hot-Reload</span>
                </span>
                <div class="form-actions-right">
                  <button class="btn" id="btn-reload-config" type="button">Reset Changes</button>
                  <button class="btn btn-primary" id="btn-save-config" type="submit">Save &amp; Hot-Reload</button>
                </div>
              </div>
            </form>
          </section>

          <!-- CC Switch & Model Tester View -->
          <section class="view" id="view-ccswitch">
            <div class="page-header">
              <div>
                <h1 class="page-title">Connections &amp; Tester</h1>
                <p class="page-subtitle">Connection details, upstream model verification, and optional client integrations</p>
              </div>
            </div>

            <div class="card">
              <div class="card-header">
                <div>
                  <div class="card-title">Client Connection Details</div>
                  <div class="card-desc">Connect a Gemini Native client to this local proxy. CC Switch setup is covered in Setup Guide.</div>
                </div>
              </div>

              <div class="copy-rows">
                <div class="copy-row">
                  <div class="copy-label">Protocol</div>
                  <div class="copy-value selectable" id="cc-protocol">Gemini Native (genai)</div>
                  <button class="btn btn-sm" data-copy-target="cc-protocol" type="button">Copy</button>
                </div>
                <div class="copy-row">
                  <div class="copy-label">Base URL</div>
                  <div class="copy-value selectable" id="cc-baseurl">http://127.0.0.1:8318</div>
                  <button class="btn btn-sm" data-copy-target="cc-baseurl" type="button">Copy</button>
                </div>
                <div class="copy-row">
                  <div class="copy-label">API Key</div>
                  <div class="copy-value selectable" id="cc-apikey">local-proxy</div>
                  <button class="btn btn-sm" data-copy-target="cc-apikey" type="button">Copy</button>
                </div>
                <div class="copy-row">
                  <div class="copy-label">Fetched Model IDs</div>
                  <div class="copy-value selectable" id="cc-models">Click Fetch Models below to populate</div>
                  <button class="btn btn-sm" id="btn-copy-models" type="button">Copy</button>
                </div>
              </div>

              <div class="callout">
                <strong>Aggregation Mode:</strong> Adding this proxy under <strong>Gemini Native (genai)</strong> lets Antigravity (<code>agy</code>) mix any OpenAI-compatible provider's models alongside native Gemini models inside a single <code>genai</code> model picker, with pass-through SSE streaming and tool-call / thinking translation.
              </div>
            </div>

            <div class="card">
              <div class="card-header">
                <div>
                  <div class="card-title">Antigravity Image Input</div>
                  <div class="card-desc">Check GPT effort aliases in your regular Antigravity profile.</div>
                </div>
              </div>
              <div class="tester-controls">
                <button class="btn btn-sm" id="btn-check-vision" type="button" disabled>Check Status</button>
                <button class="btn btn-primary btn-sm" id="btn-configure-vision" type="button" disabled>Configure Image Input</button>
              </div>
              <div class="callout" id="vision-status" role="status">Open this page in the desktop app to check your configuration.</div>
            </div>

            <div class="card">
              <div class="card-header">
                <div>
                  <div class="card-title">Optional Integration: CC Switch Effort Aliases</div>
                  <div class="card-desc" id="effort-status">Disabled — enable for selected models in Settings.</div>
                </div>
                <button class="btn btn-primary btn-sm" id="btn-copy-gateway" type="button">Copy Gateway JSON</button>
              </div>
              <div class="callout">
                This JSON contains only opted-in models when aliases are enabled. Merge it into the <code>gateway</code> object of this proxy's provider in CC Switch, then save in Routing or Aggregation mode. Keep other models, credentials and context/output limits (copy the base model's limits to its aliases). Do not configure <code>effortVariants</code> on the alias entries.
                <br />Prefer the visual form? See Setup Guide for step-by-step instructions without JSON editing. Native Antigravity labels are Low, Medium, High, Extra, Max. Unsupported upstream levels return an error, never a silent downgrade.
              </div>
              <pre class="gateway-preview selectable" id="gateway-preview"></pre>
            </div>

            <div class="card">
              <div class="card-header">
                <div>
                  <div class="card-title">Upstream Connection &amp; Model Tester</div>
                  <div class="card-desc">Fetch available upstream models and run an end-to-end latency &amp; translation probe</div>
                </div>
                <button class="btn btn-primary btn-sm" id="btn-fetch-models" type="button">Fetch Models</button>
              </div>

              <div class="tester-controls">
                <input id="model-search" class="input sans" type="text" placeholder="Filter fetched models or enter a model ID..." />
                <select id="model-select" class="select" style="max-width: 280px;">
                  <option value="">Select a model...</option>
                </select>
                <select id="test-effort" class="select" aria-label="Reasoning effort for model test">
                  <option value="">Model default</option>
                </select>
                <button class="btn btn-emerald" id="btn-test-model" type="button">Test Model</button>
              </div>

              <div class="model-chips" id="model-chips"></div>
              <div id="test-result-container"></div>
            </div>
          </section>

          <!-- Live Request Log View -->
          <section class="view" id="view-logs">
            <div class="page-header">
              <div>
                <h1 class="page-title">Live Request Log</h1>
                <p class="page-subtitle">Real-time ring buffer of up to 200 requests (newest first)</p>
              </div>
            </div>

            <div class="card">
              <div class="toolbar">
                <div class="toolbar-left">
                  <input id="log-search" class="input sans" type="text" placeholder="Filter by model, endpoint, status, or error..." />
                  <span class="text-muted mono" id="log-count-label" style="font-size: 11.5px;">0 entries</span>
                </div>
                <button class="btn btn-rose btn-sm" id="btn-clear-logs" type="button">Clear Logs</button>
              </div>

              <div class="table-wrap table-scroll">
                <table>
                  <thead>
                    <tr>
                      <th>Timestamp</th>
                      <th>Endpoint</th>
                      <th>Model</th>
                      <th>Status</th>
                      <th>TTFT (ms)</th>
                      <th>Duration (ms)</th>
                      <th>Tokens (in / out)</th>
                      <th>Error</th>
                    </tr>
                  </thead>
                  <tbody id="full-logs-tbody"></tbody>
                </table>
              </div>
            </div>
          </section>
          ${setupGuide}
        </main>
      </div>
    </div>
    <div class="toast-container" id="toast-container"></div>
  `;
}

function positionNavIndicator(view: ViewId): void {
  const indicator = document.getElementById("nav-indicator");
  const activeBtn = document.querySelector<HTMLButtonElement>(`.nav-btn[data-view="${view}"]`);
  if (!indicator) return;
  const y = activeBtn ? activeBtn.offsetTop : VIEW_META[view].index * 36;
  indicator.style.transform = `translateY(${y}px)`;
}

function setActiveView(view: ViewId): void {
  state.activeView = view;
  document.querySelectorAll<HTMLButtonElement>(".nav-btn").forEach((btn) => {
    btn.classList.toggle("active", btn.dataset.view === view);
  });
  document.querySelectorAll<HTMLElement>(".view").forEach((sec) => {
    sec.classList.toggle("active", sec.id === `view-${view}`);
  });
  byId<HTMLSpanElement>("topbar-view-name").textContent = VIEW_META[view].label;
  if (view === "dashboard" || view === "logs") renderLogs();
  if (view === "ccswitch" && isWailsEnv()) void checkAntigravityImages();
  positionNavIndicator(view);
}

function renderStatus(): void {
  const { running, uptimeSec, totalRequests, activeRequests, avgTtftMs } = state.stats;
  const url = listenUrl();
  const port = state.config.port || "8318";

  byId<HTMLSpanElement>("sidebar-status-dot").className = `status-dot ${running ? "running" : "stopped"}`;
  byId<HTMLSpanElement>("sidebar-status-text").textContent = running ? "Running" : "Stopped";
  byId<HTMLSpanElement>("sidebar-port").textContent = `:${port}`;

  byId<HTMLSpanElement>("topbar-status-dot").className = `status-dot ${running ? "running" : "stopped"}`;
  byId<HTMLSpanElement>("topbar-listen-url").textContent = url;

  const heroBadge = byId<HTMLSpanElement>("hero-live-badge");
  const heroDot = byId<HTMLSpanElement>("hero-live-dot");
  const heroLabel = byId<HTMLSpanElement>("hero-live-label");
  heroBadge.className = `live-badge ${running ? "running" : "stopped"}`;
  heroDot.className = `status-dot ${running ? "running" : "stopped"}`;
  heroLabel.textContent = running ? "Running" : "Stopped";

  byId<HTMLSpanElement>("hero-listen-url").textContent = url;
  byId<HTMLDivElement>("hero-upstream-line").textContent = state.config.upstreamBaseUrl
    ? `Upstream: ${state.config.upstreamBaseUrl}`
    : "Upstream: Not configured (set in Settings)";

  const startBtn = byId<HTMLButtonElement>("btn-start-proxy");
  const stopBtn = byId<HTMLButtonElement>("btn-stop-proxy");
  const restartBtn = byId<HTMLButtonElement>("btn-restart-proxy");
  const busy = state.busyAction !== null || state.hydrating;
  startBtn.disabled = busy || running;
  stopBtn.disabled = busy || !running;
  restartBtn.disabled = busy;

  if (state.hydrating) {
    const skel = `<span class="skeleton-pulse"></span>`;
    byId<HTMLDivElement>("metric-uptime").innerHTML = skel;
    byId<HTMLDivElement>("metric-active").innerHTML = skel;
    byId<HTMLDivElement>("metric-total").innerHTML = skel;
    byId<HTMLDivElement>("metric-ttft").innerHTML = skel;
    byId<HTMLDivElement>("metric-uptime-sub").textContent = "Connecting to proxy...";
    return;
  }

  byId<HTMLDivElement>("metric-uptime").textContent = running ? formatUptime(uptimeSec) : "0s";
  byId<HTMLDivElement>("metric-uptime-sub").textContent = running ? "Active listener" : "Listener stopped";
  byId<HTMLDivElement>("metric-active").textContent = String(activeRequests ?? 0);
  byId<HTMLDivElement>("metric-total").textContent = String(totalRequests ?? 0);
  byId<HTMLDivElement>("metric-ttft").textContent = `${avgTtftMs ?? 0} ms`;
}

function renderSettingsForm(): void {
  byId<HTMLInputElement>("cfg-upstream").value = state.config.upstreamBaseUrl || "";
  byId<HTMLSelectElement>("cfg-upstream-api").value = state.config.upstreamApi || "chat_completions";
  byId<HTMLInputElement>("cfg-openai-key").value = state.config.openaiApiKey || "";
  byId<HTMLInputElement>("cfg-port").value = state.config.port || "8318";
  byId<HTMLInputElement>("cfg-proxy-key").value = state.config.proxyApiKey || "";
  byId<HTMLInputElement>("cfg-minimize-tray").checked = Boolean(state.config.minimizeToTray);
  byId<HTMLInputElement>("cfg-auto-start").checked = Boolean(state.config.autoStart);
  byId<HTMLInputElement>("cfg-effort-aliases").checked = Boolean(state.config.effortAliasesEnabled);
  byId<HTMLInputElement>("cfg-auto-repair-vision").checked = Boolean(state.config.autoRepairAntigravityImages);
  byId<HTMLTextAreaElement>("cfg-effort-models").value = (state.config.effortAliasModels ?? []).join("\n");
}

function renderCCSwitch(): void {
  const models = state.models.length > 0 ? state.models : (state.ccSwitch.models ?? []);
  byId<HTMLDivElement>("cc-protocol").textContent = state.ccSwitch.protocol || "Gemini Native (genai)";
  byId<HTMLDivElement>("cc-baseurl").textContent = state.ccSwitch.baseUrl || listenUrl();
  byId<HTMLDivElement>("cc-apikey").textContent = state.ccSwitch.apiKey || state.config.proxyApiKey || "local-proxy";
  const modelsEl = byId<HTMLDivElement>("cc-models");
  if (models.length > 0) {
    modelsEl.textContent = models.join(", ");
    modelsEl.classList.remove("text-muted");
  } else {
    modelsEl.textContent = "Click Fetch Models below to populate";
    modelsEl.classList.add("text-muted");
  }
  const aliases = state.ccSwitch.effortAliases ?? [];
  byId<HTMLDivElement>("effort-status").textContent = aliases.length
    ? `${aliases.length / 5} opted-in model(s) · low / medium / high / xhigh / max`
    : "Disabled — enable for selected models in Settings.";
  byId<HTMLElement>("gateway-preview").textContent = state.ccSwitch.gatewayJson || "Save settings to generate the gateway configuration.";
  byId<HTMLButtonElement>("btn-copy-gateway").disabled = !state.ccSwitch.gatewayJson;
  renderTestEffort();
}

async function checkAntigravityImages(apply = false): Promise<void> {
  const check = byId<HTMLButtonElement>("btn-check-vision");
  const configure = byId<HTMLButtonElement>("btn-configure-vision");
  if (check.dataset.busy) return;
  const status = byId<HTMLElement>("vision-status");
  check.dataset.busy = "true";
  check.disabled = configure.disabled = true;
  status.textContent = apply ? "Updating Antigravity configuration…" : "Checking Antigravity configuration…";
  try {
    const result = await (apply ? api.configureAntigravityImages() : api.checkAntigravityImages());
    if (result.applied) {
      status.textContent = `Image input configured for ${result.aliasCount} GPT aliases. Restart Antigravity to load the new settings. Backup: ${result.backupPath}`;
    } else if (result.ready) {
      status.textContent = `Image input is configured for ${result.aliasCount} GPT aliases across ${result.modelCount} models.`;
    } else {
      status.textContent = `The profile needs an update. Configure Image Input will back up the profile and use the current ${result.modelCount}-model catalog with image input enabled for ${result.aliasCount} GPT aliases.`;
    }
    configure.disabled = result.ready;
  } catch (err) {
    status.textContent = formatError(err);
  } finally {
    delete check.dataset.busy;
    check.disabled = false;
  }
}

function renderTestEffort(): void {
  const select = byId<HTMLSelectElement>("test-effort");
  const previous = select.value;
  const model = state.selectedModel || byId<HTMLInputElement>("model-search").value.trim();
  const aliases = (state.ccSwitch.effortAliases ?? []).filter((a) => a.model === model);
  select.innerHTML = '<option value="">Model default</option>' + aliases.map((a) =>
    `<option value="${escapeHtml(a.id)}">${escapeHtml(a.label)} (${escapeHtml(a.effort)})</option>`
  ).join("");
  if (aliases.some((a) => a.id === previous)) select.value = previous;
  select.disabled = state.testingModel || aliases.length === 0;
}

function renderModels(): void {
  const filter = state.modelFilter.trim().toLowerCase();
  const filtered = filter
    ? state.models.filter((m) => m.toLowerCase().includes(filter))
    : state.models;

  const select = byId<HTMLSelectElement>("model-select");
  const current = state.selectedModel;
  select.innerHTML = [
    `<option value="">Select a model (${filtered.length})...</option>`,
    ...filtered.map(
      (m) => `<option value="${escapeHtml(m)}" ${m === current ? "selected" : ""}>${escapeHtml(m)}</option>`
    ),
  ].join("");

  const chips = byId<HTMLDivElement>("model-chips");
  if (state.models.length === 0) {
    chips.innerHTML = `<span class="text-muted" style="font-size:12px;">No models fetched yet. Click <strong>Fetch Models</strong> to query upstream <code>/models</code>.</span>`;
  } else if (filtered.length === 0) {
    chips.innerHTML = `<span class="text-muted" style="font-size:12px;">No fetched models match "${escapeHtml(state.modelFilter)}". You can still click Test Model to probe that ID directly.</span>`;
  } else {
    chips.innerHTML = filtered
      .map(
        (m) =>
          `<button type="button" class="model-chip ${m === current ? "selected" : ""}" data-model="${escapeHtml(m)}">${escapeHtml(m)}</button>`
      )
      .join("");
  }

  const fetchBtn = byId<HTMLButtonElement>("btn-fetch-models");
  fetchBtn.disabled = state.fetchingModels;
  fetchBtn.innerHTML = state.fetchingModels
    ? `<span class="spinner"></span>Fetching...`
    : "Fetch Models";

  const testBtn = byId<HTMLButtonElement>("btn-test-model");
  testBtn.disabled = state.testingModel;
  testBtn.innerHTML = state.testingModel
    ? `<span class="spinner"></span>Testing...`
    : "Test Model";
  renderTestEffort();
}

function renderTestResult(): void {
  const container = byId<HTMLDivElement>("test-result-container");
  const res = state.testResult;
  if (!res) {
    container.innerHTML = "";
    return;
  }

  const badge = res.ok
    ? `<span class="badge badge-ok">PASS</span>`
    : `<span class="badge badge-err">FAIL</span>`;
  const snippet = res.ok
    ? res.reply || "(empty reply)"
    : res.error || "Unknown error";

  container.innerHTML = `
    <div class="test-result">
      <div class="test-result-header">
        <div style="display:flex;align-items:center;gap:8px;">
          ${badge}
          <span class="mono" style="font-size:12.5px;">${escapeHtml(res.model)}</span>
        </div>
        <div class="test-metrics">
          <span>TTFT: <strong>${res.ttftMs} ms</strong></span>
          <span>Total: <strong>${res.durationMs} ms</strong></span>
        </div>
      </div>
      ${res.upstreamModel ? `<div class="test-route">Upstream: ${escapeHtml(res.upstreamModel)} · reasoning_effort: ${escapeHtml(res.reasoningEffort || "default")}</div>` : ""}
      <div class="test-snippet selectable">${escapeHtml(snippet)}</div>
    </div>
  `;
}

function emptyTableRow(colspan: number, message: string): string {
  return `
    <tr>
      <td colspan="${colspan}" class="empty-state">
        <div class="empty-state-inner">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
            <path d="M3 12h4l3-9 4 18 3-9h4" />
          </svg>
          <span>${escapeHtml(message)}</span>
        </div>
      </td>
    </tr>
  `;
}

function renderImageCounts(log: RequestLog): string {
  const images = log.images;
  if (!images) return "";
  return `<div class="text-secondary">Images: ${images.inline} inline, ${images.tool} tool, ${images.forwarded} forwarded</div>`;
}

function renderLogs(): void {
  byId<HTMLSpanElement>("nav-log-count").textContent = String(state.logs.length);
  const freshId = state.freshLogId;

  if (state.activeView === "dashboard") {
  const recentTbody = byId<HTMLTableSectionElement>("recent-logs-tbody");
  const recent = state.logs.slice(0, 5);
  if (state.hydrating) {
    recentTbody.innerHTML = emptyTableRow(7, "Loading recent activity...");
  } else if (recent.length === 0) {
    recentTbody.innerHTML = emptyTableRow(
      7,
      `No requests recorded yet. Send traffic to ${listenUrl()} to see live metrics.`
    );
  } else {
    recentTbody.innerHTML = recent
      .map(
        (log) => `
        <tr class="${log.id === freshId ? "row-fresh" : ""}">
          <td class="mono text-secondary">${escapeHtml(formatTimestamp(log.timestamp))}</td>
          <td><span class="badge ${endpointBadgeClass(log.endpoint)}">${escapeHtml(log.endpoint || "-")}</span></td>
          <td class="mono" title="${escapeHtml(log.model || "")}">${escapeHtml(log.upstreamModel || log.model || "-")}${log.reasoningEffort ? `<div class="text-secondary">effort: ${escapeHtml(log.reasoningEffort)}</div>` : ""}${renderImageCounts(log)}</td>
          <td><span class="badge ${statusBadgeClass(log.statusCode)}">${log.statusCode || "-"}</span></td>
          <td class="mono">${log.ttftMs} ms</td>
          <td class="mono">${log.durationMs} ms</td>
          <td class="mono text-secondary">${log.promptTokens} / ${log.completionTokens}</td>
        </tr>
      `
      )
      .join("");
  }

  }
  if (state.activeView !== "logs") return;
  const q = state.logFilter.trim().toLowerCase();
  const filtered = q
    ? state.logs.filter((l) => {
        const hay = `${l.model} ${l.upstreamModel ?? ""} ${l.reasoningEffort ?? ""} ${l.endpoint} ${l.statusCode} ${l.error ?? ""}`.toLowerCase();
        return hay.includes(q);
      })
    : state.logs;

  byId<HTMLSpanElement>("log-count-label").textContent =
    filtered.length === state.logs.length
      ? `${state.logs.length} entries`
      : `${filtered.length} of ${state.logs.length} entries`;

  const fullTbody = byId<HTMLTableSectionElement>("full-logs-tbody");
  if (state.hydrating) {
    fullTbody.innerHTML = emptyTableRow(8, "Loading request history...");
  } else if (filtered.length === 0) {
    fullTbody.innerHTML = emptyTableRow(
      8,
      state.logs.length === 0 ? "Waiting for incoming proxy requests..." : "No log entries match your filter."
    );
  } else {
    fullTbody.innerHTML = filtered
      .map(
        (log) => `
        <tr class="${log.id === freshId ? "row-fresh" : ""}">
          <td class="mono text-secondary">${escapeHtml(formatTimestamp(log.timestamp))}</td>
          <td><span class="badge ${endpointBadgeClass(log.endpoint)}">${escapeHtml(log.endpoint || "-")}</span></td>
          <td class="mono" title="${escapeHtml(log.model || "")}">${escapeHtml(log.upstreamModel || log.model || "-")}${log.reasoningEffort ? `<div class="text-secondary">effort: ${escapeHtml(log.reasoningEffort)}</div>` : ""}${renderImageCounts(log)}</td>
          <td><span class="badge ${statusBadgeClass(log.statusCode)}">${log.statusCode || "-"}</span></td>
          <td class="mono">${log.ttftMs}</td>
          <td class="mono">${log.durationMs}</td>
          <td class="mono text-secondary">${log.promptTokens} / ${log.completionTokens}</td>
          <td class="error-cell" title="${escapeHtml(log.error ?? "")}">${escapeHtml(log.error || "—")}</td>
        </tr>
      `
      )
      .join("");
  }
}

async function refreshCCSwitchInfo(): Promise<void> {
  if (!isWailsEnv()) return;
  try {
    const info = await api.getCCSwitchInfo();
    state.ccSwitch = info;
    if (info.models && info.models.length > 0 && state.models.length === 0) {
      state.models = info.models;
      if (!state.selectedModel) {
        state.selectedModel = info.models[0];
      }
      renderModels();
    }
    renderCCSwitch();
  } catch (err) {
    showToast(`Failed to refresh CC Switch info: ${formatError(err)}`, "error");
  }
}

async function handleProxyAction(action: "start" | "stop" | "restart"): Promise<void> {
  state.busyAction = action;
  renderStatus();
  try {
    let stats: Stats;
    if (action === "start") {
      stats = await api.startProxy();
      showToast("Proxy started", "success");
    } else if (action === "stop") {
      stats = await api.stopProxy();
      showToast("Proxy stopped", "info");
    } else {
      stats = await api.restartProxy();
      showToast("Proxy restarted", "success");
    }
    state.stats = stats;
    await refreshCCSwitchInfo();
  } catch (err) {
    showToast(`Proxy ${action} failed: ${formatError(err)}`, "error");
  } finally {
    state.busyAction = null;
    renderStatus();
  }
}

async function handleSaveConfig(event?: Event): Promise<void> {
  event?.preventDefault();
  if (state.savingConfig) return;

  const port = byId<HTMLInputElement>("cfg-port").value.trim();
  const upstreamBaseUrl = byId<HTMLInputElement>("cfg-upstream").value.trim();
  if (!port || !/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535) {
    showToast("Listen Port must be a valid TCP port (1–65535).", "error");
    return;
  }
  if (!upstreamBaseUrl) {
    showToast("Upstream Base URL is required.", "error");
    return;
  }

  const nextCfg: Config = {
    port,
    upstreamBaseUrl,
    upstreamApi: byId<HTMLSelectElement>("cfg-upstream-api").value === "responses" ? "responses" : "chat_completions",
    openaiApiKey: byId<HTMLInputElement>("cfg-openai-key").value.trim(),
    proxyApiKey: byId<HTMLInputElement>("cfg-proxy-key").value.trim(),
    minimizeToTray: byId<HTMLInputElement>("cfg-minimize-tray").checked,
    autoRepairAntigravityImages: byId<HTMLInputElement>("cfg-auto-repair-vision").checked,
    autoStart: byId<HTMLInputElement>("cfg-auto-start").checked,
    effortAliasesEnabled: byId<HTMLInputElement>("cfg-effort-aliases").checked,
    effortAliasModels: byId<HTMLTextAreaElement>("cfg-effort-models").value.split(/\r?\n/).map((m) => m.trim()).filter(Boolean),
  };

  state.savingConfig = true;
  const saveBtn = byId<HTMLButtonElement>("btn-save-config");
  saveBtn.disabled = true;
  saveBtn.innerHTML = `<span class="spinner"></span>Saving &amp; Reloading...`;

  try {
    const stats = await api.saveConfig(nextCfg);
    state.config = await api.getConfig();
    state.stats = stats;
    renderSettingsForm();
    renderStatus();
    await refreshCCSwitchInfo();
    showToast("Configuration saved and proxy hot-reloaded.", "success");
  } catch (err) {
    showToast(`Save failed: ${formatError(err)}`, "error");
  } finally {
    state.savingConfig = false;
    saveBtn.disabled = false;
    saveBtn.textContent = "Save & Hot-Reload";
  }
}

async function handleFetchModels(): Promise<void> {
  if (state.fetchingModels) return;
  state.fetchingModels = true;
  renderModels();
  try {
    const models = await api.fetchModels();
    state.models = Array.isArray(models) ? models : [];
    if (state.models.length > 0 && !state.models.includes(state.selectedModel)) {
      state.selectedModel = state.models[0];
    }
    await refreshCCSwitchInfo();
    renderCCSwitch();
    showToast(`Fetched ${state.models.length} upstream model(s).`, "success");
  } catch (err) {
    showToast(`Fetch models failed: ${formatError(err)}`, "error");
  } finally {
    state.fetchingModels = false;
    renderModels();
  }
}

async function handleTestModel(): Promise<void> {
  if (state.testingModel) return;
  const searchVal = byId<HTMLInputElement>("model-search").value.trim();
  const model = byId<HTMLSelectElement>("test-effort").value || state.selectedModel || searchVal;
  if (!model) {
    showToast("Select or enter a model ID to test.", "error");
    return;
  }

  state.testingModel = true;
  renderModels();
  try {
    const result = await api.testModel(model);
    state.testResult = result;
    renderTestResult();
    if (result.ok) {
      showToast(`Model ${result.model} passed (TTFT ${result.ttftMs} ms).`, "success");
    } else {
      showToast(`Model ${result.model} failed: ${result.error || "Unknown error"}`, "error");
    }
  } catch (err) {
    state.testResult = {
      ok: false,
      model,
      reply: "",
      ttftMs: 0,
      durationMs: 0,
      error: formatError(err),
    };
    renderTestResult();
    showToast(`Test failed: ${formatError(err)}`, "error");
  } finally {
    state.testingModel = false;
    renderModels();
  }
}

async function handleClearLogs(): Promise<void> {
  try {
    await api.clearLogs();
    state.logs = [];
    state.freshLogId = null;
    renderLogs();
    showToast("Request logs cleared.", "info");
  } catch (err) {
    showToast(`Failed to clear logs: ${formatError(err)}`, "error");
  }
}

function bindEvents(): void {
  // Sidebar navigation
  byId<HTMLElement>("nav-list").addEventListener("click", (e) => {
    const btn = (e.target as HTMLElement).closest<HTMLButtonElement>(".nav-btn");
    if (!btn?.dataset.view) return;
    setActiveView(btn.dataset.view as ViewId);
  });

  byId<HTMLButtonElement>("btn-goto-logs").addEventListener("click", () => {
    setActiveView("logs");
  });

  // Keyboard shortcuts: Ctrl+1..4 for views, Ctrl+S on Settings
  window.addEventListener("keydown", (e) => {
    if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
    const key = e.key.toLowerCase();
    if (key === "1") {
      e.preventDefault();
      setActiveView("dashboard");
    } else if (key === "2") {
      e.preventDefault();
      setActiveView("settings");
    } else if (key === "3") {
      e.preventDefault();
      setActiveView("ccswitch");
    } else if (key === "4") {
      e.preventDefault();
      setActiveView("logs");
    } else if (key === "5") {
      e.preventDefault();
      setActiveView("guide");
    } else if (key === "s" && state.activeView === "settings") {
      e.preventDefault();
      void handleSaveConfig();
    }
  });

  window.addEventListener("resize", () => {
    positionNavIndicator(state.activeView);
  });

  // Dashboard actions
  byId<HTMLButtonElement>("btn-start-proxy").addEventListener("click", () => void handleProxyAction("start"));
  byId<HTMLButtonElement>("btn-stop-proxy").addEventListener("click", () => void handleProxyAction("stop"));
  byId<HTMLButtonElement>("btn-restart-proxy").addEventListener("click", () => void handleProxyAction("restart"));

  const copyListenBtn = byId<HTMLButtonElement>("btn-copy-listen-url");
  copyListenBtn.addEventListener("click", async () => {
    const ok = await copyToClipboard(listenUrl());
    if (ok) flashCopied(copyListenBtn);
    showToast(ok ? "Copied listening URL" : "Copy failed", ok ? "success" : "error");
  });

  // Settings form
  byId<HTMLFormElement>("settings-form").addEventListener("submit", (e) => void handleSaveConfig(e));
  byId<HTMLButtonElement>("btn-reload-config").addEventListener("click", () => {
    renderSettingsForm();
    showToast("Reverted unsaved changes.", "info");
  });

  document.querySelectorAll<HTMLButtonElement>("[data-toggle-secret]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const targetId = btn.dataset.toggleSecret;
      if (!targetId) return;
      const input = byId<HTMLInputElement>(targetId);
      const hidden = input.type === "password";
      input.type = hidden ? "text" : "password";
      btn.textContent = hidden ? "Hide" : "Show";
    });
  });

  // CC Switch quick copy
  document.querySelectorAll<HTMLButtonElement>("[data-copy-target]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const targetId = btn.dataset.copyTarget;
      if (!targetId) return;
      const text = byId<HTMLElement>(targetId).textContent?.trim() ?? "";
      const ok = await copyToClipboard(text);
      if (ok) flashCopied(btn);
      showToast(ok ? "Copied to clipboard" : "Copy failed", ok ? "success" : "error");
    });
  });

  const copyModelsBtn = byId<HTMLButtonElement>("btn-copy-models");
  copyModelsBtn.addEventListener("click", async () => {
    const models = state.models.length > 0 ? state.models : (state.ccSwitch.models ?? []);
    if (models.length === 0) {
      showToast("No models fetched yet. Click Fetch Models first.", "info");
      return;
    }
    const ok = await copyToClipboard(models.join(", "));
    if (ok) flashCopied(copyModelsBtn);
    showToast(ok ? `Copied ${models.length} model ID(s)` : "Copy failed", ok ? "success" : "error");
  });

  const copyGatewayBtn = byId<HTMLButtonElement>("btn-copy-gateway");
  copyGatewayBtn.addEventListener("click", async () => {
    const ok = await copyToClipboard(state.ccSwitch.gatewayJson);
    if (ok) flashCopied(copyGatewayBtn);
    showToast(ok ? "Gateway JSON copied. Merge it into this provider in CC Switch." : "Copy failed", ok ? "success" : "error");
  });

  // Model Tester
  byId<HTMLButtonElement>("btn-check-vision").disabled = !isWailsEnv();
  byId<HTMLButtonElement>("btn-check-vision").addEventListener("click", () => void checkAntigravityImages());
  byId<HTMLButtonElement>("btn-configure-vision").addEventListener("click", () => void checkAntigravityImages(true));
  byId<HTMLButtonElement>("btn-fetch-models").addEventListener("click", () => void handleFetchModels());
  byId<HTMLButtonElement>("btn-test-model").addEventListener("click", () => void handleTestModel());

  byId<HTMLInputElement>("model-search").addEventListener("input", (e) => {
    state.modelFilter = (e.target as HTMLInputElement).value;
    renderModels();
  });

  byId<HTMLSelectElement>("model-select").addEventListener("change", (e) => {
    state.selectedModel = (e.target as HTMLSelectElement).value;
    renderModels();
  });

  byId<HTMLDivElement>("model-chips").addEventListener("click", (e) => {
    const chip = (e.target as HTMLElement).closest<HTMLButtonElement>(".model-chip");
    if (!chip?.dataset.model) return;
    state.selectedModel = chip.dataset.model;
    renderModels();
  });

  // Logs
  byId<HTMLInputElement>("log-search").addEventListener("input", (e) => {
    state.logFilter = (e.target as HTMLInputElement).value;
    renderLogs();
  });

  byId<HTMLButtonElement>("btn-clear-logs").addEventListener("click", () => void handleClearLogs());
}

async function bootstrap(): Promise<void> {
  renderShell();
  bindEvents();
  positionNavIndicator(state.activeView);
  renderStatus();
  renderSettingsForm();
  renderCCSwitch();
  renderModels();
  renderLogs();

  if (!isWailsEnv()) {
    state.hydrating = false;
    renderStatus();
    renderLogs();
    showToast("Preview mode (Wails backend not attached).", "info");
    return;
  }

  onWailsEvent<Stats>("proxy:status", (stats) => {
    if (!stats) return;
    state.stats = stats;
    state.hydrating = false;
    renderStatus();
  });

  onWailsEvent<RequestLog>("proxy:log", (entry) => {
    if (!entry) return;
    state.freshLogId = entry.id;
    state.logs = [entry, ...state.logs.filter((x) => x.id !== entry.id)].slice(0, MAX_LOGS);
    scheduleLogRender();
  });

  onWailsEvent<AntigravityImageStatus>("antigravity:images-repaired", (result) => {
    if (!result?.applied) return;
    showToast("Antigravity image input restored. Restart Antigravity to load the updated settings.", "success");
    if (state.activeView === "ccswitch") void checkAntigravityImages();
  });

  try {
    const [status, cfg, logs, ccInfo] = await Promise.all([
      api.getStatus(),
      api.getConfig(),
      api.getLogs(),
      api.getCCSwitchInfo(),
    ]);
    state.stats = status;
    state.config = cfg;
    state.logs = Array.isArray(logs) ? logs.slice(0, MAX_LOGS) : [];
    state.ccSwitch = ccInfo;
    if (ccInfo.models && ccInfo.models.length > 0) {
      state.models = ccInfo.models;
      state.selectedModel = ccInfo.models[0];
    }
  } catch (err) {
    showToast(`Initial load error: ${formatError(err)}`, "error");
  } finally {
    state.hydrating = false;
    renderStatus();
    renderSettingsForm();
    renderCCSwitch();
    renderModels();
    renderLogs();
  }
}

void bootstrap();
