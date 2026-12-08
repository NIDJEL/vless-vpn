package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/core"
	"github.com/NIDJEL/vless-vpn/internal/coreclient"
	"github.com/NIDJEL/vless-vpn/internal/diagnostics"
	"github.com/NIDJEL/vless-vpn/internal/ipc"
	"github.com/NIDJEL/vless-vpn/internal/model"
	"github.com/NIDJEL/vless-vpn/internal/platform"
	"github.com/NIDJEL/vless-vpn/internal/socks5"
	"github.com/NIDJEL/vless-vpn/internal/storage"
	"github.com/NIDJEL/vless-vpn/internal/subscription"
	"github.com/NIDJEL/vless-vpn/internal/vless"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const appVersion = "1.3.3"

type App struct {
	ctx              context.Context
	store            *storage.Store
	core             *coreclient.Manager
	proxy            *platform.ProxyManager
	subscriptions    *subscription.Client
	logs             *diagnostics.Logger
	refreshMu        sync.Mutex
	refreshing       map[string]bool
	exiting          atomic.Bool
	tray             *platform.Tray
	singleInstance   *platform.SingleInstance
	startupProfileID string
}

type BootstrapData struct {
	Version       string                 `json:"version"`
	Profiles      []model.ProfileSummary `json:"profiles"`
	Subscriptions []model.Subscription   `json:"subscriptions"`
	Settings      model.Settings         `json:"settings"`
	Status        model.ConnectionStatus `json:"status"`
}

type ImportResult struct {
	Imported []model.ProfileSummary `json:"imported"`
	Errors   []string               `json:"errors"`
}

type ClipboardImportResult struct {
	Kind             string                 `json:"kind"`
	Imported         []model.ProfileSummary `json:"imported,omitempty"`
	SubscriptionID   string                 `json:"subscriptionId,omitempty"`
	SubscriptionName string                 `json:"subscriptionName,omitempty"`
	Warnings         []string               `json:"warnings,omitempty"`
}

type RefreshResult struct {
	SubscriptionID string                 `json:"subscriptionId"`
	Profiles       []model.ProfileSummary `json:"profiles"`
	Warnings       []string               `json:"warnings"`
	RefreshedAt    time.Time              `json:"refreshedAt"`
}

type LatencyResult struct {
	ProfileID string  `json:"profileId"`
	MS        float64 `json:"ms"`
	Status    string  `json:"status"`
	Error     string  `json:"error,omitempty"`
}

func NewApp() (*App, error) {
	configDirectory, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dataDirectory := filepath.Join(configDirectory, "Vless VPN")
	return newAppAtDirectory(dataDirectory)
}

func newAppAtDirectory(dataDirectory string) (*App, error) {
	store, err := storage.New(dataDirectory, storage.NewDPAPIProtector())
	if err != nil {
		return nil, err
	}
	app := &App{
		store: store, core: coreclient.New(), proxy: platform.NewProxyManager(dataDirectory),
		subscriptions: subscription.NewClient(), logs: diagnostics.New(1000),
		refreshing: make(map[string]bool),
	}
	if err := app.proxy.Restore(); err != nil {
		app.logs.Add("warning", "Could not restore stale system proxy: "+err.Error())
	}
	return app, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.singleInstance != nil {
		a.singleInstance.Watch(a.ShowWindow)
	}
	a.logs.Add("info", "Vless VPN started")
	a.tray = platform.NewTray(platform.TrayCallbacks{
		Open:   a.ShowWindow,
		Toggle: func() { go a.toggleFromTray() },
		Exit:   func() { a.Quit() },
	})
	a.tray.Start()
	go a.backgroundTasks()
	settings := a.store.Settings()
	if settings.LaunchAtLogin {
		if err := platform.SetLaunchAtLogin(true); err != nil {
			a.logs.Add("warning", "Could not refresh the startup application path: "+err.Error())
		}
	}
	profileID := a.startupProfileID
	if profileID == "" && settings.AutoConnect {
		profileID = settings.LastProfileID
	}
	if profileID != "" {
		go func() {
			if _, err := a.Connect(profileID, settings.Mode); err != nil {
				a.logs.Add("error", "Auto-connect failed: "+err.Error())
			}
		}()
	}
}

