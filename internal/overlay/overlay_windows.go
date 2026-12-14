//go:build windows

package overlay

import (
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wndProcCallback     = windows.NewCallback(wndProc)
	enumWindowsCallback = windows.NewCallback(enumWindowsProc)
)

// theOverlay is the single overlay instance (there is only one window per
// process; everything touching it runs on the overlay thread).
var theOverlay *winOverlay

// winPlatform implements platform for Windows.
type winPlatform struct {
	logf func(level, format string, args ...any)

	mu      sync.Mutex
	ov      *winOverlay
	closing bool
}

func newPlatform(logf func(level, format string, args ...any)) platform {
	return &winPlatform{logf: logf}
}

func (p *winPlatform) start(s *Service) {
	go p.run(s)
}

func (p *winPlatform) notify(s *Service) {
	p.mu.Lock()
	ov := p.ov
	p.mu.Unlock()
	if ov != nil {
		callPtr(procPostMessageW, ov.hwnd, wmAppSync, 0, 0)
	}
}

func (p *winPlatform) close(s *Service) {
	p.mu.Lock()
	p.closing = true
	ov := p.ov
	p.mu.Unlock()
	if ov != nil {
		callPtr(procPostMessageW, ov.hwnd, wmAppQuit, 0, 0)
	}
}

func (p *winPlatform) logfLine(level, format string, args ...any) {
	if p.logf != nil {
		p.logf(level, format, args...)
	}
}

// winOverlay holds the Win32 resources and drawing state of the overlay
// window. It is only touched from the overlay thread (and via posted messages
// from other goroutines).
type winOverlay struct {
	svc *Service
	win *winPlatform

	hwnd  uintptr
	memDC uintptr
	bmp   uintptr
	old   uintptr
	bits  unsafe.Pointer
	pix   []byte
	w, h  int

	renderer *Renderer
	text     *gdiText
	gui      GUIState
	layout   *GUILayout

	timerOn      bool
	rshiftHeld   bool // previous polled state of Right Shift
	clickThrough bool
	dragging     bool
	dragHit      Hit
	frameLogged  bool

	// Minecraft window tracking.
	mcHwnd   uintptr
	lastScan time.Time
}

func (p *winPlatform) run(s *Service) {
	// GDI and layered windows are per-thread resources: pin this goroutine to
	// its OS thread for the whole lifetime of the window.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.done)

	// Make the process per-monitor DPI aware so overlay pixels match the
	// physical pixels of the Minecraft window.
	if r := callPtr(procSetProcessDpiAwarenessContext, ^uintptr(3)); r == 0 {
		callPtr(procSetProcessDPIAware)
	}

	instance := callPtr(procGetModuleHandleW, 0)
	className := utf16Ptr("KaxiomOverlayWindow")
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   wndProcCallback,
		hInstance:     instance,
		hCursor:       callPtr(procLoadCursorW, 0, 32512), // IDC_ARROW
		lpszClassName: className,
	}
	callPtr(procRegisterClassExW, uintptr(unsafe.Pointer(&wc)))

	exStyle := uintptr(wsExLayered | wsExToolWin | wsExNoActive | wsExTopmost | wsExTransp)
	hwnd := callPtr(procCreateWindowExW,
		exStyle, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(utf16Ptr("kaxiom overlay"))),
		wsPopup, 0, 0, 100, 100, 0, 0, instance, 0)
	if hwnd == 0 {
		p.logfLine("warn", "overlay: could not create window")
		return
	}

	ov := &winOverlay{svc: s, win: p, hwnd: hwnd, clickThrough: true}
	ov.text = newGDIText()
	theOverlay = ov
	p.mu.Lock()
	p.ov = ov
	closing := p.closing
	p.mu.Unlock()
	defer func() {
		if ov.timerOn {
			callPtr(procKillTimer, hwnd, timerID)
		}
		ov.releaseBuffer()
		if ov.text != nil {
			ov.text.close()
		}
		callPtr(procDestroyWindow, hwnd)
		theOverlay = nil
		p.mu.Lock()
		p.ov = nil
		p.mu.Unlock()
	}()

	if closing {
		return
	}
	ov.syncEnabled()
	if ov.gui.Open {
		// never open by default
	}

	var m winMsg
	for {
		r := callPtr(procGetMessageW, uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		callPtr(procTranslateMessage, uintptr(unsafe.Pointer(&m)))
		callPtr(procDispatchMessageW, uintptr(unsafe.Pointer(&m)))
	}
}

