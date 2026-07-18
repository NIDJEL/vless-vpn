//go:build windows

package platform

import (
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmUser          = 0x0400
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	trayMessage     = wmUser + 77

	nimAdd     = 0x00000000
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString       = 0x00000000
	mfSeparator    = 0x00000800
	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	cmdOpen   = 1001
	cmdToggle = 1002
	cmdExit   = 1003
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	shell32                 = windows.NewLazySystemDLL("shell32.dll")
	kernel32Tray            = windows.NewLazySystemDLL("kernel32.dll")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW    = kernel32Tray.NewProc("GetModuleHandleW")
	windowProc              = windows.NewCallback(trayWindowProc)
	trayWindows             sync.Map
)

type TrayCallbacks struct {
	Open   func()
	Toggle func()
	Exit   func()
}

type Tray struct {
	callbacks TrayCallbacks
	mu        sync.RWMutex
	hwnd      uintptr
	connected bool
	stopOnce  sync.Once
}

func NewTray(callbacks TrayCallbacks) *Tray { return &Tray{callbacks: callbacks} }

func (t *Tray) Start() { go t.run() }

func (t *Tray) Stop() {
	t.stopOnce.Do(func() {
		t.mu.RLock()
		hwnd := t.hwnd
		t.mu.RUnlock()
		if hwnd != 0 {
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		}
	})
}

func (t *Tray) SetConnected(value bool) {
	t.mu.Lock()
	t.connected = value
	t.mu.Unlock()
}

func (t *Tray) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	className, _ := windows.UTF16PtrFromString("VlessVpnTrayWindow")
	instance, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{
		Size: uint32(unsafe.Sizeof(wndClassEx{})), WindowProc: windowProc,
		Instance: instance, ClassName: className,
	}
	if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		return
	}
	hwnd, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0, 0, 0, instance, 0,
	)
	if hwnd == 0 {
		return
	}
	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()
	trayWindows.Store(hwnd, t)
	defer trayWindows.Delete(hwnd)
	icon, _, _ := procLoadIconW.Call(0, 32512)
	data := notifyIconData{
		Size: uint32(unsafe.Sizeof(notifyIconData{})), Window: hwnd, ID: 1,
		Flags: nifMessage | nifIcon | nifTip, CallbackMessage: trayMessage, Icon: icon,
	}
	copy(data.Tip[:], windows.StringToUTF16("Vless VPN"))
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&data)))
	defer procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
	var message winMessage
	for {
		result, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(result) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
	}
}

func trayWindowProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	loaded, ok := trayWindows.Load(hwnd)
	if ok {
		tray := loaded.(*Tray)
		switch message {
		case trayMessage:
			switch uint32(lParam) {
			case wmLButtonDblClk:
				if tray.callbacks.Open != nil {
					go tray.callbacks.Open()
				}
			case wmRButtonUp:
				tray.showMenu()
			}
			return 0
		case wmClose:
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	result, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func (t *Tray) showMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	appendMenu(menu, mfString, cmdOpen, "Open Vless VPN")
	t.mu.RLock()
	connected := t.connected
	t.mu.RUnlock()
	if connected {
		appendMenu(menu, mfString, cmdToggle, "Disconnect")
	} else {
		appendMenu(menu, mfString, cmdToggle, "Connect")
	}
	appendMenu(menu, mfSeparator, 0, "")
	appendMenu(menu, mfString, cmdExit, "Exit")
	var point winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&point)))
	procSetForegroundWindow.Call(t.hwnd)
	command, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd, uintptr(point.X), uintptr(point.Y), 0, t.hwnd, 0)
	switch command {
	case cmdOpen:
		if t.callbacks.Open != nil {
			go t.callbacks.Open()
		}
	case cmdToggle:
		if t.callbacks.Toggle != nil {
			go t.callbacks.Toggle()
		}
	case cmdExit:
		if t.callbacks.Exit != nil {
			go t.callbacks.Exit()
		}
	}
}

func appendMenu(menu, flags, id uintptr, label string) {
	value, _ := windows.UTF16PtrFromString(label)
	procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(value)))
}

type wndClassEx struct {
	Size, Style                        uint32
	WindowProc                         uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSmall                          uintptr
}

type winPoint struct{ X, Y int32 }

type winMessage struct {
	Window  uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Point   winPoint
	Private uint32
}

type notifyIconData struct {
	Size                       uint32
	Window                     uintptr
	ID, Flags, CallbackMessage uint32
	Icon                       uintptr
	Tip                        [128]uint16
	State, StateMask           uint32
	Info                       [256]uint16
	TimeoutOrVersion           uint32
	InfoTitle                  [64]uint16
	InfoFlags                  uint32
	GUIDItem                   [16]byte
	BalloonIcon                uintptr
}
