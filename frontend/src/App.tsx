import { useCallback, useEffect, useMemo, useState } from "react";
import "flag-icons/css/flag-icons.min.css";
import { api } from "./api";
import { profileCountryCode, profileDisplayName } from "./country";
import { translator } from "./i18n";
import { formatLatency } from "./latency";
import type {
  BootstrapData,
  ConnectionMode,
  ConnectionStatus,
  InstalledBrowser,
  LatencyResult,
  Profile,
  ProfileSummary,
  RunningApplication,
  Settings,
  Subscription,
} from "./types";

type Tab = "overview" | "profiles" | "apps" | "settings";
type AppsPanel = "processes" | "browser";
type ModalName = "none" | "profile" | "subscription" | "application";

const emptyStats = { uploadRate: 0, downloadRate: 0, uploadTotal: 0, downloadTotal: 0, connections: 0 };
const emptyStatus: ConnectionStatus = { state: "stopped", stats: emptyStats };

const newProfile = (): Profile => ({
  id: "", name: "", protocol: "vless", server: "", port: 443, userId: "", username: "", password: "", transport: "tcp",
  security: "reality", flow: "xtls-rprx-vision", sni: "", fingerprint: "chrome",
  realityPublicKey: "", realityShortId: "", path: "/", host: "", serviceName: "",
});

