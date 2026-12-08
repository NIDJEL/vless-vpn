package core

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
	box "github.com/sagernet/sing-box"
)

func TestStatusDoesNotWaitForNetworkOperation(t *testing.T) {
	for _, state := range []string{model.StateStarting, model.StateStopping} {
		t.Run(state, func(t *testing.T) {
			engine := NewEngine()
			engine.mu.Lock()
			defer engine.mu.Unlock()
			engine.status = model.ConnectionStatus{State: state, ActiveProfileID: "pending-profile"}
			engine.publishStatusLocked()
			// Starting and resetting a network can hold this lock for several seconds.
			// IPC status reads must still finish inside the GUI's two-second deadline.
			done := make(chan model.ConnectionStatus, 1)
			go func() { done <- engine.Status() }()
			select {
			case status := <-done:
				if status.State != state || status.ActiveProfileID != "pending-profile" {
					t.Fatalf("unexpected snapshot: %#v", status)
				}
			case <-time.After(250 * time.Millisecond):
				t.Fatal("status blocked behind the network operation")
			}
		})
	}
}

func TestHealthStateTransitions(t *testing.T) {
	engine := NewEngine()
	engine.instance = &box.Box{}
	engine.status = model.ConnectionStatus{State: model.StateRunning}
	engine.recordHealth(errors.New("probe failed"))
	status := engine.Status()
	if status.State != model.StateRunning || status.LastError != "" {
		t.Fatalf("one failed cycle must be tolerated, got %#v", status)
	}
	engine.recordHealth(errors.New("probe failed again"))
	status = engine.Status()
	if status.State != model.StateDegraded || status.LastError == "" {
		t.Fatalf("expected confirmed degraded state, got %#v", status)
	}
	engine.recordHealth(nil)
	status = engine.Status()
	if status.State != model.StateRunning || status.LastError != "" {
		t.Fatalf("expected recovered state, got %#v", status)
	}
}

func TestHealthProbeFailureDoesNotOverrideRecentTraffic(t *testing.T) {
	engine := NewEngine()
	engine.instance = &box.Box{}
	engine.status = model.ConnectionStatus{State: model.StateRunning}
	engine.lastTrafficAt = time.Now()
	engine.recordHealth(errors.New("blocked synthetic endpoint"))
	engine.recordHealth(errors.New("blocked synthetic endpoint"))
	if status := engine.Status(); status.State != model.StateRunning || status.LastError != "" {
		t.Fatalf("live traffic was incorrectly marked degraded: %#v", status)
	}
}

func TestMeasureTCPConnectLatency(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			_ = connection.Close()
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	duration, err := measureTCPConnectLatency(ctx, listener.Addr().String(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if duration < 0 || duration > time.Second {
		t.Fatalf("unexpected latency: %v", duration)
	}

	_ = listener.Close()
	<-done
}

func TestMeasureTCPConnectLatencyRejectsMissingAttempts(t *testing.T) {
	if _, err := measureTCPConnectLatency(context.Background(), "127.0.0.1:1", 0); err == nil {
		t.Fatal("expected invalid attempts error")
	}
}

func TestProbeThroughTunnelRequiresSuccessfulResponse(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		wantError  bool
	}{
		{name: "working proxy", statusCode: http.StatusNoContent},
		{name: "reachable endpoint with access denied", statusCode: http.StatusForbidden},
		{name: "broken proxy", statusCode: http.StatusBadGateway, wantError: true},
	}
	for _, item := range tests {
		t.Run(item.name, func(t *testing.T) {
			proxy := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
				response.WriteHeader(item.statusCode)
			}))
			defer proxy.Close()
			_, portText, err := net.SplitHostPort(proxy.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			port, err := strconv.ParseUint(portText, 10, 16)
			if err != nil {
				t.Fatal(err)
			}
			options := StartOptions{
				ProxyPort: uint16(port),
				Settings:  model.Settings{LatencyTestURL: "http://probe.invalid/generate_204"},
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err = probeThroughTunnel(ctx, options)
			if item.wantError && err == nil {
				t.Fatal("broken proxy was accepted")
			}
			if !item.wantError && err != nil {
				t.Fatalf("working proxy was rejected: %v", err)
			}
		})
	}
}

func TestProbeThroughTunnelUsesFallbackEndpoint(t *testing.T) {
	previousFallbackURLs := tunnelProbeFallbackURLs
	tunnelProbeFallbackURLs = []string{"http://fallback.invalid/generate_204"}
	defer func() { tunnelProbeFallbackURLs = previousFallbackURLs }()

	proxy := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Host == "probe.invalid" {
			response.WriteHeader(http.StatusBadGateway)
			return
		}
		response.WriteHeader(http.StatusNoContent)
	}))
	defer proxy.Close()
	_, portText, err := net.SplitHostPort(proxy.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	options := StartOptions{
		ProxyPort: uint16(port),
		Settings:  model.Settings{LatencyTestURL: "http://probe.invalid/generate_204"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := probeThroughTunnel(ctx, options); err != nil {
		t.Fatalf("fallback endpoint was not used: %v", err)
	}
}

func TestTunnelHealthCycleRecoversAfterNetworkReset(t *testing.T) {
	probeCalls := 0
	resetCalls := 0
	err := checkTunnelHealthCycle(
		context.Background(),
		StartOptions{},
		func(context.Context, StartOptions) error {
			probeCalls++
			if probeCalls == 1 {
				return errors.New("stale connection")
			}
			return nil
		},
		func() bool {
			resetCalls++
			return true
		},
	)
	if err != nil {
		t.Fatalf("health cycle did not recover: %v", err)
	}
	if probeCalls != 2 || resetCalls != 1 {
		t.Fatalf("probe calls = %d, reset calls = %d; want 2 and 1", probeCalls, resetCalls)
	}
}

func TestTunnelHealthCycleReportsFailedRetry(t *testing.T) {
	probeCalls := 0
	err := checkTunnelHealthCycle(
		context.Background(),
		StartOptions{},
		func(context.Context, StartOptions) error {
			probeCalls++
			return errors.New("unreachable")
		},
		func() bool { return true },
	)
	if err == nil || !strings.Contains(err.Error(), "retry after network reset failed") {
		t.Fatalf("unexpected health error: %v", err)
	}
	if probeCalls != 2 {
		t.Fatalf("probe calls = %d, want 2", probeCalls)
	}
}

func TestTunnelHealthCycleDoesNotResetWorkingPath(t *testing.T) {
	resetCalls := 0
	err := checkTunnelHealthCycle(
		context.Background(),
		StartOptions{},
		func(context.Context, StartOptions) error { return nil },
		func() bool {
			resetCalls++
			return true
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if resetCalls != 0 {
		t.Fatalf("working path was reset %d time(s)", resetCalls)
	}
}
