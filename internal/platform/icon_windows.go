//go:build windows

package platform

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	shgfiIcon    = 0x000000100
	dibRGBColors = 0
	biRGB        = 0
)

type shFileInfo struct {
	Icon        windows.Handle
	IconIndex   int32
	Attributes  uint32
	DisplayName [260]uint16
	TypeName    [80]uint16
}

type iconInfo struct {
	IsIcon   int32
	XHotspot uint32
	YHotspot uint32
	Mask     windows.Handle
	Color    windows.Handle
}

type bitmapObject struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       unsafe.Pointer
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

var (
	iconShell32            = windows.NewLazySystemDLL("shell32.dll")
	iconUser32             = windows.NewLazySystemDLL("user32.dll")
	iconGDI32              = windows.NewLazySystemDLL("gdi32.dll")
	procSHGetFileInfoW     = iconShell32.NewProc("SHGetFileInfoW")
	procGetIconInfo        = iconUser32.NewProc("GetIconInfo")
	procDestroyIcon        = iconUser32.NewProc("DestroyIcon")
	procGetObjectW         = iconGDI32.NewProc("GetObjectW")
	procCreateCompatibleDC = iconGDI32.NewProc("CreateCompatibleDC")
	procDeleteDC           = iconGDI32.NewProc("DeleteDC")
	procDeleteObject       = iconGDI32.NewProc("DeleteObject")
	procGetDIBits          = iconGDI32.NewProc("GetDIBits")
	iconCacheMu            sync.Mutex
	iconCache              = make(map[string]string)
)

func executableIconDataURL(path string) string {
	iconCacheMu.Lock()
	defer iconCacheMu.Unlock()
	if value, exists := iconCache[path]; exists {
		return value
	}
	value := loadExecutableIconDataURL(path)
	iconCache[path] = value
	return value
}

func loadExecutableIconDataURL(path string) string {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	var fileInfo shFileInfo
	result, _, _ := procSHGetFileInfoW.Call(uintptr(unsafe.Pointer(pathPointer)), 0, uintptr(unsafe.Pointer(&fileInfo)), unsafe.Sizeof(fileInfo), shgfiIcon)
	if result == 0 || fileInfo.Icon == 0 {
		return ""
	}
	defer procDestroyIcon.Call(uintptr(fileInfo.Icon))
	var info iconInfo
	if ok, _, _ := procGetIconInfo.Call(uintptr(fileInfo.Icon), uintptr(unsafe.Pointer(&info))); ok == 0 || info.Color == 0 {
		return ""
	}
	if info.Color != 0 {
		defer procDeleteObject.Call(uintptr(info.Color))
	}
	if info.Mask != 0 {
		defer procDeleteObject.Call(uintptr(info.Mask))
	}
	var object bitmapObject
	if ok, _, _ := procGetObjectW.Call(uintptr(info.Color), unsafe.Sizeof(object), uintptr(unsafe.Pointer(&object))); ok == 0 || object.Width <= 0 || object.Height <= 0 {
		return ""
	}
	width, height := int(object.Width), int(object.Height)
	colorPixels, ok := bitmapPixels(info.Color, width, height)
	if !ok {
		return ""
	}
	maskPixels, hasMask := bitmapPixels(info.Mask, width, height)
	hasAlpha := false
	for index := 3; index < len(colorPixels); index += 4 {
		if colorPixels[index] != 0 {
			hasAlpha = true
			break
		}
	}
	output := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			index := (y*width + x) * 4
			alpha := colorPixels[index+3]
			if !hasAlpha {
				alpha = 255
				if hasMask && maskPixels[index] > 127 {
					alpha = 0
				}
			}
			output.SetNRGBA(x, y, color.NRGBA{R: colorPixels[index+2], G: colorPixels[index+1], B: colorPixels[index], A: alpha})
		}
	}
	var encoded bytes.Buffer
	if png.Encode(&encoded, output) != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes())
}

func bitmapPixels(bitmap windows.Handle, width, height int) ([]byte, bool) {
	if bitmap == 0 {
		return nil, false
	}
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		return nil, false
	}
	defer procDeleteDC.Call(dc)
	pixels := make([]byte, width*height*4)
	header := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: int32(width), Height: -int32(height), Planes: 1, BitCount: 32, Compression: biRGB, SizeImage: uint32(len(pixels))}
	lines, _, _ := procGetDIBits.Call(dc, uintptr(bitmap), 0, uintptr(height), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header)), dibRGBColors)
	return pixels, lines == uintptr(height)
}
