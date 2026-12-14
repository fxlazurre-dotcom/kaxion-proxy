//go:build windows

package overlay

import (
	"fmt"
	"os"
	"path/filepath"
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

// diag appends a line to %AppData%\kaxiom\overlay-debug.log so overlay
// visibility problems can be diagnosed even when /debug is off. The file is
// truncated when it grows beyond 512 KiB.
func (p *winPlatform) diag(format string, args ...any) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	dir = filepath.Join(dir, "kaxiom")
	_ = os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, "overlay-debug.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 512*1024 {
		_ = os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("15:04:05.000"), fmt.Sprintf(format, args...))
	_ = f.Close()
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
	anim     *AnimState

	timerOn     bool
	shown       bool
	frameLogged bool
	focusLogged bool
	diagLast    time.Time
	diagKey     string

	// Minecraft window tracking.
	mcHwnd   uintptr
	mcPID    uint32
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

	// The overlay is always click-through and never activates: it only draws.
	exStyle := uintptr(wsExLayered | wsExToolWin | wsExNoActive | wsExTopmost | wsExTransp)
	hwnd := callPtr(procCreateWindowExW,
		exStyle, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(utf16Ptr("kaxiom overlay"))),
		wsPopup, 0, 0, 100, 100, 0, 0, instance, 0)
	if hwnd == 0 {
		p.logfLine("warn", "overlay: could not create window")
		return
	}

	ov := &winOverlay{svc: s, win: p, hwnd: hwnd}
	ov.text = newGDIText()
	ov.anim = NewAnimState()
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

// syncEnabled applies the service enabled flag to the window: starts/stops
// the 60 fps render timer and hides the window when disabled.
func (ov *winOverlay) syncEnabled() {
	on := ov.svc.enabled.Load()
	if on {
		if !ov.timerOn {
			callPtr(procSetTimer, ov.hwnd, timerID, 16, 0)
			ov.timerOn = true
		}
		ov.win.logfLine("info", "overlay: enabled — shown while Minecraft is the focused window")
		ov.win.diag("enabled (window %#x)", ov.hwnd)
		ov.render()
	} else {
		if ov.timerOn {
			callPtr(procKillTimer, ov.hwnd, timerID)
			ov.timerOn = false
		}
		ov.hide()
		ov.win.logfLine("info", "overlay: disabled")
		ov.win.diag("disabled")
	}
}

func (ov *winOverlay) hide() {
	if ov.shown {
		callPtr(procShowWindow, ov.hwnd, swHide)
		ov.shown = false
	}
}

// render computes one frame and pushes it to the layered window. The overlay
// is only visible while the Minecraft window is in the foreground: when the
// user switches to another application (Telegram, browser, …) the window is
// hidden so it never covers anything except Minecraft.
func (ov *winOverlay) render() {
	if !ov.svc.enabled.Load() {
		return
	}
	world := ov.svc.world.Get()
	list := ov.svc.mods.List()
	enabled := make([]string, 0, 4)
	for _, it := range list {
		if it.Enabled {
			enabled = append(enabled, it.Name)
		}
	}
	x, y, w, h, focused := ov.targetRect()
	fg := callPtr(procGetForegroundWindow)
	var fgPID uint32
	if fg != 0 {
		callPtr(procGetWindowThreadProcessID, fg, uintptr(unsafe.Pointer(&fgPID)))
	}
	state := fmt.Sprintf("enabled=true focused=%v shown=%v mcHwnd=%#x mcPID=%d fgPID=%d rect=%dx%d@%d,%d hasLocal=%v entities=%d modules=[%s]",
		focused, ov.shown, ov.mcHwnd, ov.mcPID, fgPID, w, h, x, y, world.HasLocal, len(world.Players), strings.Join(enabled, ","))
	if world.HasLocal {
		n := 0
		detail := ""
		for _, p := range world.Players {
			if p.Username == "" {
				continue
			}
			detail += fmt.Sprintf(" %s(%.1f,%.1f,%.1f,seq=%d)", p.Username, p.Pos[0], p.Pos[1], p.Pos[2], p.UpdateSeq)
			n++
			if n >= 4 {
				break
			}
		}
		state += fmt.Sprintf(" cam=(%.2f,%.2f,%.2f) yaw=%.1f pitch=%.1f eyeOff=%.2f%s",
			world.Pos[0], world.Pos[1], world.Pos[2], world.Yaw, world.Pitch, world.EyeOffset, detail)
	}
	key := fmt.Sprintf("%v|%d|%d|%v|%s", focused, ov.mcHwnd, ov.mcPID, world.HasLocal, strings.Join(enabled, ","))
	now := time.Now()
	if key != ov.diagKey || now.Sub(ov.diagLast) > 2*time.Second {
		ov.diagKey = key
		ov.diagLast = now
		ov.win.diag("%s", state)
	}
	if !focused {
		if !ov.focusLogged {
			ov.focusLogged = true
			if ov.mcHwnd == 0 {
				ov.win.logfLine("info", "overlay: Minecraft window not found — waiting for it to be in focus")
			} else {
				ov.win.logfLine("debug", "overlay: Minecraft is not the foreground window — hiding")
			}
		}
		ov.hide()
		return
	}
	if !ov.focusLogged {
		ov.focusLogged = true
		ov.win.logfLine("info", "overlay: Minecraft is focused — drawing")
	}
	if w < 16 || h < 16 {
		ov.hide()
		return
	}
	if !ov.shown {
		callPtr(procShowWindow, ov.hwnd, swShowNoAct)
		ov.shown = true
	}
	if !ov.ensureBuffer(int(w), int(h)) {
		return
	}
	ov.renderer.Font = ov.text
	Frame(ov.renderer, world, list, ov.anim)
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
		ov.win.diag("UpdateLayeredWindow failed (%v), window %dx%d at %d,%d", err, w, h, x, y)
	} else if ok != 0 && !ov.frameLogged {
		ov.frameLogged = true
		ov.win.logfLine("debug", "overlay: first frame %dx%d at %d,%d (Minecraft window %v)", w, h, x, y, ov.mcHwnd != 0)
		ov.win.diag("first frame %dx%d at %d,%d", w, h, x, y)
	}
	// Keep the overlay topmost above the Minecraft window.
	callPtr(procSetWindowPos, ov.hwnd, hwndTopmost, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate|swpNoOwnerZ)
}

