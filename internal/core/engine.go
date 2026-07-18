package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
	box "github.com/sagernet/sing-box"
)

type Engine struct {
	mu               sync.RWMutex
	instance         *box.Box
	cancel           context.CancelFunc
	status           model.ConnectionStatus
	controllerPort   uint16
	controllerSecret string
	statsCancel      context.CancelFunc
	healthCancel     context.CancelFunc
}

func NewEngine() *Engine {
	return &Engine{status: model.ConnectionStatus{State: model.StateStopped}}
}

func (e *Engine) Start(options StartOptions) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.instance != nil {
		return errors.New("core is already running")
	}
	e.status = model.ConnectionStatus{
		State: model.StateStarting, ActiveProfileID: options.Profile.ID, Mode: options.Mode,
	}
	config, err := BuildConfig(options)
	if err != nil {
		e.setErrorLocked(err)
		return err
	}
	parsed, baseCtx, err := ParseConfig(config, options.DataDirectory)
	if err != nil {
		e.setErrorLocked(fmt.Errorf("invalid sing-box configuration: %w", err))
		return err
	}
	ctx, cancel := context.WithCancel(baseCtx)
	instance, err := box.New(box.Options{Options: parsed, Context: ctx})
	if err != nil {
		cancel()
		e.setErrorLocked(fmt.Errorf("create sing-box: %w", err))
		return err
	}
	if err := instance.Start(); err != nil {
		instance.Close()
		cancel()
		e.setErrorLocked(fmt.Errorf("start sing-box: %w", err))
		return err
	}
	e.instance = instance
	e.cancel = cancel
	e.controllerPort = options.ControllerPort
	e.controllerSecret = options.ControllerSecret
	e.status = model.ConnectionStatus{
		State: model.StateRunning, ActiveProfileID: options.Profile.ID, Mode: options.Mode,
		Since: time.Now().UTC(), ProxyPort: options.ProxyPort,
	}
	statsCtx, statsCancel := context.WithCancel(context.Background())
	e.statsCancel = statsCancel
	go e.pollStats(statsCtx)
	healthCtx, healthCancel := context.WithCancel(context.Background())
	e.healthCancel = healthCancel
	go e.monitorHealth(healthCtx, options)
	return nil
}

func (e *Engine) Stop() error {
	e.mu.Lock()
	if e.instance == nil {
		e.status = model.ConnectionStatus{State: model.StateStopped}
		e.mu.Unlock()
		return nil
	}
	e.status.State = model.StateStopping
	instance := e.instance
	cancel := e.cancel
	statsCancel := e.statsCancel
	healthCancel := e.healthCancel
	e.instance = nil
	e.cancel = nil
	e.statsCancel = nil
	e.healthCancel = nil
	e.mu.Unlock()
	if statsCancel != nil {
		statsCancel()
	}
	if healthCancel != nil {
		healthCancel()
	}
	if cancel != nil {
		cancel()
	}
	err := instance.Close()
	e.mu.Lock()
	e.status = model.ConnectionStatus{State: model.StateStopped}
	e.controllerPort = 0
	e.controllerSecret = ""
	e.mu.Unlock()
	return err
}

