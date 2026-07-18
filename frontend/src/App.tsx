import { useCallback, useEffect, useMemo, useState } from "react";
import "flag-icons/css/flag-icons.min.css";
import { api } from "./api";
import { profileCountryCode, profileDisplayName } from "./country";
import { translator } from "./i18n";
import type {
  BootstrapData,
  ConnectionStatus,
  LatencyResult,
  Profile,
  ProfileSummary,
  Settings,
  Subscription,
} from "./types";

type Tab = "overview" | "profiles" | "subscriptions" | "settings";
type ModalName = "none" | "profile" | "subscription";

const emptyStats = { uploadRate: 0, downloadRate: 0, uploadTotal: 0, downloadTotal: 0, connections: 0 };
const emptyStatus: ConnectionStatus = { state: "stopped", stats: emptyStats };

const newProfile = (): Profile => ({
  id: "", name: "", server: "", port: 443, userId: "", transport: "tcp",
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
    const timer = window.setInterval(() => api().GetStatus().then(setStatus).catch(() => undefined), 1000);
    return () => window.clearInterval(timer);
  }, []);

  const connectionLabel = status.state === "connected" ? t("connected")
    : status.state === "degraded" ? t("degraded")
      : changing ? t("connecting")
        : status.state === "error" ? t("error") : t("disconnected");

  async function toggleConnection() {
    if (changing || (!running && !selectedId)) return;
    setBusy(true);
    setNotice(null);
    try {
      setStatus(running ? await api().Disconnect() : await api().Connect(selectedId, "system_proxy"));
      await reload();
    } catch (error) { showError(error); } finally { setBusy(false); }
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
    try {
      const results = await api().TestLatency(ids);
      setLatencies((current) => ({ ...current, ...Object.fromEntries(results.map((item) => [item.profileId, item])) }));
    } catch (error) { showError(error); } finally { setBusy(false); }
  }

  async function saveSettings(next: Settings) {
    try {
      const saved = await api().SaveSettings({ ...next, mode: "system_proxy" });
      setData((current) => current ? { ...current, settings: saved } : current);
      setNotice({ kind: "ok", text: translator(saved.locale)("saved") });
    } catch (error) { showError(error); }
  }

  if (!data || !settings) return <div className="splash"><div className="brand-mark">V</div><span>Vless VPN</span></div>;

  return (
    <div className="app-shell">
      <header className="topbar">
        <button className="brand" onClick={() => setTab("overview")} aria-label="Vless VPN">
          <div className="brand-mark">V</div><div><strong>Vless VPN</strong><small>{t("proxy")}</small></div>
        </button>
        <nav>
          {(["overview", "profiles", "subscriptions", "settings"] as Tab[]).map((item) => (
            <button key={item} className={tab === item ? "active" : ""} onClick={() => setTab(item)}>{t(item)}</button>
          ))}
        </nav>
        <div className="topbar-actions">
          <div className={`status-chip ${status.state}`}><span className="status-dot" />{connectionLabel}</div>
          <LocaleSwitch settings={settings} onSave={saveSettings} />
        </div>
      </header>

      <main>
        {notice && <div className={`notice ${notice.kind}`}><span>{notice.text}</span><button onClick={() => setNotice(null)}>×</button></div>}

        {tab === "overview" && (
          <section className="page overview-page">
            <div className="page-heading centered"><span className="eyebrow">{t("proxy")}</span><h1>{connectionLabel}</h1><p>{t("proxyOnlyHint")}</p></div>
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
                {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profileCountryCode(profile) ?? "•"} · {profileDisplayName(profile.name)}</option>)}
              </select></label>
              <button className={`connect-button ${running ? "disconnect" : ""}`} onClick={toggleConnection} disabled={busy || changing || (!running && !selectedId)}>{changing ? t("connecting") : running ? t("disconnect") : t("connect")}</button>
              <button className="clipboard-button" onClick={importFromClipboard} disabled={busy}><span>＋</span>{t("clipboardAdd")}</button>
            </div>
            <div className="metrics-grid">
              <MetricCard label={t("speed")} value={`↓ ${formatRate(status.stats.downloadRate)}`} secondary={`↑ ${formatRate(status.stats.uploadRate)}`} />
              <MetricCard label={t("totalTraffic")} value={formatBytes(status.stats.downloadTotal + status.stats.uploadTotal)} secondary={t("session")} />
              <MetricCard label={t("latency")} value={selectedId && latencies[selectedId]?.status === "ok" ? `${latencies[selectedId].ms} ms` : "—"} secondary={t("checkLatency")} action={selectedId ? () => testLatency([selectedId]) : undefined} />
            </div>
          </section>
        )}

        {tab === "profiles" && (
          <section className="page">
            <PageHeader title={t("profiles")} subtitle={t("serversAvailable")} actions={<><button className="ghost" onClick={() => testLatency(profiles.map((profile) => profile.id))} disabled={!profiles.length || busy}>{t("pingAll")}</button><button className="ghost" onClick={() => openProfile()}>{t("addManually")}</button><button className="primary" onClick={importFromClipboard} disabled={busy}>＋ {t("clipboardAdd")}</button></>} />
            {profiles.length === 0 ? <EmptyState text={t("clipboardHint")} action={t("clipboardAdd")} onAction={importFromClipboard} /> : <div className="profile-list">
              {profiles.map((profile) => <ProfileRow key={profile.id} profile={profile} active={status.activeProfileId === profile.id} selected={selectedId === profile.id} latency={latencies[profile.id]} t={t} onSelect={() => setSelectedId(profile.id)} onEdit={() => openProfile(profile.id)} onDelete={() => deleteProfile(profile.id)} onPing={() => testLatency([profile.id])} />)}
            </div>}
          </section>
        )}

        {tab === "subscriptions" && (
          <section className="page">
            <PageHeader title={t("subscriptions")} subtitle={t("subscriptionHint")} actions={<button className="primary" onClick={importFromClipboard} disabled={busy}>＋ {t("clipboardAdd")}</button>} />
            {subscriptions.length === 0 ? <EmptyState text={t("clipboardHint")} action={t("clipboardAdd")} onAction={importFromClipboard} /> : <div className="subscription-list">
              {subscriptions.map((item) => <article key={item.id} className="subscription-card"><div className="subscription-icon">↻</div><div className="grow"><h3>{item.name}</h3><p className={item.lastError ? "danger" : ""}>{item.lastError || (item.lastRefresh ? `${t("updated")}: ${new Date(item.lastRefresh).toLocaleString(settings.locale)}` : t("never"))}</p></div><div className="row-actions"><button onClick={() => refreshSubscription(item.id)}>{t("refresh")}</button><button onClick={() => openSubscription(item.id)}>{t("edit")}</button><button className="danger" onClick={() => deleteSubscription(item.id)}>{t("delete")}</button></div></article>)}
            </div>}
          </section>
        )}

        {tab === "settings" && (
          <section className="page settings-page">
            <PageHeader title={t("settings")} subtitle={t("settingsHint")} />
            <div className="settings-card">
              <SettingToggle label={t("autoStart")} checked={settings.launchAtLogin} onChange={(value) => saveSettings({ ...settings, launchAtLogin: value })} />
              <SettingToggle label={t("autoConnect")} checked={settings.autoConnect} disabled={!settings.launchAtLogin} onChange={(value) => saveSettings({ ...settings, autoConnect: value })} />
              <SettingToggle label={t("minimize")} checked={settings.minimizeToTray} onChange={(value) => saveSettings({ ...settings, minimizeToTray: value })} />
              <div className="setting-row"><div><strong>{t("language")}</strong><small>Русский / English</small></div><LocaleSwitch settings={settings} onSave={saveSettings} /></div>
            </div>
            <div className="privacy-note"><span>✓</span><p><strong>{t("simpleAndPrivate")}</strong>{t("simpleAndPrivateHint")}</p></div>
          </section>
        )}
      </main>

      {modal !== "none" && <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setModal("none"); }}>
        {modal === "profile" && <Modal title={profileDraft.id ? t("edit") : t("addProfile")} onClose={() => setModal("none")} footer={<><button className="ghost" onClick={() => setModal("none")}>{t("cancel")}</button><button className="primary" disabled={busy} onClick={saveProfile}>{t("save")}</button></>}><ProfileForm profile={profileDraft} onChange={setProfileDraft} t={t} /></Modal>}
        {modal === "subscription" && <Modal title={t("edit")} onClose={() => setModal("none")} footer={<><button className="ghost" onClick={() => setModal("none")}>{t("cancel")}</button><button className="primary" disabled={busy || !subscriptionDraft.url} onClick={saveSubscription}>{t("save")}</button></>}><div className="form-grid single"><Field label={t("subscriptionName")} value={subscriptionDraft.name} onChange={(value) => setSubscriptionDraft({ ...subscriptionDraft, name: value })} /><Field label={t("subscriptionUrl")} value={subscriptionDraft.url} onChange={(value) => setSubscriptionDraft({ ...subscriptionDraft, url: value })} type="url" /></div></Modal>}
      </div>}
    </div>
  );
}

