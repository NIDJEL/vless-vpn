//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	gwOwner        = 4
	gwlExStyle     = ^uintptr(19) // -20 as uintptr for GetWindowLongPtrW.
	wsExToolWindow = 0x00000080
	dwmwaCloaked   = 14
)

var (
	runningAppsUser32                 = windows.NewLazySystemDLL("user32.dll")
	runningAppsDWMAPI                 = windows.NewLazySystemDLL("dwmapi.dll")
	procRunningGetWindow              = runningAppsUser32.NewProc("GetWindow")
	procRunningGetWindowLongPtrW      = runningAppsUser32.NewProc("GetWindowLongPtrW")
	procRunningGetWindowTextLengthW   = runningAppsUser32.NewProc("GetWindowTextLengthW")
	procRunningGetWindowTextW         = runningAppsUser32.NewProc("GetWindowTextW")
	procRunningGetWindowThreadProcess = runningAppsUser32.NewProc("GetWindowThreadProcessId")
	procRunningDwmGetWindowAttribute  = runningAppsDWMAPI.NewProc("DwmGetWindowAttribute")
)

// RunningApplication describes an executable that owns a visible top-level
// window on the current Windows desktop.
type RunningApplication struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

// ListRunningApplications returns launchable executables for the applications
// the user can currently see. Background services and utility windows are
// intentionally excluded.
func ListRunningApplications() ([]RunningApplication, error) {
	applications := make(map[string]RunningApplication)
	currentPID := uint32(os.Getpid())
	currentExecutable, _ := os.Executable()
	currentExecutable = filepath.Clean(currentExecutable)

	callback := windows.NewCallback(func(window uintptr, _ uintptr) uintptr {
		if !windows.IsWindowVisible(windows.HWND(window)) || isOwnedOrToolWindow(window) || isCloakedWindow(window) {
			return 1
		}
		title := windowTitle(window)
		if title == "" {
			return 1
		}

		var processID uint32
		procRunningGetWindowThreadProcess.Call(window, uintptr(unsafe.Pointer(&processID)))
		if processID == 0 || processID == currentPID {
			return 1
		}
		executable, err := processExecutable(processID)
		if err != nil || executable == "" || strings.EqualFold(executable, currentExecutable) {
			return 1
		}
		addRunningApplication(applications, title, executable)
		return 1
	})
	if err := windows.EnumWindows(callback, nil); err != nil {
		return nil, err
	}

	result := make([]RunningApplication, 0, len(applications))
	for _, application := range applications {
		result = append(result, application)
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := strings.ToLower(result[i].Name), strings.ToLower(result[j].Name)
		if left == right {
			return strings.ToLower(result[i].Title) < strings.ToLower(result[j].Title)
		}
		return left < right
	})
	return result, nil
}

func isOwnedOrToolWindow(window uintptr) bool {
	owner, _, _ := procRunningGetWindow.Call(window, gwOwner)
	if owner != 0 {
		return true
	}
	style, _, _ := procRunningGetWindowLongPtrW.Call(window, gwlExStyle)
	return style&wsExToolWindow != 0
}

func isCloakedWindow(window uintptr) bool {
	var cloaked uint32
	result, _, _ := procRunningDwmGetWindowAttribute.Call(
		window,
		dwmwaCloaked,
		uintptr(unsafe.Pointer(&cloaked)),
		unsafe.Sizeof(cloaked),
	)
	return result == 0 && cloaked != 0
}

func windowTitle(window uintptr) string {
	length, _, _ := procRunningGetWindowTextLengthW.Call(window)
	if length == 0 {
		return ""
	}
	buffer := make([]uint16, length+1)
	copied, _, _ := procRunningGetWindowTextW.Call(
		window,
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
	)
	if copied == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buffer[:copied]))
}

func processExecutable(processID uint32) (string, error) {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, processID)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(process)

	buffer := make([]uint16, 32768)
	size := uint32(len(buffer))
	if err := windows.QueryFullProcessImageName(process, 0, &buffer[0], &size); err != nil {
		return "", err
	}
	return filepath.Clean(windows.UTF16ToString(buffer[:size])), nil
}

func addRunningApplication(applications map[string]RunningApplication, title, executable string) {
	executable = filepath.Clean(strings.TrimSpace(executable))
	if executable == "." || !strings.EqualFold(filepath.Ext(executable), ".exe") {
		return
	}
	key := strings.ToLower(executable)
	if _, exists := applications[key]; exists {
		return
	}
	applications[key] = RunningApplication{
		Name:  filepath.Base(executable),
		Title: strings.TrimSpace(title),
		Path:  executable,
	}
}
