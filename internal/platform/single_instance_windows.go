//go:build windows

package platform

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

const singleInstancePollIntervalMS = 100

// SingleInstance keeps the named Windows objects alive for the lifetime of
// the primary GUI process and listens for activation requests from later
// launches.
type SingleInstance struct {
	mutex      windows.Handle
	activation windows.Handle
	stop       chan struct{}
	watchOnce  sync.Once
	closeOnce  sync.Once
	wait       sync.WaitGroup
}

// AcquireSingleInstance returns secondary=true after notifying the already
// running instance. Names include the current Windows user SID so different
// users may run their own independent client.
func AcquireSingleInstance(application string) (instance *SingleInstance, secondary bool, err error) {
	application = strings.TrimSpace(application)
	if application == "" {
		return nil, false, errors.New("application name is required")
	}
	sid, err := currentUserSID()
	if err != nil {
		return nil, false, fmt.Errorf("resolve current user SID: %w", err)
	}
	baseName := `Local\` + application + "-" + sid
	eventName, err := windows.UTF16PtrFromString(baseName + "-Activate")
	if err != nil {
		return nil, false, err
	}
	mutexName, err := windows.UTF16PtrFromString(baseName + "-Mutex")
	if err != nil {
		return nil, false, err
	}

	activation, eventErr := windows.CreateEvent(nil, 0, 0, eventName)
	if eventErr != nil && !errors.Is(eventErr, windows.ERROR_ALREADY_EXISTS) {
		if activation != 0 {
			_ = windows.CloseHandle(activation)
		}
		return nil, false, fmt.Errorf("create activation event: %w", eventErr)
	}
	mutex, mutexErr := windows.CreateMutex(nil, false, mutexName)
	if mutexErr != nil && !errors.Is(mutexErr, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.CloseHandle(activation)
		if mutex != 0 {
			_ = windows.CloseHandle(mutex)
		}
		return nil, false, fmt.Errorf("create instance mutex: %w", mutexErr)
	}
	if errors.Is(mutexErr, windows.ERROR_ALREADY_EXISTS) {
		signalErr := windows.SetEvent(activation)
		_ = windows.CloseHandle(activation)
		_ = windows.CloseHandle(mutex)
		if signalErr != nil {
			return nil, true, fmt.Errorf("activate existing instance: %w", signalErr)
		}
		return nil, true, nil
	}

	return &SingleInstance{
		mutex: mutex, activation: activation, stop: make(chan struct{}),
	}, false, nil
}

func currentUserSID() (string, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

// Watch starts one activation listener. The callback is invoked whenever a
// later process attempts to launch the GUI.
func (s *SingleInstance) Watch(onActivate func()) {
	if s == nil || onActivate == nil {
		return
	}
	s.watchOnce.Do(func() {
		s.wait.Add(1)
		go func() {
			defer s.wait.Done()
			for {
				select {
				case <-s.stop:
					return
				default:
				}
				result, err := windows.WaitForSingleObject(s.activation, singleInstancePollIntervalMS)
				if err != nil {
					return
				}
				switch result {
				case windows.WAIT_OBJECT_0:
					onActivate()
				case uint32(windows.WAIT_TIMEOUT):
				default:
					return
				}
			}
		}()
	})
}

func (s *SingleInstance) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		close(s.stop)
		s.wait.Wait()
		_ = windows.CloseHandle(s.activation)
		_ = windows.CloseHandle(s.mutex)
	})
}
