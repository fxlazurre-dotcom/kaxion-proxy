//go:build windows

package overlay

import (
	"sync"
	"unsafe"
)

// gdiText renders overlay text with GDI into a scratch 32bpp DIB (white on
// black) and composites the coverage into the premultiplied overlay buffer.
// GDI does not write alpha, so reading the luminance as coverage gives smooth
// anti-aliased text on top of any background.
type gdiText struct {
	mu       sync.Mutex
	dc       uintptr
	bmp      uintptr
	old      uintptr
	bits     unsafe.Pointer
	pix      []byte
	scratchW int
	scratchH int
	fonts    map[fontKey]uintptr
}

type fontKey struct {
	size int
	bold bool
}

func newGDIText() *gdiText {
	t := &gdiText{scratchW: 1024, scratchH: 96, fonts: map[fontKey]uintptr{}}
	screenDC := callPtr(procGetDC, 0)
	if screenDC == 0 {
		return t
	}
	t.dc = callPtr(procCreateCompatibleDC, screenDC)
	callPtr(procReleaseDC, 0, screenDC)
	if t.dc == 0 {
		return t
	}
	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(t.scratchW)
	bi.bmiHeader.biHeight = -int32(t.scratchH) // top-down
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = 0 // BI_RGB
	bmp := callPtr(procCreateDIBSection, t.dc, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&t.bits)), 0, 0)
	if bmp == 0 || t.bits == nil {
		return t
	}
	t.bmp = bmp
	t.old = callPtr(procSelectObject, t.dc, bmp)
	t.pix = unsafe.Slice((*byte)(t.bits), t.scratchW*t.scratchH*4)
	return t
}

func (t *gdiText) font(size int, bold bool) uintptr {
	k := fontKey{size, bold}
	if f, ok := t.fonts[k]; ok {
		return f
	}
	if size < 6 {
		size = 6
	}
	weight := uintptr(fwNormal)
	if bold {
		weight = fwBold
	}
	f := callPtr(procCreateFontW,
		uintptr(-size), 0, 0, 0, weight,
		0, 0, 0, charsetDefault, 0, 0, qualityAntialiased, 0,
		uintptr(unsafe.Pointer(utf16Ptr("Segoe UI"))))
	t.fonts[k] = f
	return f
}

// Measure returns the pixel size of text.
func (t *gdiText) Measure(text string, size int, bold bool) (int, int) {
	if t == nil || t.dc == 0 || text == "" {
		return 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.measureLocked(text, size, bold)
}

// measureLocked is Measure without locking (the caller holds t.mu).
func (t *gdiText) measureLocked(text string, size int, bold bool) (int, int) {
	f := t.font(size, bold)
	if f == 0 {
		return 0, 0
	}
	old := callPtr(procSelectObject, t.dc, f)
	u := utf16FromString(text)
	var sz textSize
	callPtr(procGetTextExtentPoint32W, t.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	callPtr(procSelectObject, t.dc, old)
	return int(sz.CX), int(sz.CY)
}

// Draw renders text into the premultiplied BGRA buffer pix (stride bytes per
// row, canvasW x canvasH) at (x, y), blending colour c with opacity alpha.
func (t *gdiText) Draw(pix []byte, stride, canvasW, canvasH, x, y int, text string, size int, bold bool, c RGBA, alpha float32) {
	if t == nil || t.dc == 0 || text == "" || alpha <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if y >= canvasH || x >= canvasW {
		return
	}
	f := t.font(size, bold)
	if f == 0 {
		return
	}
	// Clear the scratch bitmap to black (transparent background for text).
	for i := range t.pix {
		t.pix[i] = 0
	}
	old := callPtr(procSelectObject, t.dc, f)
	callPtr(procSetBkMode, t.dc, 1) // TRANSPARENT
	callPtr(procSetBkColor, t.dc, 0)
	callPtr(procSetTextColor, t.dc, 0x00ffffff)

	w, h := t.measureLocked(text, size, bold)
	if w <= 0 || h <= 0 {
		callPtr(procSelectObject, t.dc, old)
		return
	}
	if w > t.scratchW {
		w = t.scratchW
	}
	if h > t.scratchH {
		h = t.scratchH
	}
	u := utf16FromString(text)
	rc := rect{0, 0, int32(t.scratchW), int32(t.scratchH)}
	callPtr(procDrawTextW, t.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1),
		uintptr(unsafe.Pointer(&rc)), dtLeft|dtTop|dtSingle|dtNoPrefix)
	callPtr(procSelectObject, t.dc, old)

	ca := alpha * float32(c.A) / 255
	for row := 0; row < h; row++ {
		py := y + row
		if py < 0 || py >= canvasH {
			continue
		}
		srcRow := row * t.scratchW * 4
		dstRow := py * stride
		for col := 0; col < w; col++ {
			px := x + col
			if px < 0 || px >= canvasW {
				continue
			}
			s := srcRow + col*4
			// GDI writes B, G, R (alpha is left 0). Luminance is the coverage.
			lum := t.pix[s]
			if g := t.pix[s+1]; g > lum {
				lum = g
			}
			if r := t.pix[s+2]; r > lum {
				lum = r
			}
			if lum == 0 {
				continue
			}
			a := ca * float32(lum) / 255
			ia := 1 - a
			d := dstRow + px*4
			pix[d+0] = uint8(float32(c.B)*a + float32(pix[d+0])*ia)
			pix[d+1] = uint8(float32(c.G)*a + float32(pix[d+1])*ia)
			pix[d+2] = uint8(float32(c.R)*a + float32(pix[d+2])*ia)
			pix[d+3] = uint8(a*255 + float32(pix[d+3])*ia)
		}
	}
}

func (t *gdiText) close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, f := range t.fonts {
		callPtr(procDeleteObject, f)
	}
	t.fonts = map[fontKey]uintptr{}
	if t.dc != 0 {
		if t.bmp != 0 {
			callPtr(procSelectObject, t.dc, t.old)
			callPtr(procDeleteObject, t.bmp)
		}
		callPtr(procDeleteDC, t.dc)
		t.dc = 0
		t.bmp = 0
	}
}

func utf16FromString(s string) []uint16 {
	u := make([]uint16, 0, len(s)+1)
	for _, r := range s {
		if r < 0x10000 {
			u = append(u, uint16(r))
			continue
		}
		r -= 0x10000
		u = append(u, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
	}
	return append(u, 0)
}
