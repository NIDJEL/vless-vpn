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
	"sort"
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

var tunnelProbeFallbackURLs = []string{
	"https://connectivitycheck.gstatic.com/generate_204",
	"https://www.msftconnecttest.com/connecttest.txt",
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
	verificationCtx, verificationCancel := context.WithTimeout(context.Background(), 7*time.Second)
	verificationErr := probeThroughTunnel(verificationCtx, options)
	verificationCancel()
	if verificationErr != nil {
		_ = instance.Close()
		cancel()
		if options.Profile.Protocol == model.ProtocolSOCKS5 {
			verificationErr = fmt.Errorf("SOCKS5 proxy check failed: %w", verificationErr)
		} else {
			verificationErr = fmt.Errorf("connection check failed: %w", verificationErr)
		}
		e.setErrorLocked(verificationErr)
		return verificationErr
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
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	failures := 0
	for {
		err := probeThroughTunnel(ctx, options)
		if err == nil {
			failures = 0
			e.recordHealth(true, nil)
		} else if !errors.Is(err, context.Canceled) {
			failures++
			if failures >= 1 {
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
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	probeURLs := make([]string, 0, 1+len(tunnelProbeFallbackURLs))
	seen := make(map[string]struct{}, 1+len(tunnelProbeFallbackURLs))
	for _, probeURL := range append([]string{options.Settings.LatencyTestURL}, tunnelProbeFallbackURLs...) {
		if _, exists := seen[probeURL]; exists {
			continue
		}
		seen[probeURL] = struct{}{}
		probeURLs = append(probeURLs, probeURL)
	}

	var lastErr error
	for _, probeURL := range probeURLs {
		if err := ctx.Err(); err != nil {
			return err
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := probeURLThroughTunnel(attemptCtx, client, probeURL)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no connectivity check URLs configured")
	}
	return fmt.Errorf("all tunnel connectivity checks failed: %w", lastErr)
}

func probeURLThroughTunnel(ctx context.Context, client *http.Client, probeURL string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	response.Body.Close()
	// A response below 500 proves that the request reached an HTTP service.
	// In particular, access-controlled probe endpoints may legitimately return
	// 401 or 403 for some server exit IPs. Proxy-generated 5xx responses still
	// indicate that the outbound tunnel could not complete the request.
	if response.StatusCode >= 500 {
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

func (e *Engine) Latency(ctx context.Context, profile model.Profile, _ model.Settings, _ string) (time.Duration, error) {
	address := net.JoinHostPort(profile.Server, fmt.Sprint(profile.Port))
	return measureTCPConnectLatency(ctx, address, 3)
}

// measureTCPConnectLatency reports the median TCP handshake time. Tunnel
// health is checked separately, so the UI ping does not include VLESS,
// REALITY/TLS and HTTP probe setup time.
func measureTCPConnectLatency(ctx context.Context, address string, attempts int) (time.Duration, error) {
	if attempts < 1 {
		return 0, errors.New("latency attempts must be positive")
	}

	samples := make([]time.Duration, 0, attempts)
	var lastErr error
	for range attempts {
		if err := ctx.Err(); err != nil {
			lastErr = err
			break
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		started := time.Now()
		connection, err := (&net.Dialer{KeepAlive: -1}).DialContext(attemptCtx, "tcp", address)
		duration := time.Since(started)
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		_ = connection.Close()
		samples = append(samples, duration)
	}
	if len(samples) == 0 {
		if lastErr == nil {
			lastErr = errors.New("no latency samples")
		}
		return 0, fmt.Errorf("server latency test failed: %w", lastErr)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return samples[len(samples)/2], nil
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
