package core

import (
	"context"
	"errors"
	"net"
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
