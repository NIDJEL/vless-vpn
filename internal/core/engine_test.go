package core

import (
	"errors"
	"testing"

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