function App() {
  const [data, setData] = useState<BootstrapData | null>(null);
  const [status, setStatus] = useState<ConnectionStatus>(emptyStatus);
  const [tab, setTab] = useState<Tab>("overview");
  const [selectedId, setSelectedId] = useState("");
  const [modal, setModal] = useState<ModalName>("none");
  const [profileDraft, setProfileDraft] = useState<Profile>(newProfile());
  const [subscriptionDraft, setSubscriptionDraft] = useState<Subscription>({ id: "", name: "", url: "" });
  const [runningApplications, setRunningApplications] = useState<RunningApplication[]>([]);
  const [applicationSearch, setApplicationSearch] = useState("");
  const [applicationsLoading, setApplicationsLoading] = useState(false);
  const [appsPanel, setAppsPanel] = useState<AppsPanel>("processes");
  const [showAllProcesses, setShowAllProcesses] = useState(false);
  const [installedBrowsers, setInstalledBrowsers] = useState<InstalledBrowser[]>([]);
  const [selectedBrowserId, setSelectedBrowserId] = useState("");
  const [browserURLs, setBrowserURLs] = useState("");
  const [latencies, setLatencies] = useState<Record<string, LatencyResult>>({});
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<{ kind: "ok" | "error"; text: string } | null>(null);

  const t = useMemo(() => translator(data?.settings.locale ?? "ru"), [data?.settings.locale]);
  const profiles = data?.profiles ?? [];
  const subscriptions = data?.subscriptions ?? [];
  const settings = data?.settings;
  const selected = profiles.find((profile) => profile.id === selectedId);
  const active = profiles.find((profile) => profile.id === status.activeProfileId) ?? selected;
  const running = status.state === "connected" || status.state === "degraded";
  const changing = status.state === "starting" || status.state === "stopping";

  const showError = useCallback((error: unknown) => {
    setNotice({ kind: "error", text: error instanceof Error ? error.message : String(error) });
  }, []);

  const reload = useCallback(async () => {
    const next = await api().Bootstrap();
    setData(next);
    setStatus(next.status);
    setSelectedId((current) => current || next.settings.lastProfileId || next.profiles[0]?.id || "");
  }, []);

  useEffect(() => { reload().catch(showError); }, [reload, showError]);
  useEffect(() => {
    if (busy) return;
    let cancelled = false;
    let pending = false;
    const timer = window.setInterval(() => {
      if (pending) return;
      pending = true;
      api().GetStatus().then((next) => { if (!cancelled) setStatus(next); })
        .catch(() => undefined).finally(() => { pending = false; });
    }, 1000);
    return () => { cancelled = true; window.clearInterval(timer); };
  }, [busy]);
  useEffect(() => {
    if (tab !== "apps") return;
    void loadRunningApplications();
    api().ListInstalledBrowsers().then((items) => {
      setInstalledBrowsers(items);
      setSelectedBrowserId((current) => current || items[0]?.id || "");
    }).catch(showError);
  }, [tab, showError]);

  const connectionLabel = status.state === "connected" ? t("connected")
    : status.state === "degraded" ? t("degraded")
      : changing ? t("connecting")
        : status.state === "error" ? t("error") : t("disconnected");

  async function toggleConnection() {
    if (!settings || changing || (!running && !selectedId)) return;
    setBusy(true);
    setNotice(null);
    setStatus((current) => ({ ...current, state: running ? "stopping" : "starting", lastError: "" }));
    try {
      setStatus(running ? await api().Disconnect() : await api().Connect(selectedId, settings.mode));
      await reload();
    } catch (error) {
      const failedProfile = profiles.find((profile) => profile.id === selectedId);
      setNotice({
        kind: "error",
        text: failedProfile?.protocol === "socks5" ? t("socks5Unavailable") : t("connectionUnavailable"),
      });
      try { setStatus(await api().GetStatus()); } catch { /* keep the friendly connection error */ }
    } finally { setBusy(false); }
  }

  async function importFromClipboard() {
    setBusy(true);
    setNotice(null);
    try {
      const result = await api().ImportClipboard();
      await reload();
      const imported = result.imported ?? [];
      if (imported[0]) setSelectedId(imported[0].id);
      const message = result.kind === "subscription"
        ? `${t("clipboardSubscription")}: ${result.subscriptionName ?? "VLESS"}`
        : `${t("clipboardProfiles")}: ${imported.length}`;
      const warning = result.warnings?.[0];
      setNotice({ kind: warning ? "error" : "ok", text: warning ? `${message}. ${warning}` : message });
    } catch (error) { showError(error); } finally { setBusy(false); }
  }

  async function openProfile(id?: string) {
    if (!id) setProfileDraft(newProfile());
    else {
      try { setProfileDraft(await api().GetProfile(id)); }
      catch (error) { showError(error); return; }
    }
    setModal("profile");
  }

  async function saveProfile() {
    setBusy(true);
    try {
      await api().SaveProfile({ ...profileDraft, alpn: normaliseList(profileDraft.alpn) });
      setModal("none");
      await reload();
    } catch (error) { showError(error); } finally { setBusy(false); }
  }

  async function deleteProfile(id: string) {
    if (!window.confirm(t("confirmDelete"))) return;
    try {
      await api().DeleteProfile(id);
      if (selectedId === id) setSelectedId("");
      await reload();
    } catch (error) { showError(error); }
  }

  async function openSubscription(id: string) {
    try { setSubscriptionDraft(await api().GetSubscription(id)); setModal("subscription"); }
    catch (error) { showError(error); }
  }

  async function saveSubscription() {
    setBusy(true);
    try {
      const saved = await api().SaveSubscription(subscriptionDraft);
      setModal("none");
      await api().RefreshSubscription(saved.id);
      await reload();
    } catch (error) { showError(error); } finally { setBusy(false); }
  }

  async function refreshSubscription(id: string) {
    setBusy(true);
    try { await api().RefreshSubscription(id); await reload(); }
    catch (error) { showError(error); } finally { setBusy(false); }
  }

  async function deleteSubscription(id: string) {
    if (!window.confirm(t("confirmDelete"))) return;
    try { await api().DeleteSubscription(id); await reload(); }
    catch (error) { showError(error); }
  }

  async function testLatency(ids: string[]) {
    setBusy(true);
    setLatencies((current) => ({
      ...current,
      ...Object.fromEntries(ids.map((profileId) => [profileId, { profileId, ms: 0, status: "pending" }])),
    }));
    try {
      const results = await api().TestLatency(ids);
      setLatencies((current) => ({ ...current, ...Object.fromEntries(results.map((item) => [item.profileId, item])) }));
      return results;
    } catch (error) {
      setLatencies((current) => ({
        ...current,
        ...Object.fromEntries(ids.map((profileId) => [profileId, { profileId, ms: 0, status: "error" }])),
      }));
      showError(error);
      return [];
    } finally { setBusy(false); }
  }

  async function selectBestProfile() {
    const results = await testLatency(profiles.map((profile) => profile.id));
    const best = results.filter((item) => item.status === "ok" && (item.ms ?? 0) > 0).sort((left, right) => (left.ms ?? Infinity) - (right.ms ?? Infinity))[0];
    if (!best) {
      setNotice({ kind: "error", text: t("noWorkingProfiles") });
      return;
    }
    setSelectedId(best.profileId);
    setNotice({ kind: "ok", text: `${t("smartSelected")}: ${Math.round(best.ms ?? 0)} ms` });
  }

  async function saveSettings(next: Settings): Promise<boolean> {
    try {
      const saved = await api().SaveSettings(next);
      setData((current) => current ? { ...current, settings: saved } : current);
      setNotice({ kind: "ok", text: translator(saved.locale)("saved") });
      return true;
    } catch (error) {
      showError(error);
      return false;
    }
  }

  async function loadRunningApplications() {
    setApplicationsLoading(true);
    try {
      setRunningApplications(await api().ListRunningApplications());
    } catch (error) {
      setRunningApplications([]);
      showError(error);
    } finally {
      setApplicationsLoading(false);
    }
  }

  function openApplicationPicker() {
    if (!settings || running || changing) return;
    setApplicationSearch("");
    setModal("application");
    void loadRunningApplications();
  }

  async function addDirectApplication(application: string) {
    if (!settings || running || changing) return;
    const exists = settings.directApps.some((item) => item.toLocaleLowerCase() === application.toLocaleLowerCase());
    if (!exists) {
      const saved = await saveSettings({ ...settings, mode: "tun", directApps: [...settings.directApps, application] });
      if (!saved) return;
    }
    setModal("none");
  }

  async function browseDirectApplication() {
    try {
      const application = await api().SelectDirectApplication();
      if (application) await addDirectApplication(application);
    } catch (error) { showError(error); }
  }

  async function removeDirectApplication(application: string) {
    if (!settings || running || changing) return;
    await saveSettings({ ...settings, directApps: settings.directApps.filter((item) => item !== application) });
  }

  async function setApplicationRoute(application: string, route: "default" | "direct" | "vpn") {
    if (!settings || running || changing) return;
    const without = (items: string[]) => items.filter((item) => item.toLocaleLowerCase() !== application.toLocaleLowerCase());
    const directApps = without(settings.directApps);
    const vpnApps = without(settings.vpnApps);
    if (route === "direct") directApps.push(application);
    if (route === "vpn") vpnApps.push(application);
    const saved = await saveSettings({ ...settings, mode: "tun", directApps, vpnApps });
    if (saved) setNotice({ kind: "ok", text: t("appsSavedReconnect") });
  }

  function applicationRoute(application: string): "default" | "direct" | "vpn" {
    if (settings?.directApps.some((item) => item.toLocaleLowerCase() === application.toLocaleLowerCase())) return "direct";
    if (settings?.vpnApps.some((item) => item.toLocaleLowerCase() === application.toLocaleLowerCase())) return "vpn";
    return "default";
  }

  async function launchBrowserWorkspace(route: "vpn" | "direct") {
    if (!selectedBrowserId || !running) {
      setNotice({ kind: "error", text: t("connectBrowserFirst") });
      return;
    }
    setBusy(true);
    try {
      await api().LaunchBrowserWorkspace(selectedBrowserId, browserURLs.split(/\r?\n/).map((item) => item.trim()).filter(Boolean), route);
      setNotice({ kind: "ok", text: t(route === "vpn" ? "browserOpened" : "directBrowserOpened") });
    } catch (error) { showError(error); } finally { setBusy(false); }
  }

  if (!data || !settings) return <div className="splash"><span>Vless VPN</span></div>;

  return (
    <div className="app-shell">
      <main>
        {notice && <div className={`notice ${notice.kind}`}><span>{notice.text}</span><button onClick={() => setNotice(null)}>×</button></div>}

        {tab === "overview" && (
          <section className="page overview-page">
            <div className={`page-heading centered connection-heading ${status.state}`}><h1>{status.state === "connected" && <span className="connection-status-light" />}{connectionLabel}</h1></div>
            <div className={`connection-card ${running ? "connected" : ""}`}>
              <div className="server-identity">
                <div className="country-flag"><CountryFlag profile={active} /></div>
                <div>
                  <h2>{active ? profileDisplayName(active.name) : t("noProfile")}</h2>
                  <p>{status.lastError || (active ? `${active.server}:${active.port}` : t("clipboardHint"))}</p>
                </div>
              </div>
              <label className="server-select"><span>{t("currentServer")}</span><select value={selectedId} onChange={(event) => setSelectedId(event.target.value)} disabled={running || changing}>
                <option value="">{t("noProfile")}</option>
                {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profileCountryCode(profile) ?? "•"} · {profile.protocol === "socks5" ? "SOCKS5 · " : ""}{profileDisplayName(profile.name)}</option>)}
              </select></label>
              <button className={`connect-button ${running ? "disconnect" : ""}`} onClick={toggleConnection} disabled={busy || changing || (!running && !selectedId)}>{changing ? t("connecting") : running ? t("disconnect") : t("connect")}</button>
              <button className="clipboard-button" onClick={importFromClipboard} disabled={busy}><span>＋</span>{t("clipboardAdd")}</button>
              <div className="connection-metrics">
                <div className="metric-inline"><small>{t("speed")}</small><strong>↓ {formatRate(status.stats.downloadRate)}</strong><span>↑ {formatRate(status.stats.uploadRate)}</span></div>
                <button className="metric-inline latency-inline" onClick={() => selectedId && testLatency([selectedId])} disabled={!selectedId || busy}><small>{t("latency")}</small><strong>{formatLatency(selectedId ? latencies[selectedId] : undefined)}</strong><span>{t("checkLatency")}</span></button>
              </div>
            </div>
          </section>
        )}

        {tab === "profiles" && (
          <section className="page">
            <PageHeader title={t("profiles")} actions={<button className="primary" onClick={importFromClipboard} disabled={busy}>＋ {t("clipboardAdd")}</button>} />
            <div className="compact-actions"><button className="ghost" onClick={() => void selectBestProfile()} disabled={!profiles.length || busy}>{t("smartSelect")}</button><button className="ghost" onClick={() => testLatency(profiles.map((profile) => profile.id))} disabled={!profiles.length || busy}>{t("pingAll")}</button><button className="ghost" onClick={() => openProfile()}>{t("addManually")}</button></div>
            {profiles.length === 0 ? <EmptyState text={t("clipboardHint")} action={t("clipboardAdd")} onAction={importFromClipboard} /> : <div className="profile-list">
              {profiles.map((profile) => <ProfileRow key={profile.id} profile={profile} active={status.activeProfileId === profile.id} selected={selectedId === profile.id} latency={latencies[profile.id]} t={t} onSelect={() => setSelectedId(profile.id)} onEdit={() => openProfile(profile.id)} onDelete={() => deleteProfile(profile.id)} onPing={() => testLatency([profile.id])} />)}
            </div>}
            <div className="section-heading"><h2>{t("subscriptions")}</h2><span>{subscriptions.length}</span></div>
            {subscriptions.length === 0 ? <p className="section-empty">{t("noSubscriptions")}</p> : <div className="subscription-list">
              {subscriptions.map((item) => <article key={item.id} className="subscription-card"><div className="grow"><h3>{item.name}</h3><p className={item.lastError ? "danger" : ""}>{item.lastError || (item.lastRefresh ? `${t("updated")}: ${new Date(item.lastRefresh).toLocaleString(settings.locale)}` : t("never"))}</p></div><div className="row-actions"><button aria-label={t("refresh")} title={t("refresh")} onClick={() => refreshSubscription(item.id)}>↻</button><button aria-label={t("edit")} title={t("edit")} onClick={() => openSubscription(item.id)}>✎</button><button aria-label={t("delete")} title={t("delete")} className="danger" onClick={() => deleteSubscription(item.id)}>×</button></div></article>)}
            </div>}
          </section>
        )}

        {tab === "apps" && (
          <section className="page apps-page">
            <PageHeader title={t("apps")} actions={<button className={`application-refresh ${applicationsLoading ? "loading" : ""}`} disabled={applicationsLoading} onClick={() => void loadRunningApplications()} aria-label={t("refreshApplications")}><span>↻</span></button>} />
            <div className="apps-panel-switch">
              <button className={appsPanel === "processes" ? "active" : ""} onClick={() => setAppsPanel("processes")}>{t("apps")}</button>
              <button className={appsPanel === "browser" ? "active" : ""} onClick={() => setAppsPanel("browser")}>{t("browserWorkspace")}</button>
            </div>

            {appsPanel === "processes" && <>
              <div className="routing-modes">
                <button className={settings.appRoutingMode === "all_vpn" ? "active" : ""} disabled={running || changing} onClick={() => saveSettings({ ...settings, mode: "tun", appRoutingMode: "all_vpn" })}>
                  <strong>{t("routingAllVPN")}</strong><small>{t("routingAllVPNHint")}</small>
                </button>
                <button className={settings.appRoutingMode === "selected_vpn" ? "active" : ""} disabled={running || changing} onClick={() => saveSettings({ ...settings, mode: "tun", appRoutingMode: "selected_vpn" })}>
                  <strong>{t("routingSelectedVPN")}</strong><small>{t("routingSelectedVPNHint")}</small>
                </button>
              </div>
              {running || changing ? <p className="route-lock-hint">{t("disconnectToEdit")}</p> : null}
              <div className="application-picker-toolbar apps-toolbar">
                <label className="application-search"><span>⌕</span><input value={applicationSearch} onChange={(event) => setApplicationSearch(event.target.value)} placeholder={t("searchApplications")} /></label>
                <div className="process-filter"><button className={!showAllProcesses ? "active" : ""} onClick={() => setShowAllProcesses(false)}>{t("visibleApps")}</button><button className={showAllProcesses ? "active" : ""} onClick={() => setShowAllProcesses(true)}>{t("allProcesses")}</button></div>
              </div>
              <div className="process-list" aria-busy={applicationsLoading}>
                {applicationsLoading ? <div className="application-picker-empty"><span className="application-loader" />{t("loadingApplications")}</div> : runningApplications
                  .filter((application) => showAllProcesses || application.hasWindow)
                  .filter((application) => !applicationSearch.trim() || `${application.name} ${application.title} ${application.path} ${application.pids.join(" ")}`.toLocaleLowerCase().includes(applicationSearch.trim().toLocaleLowerCase()))
                  .map((application) => <article className="process-card" key={application.path}>
                    <ApplicationIcon application={application} />
                    <div className="process-copy"><strong>{application.name.replace(/\.exe$/i, "")}</strong><span>{application.title || t("noAppTitle")}</span><small>{application.path}</small><em>PID {application.pids.slice(0, 4).join(", ")}{application.pids.length > 4 ? "…" : ""} · {application.processCount} {t("processCount")}</em></div>
                    <div className="route-choice">
                      {(["default", "direct", "vpn"] as const).map((route) => <button key={route} className={applicationRoute(application.path) === route ? `active ${route}` : route} disabled={running || changing} onClick={() => void setApplicationRoute(application.path, route)}>{route === "default" ? t("appDefault") : route === "direct" ? t("appDirect") : t("appVPN")}</button>)}
                    </div>
                  </article>)}
              </div>
            </>}

            {appsPanel === "browser" && <div className="browser-workspace-card">
              <div className="browser-workspace-hero"><span>◎</span><div><h2>{t("browserWorkspace")}</h2><p>{t("browserWorkspaceHint")}</p></div></div>
              {installedBrowsers.length === 0 ? <p className="section-empty">{t("noBrowsers")}</p> : <div className="browser-grid">{installedBrowsers.map((browser) => <button className={selectedBrowserId === browser.id ? "selected" : ""} key={browser.id} onClick={() => setSelectedBrowserId(browser.id)}><ApplicationIcon application={browser} /><span><strong>{browser.name}</strong><small>{browser.path}</small></span></button>)}</div>}
              <label className="browser-urls"><span>{t("browserURLs")}</span><textarea value={browserURLs} onChange={(event) => setBrowserURLs(event.target.value)} placeholder={"https://www.twitch.tv/\nhttps://browserleaks.com/ip"} /></label>
              <div className="browser-launches">
                <button className="primary browser-launch" disabled={busy || !running || !selectedBrowserId} onClick={() => void launchBrowserWorkspace("vpn")}>{running ? t("openVPNBrowser") : t("connectBrowserFirst")}</button>
                <button className="direct-browser-button browser-launch" disabled={busy || !running || !selectedBrowserId} onClick={() => void launchBrowserWorkspace("direct")}>{running ? t("openDirectBrowser") : t("connectBrowserFirst")}</button>
              </div>
            </div>}
          </section>
        )}

        {tab === "settings" && (
          <section className="page settings-page">
            <PageHeader title={t("settings")} />
            <div className="settings-card">
              <div className="setting-row setting-mode">
                <div><strong>{t("connectionMode")}</strong><small>{settings.mode === "tun" ? t("tunModeHint") : t("systemProxyHint")}</small></div>
                <select value={settings.mode} disabled={running || changing} onChange={(event) => saveSettings({ ...settings, mode: event.target.value as ConnectionMode })}>
                  <option value="system_proxy">{t("systemProxyMode")}</option>
                  <option value="tun">{t("tunMode")}</option>
                </select>
              </div>
              <SettingToggle label={t("strictRoute")} hint={t("strictRouteHint")} checked={settings.strictRoute} disabled={settings.mode !== "tun" || running || changing} onChange={(value) => saveSettings({ ...settings, strictRoute: value })} />
              <SettingToggle label={t("bypassRussianServices")} hint={t("bypassRussianServicesHint")} checked={settings.bypassRussianServices} disabled={running || changing} onChange={(value) => saveSettings({ ...settings, bypassRussianServices: value })} />
              <SettingToggle label={t("autoStart")} checked={settings.launchAtLogin} onChange={(value) => saveSettings({ ...settings, launchAtLogin: value })} />
              <SettingToggle label={t("autoConnect")} checked={settings.autoConnect} disabled={!settings.launchAtLogin} onChange={(value) => saveSettings({ ...settings, autoConnect: value })} />
              <SettingToggle label={t("minimize")} checked={settings.minimizeToTray} onChange={(value) => saveSettings({ ...settings, minimizeToTray: value })} />
              <div className="setting-row"><div><strong>{t("language")}</strong><small>Русский / English</small></div><LocaleSwitch settings={settings} onSave={saveSettings} /></div>
            </div>
          </section>
        )}
      </main>

      <nav className="bottom-nav" aria-label="Navigation">
        {(["overview", "profiles", "apps", "settings"] as Tab[]).map((item) => <button key={item} className={tab === item ? "active" : ""} onClick={() => setTab(item)}>{t(item)}</button>)}
      </nav>

      {modal !== "none" && <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setModal("none"); }}>
        {modal === "profile" && <Modal title={profileDraft.id ? t("edit") : t("addProfile")} onClose={() => setModal("none")} footer={<><button className="ghost" onClick={() => setModal("none")}>{t("cancel")}</button><button className="primary" disabled={busy} onClick={saveProfile}>{t("save")}</button></>}><ProfileForm profile={profileDraft} onChange={setProfileDraft} t={t} /></Modal>}
        {modal === "subscription" && <Modal title={t("edit")} onClose={() => setModal("none")} footer={<><button className="ghost" onClick={() => setModal("none")}>{t("cancel")}</button><button className="primary" disabled={busy || !subscriptionDraft.url} onClick={saveSubscription}>{t("save")}</button></>}><div className="form-grid single"><Field label={t("subscriptionName")} value={subscriptionDraft.name} onChange={(value) => setSubscriptionDraft({ ...subscriptionDraft, name: value })} /><Field label={t("subscriptionUrl")} value={subscriptionDraft.url} onChange={(value) => setSubscriptionDraft({ ...subscriptionDraft, url: value })} type="url" /></div></Modal>}
        {modal === "application" && <Modal title={t("applicationPickerTitle")} onClose={() => setModal("none")} footer={<><button className="ghost modal-leading-action" onClick={browseDirectApplication}>{t("browseApplication")}</button><button className="ghost" onClick={() => setModal("none")}>{t("cancel")}</button></>}>
          <ApplicationPicker applications={runningApplications} directApps={settings.directApps} search={applicationSearch} loading={applicationsLoading} t={t} onSearch={setApplicationSearch} onRefresh={() => void loadRunningApplications()} onSelect={(application) => void addDirectApplication(application)} />
        </Modal>}
      </div>}
    </div>
  );
}

