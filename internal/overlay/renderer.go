package overlay

import (
	"math"
	"strconv"
	"strings"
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

// parseColor parses "#RRGGBB", "#AARRGGBB", "#RGB" or "#ARGB" (the leading #
// is optional). Invalid strings fall back to the accent colour.
func parseColor(s string) RGBA {
	s = strings.TrimSpace(s)
	// Accept the named colours too (keeps old configs / .set values working).
	switch strings.ToLower(s) {
	case "accent":
		return colAccent
	case "red":
		return colRed
	case "green":
		return colGreen
	case "aqua":
		return colAqua
	case "white":
		return colWhite
	case "yellow":
		return colYellow
	case "blue":
		return RGBA{61, 154, 220, 255}
	}
	s = strings.TrimPrefix(s, "#")
	s = strings.TrimPrefix(s, "0x")
	var v uint64
	var err error
	switch len(s) {
	case 3, 4:
		var expanded strings.Builder
		for _, r := range s {
			expanded.WriteRune(r)
			expanded.WriteRune(r)
		}
		s = expanded.String()
		fallthrough
	case 6, 8:
		v, err = strconv.ParseUint(s, 16, 32)
		if err != nil {
			return colAccent
		}
	}
	switch len(s) {
	case 6:
		return RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
	case 8: // AARRGGBB
		return RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), uint8(v >> 24)}
	}
	return colAccent
}

// hsvColor converts hue (0..1), saturation and value (0..1) to RGBA.
func hsvColor(h, s, v float32) RGBA {
	if h < 0 {
		h = float32(math.Mod(float64(h), 1) + 1)
	}
	h = float32(math.Mod(float64(h), 1))
	if s < 0 {
		s = 0
	}
	if s > 1 {
		s = 1
	}
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	i := int(h * 6)
	f := h*6 - float32(i)
	p := v * (1 - s)
	q := v * (1 - f*s)
	t := v * (1 - (1-f)*s)
	var r, g, b float32
	switch i % 6 {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	default:
		r, g, b = v, p, q
	}
	return RGBA{uint8(r*255 + 0.5), uint8(g*255 + 0.5), uint8(b*255 + 0.5), 255}
}

// mulRGB scales the RGB channels (keeping alpha) for darker/lighter shades.
func mulRGB(c RGBA, f float32) RGBA {
	clamp := func(v uint8) uint8 {
		x := float32(v) * f
		if x < 0 {
			x = 0
		}
		if x > 255 {
			x = 255
		}
		return uint8(x)
	}
	return RGBA{clamp(c.R), clamp(c.G), clamp(c.B), c.A}
}

// namedColor maps the Color enum used by the HUD modules.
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

// insideRoundRect reports whether (px, py) is inside a rounded rectangle.
func insideRoundRect(px, py, x, y, w, h, rad float32) bool {
	if px < x || py < y || px > x+w || py > y+h {
		return false
	}
	if rad <= 0 {
		return true
	}
	if rad > w/2 {
		rad = w / 2
	}
	if rad > h/2 {
		rad = h / 2
	}
	cx := x + rad
	if px > x+w-rad {
		cx = x + w - rad
	}
	cy := y + rad
	if py > y+h-rad {
		cy = y + h - rad
	}
	if px >= x+rad && px <= x+w-rad {
		return true
	}
	if py >= y+rad && py <= y+h-rad {
		return true
	}
	dx, dy := px-cx, py-cy
	return dx*dx+dy*dy <= rad*rad
}

// FillRoundRect fills a rounded rectangle (alpha blended).
func (r *Renderer) FillRoundRect(x, y, w, h, rad float32, c RGBA) {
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
			if insideRoundRect(float32(xx)+0.5, float32(yy)+0.5, x, y, w, h, rad) {
				r.blendPixel(xx, yy, c)
			}
		}
	}
}

// StrokeRoundRect draws a rounded rectangle outline of thickness t.
func (r *Renderer) StrokeRoundRect(x, y, w, h, rad, t float32, c RGBA) {
	if w <= 0 || h <= 0 || t <= 0 {
		return
	}
	if t > w/2 {
		t = w / 2
	}
	if t > h/2 {
		t = h / 2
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
	ir := rad - t
	if ir < 0 {
		ir = 0
	}
	for yy := y0; yy < y1; yy++ {
		for xx := x0; xx < x1; xx++ {
			px, py := float32(xx)+0.5, float32(yy)+0.5
			if !insideRoundRect(px, py, x, y, w, h, rad) {
				continue
			}
			if insideRoundRect(px, py, x+t, y+t, w-2*t, h-2*t, ir) {
				continue
			}
			r.blendPixel(xx, yy, c)
		}
	}
}

// StrokeCircle draws a circle outline of radius rad and stroke thickness.
func (r *Renderer) StrokeCircle(cx, cy, rad, thick float32, c RGBA) {
	if rad <= 0 || thick <= 0 {
		return
	}
	outer := rad + thick/2
	inner := rad - thick/2
	if inner < 0 {
		inner = 0
	}
	x0 := int(math.Floor(float64(cx - outer)))
	y0 := int(math.Floor(float64(cy - outer)))
	x1 := int(math.Ceil(float64(cx + outer)))
	y1 := int(math.Ceil(float64(cy + outer)))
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
	outer2, inner2 := outer*outer, inner*inner
	for yy := y0; yy < y1; yy++ {
		for xx := x0; xx < x1; xx++ {
			dx := float32(xx) + 0.5 - cx
			dy := float32(yy) + 0.5 - cy
			d2 := dx*dx + dy*dy
			if d2 <= outer2 && d2 >= inner2 {
				r.blendPixel(xx, yy, c)
			}
		}
	}
}

// FillCircle draws a filled circle.
func (r *Renderer) FillCircle(cx, cy, rad float32, c RGBA) {
	if rad <= 0 {
		return
	}
	x0 := int(math.Floor(float64(cx - rad)))
	y0 := int(math.Floor(float64(cy - rad)))
	x1 := int(math.Ceil(float64(cx + rad)))
	y1 := int(math.Ceil(float64(cy + rad)))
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
	r2 := rad * rad
	for yy := y0; yy < y1; yy++ {
		for xx := x0; xx < x1; xx++ {
			dx := float32(xx) + 0.5 - cx
			dy := float32(yy) + 0.5 - cy
			if dx*dx+dy*dy <= r2 {
				r.blendPixel(xx, yy, c)
			}
		}
	}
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

// Measure returns the text size from the font drawer, or a rough estimate for
// headless use (nil font).
func (r *Renderer) Measure(s string, size int, bold bool) (int, int) {
	if r.Font != nil {
		return r.Font.Measure(s, size, bold)
	}
	if size <= 0 {
		size = 14
	}
	return len([]rune(s)) * size * 3 / 5, size + 4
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