// Import a single user-supplied file for a portable setup shortcut. Profile
// credentials remain in the existing DPAPI store, never in command arguments.
func (a *App) importStartupProfile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 128*1024+1))
	if err != nil {
		return "", err
	}
	if len(data) > 128*1024 {
		return "", errors.New("profile file is too large")
	}
	profile, err := vless.ParseURI(strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff")))
	if err != nil {
		return "", errors.New("profile file must contain one valid vless:// link")
	}
	for _, existing := range a.store.Profiles() {
		if vless.Identity(existing) == vless.Identity(profile) {
			profile = existing
			break
		}
	}
	saved, err := a.store.SaveProfile(profile)
	if err != nil {
		return "", err
	}
	settings := a.store.Settings()
	settings.LastProfileID = saved.ID
	if err := a.store.SaveSettings(settings); err != nil {
		return "", err
	}
	return saved.ID, nil
}

func (a *App) shutdown(context.Context) {
	a.exiting.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_, _ = a.disconnect(ctx)
	a.core.Shutdown()
	if a.tray != nil {
		a.tray.Stop()
	}
	a.logs.Add("info", "Vless VPN stopped")
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.exiting.Load() || !a.store.Settings().MinimizeToTray {
		return false
	}
	runtime.WindowHide(ctx)
	return true
}

func (a *App) Bootstrap() BootstrapData {
	status, _ := a.GetStatus()
	return BootstrapData{
		Version: appVersion, Profiles: a.store.ListProfiles(),
		Subscriptions: a.store.ListSubscriptions(), Settings: a.store.Settings(), Status: status,
	}
}

func (a *App) ListProfiles() []model.ProfileSummary { return a.store.ListProfiles() }

func (a *App) GetProfile(id string) (model.Profile, error) {
	profile, ok := a.store.Profile(id)
	if !ok {
		return model.Profile{}, os.ErrNotExist
	}
	return profile, nil
}

func (a *App) SaveProfile(profile model.Profile) (model.ProfileSummary, error) {
	saved, err := a.store.SaveProfile(profile)
	if err != nil {
		return model.ProfileSummary{}, err
	}
	a.logs.Add("info", "Profile saved: "+saved.Name)
	return saved.Summary(), nil
}

func (a *App) DeleteProfile(id string) error {
	status, _ := a.GetStatus()
	if status.ActiveProfileID == id && status.State != model.StateStopped {
		return errors.New("disconnect the active profile before deleting it")
	}
	if err := a.store.DeleteProfile(id); err != nil {
		return err
	}
	a.logs.Add("info", "Profile deleted")
	return nil
}

func (a *App) ImportLinks(content string) (ImportResult, error) {
	profiles, parseErrors := vless.ParseMany(content)
	result := ImportResult{}
	existing := make(map[string]struct{})
	for _, profile := range a.store.Profiles() {
		existing[vless.Identity(profile)] = struct{}{}
	}
	for _, parseErr := range parseErrors {
		result.Errors = append(result.Errors, parseErr.Error())
	}
	for _, profile := range profiles {
		if _, duplicate := existing[vless.Identity(profile)]; duplicate {
			continue
		}
		saved, err := a.store.SaveProfile(profile)
		if err != nil {
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		result.Imported = append(result.Imported, saved.Summary())
		existing[vless.Identity(saved)] = struct{}{}
	}
	if len(result.Imported) == 0 {
		if len(result.Errors) == 0 {
			result.Errors = append(result.Errors, "all profiles are already imported")
		}
		return result, errors.New(strings.Join(result.Errors, "; "))
	}
	a.logs.Add("info", fmt.Sprintf("Imported %d VLESS profile(s)", len(result.Imported)))
	return result, nil
}

func (a *App) importSOCKS5(content string) (model.ProfileSummary, error) {
	profile, err := socks5.Parse(content)
	if err != nil {
		return model.ProfileSummary{}, err
	}
	identity := vless.Identity(profile)
	for _, existing := range a.store.Profiles() {
		if vless.Identity(existing) == identity {
			return model.ProfileSummary{}, errors.New("this SOCKS5 proxy is already imported")
		}
	}
	saved, err := a.store.SaveProfile(profile)
	if err != nil {
		return model.ProfileSummary{}, err
	}
	a.logs.Add("info", "Imported SOCKS5 profile: "+saved.Name)
	return saved.Summary(), nil
}

func (a *App) ImportClipboard() (ClipboardImportResult, error) {
	if a.ctx == nil {
		return ClipboardImportResult{}, errors.New("application is not ready")
	}
	content, err := runtime.ClipboardGetText(a.ctx)
	if err != nil {
		return ClipboardImportResult{}, fmt.Errorf("read clipboard: %w", err)
	}
	return a.importContent(content)
}

func (a *App) importContent(content string) (ClipboardImportResult, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return ClipboardImportResult{}, errors.New("clipboard is empty")
	}
	if strings.Contains(strings.ToLower(content), "vless://") {
		imported, err := a.ImportLinks(content)
		result := ClipboardImportResult{Kind: "profiles", Imported: imported.Imported, Warnings: imported.Errors}
		return result, err
	}
	parsed, err := url.Parse(content)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		profile, proxyErr := a.importSOCKS5(content)
		if proxyErr != nil {
			return ClipboardImportResult{}, errors.New("clipboard must contain vless://, a subscription URL, or SOCKS5 as host:port:user:password")
		}
		return ClipboardImportResult{Kind: "profiles", Imported: []model.ProfileSummary{profile}}, nil
	}

	var item model.Subscription
	for _, existing := range a.store.Subscriptions() {
		if existing.URL == content {
			item = existing
			break
		}
	}
	if item.ID == "" {
		item, err = a.SaveSubscription(model.Subscription{URL: content})
		if err != nil {
			return ClipboardImportResult{}, err
		}
	}
	result := ClipboardImportResult{
		Kind: "subscription", SubscriptionID: item.ID, SubscriptionName: item.Name,
	}
	refreshed, refreshErr := a.RefreshSubscription(item.ID)
	if refreshErr != nil {
		result.Warnings = append(result.Warnings, diagnostics.Sanitize(refreshErr.Error()))
		return result, nil
	}
	result.Imported = refreshed.Profiles
	result.Warnings = append(result.Warnings, refreshed.Warnings...)
	return result, nil
}

