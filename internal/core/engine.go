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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
	box "github.com/sagernet/sing-box"
)

type Engine struct {
	mu               sync.RWMutex
	instance         *box.Box
	cancel           context.CancelFunc
	status           model.ConnectionStatus
	statusSnapshot   atomic.Pointer[model.ConnectionStatus]
	controllerPort   uint16
	controllerSecret string
	statsCancel      context.CancelFunc
	healthCancel     context.CancelFunc
	healthFailures   int
	lastTrafficAt    time.Time
	reality          *realityRuntime
}

var tunnelProbeFallbackURLs = []string{
	"https://connectivitycheck.gstatic.com/generate_204",
	"https://www.msftconnecttest.com/connecttest.txt",
}

func NewEngine() *Engine {
	engine := &Engine{status: model.ConnectionStatus{State: model.StateStopped}}
	engine.publishStatusLocked()
	return engine
}

func (e *Engine) Start(options StartOptions) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.publishStatusLocked()
	if e.instance != nil {
		return errors.New("core is already running")
	}
	e.status = model.ConnectionStatus{
		State: model.StateStarting, ActiveProfileID: options.Profile.ID, Mode: options.Mode,
	}
	e.publishStatusLocked()
	e.healthFailures = 0
	e.lastTrafficAt = time.Time{}
	if err := prepareRealityOptions(&options); err != nil {
		e.setErrorLocked(err)
		return err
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
	reality, err := startRealityRuntime(ctx, options, instance)
	if err != nil {
		_ = instance.Close()
		cancel()
		e.setErrorLocked(err)
		return err
	}
	verificationTimeout := 7 * time.Second
	if reality != nil {
		verificationTimeout = 12 * time.Second
	}
	verificationCtx, verificationCancel := context.WithTimeout(context.Background(), verificationTimeout)
	verificationErr := probeThroughTunnel(verificationCtx, options)
	verificationCancel()
	if verificationErr != nil {
		reality.Stop()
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
	e.reality = reality
	e.cancel = cancel
	e.controllerPort = options.ControllerPort
	e.controllerSecret = options.ControllerSecret
	e.status = model.ConnectionStatus{
		State: model.StateRunning, ActiveProfileID: options.Profile.ID, Mode: options.Mode,
		Since: time.Now().UTC(), ProxyPort: options.ProxyPort, DirectProxyPort: options.DirectProxyPort,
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
		e.publishStatusLocked()
		e.mu.Unlock()
		return nil
	}
	e.status.State = model.StateStopping
	e.publishStatusLocked()
	instance := e.instance
	cancel := e.cancel
	statsCancel := e.statsCancel
	healthCancel := e.healthCancel
	reality := e.reality
	e.instance = nil
	e.cancel = nil
	e.statsCancel = nil
	e.healthCancel = nil
	e.reality = nil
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
	reality.Stop()
	err := instance.Close()
	e.mu.Lock()
	e.status = model.ConnectionStatus{State: model.StateStopped}
	e.publishStatusLocked()
	e.controllerPort = 0
	e.controllerSecret = ""
	e.mu.Unlock()
	return err
}

func (e *Engine) monitorHealth(ctx context.Context, options StartOptions) {
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		err := e.ensureRealityTransport()
		if err == nil {
			err = checkTunnelHealthCycle(ctx, options, probeThroughTunnel, e.resetNetwork)
		}
		if !errors.Is(err, context.Canceled) {
			e.recordHealth(err)
		}
		timer.Reset(15 * time.Second)
	}
}

type tunnelProbe func(context.Context, StartOptions) error

