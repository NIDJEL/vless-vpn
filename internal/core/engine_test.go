package core

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
	box "github.com/sagernet/sing-box"
)

func TestHealthStateTransitions(t *testing.T) {
	engine := NewEngine()
	engine.instance = &box.Box{}
	engine.status = model.ConnectionStatus{State: model.StateRunning}
	engine.recordHealth(false, errors.New("probe failed"))
	status := engine.Status()
	if status.State != model.StateDegraded || status.LastError == "" {
		t.Fatalf("expected degraded state, got %#v", status)
	}
	engine.recordHealth(true, nil)
	status = engine.Status()
	if status.State != model.StateRunning || status.LastError != "" {
		t.Fatalf("expected recovered state, got %#v", status)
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