// syncEnabled applies the service enabled flag to the window: shows/hides the
// window and starts/stops the render timer. Right Shift is polled in the timer
// handler with GetAsyncKeyState (RegisterHotKey fails when another application
// already owns the key, e.g. Xbox Game Bar or an IME, and no WM_HOTKEY ever
// arrives then).
func (ov *winOverlay) syncEnabled() {
	on := ov.svc.enabled.Load()
	if on {
		if !ov.timerOn {
			callPtr(procSetTimer, ov.hwnd, timerID, 16, 0)
			ov.timerOn = true
		}
		// Do not treat a key that is already held at enable time as a press.
		ov.rshiftHeld = callPtr(procGetAsyncKeyState, vkRShift)&0x8000 != 0
		callPtr(procShowWindow, ov.hwnd, swShowNoAct)
		ov.win.logfLine("info", "overlay: enabled — press Right Shift to open ClickGUI")
		ov.render()
	} else {
		if ov.timerOn {
			callPtr(procKillTimer, ov.hwnd, timerID)
			ov.timerOn = false
		}
		ov.gui.Open = false
		ov.dragging = false
		callPtr(procShowWindow, ov.hwnd, swHide)
		ov.win.logfLine("info", "overlay: disabled")
	}
}

// pollHotkey checks the Right Shift key at ~60 Hz and toggles the ClickGUI on
// the rising edge (key down).
func (ov *winOverlay) pollHotkey() {
	down := callPtr(procGetAsyncKeyState, vkRShift)&0x8000 != 0
	if down && !ov.rshiftHeld {
		ov.toggleGUI()
	}
	ov.rshiftHeld = down
}

// render computes one frame and pushes it to the layered window.
func (ov *winOverlay) render() {
	world := ov.svc.world.Get()
	list := ov.svc.mods.List()
	x, y, w, h := ov.targetRect()
	if w < 16 || h < 16 {
		return
	}
	if !ov.ensureBuffer(int(w), int(h)) {
		return
	}
	ov.renderer.Font = ov.text
	ov.layout = Frame(ov.renderer, world, list, &ov.gui)
	ov.pushFrame(x, y, int(w), int(h))
}

// ensureBuffer makes sure the DIB matches w×h, recreating it on resize.
func (ov *winOverlay) ensureBuffer(w, h int) bool {
	if ov.w == w && ov.h == h && ov.pix != nil {
		return true
	}
	if ov.memDC == 0 {
		screenDC := callPtr(procGetDC, 0)
		if screenDC == 0 {
			return false
		}
		ov.memDC = callPtr(procCreateCompatibleDC, screenDC)
		callPtr(procReleaseDC, 0, screenDC)
		if ov.memDC == 0 {
			return false
		}
	}
	ov.releaseBitmapOnly()
	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(w)
	bi.bmiHeader.biHeight = -int32(h) // top-down
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = 0 // BI_RGB
	bmp := callPtr(procCreateDIBSection, ov.memDC, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&ov.bits)), 0, 0)
	if bmp == 0 || ov.bits == nil {
		return false
	}
	ov.bmp = bmp
	ov.old = callPtr(procSelectObject, ov.memDC, bmp)
	ov.w, ov.h = w, h
	ov.pix = unsafe.Slice((*byte)(ov.bits), w*h*4)
	for i := range ov.pix {
		ov.pix[i] = 0
	}
	ov.renderer = NewRenderer(ov.pix, w, h, ov.text)
	return true
}

func (ov *winOverlay) releaseBitmapOnly() {
	if ov.memDC != 0 && ov.bmp != 0 {
		callPtr(procSelectObject, ov.memDC, ov.old)
		callPtr(procDeleteObject, ov.bmp)
	}
	ov.bmp = 0
	ov.old = 0
	ov.bits = nil
	ov.pix = nil
	ov.w, ov.h = 0, 0
}

func (ov *winOverlay) releaseBuffer() {
	ov.releaseBitmapOnly()
	if ov.memDC != 0 {
		callPtr(procDeleteDC, ov.memDC)
		ov.memDC = 0
	}
}