func (e *Engine) monitorHealth(ctx context.Context, options StartOptions) {
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	failures := 0
	for {
		err := probeThroughTunnel(ctx, options)
		if err == nil {
			failures = 0
			e.recordHealth(true, nil)
		} else if !errors.Is(err, context.Canceled) {
			failures++
			if failures >= 3 {
				e.recordHealth(false, err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func probeThroughTunnel(ctx context.Context, options StartOptions) error {
	transport := &http.Transport{
		ForceAttemptHTTP2: true,
		Proxy: http.ProxyURL(&url.URL{
			Scheme: "http", Host: net.JoinHostPort("127.0.0.1", fmt.Sprint(options.ProxyPort)),
		}),
	}
	client := &http.Client{
		Timeout: 5 * time.Second, Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, options.Settings.LatencyTestURL, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 400 {
		return fmt.Errorf("health endpoint returned HTTP %d", response.StatusCode)
	}
	return nil
}

func (e *Engine) recordHealth(healthy bool, healthErr error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.instance == nil || (e.status.State != model.StateRunning && e.status.State != model.StateDegraded) {
		return
	}
	if healthy {
		e.status.State = model.StateRunning
		e.status.LastError = ""
		return
	}
	e.status.State = model.StateDegraded
	if healthErr != nil {
		e.status.LastError = "connection health check failed: " + healthErr.Error()
	}
}

func (e *Engine) Status() model.ConnectionStatus {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.status
}

func (e *Engine) setErrorLocked(err error) {
	e.status.State = model.StateError
	e.status.LastError = err.Error()
}

type clashSnapshot struct {
	UploadTotal   int64             `json:"uploadTotal"`
	DownloadTotal int64             `json:"downloadTotal"`
	Connections   []json.RawMessage `json:"connections"`
}

func (e *Engine) pollStats(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var previousUpload, previousDownload int64
	var previousAt time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		e.mu.RLock()
		port, secret := e.controllerPort, e.controllerSecret
		e.mu.RUnlock()
		if port == 0 {
			continue
		}
		requestCtx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
		request, _ := http.NewRequestWithContext(requestCtx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/connections", port), nil)
		request.Header.Set("Authorization", "Bearer "+secret)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			cancel()
			continue
		}
		var snapshot clashSnapshot
		err = json.NewDecoder(response.Body).Decode(&snapshot)
		response.Body.Close()
		cancel()
		if err != nil {
			continue
		}
		now := time.Now()
		stats := model.TrafficStats{
			UploadTotal: snapshot.UploadTotal, DownloadTotal: snapshot.DownloadTotal,
			Connections: len(snapshot.Connections),
		}
		if !previousAt.IsZero() {
			seconds := now.Sub(previousAt).Seconds()
			if seconds > 0 {
				stats.UploadRate = int64(float64(snapshot.UploadTotal-previousUpload) / seconds)
				stats.DownloadRate = int64(float64(snapshot.DownloadTotal-previousDownload) / seconds)
			}
		}
		previousUpload, previousDownload, previousAt = snapshot.UploadTotal, snapshot.DownloadTotal, now
		e.mu.Lock()
		if e.status.State == model.StateRunning || e.status.State == model.StateDegraded {
			e.status.Stats = stats
		}
		e.mu.Unlock()
	}
}

func (e *Engine) Latency(ctx context.Context, profile model.Profile, settings model.Settings, dataDirectory string) (time.Duration, error) {
	proxyPort, err := freePort()
	if err != nil {
		return 0, err
	}
	controllerPort, err := freePort()
	if err != nil {
		return 0, err
	}
	for controllerPort == proxyPort {
		controllerPort, err = freePort()
		if err != nil {
			return 0, err
		}
	}
	secret := randomSecret()
	temporary := NewEngine()
	options := StartOptions{
		Profile: profile, Settings: settings, Mode: model.ModeSystemProxy,
		DataDirectory: dataDirectory, ProxyPort: proxyPort,
		ControllerPort: controllerPort, ControllerSecret: secret,
	}
	if err := temporary.Start(options); err != nil {
		return 0, err
	}
	defer temporary.Stop()
	proxyURL := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", fmt.Sprint(proxyPort))}
	client := &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{Proxy: http.ProxyURL(proxyURL), ForceAttemptHTTP2: true},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, settings.LatencyTestURL, nil)
	if err != nil {
		return 0, err
	}
	started := time.Now()
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 400 {
		return 0, fmt.Errorf("latency endpoint returned HTTP %d", response.StatusCode)
	}
	return time.Since(started), nil
}

func freePort() (uint16, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return uint16(listener.Addr().(*net.TCPAddr).Port), nil
}

func FreePort() (uint16, error) { return freePort() }

func randomSecret() string {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(value[:])
}

func RandomSecret() string { return randomSecret() }
