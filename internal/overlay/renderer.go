package overlay

import (
	"math"
)

// RGBA is a straight (non-premultiplied) colour used by the overlay drawing
// helpers.
type RGBA struct{ R, G, B, A uint8 }

func rgb(r, g, b uint8) RGBA { return RGBA{r, g, b, 255} }

func withAlpha(c RGBA, a float32) RGBA {
	if a < 0 {
		a = 0
	}
	if a > 1 {
		a = 1
	}
	c.A = uint8(float32(c.A) * a)
	return c
}

// Palette (same warm charcoal / coral accent as the kaxiom TUI).
var (
	colBG      = RGBA{26, 25, 24, 238}
	colPanel   = RGBA{41, 40, 36, 255}
	colBorder  = RGBA{62, 60, 54, 255}
	colAccent  = RGBA{217, 119, 87, 255}
	colText    = RGBA{233, 229, 220, 255}
	colDim     = RGBA{154, 149, 138, 255}
	colFaint   = RGBA{102, 98, 90, 255}
	colGreen   = RGBA{143, 191, 127, 255}
	colRed     = RGBA{229, 115, 107, 255}
	colYellow  = RGBA{224, 179, 106, 255}
	colAqua    = RGBA{86, 200, 220, 255}
	colShadow  = RGBA{0, 0, 0, 110}
	colScrim   = RGBA{0, 0, 0, 70}
	colBlack   = RGBA{0, 0, 0, 255}
	colTrack   = RGBA{55, 53, 48, 255}
	colTrackOn = RGBA{72, 108, 64, 255}
	colWhite   = RGBA{255, 255, 255, 255}
)

// namedColor maps the Color enum used by ESP, NameTags and HUD.
func namedColor(name string) RGBA {
	switch name {
	case "Red":
		return colRed
	case "Green":
		return colGreen
	case "Aqua":
		return colAqua
	case "White":
		return colWhite
	case "Yellow":
		return colYellow
	default:
		return colAccent
	}
}

// TextDrawer rasterises a string and composites it into a premultiplied BGRA
// pixel buffer. The Windows implementation uses GDI; tests can leave it nil
// (text is simply skipped).
type TextDrawer interface {
	Measure(text string, size int, bold bool) (w, h int)
	Draw(pix []byte, stride, canvasW, canvasH, x, y int, text string, size int, bold bool, c RGBA, alpha float32)
}

// Renderer draws into a premultiplied BGRA pixel buffer (top-down rows).
type Renderer struct {
	W, H int
	Pix  []byte
	Font TextDrawer
}

// NewRenderer wraps a pixel buffer (len must be W*H*4).
func NewRenderer(pix []byte, w, h int, text TextDrawer) *Renderer {
	return &Renderer{W: w, H: h, Pix: pix, Font: text}
}

// Clear resets the buffer to fully transparent.
func (r *Renderer) Clear() {
	for i := range r.Pix {
		r.Pix[i] = 0
	}
}

// blendPixel alpha-blends a colour at (x, y); coordinates are clipped.
func (r *Renderer) blendPixel(x, y int, c RGBA) {
	if x < 0 || y < 0 || x >= r.W || y >= r.H || c.A == 0 {
		return
	}
	i := (y*r.W + x) * 4
	sa := uint32(c.A)
	inv := 255 - sa
	// destination is premultiplied: dst + src*a*(1 - dstA/255) is approximated
	// with the standard "over" operator on premultiplied pixels:
	// out = src*a + dst*(1-a).
	dr := uint32(r.Pix[i+2])
	dg := uint32(r.Pix[i+1])
	db := uint32(r.Pix[i+0])
	da := uint32(r.Pix[i+3])
	r.Pix[i+0] = uint8((uint32(c.B)*sa + db*inv) / 255)
	r.Pix[i+1] = uint8((uint32(c.G)*sa + dg*inv) / 255)
	r.Pix[i+2] = uint8((uint32(c.R)*sa + dr*inv) / 255)
	r.Pix[i+3] = uint8((sa*255 + da*inv) / 255)
}

// FillRect fills a rectangle (straight colour, alpha blended).
func (r *Renderer) FillRect(x, y, w, h float32, c RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	x0 := int(math.Floor(float64(x)))
	y0 := int(math.Floor(float64(y)))
	x1 := int(math.Ceil(float64(x + w)))
	y1 := int(math.Ceil(float64(y + h)))
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > r.W {
		x1 = r.W
	}
	if y1 > r.H {
		y1 = r.H
	}
	for yy := y0; yy < y1; yy++ {
		for xx := x0; xx < x1; xx++ {
			r.blendPixel(xx, yy, c)
		}
	}
}

// StrokeRect draws a hollow rectangle of the given thickness inward.
func (r *Renderer) StrokeRect(x, y, w, h, t float32, c RGBA) {
	if t < 1 {
		t = 1
	}
	if w <= 0 || h <= 0 {
		return
	}
	r.FillRect(x, y, w, t, c)           // top
	r.FillRect(x, y+h-t, w, t, c)       // bottom
	r.FillRect(x, y+t, t, h-2*t, c)     // left
	r.FillRect(x+w-t, y+t, t, h-2*t, c) // right
}

// Line draws a thick line segment using a square brush.
func (r *Renderer) Line(x1, y1, x2, y2, thick float32, c RGBA) {
	if thick < 1 {
		thick = 1
	}
	dx := x2 - x1
	dy := y2 - y1
	steps := int(math.Ceil(math.Max(math.Abs(float64(dx)), math.Abs(float64(dy)))))
	if steps <= 0 {
		r.FillRect(x1-thick/2, y1-thick/2, thick, thick, c)
		return
	}
	half := thick / 2
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		px := x1 + dx*t - half
		py := y1 + dy*t - half
		r.FillRect(px, py, thick, thick, c)
	}
}

// Text draws a string at (x, y) and returns its measured width and height.
func (r *Renderer) Text(x, y int, s string, size int, bold bool, c RGBA) (int, int) {
	if r.Font == nil || s == "" {
		return 0, 0
	}
	w, h := r.Font.Measure(s, size, bold)
	r.Font.Draw(r.Pix, r.W*4, r.W, r.H, x, y, s, size, bold, c, 1)
	return w, h
}

// TextShadow draws text with a 1px dark drop shadow for readability on any
// game background.
func (r *Renderer) TextShadow(x, y int, s string, size int, bold bool, c RGBA) (int, int) {
	sh := withAlpha(RGBA{0, 0, 0, 255}, 0.75)
	r.Text(x+1, y+1, s, size, bold, sh)
	return r.Text(x, y, s, size, bold, c)
}