// pushFrame uploads the premultiplied BGRA bitmap to the layered window at
// screen position (x, y).
func (ov *winOverlay) pushFrame(x, y int32, w, h int) {
	dst := point{X: x, Y: y}
	sz := textSize{CX: int32(w), CY: int32(h)}
	src := point{0, 0}
	blend := blendFunction{BlendOp: acSrcOver, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: acSrcAlpha}
	ok := callPtr(procUpdateLayeredWindow, ov.hwnd, 0,
		uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&sz)),
		ov.memDC, uintptr(unsafe.Pointer(&src)), 0,
		uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	if ok == 0 && !ov.frameLogged {
		ov.frameLogged = true
		_, _, err := procUpdateLayeredWindow.Call(ov.hwnd, 0,
			uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&sz)),
			ov.memDC, uintptr(unsafe.Pointer(&src)), 0,
			uintptr(unsafe.Pointer(&blend)), ulwAlpha)
		ov.win.logfLine("warn", "overlay: UpdateLayeredWindow failed (%v), window %dx%d at %d,%d", err, w, h, x, y)
	} else if ok != 0 && !ov.frameLogged {
		ov.frameLogged = true
		ov.win.logfLine("debug", "overlay: first frame %dx%d at %d,%d (Minecraft window %v)", w, h, x, y, ov.mcHwnd != 0)
	}
	// Keep the overlay topmost above the Minecraft window.
	callPtr(procSetWindowPos, ov.hwnd, hwndTopmost, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate|swpNoOwnerZ)
}

// updateClickThrough toggles WS_EX_TRANSPARENT: while the ClickGUI is closed
// the overlay lets every mouse event pass to the game, while it is open the
// opaque GUI pixels catch clicks (fully transparent pixels still fall through
// for WS_EX_LAYERED windows).
func (ov *winOverlay) updateClickThrough(clickThrough bool) {
	if ov.clickThrough == clickThrough {
		return
	}
	ov.clickThrough = clickThrough
	ex := callPtr(procGetWindowLongPtrW, ov.hwnd, gwlExStyle)
	if clickThrough {
		ex |= wsExTransp
	} else {
		ex &^= wsExTransp
	}
	callPtr(procSetWindowLongPtrW, ov.hwnd, gwlExStyle, ex)
	callPtr(procSetWindowPos, ov.hwnd, hwndTopmost, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate|swpNoOwnerZ|swpFrameChg)
}

func (ov *winOverlay) toggleGUI() {
	ov.gui.Open = !ov.gui.Open
	ov.gui.MouseIn = false
	ov.dragging = false
	if !ov.gui.Open {
		callPtr(procReleaseCapture)
	}
	ov.updateClickThrough(!ov.gui.Open)
	if ov.gui.Open {
		ov.win.logfLine("info", "overlay: ClickGUI opened")
	} else {
		ov.win.logfLine("info", "overlay: ClickGUI closed")
	}
	ov.render()
}

// targetRect returns the screen rectangle of the Minecraft client area, or of
// the primary monitor when Minecraft is not found.
func (ov *winOverlay) targetRect() (x, y, w, h int32) {
	now := time.Now()
	if ov.mcHwnd == 0 || now.Sub(ov.lastScan) > time.Second {
		ov.lastScan = now
		ov.mcHwnd = findMinecraftWindow()
	}
	if ov.mcHwnd != 0 && callPtr(procIsWindow, ov.mcHwnd) != 0 {
		var rc rect
		if callPtr(procGetClientRect, ov.mcHwnd, uintptr(unsafe.Pointer(&rc))) != 0 {
			pt := point{0, 0}
			callPtr(procClientToScreen, ov.mcHwnd, uintptr(unsafe.Pointer(&pt)))
			cw, ch := rc.Right-rc.Left, rc.Bottom-rc.Top
			if cw >= 200 && ch >= 120 {
				return pt.X, pt.Y, cw, ch
			}
		}
	}
	sw := int32(callPtr(procGetSystemMetrics, smCXScreen))
	sh := int32(callPtr(procGetSystemMetrics, smCYScreen))
	return 0, 0, sw, sh
}

// scanState is used by the EnumWindows callback (overlay thread only).
var scanBestHwnd uintptr
var scanBestArea int64

func findMinecraftWindow() uintptr {
	scanBestHwnd = 0
	scanBestArea = 0
	callPtr(procEnumWindows, enumWindowsCallback, 0)
	return scanBestHwnd
}

