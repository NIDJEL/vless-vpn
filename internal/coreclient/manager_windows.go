//go:build windows

package coreclient

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/core"
	"github.com/NIDJEL/vless-vpn/internal/ipc"
	"github.com/NIDJEL/vless-vpn/internal/model"
	"golang.org/x/sys/windows"
)

type Manager struct {
	mu             sync.Mutex
	client         ipc.Client
	helper         bool
	helperElevated bool
	helperProcess  *os.Process
}

func New() *Manager { return &Manager{} }

func (m *Manager) Ensure(ctx context.Context, mode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	requireElevation := mode == model.ModeTUN
	if m.client.Pipe != "" {
		probeCtx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
		err := m.client.Ping(probeCtx)
		cancel()
		if err == nil && m.helper && (m.helperElevated || !requireElevation) {
			return nil
		}
		if m.helper {
			m.shutdownLocked()
		}
	}
	return m.startHelperLocked(ctx, requireElevation)
}

func (m *Manager) Call(ctx context.Context, command string, input any, output any) error {
	m.mu.Lock()
	client := m.client
	m.mu.Unlock()
	return client.Call(ctx, command, input, output)
}

func (m *Manager) Shutdown() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.helper {
		m.shutdownLocked()
	}
}

func (m *Manager) startHelperLocked(ctx context.Context, elevated bool) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	pipe := `\\.\pipe\VlessVpn-` + strings.ReplaceAll(model.NewID(), "-", "")
	args := []string{"--core-helper", "--pipe", pipe, "--parent-pid", strconv.Itoa(os.Getpid())}
	if elevated {
		verb, _ := windows.UTF16PtrFromString("runas")
		file, _ := windows.UTF16PtrFromString(executable)
		parameters, _ := windows.UTF16PtrFromString(strings.Join(args, " "))
		directory, _ := windows.UTF16PtrFromString(filepath.Dir(executable))
		if err := windows.ShellExecute(0, verb, file, parameters, directory, windows.SW_HIDE); err != nil {
			return fmt.Errorf("start elevated core helper: %w", err)
		}
	} else {
		command := exec.Command(executable, args...)
		command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		if err := command.Start(); err != nil {
			return fmt.Errorf("start core helper: %w", err)
		}
		m.helperProcess = command.Process
		go command.Wait()
	}
	client := ipc.Client{Pipe: pipe}
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		probeCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		err := client.Ping(probeCtx)
		cancel()
		if err == nil {
			m.client = client
			m.helper = true
			m.helperElevated = elevated
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return fmt.Errorf("core helper did not become ready")
}

func (m *Manager) shutdownLocked() {
	if m.client.Pipe != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = m.client.Call(ctx, ipc.CommandShutdown, nil, nil)
		cancel()
	}
	if m.helperProcess != nil {
		_ = m.helperProcess.Release()
	}
	m.client = ipc.Client{}
	m.helper = false
	m.helperElevated = false
	m.helperProcess = nil
}

func (m *Manager) Start(ctx context.Context, options core.StartOptions) (model.ConnectionStatus, error) {
	if err := m.Ensure(ctx, options.Mode); err != nil {
		return model.ConnectionStatus{}, err
	}
	var status model.ConnectionStatus
	err := m.Call(ctx, ipc.CommandStart, options, &status)
	return status, err
}

func (m *Manager) Stop(ctx context.Context) (model.ConnectionStatus, error) {
	m.mu.Lock()
	configured := m.client.Pipe != ""
	m.mu.Unlock()
	if !configured {
		return model.ConnectionStatus{State: model.StateStopped}, nil
	}
	var status model.ConnectionStatus
	err := m.Call(ctx, ipc.CommandStop, nil, &status)
	return status, err
}

func (m *Manager) Status(ctx context.Context) (model.ConnectionStatus, error) {
	m.mu.Lock()
	configured := m.client.Pipe != ""
	m.mu.Unlock()
	if !configured {
		return model.ConnectionStatus{State: model.StateStopped}, nil
	}
	var status model.ConnectionStatus
	err := m.Call(ctx, ipc.CommandStatus, nil, &status)
	return status, err
}

func (m *Manager) Latency(ctx context.Context, request ipc.LatencyRequest) (ipc.LatencyResponse, error) {
	if err := m.Ensure(ctx, model.ModeSystemProxy); err != nil {
		return ipc.LatencyResponse{}, err
	}
	var response ipc.LatencyResponse
	err := m.Call(ctx, ipc.CommandLatency, request, &response)
	return response, err
}