// checkTunnelHealthCycle verifies the current path and, when every probe
// endpoint fails, discards sing-box's cached outbound connections before one
// immediate retry. This clears half-open gRPC/TCP sessions without rebuilding
// the TUN interface or waiting for the operating-system TCP timeout.
func checkTunnelHealthCycle(
	ctx context.Context,
	options StartOptions,
	probe tunnelProbe,
	resetNetwork func() bool,
) error {
	firstErr := probe(ctx, options)
	if firstErr == nil || errors.Is(firstErr, context.Canceled) {
		return firstErr
	}
	if !resetNetwork() {
		return firstErr
	}
	retryErr := probe(ctx, options)
	if retryErr == nil || errors.Is(retryErr, context.Canceled) {
		return retryErr
	}
	return fmt.Errorf("tunnel check failed (%v); retry after network reset failed: %w", firstErr, retryErr)
}

func (e *Engine) resetNetwork() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.instance == nil || (e.status.State != model.StateRunning && e.status.State != model.StateDegraded) {
		return false
	}
	if !e.lastTrafficAt.IsZero() && time.Since(e.lastTrafficAt) <= 30*time.Second {
		return false
	}
	e.instance.Router().ResetNetwork()
	if e.reality != nil {
		name, err := realityInterface(e.instance, e.reality.profile)
		if err != nil {
			return false
		}
		e.reality.Stop()
		if err := e.reality.Ensure(name); err != nil {
			return false
		}
	}
	return true
}

func (e *Engine) ensureRealityTransport() error {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.instance == nil {
		return context.Canceled
	}
	if e.reality == nil {
		return nil
	}
	name, err := realityInterface(e.instance, e.reality.profile)
	if err != nil {
		return err
	}
	return e.reality.Ensure(name)
}

func probeThroughTunnel(ctx context.Context, options StartOptions) error {
	probeURLs := make([]string, 0, 1+len(tunnelProbeFallbackURLs))
	seen := make(map[string]struct{}, 1+len(tunnelProbeFallbackURLs))
	for _, probeURL := range append([]string{options.Settings.LatencyTestURL}, tunnelProbeFallbackURLs...) {
		if _, exists := seen[probeURL]; exists {
			continue
		}
		seen[probeURL] = struct{}{}
		probeURLs = append(probeURLs, probeURL)
	}

	if len(probeURLs) == 0 {
		return errors.New("no connectivity check URLs configured")
	}
	probeCtx, cancelAll := context.WithCancel(ctx)
	defer cancelAll()
	type result struct {
		url string
		err error
	}
	results := make(chan result, len(probeURLs))
	for _, probeURL := range probeURLs {
		go func(target string) {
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
			attemptTimeout := 4 * time.Second
			if options.RealityProxyPort != 0 {
				attemptTimeout = 8 * time.Second
			}
			attemptCtx, cancel := context.WithTimeout(probeCtx, attemptTimeout)
			err := probeURLThroughTunnel(attemptCtx, client, target)
			cancel()
			results <- result{url: target, err: err}
		}(probeURL)
	}
	errorsByURL := make([]string, 0, len(probeURLs))
	for range probeURLs {
		result := <-results
		if result.err == nil {
			cancelAll()
			return nil
		}
		if errors.Is(result.err, context.Canceled) && ctx.Err() != nil {
			return ctx.Err()
		}
		errorsByURL = append(errorsByURL, fmt.Sprintf("%s: %v", result.url, result.err))
	}
	sort.Strings(errorsByURL)
	return fmt.Errorf("all tunnel connectivity checks failed: %s", strings.Join(errorsByURL, "; "))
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

func (e *Engine) recordHealth(healthErr error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.instance == nil || (e.status.State != model.StateRunning && e.status.State != model.StateDegraded) {
		return
	}
	if healthErr == nil {
		e.healthFailures = 0
		e.status.State = model.StateRunning
		e.status.LastError = ""
		return
	}
	// An HTTP connectivity endpoint can be blocked while the tunnel is still
	// carrying real application traffic. Never downgrade a demonstrably live
	// tunnel because a synthetic probe happened to fail.
	if !e.lastTrafficAt.IsZero() && time.Since(e.lastTrafficAt) <= 30*time.Second {
		e.healthFailures = 0
		e.status.State = model.StateRunning
		e.status.LastError = ""
		return
	}
	e.healthFailures++
	// A single fully failed cycle is treated as packet loss. Degraded is shown
	// only after two consecutive cycles, each of which already retried after a
	// sing-box network reset.
	if e.healthFailures < 2 {
		return
	}
	e.status.State = model.StateDegraded
	e.status.LastError = "connection health check failed: " + healthErr.Error()
}

func (e *Engine) Status() model.ConnectionStatus {
	if e.mu.TryRLock() {
		defer e.mu.RUnlock()
		e.publishStatusLocked()
		return e.status
	}
	// A slow start/stop or recovery must not make the GUI's IPC poll time out.
	if snapshot := e.statusSnapshot.Load(); snapshot != nil {
		return *snapshot
	}
	return model.ConnectionStatus{State: model.StateStopped}
}

// Call while holding mu (or before publishing a newly created Engine).
func (e *Engine) publishStatusLocked() {
	snapshot := e.status
	e.statusSnapshot.Store(&snapshot)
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
		e.mu.Lock()
		if e.status.State == model.StateRunning || e.status.State == model.StateDegraded {
			if snapshot.UploadTotal > previousUpload || snapshot.DownloadTotal > previousDownload {
				e.lastTrafficAt = now
			}
			e.status.Stats = stats
		}
		e.mu.Unlock()
		previousUpload, previousDownload, previousAt = snapshot.UploadTotal, snapshot.DownloadTotal, now
	}
}