func enumWindowsProc(hwnd uintptr, lparam uintptr) uintptr {
	if callPtr(procIsWindowVisible, hwnd) == 0 {
		return 1
	}
	matched := false
	var buf [128]uint16
	n := callPtr(procGetClassNameW, hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n > 0 {
		class := syscall.UTF16ToString(buf[:n])
		if strings.EqualFold(class, "Minecraft.Windows") {
			matched = true
		}
	}
	if !matched {
		var pid uint32
		callPtr(procGetWindowThreadProcessID, hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != 0 {
			h, err := windows.OpenProcess(processQueryLimit, false, pid)
			if err == nil {
				var pbuf [512]uint16
				sz := uint32(len(pbuf))
				r := callPtr(procQueryFullProcessImageNameW, uintptr(h), 0, uintptr(unsafe.Pointer(&pbuf[0])), uintptr(unsafe.Pointer(&sz)))
				_ = windows.CloseHandle(h)
				if r != 0 && sz > 0 {
					path := syscall.UTF16ToString(pbuf[:sz])
					base := strings.ToLower(path)
					if i := strings.LastIndexAny(base, `\/`); i >= 0 {
						base = base[i+1:]
					}
					if base == "minecraft.windows.exe" {
						matched = true
					}
				}
			}
		}
	}
	if !matched {
		return 1
	}
	var rc rect
	if callPtr(procGetClientRect, hwnd, uintptr(unsafe.Pointer(&rc))) == 0 {
		return 1
	}
	w, h := int64(rc.Right-rc.Left), int64(rc.Bottom-rc.Top)
	if w < 200 || h < 120 {
		return 1
	}
	// Prefer the largest matching client area.
	if area := w * h; area > scanBestArea {
		scanBestArea = area
		scanBestHwnd = hwnd
	}
	return 1
}

// wndProc is the window procedure of the overlay window.
func wndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	ov := theOverlay
	if ov == nil {
		return callPtr(procDefWindowProcW, hwnd, msg, wparam, lparam)
	}
	switch msg {
	case wmAppSync:
		ov.syncEnabled()
		return 0
	case wmAppQuit:
		callPtr(procDestroyWindow, hwnd)
		return 0
	case wmTimer:
		if ov.timerOn {
			ov.pollHotkey()
			ov.render()
		}
		return 0
	case wmHotkey:
		if wparam == hotkeyID {
			ov.pollHotkey()
		}
		return 0
	case wmMouseActivate:
		return maNoActivate
	case wmEraseBkgnd:
		return 1
	case wmMouseMove:
		if ov.gui.Open {
			mx, my := signedX(lparam), signedY(lparam)
			ov.gui.MouseX, ov.gui.MouseY, ov.gui.MouseIn = float32(mx), float32(my), true
			if ov.dragging {
				ApplyHit(ov.svc.mods, &ov.gui, &ov.dragHit, float32(mx))
			}
		}
		return 0
	case wmLButtonDown:
		if ov.gui.Open {
			mx, my := signedX(lparam), signedY(lparam)
			ov.gui.MouseX, ov.gui.MouseY, ov.gui.MouseIn = float32(mx), float32(my), true
			if hit := ov.layout.HitAt(float32(mx), float32(my)); hit != nil {
				if hit.Kind == HitSettingSlider {
					ov.dragging = true
					ov.dragHit = *hit
					callPtr(procSetCapture, hwnd)
					ApplyHit(ov.svc.mods, &ov.gui, &ov.dragHit, float32(mx))
				} else {
					ApplyHit(ov.svc.mods, &ov.gui, hit, float32(mx))
				}
				ov.render()
			}
		}
		return 0
	case wmLButtonUp:
		if ov.dragging {
			ov.dragging = false
			callPtr(procReleaseCapture)
		}
		return 0
	case wmRButtonDown:
		if ov.gui.Open {
			mx, my := signedX(lparam), signedY(lparam)
			if hit := ov.layout.HitAt(float32(mx), float32(my)); hit != nil && hit.Kind == HitModuleExpand {
				_, _ = ov.svc.mods.Toggle(hit.Module)
				ov.render()
			}
		}
		return 0
	case wmMouseWheel:
		if ov.gui.Open {
			delta := int32(int16((wparam >> 16) & 0xffff))
			pt := point{X: signedX(lparam), Y: signedY(lparam)}
			callPtr(procScreenToClient, hwnd, uintptr(unsafe.Pointer(&pt)))
			ov.gui.MouseX, ov.gui.MouseY, ov.gui.MouseIn = float32(pt.X), float32(pt.Y), true
			ScrollGUI(&ov.gui, -float32(delta)/120*48)
			ov.render()
		}
		return 0
	case wmClose:
		callPtr(procDestroyWindow, hwnd)
		return 0
	case wmDestroy:
		callPtr(procPostQuitMessage, 0)
		return 0
	}
	return callPtr(procDefWindowProcW, hwnd, msg, wparam, lparam)
}
