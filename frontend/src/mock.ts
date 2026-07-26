import type { AppAPI } from "./api";
import type {
  BootstrapData,
  ConnectionStatus,
  DiagnosticEntry,
  Profile,
  ProfileSummary,
  RunningApplication,
  Settings,
  Subscription,
} from "./types";

const emptyStats = () => ({ uploadRate: 0, downloadRate: 0, uploadTotal: 0, downloadTotal: 0, connections: 0 });
let settings: Settings = {
  mode: "system_proxy",
  locale: "ru",
  dohUrl: "https://cloudflare-dns.com/dns-query",
  strictRoute: true,
  bypassRussianServices: true,
  directApps: [],
  launchAtLogin: false,
  autoConnect: false,
  minimizeToTray: true,
  lastProfileId: "demo-reality",
  latencyTestUrl: "https://cp.cloudflare.com/generate_204",
};
let profiles: Profile[] = [
  {
    id: "demo-reality", name: "🇩🇪 Frankfurt · Reality", protocol: "vless", server: "de.example.net", port: 443,
    userId: "11111111-1111-4111-8111-111111111111", transport: "tcp", security: "reality",
    flow: "xtls-rprx-vision", sni: "www.microsoft.com", fingerprint: "chrome",
    realityPublicKey: "demo-public-key", realityShortId: "a1b2c3d4",
  },
  {
    id: "demo-ws", name: "🇳🇱 Amsterdam · WebSocket", protocol: "vless", server: "nl.example.net", port: 443,
    userId: "22222222-2222-4222-8222-222222222222", transport: "ws", security: "tls",
    sni: "nl.example.net", host: "nl.example.net", path: "/vless", sourceId: "demo-sub",
  },
  {
    id: "demo-grpc", name: "🇫🇮 Helsinki · gRPC", protocol: "vless", server: "fi.example.net", port: 443,
    userId: "33333333-3333-4333-8333-333333333333", transport: "grpc", security: "tls",
    sni: "fi.example.net", serviceName: "vless-grpc", sourceId: "demo-sub",
  },
];
let subscriptions: Subscription[] = [{ id: "demo-sub", name: "Team subscription", url: "https://example.net/subscription" }];
let status: ConnectionStatus = { state: "stopped", stats: emptyStats() };
let diagnostics: DiagnosticEntry[] = [
  { time: new Date().toISOString(), level: "info", message: "Vless VPN started" },
  { time: new Date().toISOString(), level: "info", message: "Development preview uses local sample data" },
];
const runningApplications: RunningApplication[] = [
  { name: "chrome.exe", title: "GitHub · Google Chrome", path: "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe" },
  { name: "Telegram.exe", title: "Telegram", path: "C:\\Users\\Demo\\AppData\\Roaming\\Telegram Desktop\\Telegram.exe" },
  { name: "Code.exe", title: "vless-vpn — Visual Studio Code", path: "C:\\Users\\Demo\\AppData\\Local\\Programs\\Microsoft VS Code\\Code.exe" },
  { name: "Spotify.exe", title: "Spotify Premium", path: "C:\\Users\\Demo\\AppData\\Roaming\\Spotify\\Spotify.exe" },
];

const summary = (profile: Profile): ProfileSummary => ({
  id: profile.id, name: profile.name, protocol: profile.protocol, server: profile.server, port: profile.port,
  transport: profile.transport, security: profile.security, sourceId: profile.sourceId,
});
const clone = <T,>(value: T): T => structuredClone(value);

export const mockAPI: AppAPI = {
  async Bootstrap(): Promise<BootstrapData> {
    return clone({ version: "1.2.1-dev", profiles: profiles.map(summary), subscriptions, settings, status });
  },
  async ListProfiles() { return clone(profiles.map(summary)); },
  async GetProfile(id) {
    const profile = profiles.find((item) => item.id === id);
    if (!profile) throw new Error("Profile not found");
    return clone(profile);
  },
  async SaveProfile(profile) {
    const saved = { ...profile, id: profile.id || `profile-${Date.now()}` };
    profiles = [...profiles.filter((item) => item.id !== saved.id), saved];
    return clone(summary(saved));
  },
  async DeleteProfile(id) { profiles = profiles.filter((item) => item.id !== id); },
  async ImportLinks(content) {
    if (!content.includes("vless://")) throw new Error("No VLESS links found");
    const imported = { ...profiles[0], id: `import-${Date.now()}`, name: "Imported VLESS" };
    profiles = [...profiles, imported];
    return { imported: [summary(imported)], errors: [] };
  },
  async ImportClipboard() {
    const imported = { ...profiles[0], id: `clipboard-${Date.now()}`, name: "Clipboard VLESS" };
    profiles = [...profiles, imported];
    return { kind: "profiles", imported: [summary(imported)], warnings: [] };
  },
  async ListSubscriptions() { return clone(subscriptions); },
  async GetSubscription(id) {
    const item = subscriptions.find((subscription) => subscription.id === id);
    if (!item) throw new Error("Subscription not found");
    return clone(item);
  },
  async SaveSubscription(item) {
    const saved = { ...item, id: item.id || `subscription-${Date.now()}` };
    subscriptions = [...subscriptions.filter((subscription) => subscription.id !== saved.id), saved];
    return clone(saved);
  },
  async DeleteSubscription(id) { subscriptions = subscriptions.filter((item) => item.id !== id); },
  async RefreshSubscription(id) {
    return { subscriptionId: id, profiles: profiles.filter((item) => item.sourceId === id).map(summary), refreshedAt: new Date().toISOString() };
  },
  async Connect(profileId, mode) {
    status = { state: "connected", activeProfileId: profileId, mode: mode as Settings["mode"], since: new Date().toISOString(), stats: emptyStats() };
    return clone(status);
  },
  async Disconnect() { status = { state: "stopped", stats: emptyStats() }; return clone(status); },
  async GetStatus() { return clone(status); },
  async TestLatency(ids) { return ids.map((profileId, index) => ({ profileId, ms: 48 + index * 17, status: "ok" })); },
  async GetSettings() { return clone(settings); },
  async SaveSettings(next) { settings = clone(next); return clone(settings); },
  async ListRunningApplications() { return clone(runningApplications); },
  async SelectDirectApplication() { return "C:\\Program Files\\Example\\Example.exe"; },
  async GetDiagnostics() { return clone(diagnostics); },
  async ClearDiagnostics() { diagnostics = []; },
};