function PageHeader({ title, actions }: { title: string; actions?: React.ReactNode }) { return <header className="page-header"><h1>{title}</h1>{actions && <div className="header-actions">{actions}</div>}</header>; }
function EmptyState({ text, action, onAction }: { text: string; action: string; onAction: () => void }) { return <div className="empty-state"><div className="empty-glyph">＋</div><p>{text}</p><button className="primary" onClick={onAction}>{action}</button></div>; }
function CountryFlag({ profile }: { profile?: Pick<ProfileSummary, "name" | "server"> }) { const code = profile ? profileCountryCode(profile) : undefined; return code ? <span className={`fi fi-${code.toLowerCase()}`} role="img" aria-label={code} /> : <span aria-label="Unknown country">🌐</span>; }

function ApplicationIcon({ application }: { application: Pick<RunningApplication, "name" | "icon"> }) {
  return application.icon
    ? <img className="application-real-icon" src={application.icon} alt="" />
    : <span className="application-picker-icon">{applicationInitial(application.name)}</span>;
}

function ApplicationPicker({ applications, directApps, search, loading, t, onSearch, onRefresh, onSelect }: {
  applications: RunningApplication[];
  directApps: string[];
  search: string;
  loading: boolean;
  t: ReturnType<typeof translator>;
  onSearch: (value: string) => void;
  onRefresh: () => void;
  onSelect: (path: string) => void;
}) {
  const query = search.trim().toLocaleLowerCase();
  const visibleApplications = applications.filter((application) => !query
    || `${application.name} ${application.title} ${application.path}`.toLocaleLowerCase().includes(query));
  const added = new Set(directApps.map((application) => application.toLocaleLowerCase()));

  return <div className="application-picker">
    <p className="application-picker-hint">{t("runningApplicationsHint")}</p>
    <div className="application-picker-toolbar">
      <label className="application-search"><span aria-hidden="true">⌕</span><input autoFocus value={search} onChange={(event) => onSearch(event.target.value)} placeholder={t("searchApplications")} /></label>
      <button className={`application-refresh ${loading ? "loading" : ""}`} disabled={loading} onClick={onRefresh} aria-label={t("refreshApplications")} title={t("refreshApplications")}><span aria-hidden="true">↻</span></button>
    </div>
    <div className="application-picker-list" aria-busy={loading}>
      {loading
        ? <div className="application-picker-empty"><span className="application-loader" />{t("loadingApplications")}</div>
        : visibleApplications.length === 0
          ? <div className="application-picker-empty">{t("noRunningApplications")}</div>
          : visibleApplications.map((application) => {
            const alreadyAdded = added.has(application.path.toLocaleLowerCase());
            return <button className="application-picker-row" key={application.path} disabled={alreadyAdded} onClick={() => onSelect(application.path)}>
              <ApplicationIcon application={application} />
              <span className="application-picker-copy">
                <strong>{application.name}</strong>
                <span>{application.title}</span>
                <small>{application.path}</small>
              </span>
              {alreadyAdded ? <span className="application-added">{t("applicationAlreadyAdded")}</span> : <span className="application-add-arrow">＋</span>}
            </button>;
          })}
    </div>
  </div>;
}