func (e *Engine) Latency(ctx context.Context, profile model.Profile, settings model.Settings, dataDirectory string) (time.Duration, error) {
	proxyPort, err := freePort()
	if err != nil {
		return 0, err
	}
	directProxyPort, err := freePort()
	if err != nil {
		return 0, err
	}
	for directProxyPort == proxyPort {
		directProxyPort, err = freePort()
		if err != nil {
			return 0, err
		}
	}
	controllerPort, err := freePort()
	if err != nil {
		return 0, err
	}
	for controllerPort == proxyPort || controllerPort == directProxyPort {
		controllerPort, err = freePort()
		if err != nil {
			return 0, err
		}
	}
	settings.Mode = model.ModeSystemProxy
	options := StartOptions{
		Profile: profile, Settings: settings, Mode: model.ModeSystemProxy,
		DataDirectory: dataDirectory, ProxyPort: proxyPort, DirectProxyPort: directProxyPort,
		ControllerPort: controllerPort, ControllerSecret: randomSecret(),
	}
	if err := prepareRealityOptions(&options); err != nil {
		return 0, err
	}
	config, err := BuildConfig(options)
	if err != nil {
		return 0, err
	}
	parsed, baseCtx, err := ParseConfig(config, dataDirectory)
	if err != nil {
		return 0, fmt.Errorf("invalid profile configuration: %w", err)
	}
	instanceCtx, cancel := context.WithCancel(baseCtx)
	defer cancel()
	instance, err := box.New(box.Options{Options: parsed, Context: instanceCtx})
	if err != nil {
		return 0, fmt.Errorf("create profile probe: %w", err)
	}
	defer instance.Close()
	started := time.Now()
	if err := instance.Start(); err != nil {
		return 0, fmt.Errorf("start profile probe: %w", err)
	}
	reality, err := startRealityRuntime(instanceCtx, options, instance)
	if err != nil {
		return 0, err
	}
	defer reality.Stop()
	if err := probeThroughTunnel(ctx, options); err != nil {
		return 0, fmt.Errorf("full tunnel test failed: %w", err)
	}
	return time.Since(started), nil
}

// measureTCPConnectLatency is retained as a focused network primitive for
// diagnostics and tests. The UI latency test above deliberately verifies the
// complete VLESS/REALITY/TLS/transport path instead of only a TCP SYN.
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

func PortAvailable(port uint16) bool {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}

func randomSecret() string {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(value[:])
}

func RandomSecret() string { return randomSecret() }
