export type ConnectionState = "stopped" | "starting" | "connected" | "degraded" | "stopping" | "error";
export type ConnectionMode = "system_proxy" | "tun";
export type Locale = "ru" | "en";
export type AppRoutingMode = "all_vpn" | "selected_vpn";

export interface ProfileSummary {
  id: string;
  name: string;
  protocol: "vless" | "socks5";
  server: string;
  port: number;
  transport: "" | "tcp" | "ws" | "grpc" | "http" | "httpupgrade";
  security: "" | "tls" | "reality";
  sourceId?: string;
  latencyMs?: number;
  latencyStatus?: string;
}

export interface Profile extends ProfileSummary {
  userId: string;
  username?: string;
  password?: string;
  flow?: string;
  sni?: string;
  alpn?: string[];
  fingerprint?: string;
  allowInsecure?: boolean;
  realityPublicKey?: string;
  realityShortId?: string;
  host?: string;
  path?: string;
  serviceName?: string;
  nameOverridden?: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface Subscription {
  id: string;
  name: string;
  url: string;
  lastRefresh?: string;
  lastError?: string;
  createdAt?: string;
}

export interface Settings {
  mode: ConnectionMode;
  locale: Locale;
  dohUrl: string;
  strictRoute: boolean;
  bypassRussianServices: boolean;
  directApps: string[];
  vpnApps: string[];
  appRoutingMode: AppRoutingMode;
  localProxyPort: number;
  localDirectProxyPort: number;
  launchAtLogin: boolean;
  autoConnect: boolean;
  minimizeToTray: boolean;
  lastProfileId?: string;
  latencyTestUrl: string;
}

export interface RunningApplication {
  name: string;
  title: string;
  path: string;
  icon?: string;
  pids: number[];
  processCount: number;
  hasWindow: boolean;
}

export interface InstalledBrowser {
  id: string;
  name: string;
  path: string;
  icon?: string;
}

export interface TrafficStats {
  uploadRate: number;
  downloadRate: number;
  uploadTotal: number;
  downloadTotal: number;
  connections: number;
}

export interface ConnectionStatus {
  state: ConnectionState;
  activeProfileId?: string;
  mode?: ConnectionMode;
  since?: string;
  lastError?: string;
  proxyPort?: number;
  directProxyPort?: number;
  stats: TrafficStats;
}

export interface DiagnosticEntry {
  time: string;
  level: string;
  message: string;
}

export interface BootstrapData {
  version: string;
  profiles: ProfileSummary[];
  subscriptions: Subscription[];
  settings: Settings;
  status: ConnectionStatus;
}

export interface ImportResult {
  imported: ProfileSummary[];
  errors?: string[];
}

export interface ClipboardImportResult {
  kind: "profiles" | "subscription";
  imported?: ProfileSummary[];
  subscriptionId?: string;
  subscriptionName?: string;
  warnings?: string[];
}

export interface RefreshResult {
  subscriptionId: string;
  profiles: ProfileSummary[];
  warnings?: string[];
  refreshedAt: string;
}

export interface LatencyResult {
  profileId: string;
  ms?: number;
  status: string;
  error?: string;
}