function PageHeader({ title, subtitle, actions }: { title: string; subtitle?: string; actions?: React.ReactNode }) { return <header className="page-header"><div><h1>{title}</h1>{subtitle && <p>{subtitle}</p>}</div>{actions && <div className="header-actions">{actions}</div>}</header>; }
function EmptyState({ text, action, onAction }: { text: string; action: string; onAction: () => void }) { return <div className="empty-state"><div className="empty-glyph">＋</div><p>{text}</p><button className="primary" onClick={onAction}>{action}</button></div>; }
function MetricCard({ label, value, secondary, action }: { label: string; value: string; secondary: string; action?: () => void }) { return <article className={`metric-card ${action ? "clickable" : ""}`} onClick={action}><small>{label}</small><strong>{value}</strong><span>{secondary}</span></article>; }
function CountryFlag({ profile }: { profile?: Pick<ProfileSummary, "name" | "server"> }) { const code = profile ? profileCountryCode(profile) : undefined; return code ? <span className={`fi fi-${code.toLowerCase()}`} role="img" aria-label={code} /> : <span aria-label="Unknown country">🌐</span>; }

function ProfileRow({ profile, active, selected, latency, t, onSelect, onEdit, onDelete, onPing }: { profile: ProfileSummary; active: boolean; selected: boolean; latency?: LatencyResult; t: ReturnType<typeof translator>; onSelect: () => void; onEdit: () => void; onDelete: () => void; onPing: () => void }) {
  return <article className={`profile-row ${selected ? "selected" : ""}`} onClick={onSelect}><div className="profile-flag"><CountryFlag profile={profile} /></div><div className="grow"><div className="profile-title"><h3>{profileDisplayName(profile.name)}</h3>{active && <span className="active-pill">{t("online")}</span>}</div><p>{profile.server}:{profile.port}</p><div className="tags"><span>{profile.transport.toUpperCase()}</span><span>{profile.security.toUpperCase()}</span></div></div><button className="latency-button" onClick={(event) => { event.stopPropagation(); onPing(); }}>{latency?.status === "ok" ? `${latency.ms} ms` : latency?.status === "error" ? "!" : t("ping")}</button><div className="row-actions"><button onClick={(event) => { event.stopPropagation(); onEdit(); }}>{t("edit")}</button><button className="danger" onClick={(event) => { event.stopPropagation(); onDelete(); }}>{t("delete")}</button></div></article>;
}