func (a *App) ListSubscriptions() []model.Subscription { return a.store.ListSubscriptions() }

func (a *App) GetSubscription(id string) (model.Subscription, error) {
	item, ok := a.store.Subscription(id)
	if !ok {
		return model.Subscription{}, os.ErrNotExist
	}
	return item, nil
}

func (a *App) SaveSubscription(item model.Subscription) (model.Subscription, error) {
	saved, err := a.store.SaveSubscription(item)
	if err != nil {
		return model.Subscription{}, err
	}
	a.logs.Add("info", "Subscription saved: "+saved.Name)
	return saved, nil
}

func (a *App) DeleteSubscription(id string) error {
	if err := a.store.DeleteSubscription(id); err != nil {
		return err
	}
	a.logs.Add("info", "Subscription deleted")
	return nil
}

func (a *App) RefreshSubscription(id string) (RefreshResult, error) {
	a.refreshMu.Lock()
	if a.refreshing[id] {
		a.refreshMu.Unlock()
		return RefreshResult{}, errors.New("subscription refresh is already running")
	}
	a.refreshing[id] = true
	a.refreshMu.Unlock()
	defer func() {
		a.refreshMu.Lock()
		delete(a.refreshing, id)
		a.refreshMu.Unlock()
	}()
	item, ok := a.store.Subscription(id)
	if !ok {
		return RefreshResult{}, os.ErrNotExist
	}
	ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
	defer cancel()
	profiles, warnings, err := a.subscriptions.Fetch(ctx, item)
	now := time.Now().UTC()
	if err != nil {
		_ = a.store.UpdateSubscriptionResult(id, now, diagnostics.Sanitize(err.Error()))
		a.logs.Add("error", "Subscription refresh failed: "+err.Error())
		return RefreshResult{}, err
	}
	if err := a.store.MergeSubscription(id, profiles); err != nil {
		return RefreshResult{}, err
	}
	_ = a.store.UpdateSubscriptionResult(id, now, "")
	result := RefreshResult{SubscriptionID: id, RefreshedAt: now}
	for _, profile := range profiles {
		result.Profiles = append(result.Profiles, profile.Summary())
	}
	for _, warning := range warnings {
		result.Warnings = append(result.Warnings, warning.Error())
	}
	a.logs.Add("info", fmt.Sprintf("Subscription refreshed: %d profiles", len(profiles)))
	return result, nil
}

func (a *App) Connect(profileID, mode string) (model.ConnectionStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return a.connect(ctx, profileID, mode)
}

