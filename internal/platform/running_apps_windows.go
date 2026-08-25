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
	gwlExStyle     = ^uintptr(19)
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

type RunningApplication struct {
	Name         string   `json:"name"`
	Title        string   `json:"title"`
	Path         string   `json:"path"`
	Icon         string   `json:"icon,omitempty"`
	PIDs         []uint32 `json:"pids"`
	ProcessCount int      `json:"processCount"`
	HasWindow    bool     `json:"hasWindow"`
}

func ListRunningApplications() ([]RunningApplication, error) {
	titles, err := visibleWindowTitles()
	if err != nil {
		return nil, err
	}
	applications := make(map[string]RunningApplication)
	currentPID := uint32(os.Getpid())
	currentExecutable, _ := os.Executable()
	currentExecutable = filepath.Clean(currentExecutable)

	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		processID := entry.ProcessID
		if processID == 0 || processID == currentPID {
			continue
		}
		executable, queryErr := processExecutable(processID)
		if queryErr != nil || executable == "" || strings.EqualFold(executable, currentExecutable) {
			continue
		}
		addRunningApplication(applications, titles[processID], executable, processID)
	}
	if err != nil && err != windows.ERROR_NO_MORE_FILES {
		return nil, err
	}

	result := make([]RunningApplication, 0, len(applications))
	for _, application := range applications {
		sort.Slice(application.PIDs, func(i, j int) bool { return application.PIDs[i] < application.PIDs[j] })
		application.ProcessCount = len(application.PIDs)
		application.Icon = executableIconDataURL(application.Path)
		result = append(result, application)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].HasWindow != result[j].HasWindow {
			return result[i].HasWindow
		}
		left, right := strings.ToLower(result[i].Name), strings.ToLower(result[j].Name)
		if left == right {
			return strings.ToLower(result[i].Path) < strings.ToLower(result[j].Path)
		}
		return left < right
	})
	return result, nil
}

func visibleWindowTitles() (map[uint32]string, error) {
	titles := make(map[uint32]string)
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
		if processID != 0 {
			if _, exists := titles[processID]; !exists {
				titles[processID] = title
			}
		}
		return 1
	})
	if err := windows.EnumWindows(callback, nil); err != nil {
		return nil, err
	}
	return titles, nil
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
	result, _, _ := procRunningDwmGetWindowAttribute.Call(window, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	return result == 0 && cloaked != 0
}

func windowTitle(window uintptr) string {
	length, _, _ := procRunningGetWindowTextLengthW.Call(window)
	if length == 0 {
		return ""
	}
	buffer := make([]uint16, length+1)
	copied, _, _ := procRunningGetWindowTextW.Call(window, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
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

func addRunningApplication(applications map[string]RunningApplication, title, executable string, processID uint32) {
	executable = filepath.Clean(strings.TrimSpace(executable))
	if executable == "." || !strings.EqualFold(filepath.Ext(executable), ".exe") {
		return
	}
	key := strings.ToLower(executable)
	application := applications[key]
	if application.Path == "" {
		application.Name = filepath.Base(executable)
		application.Path = executable
	}
	application.PIDs = append(application.PIDs, processID)
	if title = strings.TrimSpace(title); title != "" {
		application.HasWindow = true
		if application.Title == "" {
			application.Title = title
		}
	}
	applications[key] = application
}