function ProfileForm({ profile, onChange, t }: { profile: Profile; onChange: (value: Profile) => void; t: ReturnType<typeof translator> }) {
  const update = <K extends keyof Profile>(key: K, value: Profile[K]) => onChange({ ...profile, [key]: value });
  return <div className="form-grid"><Field label={t("profileName")} value={profile.name} onChange={(value) => update("name", value)} /><Field label={t("server")} value={profile.server} onChange={(value) => update("server", value)} /><Field label={t("port")} value={String(profile.port)} type="number" onChange={(value) => update("port", Number(value))} /><Field label={t("uuid")} value={profile.userId} onChange={(value) => update("userId", value)} wide />
    <SelectField label={t("transport")} value={profile.transport} options={["tcp", "ws", "grpc"]} onChange={(value) => update("transport", value as Profile["transport"])} /><SelectField label={t("security")} value={profile.security} options={["reality", "tls"]} onChange={(value) => update("security", value as Profile["security"])} /><Field label={t("sni")} value={profile.sni ?? ""} onChange={(value) => update("sni", value)} /><Field label={t("fingerprint")} value={profile.fingerprint ?? "chrome"} onChange={(value) => update("fingerprint", value)} />
    {profile.security === "reality" && <><Field label={t("publicKey")} value={profile.realityPublicKey ?? ""} onChange={(value) => update("realityPublicKey", value)} wide /><Field label={t("shortId")} value={profile.realityShortId ?? ""} onChange={(value) => update("realityShortId", value)} /><Field label={t("flow")} value={profile.flow ?? ""} onChange={(value) => update("flow", value)} /></>}
    {profile.transport === "ws" && <><Field label={t("host")} value={profile.host ?? ""} onChange={(value) => update("host", value)} /><Field label={t("path")} value={profile.path ?? "/"} onChange={(value) => update("path", value)} /></>}
    {profile.transport === "grpc" && <Field label={t("serviceName")} value={profile.serviceName ?? ""} onChange={(value) => update("serviceName", value)} wide />}
    <Field label={t("alpn")} value={(profile.alpn ?? []).join(", ")} onChange={(value) => update("alpn", value.split(",").map((item) => item.trim()).filter(Boolean))} wide />
    <label className="check-field wide"><input type="checkbox" checked={profile.allowInsecure ?? false} onChange={(event) => update("allowInsecure", event.target.checked)} /><span>{t("allowInsecure")}</span></label>
  </div>;
}