func (a *App) connect(ctx context.Context, profileID, mode string) (model.ConnectionStatus, error) {
	profile, ok := a.store.Profile(profileID)
	if !ok {
		return model.ConnectionStatus{}, os.ErrNotExist
	}
	settings := a.store.Settings()
	if mode != "" {
		settings.Mode = mode
	}
	settings.Normalize()
	proxyPort := settings.LocalProxyPort
	directProxyPort := settings.LocalDirectProxyPort
	if directProxyPort == proxyPort {
		return model.ConnectionStatus{}, errors.New("local VPN and direct proxy ports must be different")
	}
	if !core.PortAvailable(proxyPort) {
		return model.ConnectionStatus{}, fmt.Errorf("local proxy port %d is already in use", proxyPort)
	}
	if !core.PortAvailable(directProxyPort) {
		return model.ConnectionStatus{}, fmt.Errorf("local direct proxy port %d is already in use", directProxyPort)
	}
	controllerPort, err := core.FreePort()
	if err != nil {
		return model.ConnectionStatus{}, err
	}
	for controllerPort == proxyPort || controllerPort == directProxyPort {
		controllerPort, err = core.FreePort()
		if err != nil {
			return model.ConnectionStatus{}, err
		}
	}
	options := core.StartOptions{
		Profile: profile, Settings: settings, Mode: settings.Mode,
		DataDirectory: a.store.Directory(), ProxyPort: proxyPort, DirectProxyPort: directProxyPort,
		ControllerPort: controllerPort, ControllerSecret: core.RandomSecret(),
	}
	status, err := a.core.Start(ctx, options)
	if err != nil {
		a.logs.Add("error", "Connection failed: "+err.Error())
		return status, err
	}
	if settings.Mode == model.ModeSystemProxy {
		if err := a.proxy.Enable(status.ProxyPort, settings.BypassRussianServices); err != nil {
			_, _ = a.core.Stop(ctx)
			return model.ConnectionStatus{}, fmt.Errorf("enable system proxy: %w", err)
		}
	}
	settings.LastProfileID = profile.ID
	if err := a.store.SaveSettings(settings); err != nil {
		a.logs.Add("warning", "Could not save connection settings: "+err.Error())
	}
	if a.tray != nil {
		a.tray.SetConnected(true)
	}
	a.logs.Add("info", "Connected: "+profile.Name)
	return status, nil
}

func (a *App) Disconnect() (model.ConnectionStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return a.disconnect(ctx)
}

func (a *App) disconnect(ctx context.Context) (model.ConnectionStatus, error) {
	status, _ := a.core.Status(ctx)
	if status.Mode == model.ModeSystemProxy || a.proxy.HasSnapshot() {
		if err := a.proxy.Restore(); err != nil {
			a.logs.Add("error", "Could not restore system proxy: "+err.Error())
		}
	}
	status, err := a.core.Stop(ctx)
	if a.tray != nil {
		a.tray.SetConnected(false)
	}
	if err == nil {
		a.logs.Add("info", "Disconnected")
	}
	return status, err
}

func (a *App) GetStatus() (model.ConnectionStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	status, err := a.core.Status(ctx)
	if err != nil {
		if a.proxy.HasSnapshot() {
			if restoreErr := a.proxy.Restore(); restoreErr != nil {
				a.logs.Add("error", "Could not restore proxy after core failure: "+restoreErr.Error())
			} else {
				a.logs.Add("warning", "System proxy restored after core failure")
			}
		}
		return model.ConnectionStatus{State: model.StateError, LastError: diagnostics.Sanitize(err.Error())}, nil
	}
	if status.Mode == model.ModeSystemProxy && (status.State == model.StateStopped || status.State == model.StateError) && a.proxy.HasSnapshot() {
		if restoreErr := a.proxy.Restore(); restoreErr != nil {
			a.logs.Add("error", "Could not restore proxy after core stop: "+restoreErr.Error())
		}
	}
	status.LastError = diagnostics.Sanitize(status.LastError)
	return status, nil
}

func (a *App) TestLatency(profileIDs []string) []LatencyResult {
	if len(profileIDs) == 0 {
		for _, summary := range a.store.ListProfiles() {
			profileIDs = append(profileIDs, summary.ID)
		}
	}
	results := make([]LatencyResult, len(profileIDs))
	semaphore := make(chan struct{}, 4)
	var wait sync.WaitGroup
	for i, id := range profileIDs {
		wait.Add(1)
		go func(index int, profileID string) {
			defer wait.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			results[index] = a.testOneLatency(profileID)
		}(i, id)
	}
	wait.Wait()
	return results
}

