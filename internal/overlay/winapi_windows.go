//go:build windows

package overlay

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 constants used by the overlay.
const (
	wsPopup       = 0x80000000
	wsExLayered   = 0x00080000
	wsExToolWin   = 0x00000080
	wsExNoActive  = 0x08000000
	wsExTopmost   = 0x00000008
	wsExTransp    = 0x00000020
	swHide        = 0
	swShowNoAct   = 4
	hwndTopmost   = ^uintptr(0) // (HWND)-1
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010
	swpFrameChg   = 0x0020
	swpNoOwnerZ   = 0x0200

	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmPaint         = 0x000F
	wmEraseBkgnd    = 0x0014
	wmMouseActivate = 0x0021
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmRButtonDown   = 0x0204
	wmMouseWheel    = 0x020A
	wmTimer         = 0x0113
	wmHotkey        = 0x0312
	wmApp           = 0x8000
	maNoActivate    = 3

	wmAppSync = wmApp + 1
	wmAppQuit = wmApp + 2

	modNoRepeat = 0x4000
	vkRShift    = 0xA1
	hotkeyID    = 1
	timerID     = 2

	ulwAlpha     = 0x00000002
	acSrcOver    = 0
	acSrcAlpha   = 1
	dibRGBColors = 0

	dtLeft     = 0x00000000
	dtTop      = 0x00000000
	dtNoPrefix = 0x00000800
	dtSingle   = 0x00000020

	charsetDefault     = 1
	qualityAntialiased = 4
	fwNormal           = 400
	fwBold             = 700
	smCXScreen         = 0
	smCYScreen         = 1
	processQueryLimit  = 0x1000
)

// gwlExStyle is GWL_EXSTYLE (-20) as an unsigned pointer-sized value.
var gwlExStyle = ^uintptr(19)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type textSize struct{ CX, CY int32 }

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procRegisterHotKey                = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey              = user32.NewProc("UnregisterHotKey")
	procSetWindowPos                  = user32.NewProc("SetWindowPos")
	procGetClientRect                 = user32.NewProc("GetClientRect")
	procClientToScreen                = user32.NewProc("ClientToScreen")
	procScreenToClient                = user32.NewProc("ScreenToClient")
	procSetCapture                    = user32.NewProc("SetCapture")
	procReleaseCapture                = user32.NewProc("ReleaseCapture")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procSetTimer                      = user32.NewProc("SetTimer")
	procKillTimer                     = user32.NewProc("KillTimer")
	procDrawTextW                     = user32.NewProc("DrawTextW")
	procFillRect                      = user32.NewProc("FillRect")
	procGetDC                         = user32.NewProc("GetDC")
	procReleaseDC                     = user32.NewProc("ReleaseDC")
	procSetWindowLongPtrW             = user32.NewProc("SetWindowLongPtrW")
	procGetWindowLongPtrW             = user32.NewProc("GetWindowLongPtrW")
	procGetClassNameW                 = user32.NewProc("GetClassNameW")
	procIsWindow                      = user32.NewProc("IsWindow")
	procIsWindowVisible               = user32.NewProc("IsWindowVisible")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procUpdateLayeredWindow           = user32.NewProc("UpdateLayeredWindow")
	procGetAsyncKeyState              = user32.NewProc("GetAsyncKeyState")
	procGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	procEnumWindows                   = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessID      = user32.NewProc("GetWindowThreadProcessId")
	procMonitorFromWindow             = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")

	procCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection      = gdi32.NewProc("CreateDIBSection")
	procSelectObject          = gdi32.NewProc("SelectObject")
	procDeleteObject          = gdi32.NewProc("DeleteObject")
	procDeleteDC              = gdi32.NewProc("DeleteDC")
	procCreateFontW           = gdi32.NewProc("CreateFontW")
	procGetTextExtentPoint32W = gdi32.NewProc("GetTextExtentPoint32W")
	procSetTextColor          = gdi32.NewProc("SetTextColor")
	procSetBkMode             = gdi32.NewProc("SetBkMode")
	procSetBkColor            = gdi32.NewProc("SetBkColor")

	procGetModuleHandleW           = kernel32.NewProc("GetModuleHandleW")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

func callPtr(p *windows.LazyProc, args ...uintptr) uintptr {
	r, _, _ := p.Call(args...)
	return r
}

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func loword(v uintptr) int32   { return int32(int16(v & 0xffff)) }
func hiword(v uintptr) int32   { return int32(int16((v >> 16) & 0xffff)) }
func signedX(lp uintptr) int32 { return int32(int16(lp & 0xffff)) }
func signedY(lp uintptr) int32 { return int32(int16((lp >> 16) & 0xffff)) }

// loWord / hiWord for pointer-sized values.
func uint16of(v uintptr) uint16 { return uint16(v & 0xffff) }

// keep unsafe imported even if some helpers end up unused in future edits.
var _ = unsafe.Pointer(nil)