function Field({ label, value, onChange, type = "text", wide = false }: { label: string; value: string; onChange: (value: string) => void; type?: string; wide?: boolean }) { return <label className={wide ? "wide" : ""}><span>{label}</span><input type={type} value={value} onChange={(event) => onChange(event.target.value)} /></label>; }
function SelectField({ label, value, options, onChange }: { label: string; value: string; options: string[]; onChange: (value: string) => void }) { return <label><span>{label}</span><select value={value} onChange={(event) => onChange(event.target.value)}>{options.map((option) => <option key={option} value={option}>{option.toUpperCase()}</option>)}</select></label>; }
function SettingToggle({ label, checked, disabled, onChange }: { label: string; checked: boolean; disabled?: boolean; onChange: (value: boolean) => void }) { return <div className={`setting-row ${disabled ? "disabled" : ""}`}><strong>{label}</strong><button className={`toggle ${checked ? "on" : ""}`} disabled={disabled} onClick={() => onChange(!checked)}><span /></button></div>; }
function LocaleSwitch({ settings, onSave }: { settings: Settings; onSave: (next: Settings) => void }) { return <div className="locale-switch"><button className={settings.locale === "ru" ? "active" : ""} onClick={() => onSave({ ...settings, locale: "ru" })}>RU</button><button className={settings.locale === "en" ? "active" : ""} onClick={() => onSave({ ...settings, locale: "en" })}>EN</button></div>; }
function Modal({ title, children, footer, onClose }: { title: string; children: React.ReactNode; footer: React.ReactNode; onClose: () => void }) { return <div className="modal"><header><h2>{title}</h2><button className="modal-close" onClick={onClose}>×</button></header><div className="modal-body">{children}</div><footer>{footer}</footer></div>; }

function formatBytes(value: number) { if (!value) return "0 B"; const units = ["B", "KB", "MB", "GB", "TB"]; const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1); return `${(value / 1024 ** index).toFixed(index > 1 ? 1 : 0)} ${units[index]}`; }
function formatRate(value: number) { return `${formatBytes(value)}/s`; }
function normaliseList(value?: string[]) { return (value ?? []).map((item) => item.trim()).filter(Boolean); }

export default App;