// targetRect returns the screen rectangle of the Minecraft client area and
// whether Minecraft is currently the foreground window. If Minecraft is not
// running or not focused, focused is false and the overlay stays hidden.
func (ov *winOverlay) targetRect() (x, y, w, h int32, focused bool) {
	now := time.Now()
	if ov.mcHwnd == 0 || now.Sub(ov.lastScan) > time.Second {
		ov.lastScan = now
		ov.mcHwnd, ov.mcPID = findMinecraftWindow()
	}
	if ov.mcHwnd == 0 || ov.mcPID == 0 || callPtr(procIsWindow, ov.mcHwnd) == 0 {
		return 0, 0, 0, 0, false
	}
	// Only draw when the Minecraft process owns the foreground window.
	fg := callPtr(procGetForegroundWindow)
	if fg == 0 {
		return 0, 0, 0, 0, false
	}
	var fgPID uint32
	callPtr(procGetWindowThreadProcessID, fg, uintptr(unsafe.Pointer(&fgPID)))
	if fgPID != ov.mcPID {
		return 0, 0, 0, 0, false
	}
	var rc rect
	if callPtr(procGetClientRect, ov.mcHwnd, uintptr(unsafe.Pointer(&rc))) == 0 {
		return 0, 0, 0, 0, false
	}
	pt := point{0, 0}
	callPtr(procClientToScreen, ov.mcHwnd, uintptr(unsafe.Pointer(&pt)))
	cw, ch := rc.Right-rc.Left, rc.Bottom-rc.Top
	if cw < 200 || ch < 120 {
		return 0, 0, 0, 0, false
	}
	return pt.X, pt.Y, cw, ch, true
}

// scanState is used by the EnumWindows callback (overlay thread only).
var (
	scanBestHwnd uintptr
	scanBestPID  uint32
	scanBestArea int64
)

func findMinecraftWindow() (uintptr, uint32) {
	scanBestHwnd = 0
	scanBestPID = 0
	scanBestArea = 0
	callPtr(procEnumWindows, enumWindowsCallback, 0)
	return scanBestHwnd, scanBestPID
}

func enumWindowsProc(hwnd uintptr, lparam uintptr) uintptr {
	if callPtr(procIsWindowVisible, hwnd) == 0 {
		return 1
	}
	var pid uint32
	callPtr(procGetWindowThreadProcessID, hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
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
		scanBestPID = pid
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
			ov.render()
		}
		return 0
	case wmEraseBkgnd:
		return 1
	case wmMouseActivate:
		return maNoActivate
	case wmClose:
		callPtr(procDestroyWindow, hwnd)
		return 0
	case wmDestroy:
		callPtr(procPostQuitMessage, 0)
		return 0
	}
	return callPtr(procDefWindowProcW, hwnd, msg, wparam, lparam)
}