function ProfileRow({ profile, active, selected, latency, t, onSelect, onEdit, onDelete, onPing }: { profile: ProfileSummary; active: boolean; selected: boolean; latency?: LatencyResult; t: ReturnType<typeof translator>; onSelect: () => void; onEdit: () => void; onDelete: () => void; onPing: () => void }) {
  return <article className={`profile-row ${selected ? "selected" : ""}`} onClick={onSelect}><div className="profile-flag"><CountryFlag profile={profile} /></div><div className="grow"><div className="profile-title"><h3>{profileDisplayName(profile.name)}</h3>{active && <span className="active-pill">{t("online")}</span>}</div><p>{profile.protocol === "socks5" ? "SOCKS5 · " : ""}{profile.server}:{profile.port}</p></div><button className="latency-button" onClick={(event) => { event.stopPropagation(); onPing(); }}>{formatLatency(latency, t("ping"))}</button><div className="row-actions"><button aria-label={t("edit")} title={t("edit")} onClick={(event) => { event.stopPropagation(); onEdit(); }}>✎</button><button aria-label={t("delete")} title={t("delete")} className="danger" onClick={(event) => { event.stopPropagation(); onDelete(); }}>×</button></div></article>;
}

function ProfileForm({ profile, onChange, t }: { profile: Profile; onChange: (value: Profile) => void; t: ReturnType<typeof translator> }) {
  const update = <K extends keyof Profile>(key: K, value: Profile[K]) => onChange({ ...profile, [key]: value });
  return <div className="form-grid"><SelectField label={t("protocol")} value={profile.protocol} options={["vless", "socks5"]} onChange={(value) => update("protocol", value as Profile["protocol"])} /><Field label={t("profileName")} value={profile.name} onChange={(value) => update("name", value)} /><Field label={t("server")} value={profile.server} onChange={(value) => update("server", value)} /><Field label={t("port")} value={String(profile.port)} type="number" onChange={(value) => update("port", Number(value))} />
    {profile.protocol === "socks5" ? <><Field label={t("username")} value={profile.username ?? ""} onChange={(value) => update("username", value)} wide /><Field label={t("password")} value={profile.password ?? ""} type="password" onChange={(value) => update("password", value)} wide /></> : <><Field label={t("uuid")} value={profile.userId} onChange={(value) => update("userId", value)} wide />
    <SelectField label={t("transport")} value={profile.transport} options={["tcp", "http", "httpupgrade", "ws", "grpc"]} onChange={(value) => update("transport", value as Profile["transport"])} /><SelectField label={t("security")} value={profile.security} options={["reality", "tls"]} onChange={(value) => update("security", value as Profile["security"])} /><Field label={t("sni")} value={profile.sni ?? ""} onChange={(value) => update("sni", value)} /><Field label={t("fingerprint")} value={profile.fingerprint ?? "chrome"} onChange={(value) => update("fingerprint", value)} />
    {profile.security === "reality" && <><Field label={t("publicKey")} value={profile.realityPublicKey ?? ""} onChange={(value) => update("realityPublicKey", value)} wide /><Field label={t("shortId")} value={profile.realityShortId ?? ""} onChange={(value) => update("realityShortId", value)} /><Field label={t("flow")} value={profile.flow ?? ""} onChange={(value) => update("flow", value)} /></>}
    {profile.transport === "ws" && <><Field label={t("host")} value={profile.host ?? ""} onChange={(value) => update("host", value)} /><Field label={t("path")} value={profile.path ?? "/"} onChange={(value) => update("path", value)} /></>}
    {(profile.transport === "http" || profile.transport === "httpupgrade") && <><Field label={t("host")} value={profile.host ?? ""} onChange={(value) => update("host", value)} /><Field label={t("path")} value={profile.path ?? "/"} onChange={(value) => update("path", value)} /></>}
    {profile.transport === "grpc" && <Field label={t("serviceName")} value={profile.serviceName ?? ""} onChange={(value) => update("serviceName", value)} wide />}
    <Field label={t("alpn")} value={(profile.alpn ?? []).join(", ")} onChange={(value) => update("alpn", value.split(",").map((item) => item.trim()).filter(Boolean))} wide />
    <label className="check-field wide"><input type="checkbox" checked={profile.allowInsecure ?? false} onChange={(event) => update("allowInsecure", event.target.checked)} /><span>{t("allowInsecure")}</span></label></>}
  </div>;
}

