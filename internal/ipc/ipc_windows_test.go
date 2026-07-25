//go:build windows

package ipc

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/core"
	"github.com/NIDJEL/vless-vpn/internal/model"
	"golang.org/x/sys/windows"
)

func TestNamedPipeProtocolAndStatus(t *testing.T) {
	pipe := fmt.Sprintf(`\\.\pipe\VlessVpnTest-%s`, model.NewID())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := NewServer(pipe, core.NewEngine(), true)
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()

	client := Client{Pipe: pipe}
	var lastErr error
	for attempt := 0; attempt < 30; attempt++ {
		callCtx, callCancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		lastErr = client.Ping(callCtx)
		callCancel()
		if lastErr == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if lastErr != nil {
		t.Fatalf("ping named pipe: %v", lastErr)
	}

	var status model.ConnectionStatus
	callCtx, callCancel := context.WithTimeout(context.Background(), time.Second)
	err := client.Call(callCtx, CommandStatus, nil, &status)
	callCancel()
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.State != model.StateStopped {
		t.Fatalf("unexpected state %q", status.State)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("server shutdown: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("named pipe server did not stop")
	}
}

func TestPipeSecurityDescriptorIsScopedToCurrentUser(t *testing.T) {
	descriptor, err := currentUserPipeSecurityDescriptor()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(descriptor, ";;;IU)") {
		t.Fatalf("descriptor grants access to all interactive users: %s", descriptor)
	}
	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(descriptor, tokenUser.User.Sid.String()) {
		t.Fatalf("descriptor does not contain current user SID: %s", descriptor)
	}
}
