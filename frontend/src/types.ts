export interface Config {
  port: string;
  upstreamBaseUrl: string;
  openaiApiKey: string;
  proxyApiKey: string;
  autoStart: boolean;
  minimizeToTray: boolean;
}

export interface Stats {
  running: boolean;
  listenAddr: string;
  uptimeSec: number;
  totalRequests: number;
  activeRequests: number;
  avgTtftMs: number;
}

export interface RequestLog {
  id: number;
  timestamp: string;
  endpoint: string;
  model: string;
  statusCode: number;
  ttftMs: number;
  durationMs: number;
  promptTokens: number;
  completionTokens: number;
  error?: string;
}

export interface TestResult {
  ok: boolean;
  model: string;
  reply: string;
  ttftMs: number;
  durationMs: number;
  error?: string;
}

export interface CCSwitchInfo {
  protocol: string;
  baseUrl: string;
  apiKey: string;
  models: string[];
}

export type ViewId = "dashboard" | "settings" | "ccswitch" | "logs";
