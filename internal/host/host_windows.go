//go:build windows

package host

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/core"
	"github.com/NIDJEL/vless-vpn/internal/ipc"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const legacyServiceName = "VlessVpnCore"

func RemoveService() error {
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	installed, err := manager.OpenService(legacyServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer installed.Close()
	if status, queryErr := installed.Query(); queryErr == nil && status.State != svc.Stopped {
		_, _ = installed.Control(svc.Stop)
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			status, queryErr = installed.Query()
			if queryErr != nil || status.State == svc.Stopped {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	if err := installed.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return err
	}
	return nil
}

func RunHelper(pipe string) error {
	if pipe == "" || len(pipe) > 240 {
		return errors.New("invalid helper pipe")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	engine := core.NewEngine()
	server := ipc.NewServer(pipe, engine, true)
	errCh := make(chan error, 1)
	go func() { errCh <- server.Serve(ctx) }()
	select {
	case <-ctx.Done():
	case <-server.ShutdownRequested():
	case err := <-errCh:
		if err != nil {
			return err
		}
	}
	cancel()
	_ = engine.Stop()
	return nil
}
