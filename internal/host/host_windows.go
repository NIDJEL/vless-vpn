//go:build windows

package host

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"sync"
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

func RunHelper(pipe string, parentPID uint32) error {
	if pipe == "" || len(pipe) > 240 {
		return errors.New("invalid helper pipe")
	}
	if parentPID == 0 {
		return errors.New("invalid helper parent process")
	}
	parent, err := windows.OpenProcess(windows.SYNCHRONIZE, false, parentPID)
	if err != nil {
		return errors.New("open helper parent process: " + err.Error())
	}
	defer windows.CloseHandle(parent)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	parentExited := make(chan struct{})
	watcherDone := make(chan struct{})
	var parentExitOnce sync.Once
	go func() {
		defer close(watcherDone)
		for {
			result, waitErr := windows.WaitForSingleObject(parent, 200)
			if waitErr != nil {
				return
			}
			if result == windows.WAIT_OBJECT_0 {
				parentExitOnce.Do(func() { close(parentExited) })
				return
			}
			select {
			case <-ctx.Done():
				return
			default:
			}
		}
	}()
	engine := core.NewEngine()
	server := ipc.NewServer(pipe, engine, true)
	errCh := make(chan error, 1)
	go func() { errCh <- server.Serve(ctx) }()
	select {
	case <-ctx.Done():
	case <-parentExited:
	case <-server.ShutdownRequested():
	case err := <-errCh:
		if err != nil {
			return err
		}
	}
	cancel()
	<-watcherDone
	_ = engine.Stop()
	return nil
}
