import type {
  BootstrapData,
  ClipboardImportResult,
  ConnectionStatus,
  DiagnosticEntry,
  ImportResult,
  LatencyResult,
  Profile,
  ProfileSummary,
  RefreshResult,
  RunningApplication,
  InstalledBrowser,
  Settings,
  Subscription,
} from "./types";
import { mockAPI } from "./mock";

export type AppAPI = {
  Bootstrap(): Promise<BootstrapData>;
  ListProfiles(): Promise<ProfileSummary[]>;
  GetProfile(id: string): Promise<Profile>;
  SaveProfile(profile: Profile): Promise<ProfileSummary>;
  DeleteProfile(id: string): Promise<void>;
  ImportLinks(content: string): Promise<ImportResult>;
  ImportClipboard(): Promise<ClipboardImportResult>;
  ListSubscriptions(): Promise<Subscription[]>;
  GetSubscription(id: string): Promise<Subscription>;
  SaveSubscription(item: Subscription): Promise<Subscription>;
  DeleteSubscription(id: string): Promise<void>;
  RefreshSubscription(id: string): Promise<RefreshResult>;
  Connect(profileId: string, mode: string): Promise<ConnectionStatus>;
  Disconnect(): Promise<ConnectionStatus>;
  GetStatus(): Promise<ConnectionStatus>;
  TestLatency(ids: string[]): Promise<LatencyResult[]>;
  GetSettings(): Promise<Settings>;
  SaveSettings(settings: Settings): Promise<Settings>;
  ListRunningApplications(): Promise<RunningApplication[]>;
  ListInstalledBrowsers(): Promise<InstalledBrowser[]>;
  LaunchVPNBrowser(browserId: string, urls: string[]): Promise<void>;
  LaunchBrowserWorkspace(browserId: string, urls: string[], route: "vpn" | "direct"): Promise<void>;
  SelectDirectApplication(): Promise<string>;
  GetDiagnostics(): Promise<DiagnosticEntry[]>;
  ClearDiagnostics(): Promise<void>;
};

declare global {
  interface Window {
    go?: { main?: { App?: AppAPI } };
  }
}

const unavailable = new Proxy(
  {},
  {
    get() {
      return () => Promise.reject(new Error("Wails backend is not available"));
    },
  },
) as AppAPI;

export function api(): AppAPI {
  return window.go?.main?.App ?? (import.meta.env.DEV ? mockAPI : unavailable);
}