function Field({ label, value, onChange, type = "text", wide = false }: { label: string; value: string; onChange: (value: string) => void; type?: string; wide?: boolean }) { return <label className={wide ? "wide" : ""}><span>{label}</span><input type={type} value={value} onChange={(event) => onChange(event.target.value)} /></label>; }
function SelectField({ label, value, options, onChange }: { label: string; value: string; options: string[]; onChange: (value: string) => void }) { return <label><span>{label}</span><select value={value} onChange={(event) => onChange(event.target.value)}>{options.map((option) => <option key={option} value={option}>{option.toUpperCase()}</option>)}</select></label>; }
function SettingToggle({ label, hint, checked, disabled, onChange }: { label: string; hint?: string; checked: boolean; disabled?: boolean; onChange: (value: boolean) => void }) { return <div className={`setting-row ${disabled ? "disabled" : ""}`}><div><strong>{label}</strong>{hint && <small>{hint}</small>}</div><button className={`toggle ${checked ? "on" : ""}`} disabled={disabled} onClick={() => onChange(!checked)}><span /></button></div>; }
function LocaleSwitch({ settings, onSave }: { settings: Settings; onSave: (next: Settings) => void }) { return <div className="locale-switch"><button className={settings.locale === "ru" ? "active" : ""} onClick={() => onSave({ ...settings, locale: "ru" })}>RU</button><button className={settings.locale === "en" ? "active" : ""} onClick={() => onSave({ ...settings, locale: "en" })}>EN</button></div>; }
function Modal({ title, children, footer, onClose }: { title: string; children: React.ReactNode; footer: React.ReactNode; onClose: () => void }) { return <div className="modal"><header><h2>{title}</h2><button className="modal-close" onClick={onClose}>×</button></header><div className="modal-body">{children}</div><footer>{footer}</footer></div>; }

function formatBytes(value: number) { if (!value) return "0 B"; const units = ["B", "KB", "MB", "GB", "TB"]; const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1); return `${(value / 1024 ** index).toFixed(index > 1 ? 1 : 0)} ${units[index]}`; }
function formatRate(value: number) { return `${formatBytes(value)}/s`; }
function normaliseList(value?: string[]) { return (value ?? []).map((item) => item.trim()).filter(Boolean); }
function applicationName(application: string) { return application.split(/[\\/]/).filter(Boolean).pop() ?? application; }
function applicationInitial(application: string) { return applicationName(application).replace(/\.exe$/i, "").trim().slice(0, 1).toLocaleUpperCase() || "•"; }

export default App;