func (a *App) testOneLatency(profileID string) LatencyResult {
	result := LatencyResult{ProfileID: profileID, Status: "error"}
	profile, ok := a.store.Profile(profileID)
	if !ok {
		result.Error = "profile not found"
		return result
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	response, err := a.core.Latency(ctx, ipc.LatencyRequest{
		Profile: profile, Settings: a.store.Settings(), DataDirectory: a.store.Directory(),
	})
	if err != nil {
		result.Error = diagnostics.Sanitize(err.Error())
		return result
	}
	result.MS = float64(response.MS)
	if response.Duration > 0 {
		// Duration is kept in the protocol for compatibility with already
		// running v1.x helpers that rounded the millisecond field down.
		result.MS = ipc.DurationMilliseconds(response.Duration)
	}
	if result.MS <= 0 {
		result.Error = "invalid latency response"
		return result
	}
	result.Status = "ok"
	return result
}

func (a *App) GetSettings() model.Settings { return a.store.Settings() }

func (a *App) SaveSettings(settings model.Settings) (model.Settings, error) {
	settings.Normalize()
	if err := settings.Validate(); err != nil {
		return model.Settings{}, err
	}
	if !settings.LaunchAtLogin {
		settings.AutoConnect = false
	}
	if err := platform.SetLaunchAtLogin(settings.LaunchAtLogin); err != nil {
		return model.Settings{}, err
	}
	if err := a.store.SaveSettings(settings); err != nil {
		return model.Settings{}, err
	}
	return settings, nil
}

func (a *App) SelectDirectApplication() (string, error) {
	if a.ctx == nil {
		return "", errors.New("application is not ready")
	}
	selected, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select application",
		Filters: []runtime.FileFilter{
			{DisplayName: "Applications (*.exe)", Pattern: "*.exe"},
		},
	})
	if err != nil || selected == "" {
		return selected, err
	}
	selected, err = filepath.Abs(selected)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(selected), ".exe") {
		return "", errors.New("select a Windows application (.exe)")
	}
	return filepath.Clean(selected), nil
}

func (a *App) ListRunningApplications() ([]platform.RunningApplication, error) {
	return platform.ListRunningApplications()
}

func (a *App) ListInstalledBrowsers() []platform.InstalledBrowser {
	return platform.ListInstalledBrowsers()
}

func (a *App) LaunchVPNBrowser(browserID string, urls []string) error {
	return a.LaunchBrowserWorkspace(browserID, urls, "vpn")
}

func (a *App) LaunchBrowserWorkspace(browserID string, urls []string, route string) error {
	status, err := a.GetStatus()
	if err != nil {
		return err
	}
	if status.State != model.StateRunning && status.State != model.StateDegraded {
		return errors.New("connect VPN before opening a browser workspace")
	}
	proxyPort := status.ProxyPort
	if route == "direct" {
		proxyPort = status.DirectProxyPort
	} else if route != "vpn" {
		return fmt.Errorf("unsupported browser route %q", route)
	}
	if err := platform.LaunchBrowserWorkspace(browserID, route, proxyPort, urls, a.store.Directory()); err != nil {
		return err
	}
	a.logs.Add("info", strings.ToUpper(route)+" browser workspace opened")
	return nil
}

func (a *App) GetDiagnostics() []model.DiagnosticEntry { return a.logs.Entries() }
func (a *App) ClearDiagnostics()                       { a.logs.Clear() }

func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
}

func (a *App) Quit() {
	if a.ctx == nil {
		return
	}
	a.exiting.Store(true)
	runtime.Quit(a.ctx)
}

func (a *App) toggleFromTray() {
	status, _ := a.GetStatus()
	if status.State == model.StateRunning || status.State == model.StateDegraded {
		_, _ = a.Disconnect()
		return
	}
	settings := a.store.Settings()
	if settings.LastProfileID != "" {
		_, _ = a.Connect(settings.LastProfileID, settings.Mode)
	} else {
		a.ShowWindow()
	}
}

func (a *App) backgroundTasks() {
	a.refreshDueSubscriptions()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			a.refreshDueSubscriptions()
		}
	}
}

func (a *App) refreshDueSubscriptions() {
	for _, summary := range a.store.ListSubscriptions() {
		item, ok := a.store.Subscription(summary.ID)
		if !ok || (!item.LastRefresh.IsZero() && time.Since(item.LastRefresh) < 24*time.Hour) {
			continue
		}
		_, _ = a.RefreshSubscription(item.ID)
	}
}
