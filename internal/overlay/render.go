package overlay

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"kaxiom/internal/modules"
)

const (
	clientName    = "kaxiom"
	clientVersion = "0.1.0"
)

// AnimState tracks the entrance animation of ArrayList rows between frames.
// It is owned by the overlay render thread; passing nil disables animations.
type AnimState struct {
	entries map[string]time.Time
}

// NewAnimState returns an empty animation state.
func NewAnimState() *AnimState { return &AnimState{entries: map[string]time.Time{}} }

// progress returns the eased 0..1 entrance progress of a row. The first time a
// row is seen its animation starts at zero.
func (a *AnimState) progress(name string, speed time.Duration, now time.Time) float32 {
	if a == nil {
		return 1
	}
	if a.entries == nil {
		a.entries = map[string]time.Time{}
	}
	start, ok := a.entries[name]
	if !ok {
		a.entries[name] = now
		return 0
	}
	if speed <= 0 {
		return 1
	}
	p := float32(now.Sub(start)) / float32(speed)
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	// ease-out cubic
	q := 1 - p
	return 1 - q*q*q
}

// prune drops animation state for rows that are no longer present.
func (a *AnimState) prune(present map[string]bool) {
	if a == nil {
		return
	}
	for name := range a.entries {
		if !present[name] {
			delete(a.entries, name)
		}
	}
}

// valuesOf returns the settings snapshot of a module from the list.
func valuesOf(list []modules.Info, name string) (modules.Info, modules.Values, bool) {
	for _, it := range list {
		if it.Name == name {
			v := make(modules.Values, len(it.Values))
			for k, val := range it.Values {
				v[k] = val
			}
			return it, v, true
		}
	}
	return modules.Info{}, nil, false
}

func styleBold(style string) bool {
	return strings.Contains(strings.ToLower(style), "bold")
}

func frac(v float64) float64 {
	v -= math.Floor(v)
	if v < 0 {
		v++
	}
	return v
}

// Frame draws everything the overlay shows for one frame: ESP (classic style
// boxes, tracers, movement prediction, name tags) and the HUD elements
// (Watermark, ArrayList, Coordinates) whose modules are enabled.
func Frame(r *Renderer, world World, list []modules.Info, anim *AnimState) {
	r.Clear()
	if !world.HasLocal || r.W <= 0 || r.H <= 0 {
		return
	}
	if it, vals, ok := valuesOf(list, "ESP"); ok && it.Enabled {
		DrawESP(r, world, vals)
	}
	if it, vals, ok := valuesOf(list, "Watermark"); ok && it.Enabled {
		DrawWatermark(r, vals)
	}
	if it, vals, ok := valuesOf(list, "ArrayList"); ok && it.Enabled {
		DrawArrayList(r, list, vals, anim)
	}
	if it, vals, ok := valuesOf(list, "Coordinates"); ok && it.Enabled {
		DrawCoordinates(r, world, vals)
	}
}

// ---------------------------------------------------------------------------
// ESP (classic ESP layout)
// ---------------------------------------------------------------------------

// DrawESP projects the full 3D bounding box of every tracked entity with the
// configured vertical FOV, then draws the selected classic ESP mode around it,
// optional tracers from a screen anchor to the box center, optional movement
// prediction from the last delta and optional name tags above players.
func DrawESP(r *Renderer, w World, vals modules.Values) {
	mode := vals.String("mode", "Brackets")
	tracers := vals.Bool("tracers", false)
	tracerPos := vals.String("tracer_position", "Bottom")
	fov := vals.Float("fov", 60)
	stroke := float32(vals.Float("stroke_width", 2))
	if stroke < 1 {
		stroke = 1
	}
	rainbow := vals.Bool("rainbow", false)
	baseColor := parseColor(vals.String("color", "#3D9ADC"))
	allObjects := vals.Bool("all_objects", false)
	movePrediction := vals.Bool("move_prediction", false)
	nameTags := vals.Bool("name_tags", true)
	nameTagSize := vals.Int("name_tag_size", 13)
	// hide_in_ui is kept for settings parity with the reference; the relay cannot see
	// whether an inventory/chat screen is open, the overlay is hidden when
	// another window is focused instead.

	if mode == "None" && !tracers && !nameTags {
		return
	}
	cam := NewCamera(w, r.W, r.H, fov)
	now := time.Now()

	color := baseColor
	if rainbow && mode != "None" {
		// classic rainbow: hue cycles every 2000 ms.
		hue := frac(float64(now.UnixMilli()-11000) / 2000.0)
		color = hsvColor(float32(hue), 1, 1)
	}

	// Tracer start point: top-center, center or bottom-center of the screen.
	tracerX := float32(r.W) / 2
	var tracerY float32
	switch tracerPos {
	case "Top":
		tracerY = 0
	case "Center":
		tracerY = float32(r.H) / 2
	default: // Bottom
		tracerY = float32(r.H)
	}

	for _, e := range w.Players {
		isPlayer := e.IsPlayer || e.Username != ""
		if !isPlayer && !allObjects {
			continue
		}
		// Player packets carry the eye position: their box spans from eye-1.62
		// (feet) to eye+0.18 (top of the 1.8 block model). Other entities use
		// their raw position as the bottom of a 1.0 block box.
		feetY := e.Pos.Y()
		topY := feetY + 1.0
		if isPlayer {
			feetY -= standingEyeHeight
			topY = feetY + 1.8
		}
		// Project all 8 corners of the 0.6 × height × 0.6 box and take the
		// screen-space bounding box (exact perspective, like the reference).
		minX, minY := math.MaxFloat64, math.MaxFloat64
		maxX, maxY := -math.MaxFloat64, -math.MaxFloat64
		count := 0
		for i := 0; i < 8; i++ {
			x := e.Pos.X()
			if i&1 == 0 {
				x -= 0.3
			} else {
				x += 0.3
			}
			z := e.Pos.Z()
			if i&4 == 0 {
				z -= 0.3
			} else {
				z += 0.3
			}
			y := feetY
			if i&2 != 0 {
				y = topY
			}
			sx, sy, _, ok := cam.Project(mgl32.Vec3{x, y, z})
			if !ok || math.IsNaN(sx) || math.IsNaN(sy) || math.IsInf(sx, 0) || math.IsInf(sy, 0) {
				continue
			}
			if sx < minX {
				minX = sx
			}
			if sx > maxX {
				maxX = sx
			}
			if sy < minY {
				minY = sy
			}
			if sy > maxY {
				maxY = sy
			}
			count++
		}
		if count == 0 || minX >= float64(r.W) || minY >= float64(r.H) || maxX <= 0 || maxY <= 0 {
			continue
		}
		bx, by := float32(minX), float32(minY)
		bw, bh := float32(maxX-minX), float32(maxY-minY)
		cx, cy := bx+bw/2, by+bh/2

		if mode != "None" {
			switch mode {
			case "RoundBox":
				rad := bw / 4
				r.FillRoundRect(bx, by, bw, bh, rad, withAlpha(color, 180.0/255.0))
			case "Glow":
				// Soft glow bands around the box + translucent fill, matching
				// the classic blurred filled rectangle.
				for i := 6; i >= 1; i-- {
					ex := float32(i) * stroke * 1.5
					a := float32(0.045) * (1 - float32(i-1)/6.0)
					// four bands around the rectangle
					r.FillRect(bx-ex, by-ex, bw+2*ex, ex, withAlpha(color, a))
					r.FillRect(bx-ex, by+bh, bw+2*ex, ex, withAlpha(color, a))
					r.FillRect(bx-ex, by, ex, bh, withAlpha(color, a))
					r.FillRect(bx+bw, by, ex, bh, withAlpha(color, a))
				}
				r.FillRect(bx, by, bw, bh, withAlpha(color, 180.0/255.0))
			default: // "Brackets": subtle fill, dark outline, soft accent outline, bright brackets
				r.FillRect(bx, by, bw, bh, withAlpha(color, 34.0/255.0))
				dark := mulRGB(color, 0.18)
				dark.A = 215
				r.StrokeRect(bx, by, bw, bh, stroke+3, dark)
				r.StrokeRect(bx, by, bw, bh, maxF(stroke, 1), withAlpha(color, 105.0/255.0))
				lenX := clampF(bw*0.22, 4, bw/2)
				lenY := clampF(bh*0.18, 4, bh/2)
				// corner brackets (L shapes), full accent colour
				r.Line(bx, by+lenY, bx, by, stroke, color)
				r.Line(bx, by, bx+lenX, by, stroke, color)
				r.Line(bx+bw-lenX, by, bx+bw, by, stroke, color)
				r.Line(bx+bw, by, bx+bw, by+lenY, stroke, color)
				r.Line(bx, by+bh-lenY, bx, by+bh, stroke, color)
				r.Line(bx, by+bh, bx+lenX, by+bh, stroke, color)
				r.Line(bx+bw-lenX, by+bh, bx+bw, by+bh, stroke, color)
				r.Line(bx+bw, by+bh-lenY, bx+bw, by+bh, stroke, color)
			}
		}

		if tracers {
			r.Line(tracerX, tracerY, cx, cy, stroke, color)
		}

		if mode != "None" && movePrediction {
			// classic movement prediction: box center → position + clamped delta.
			px := e.Pos.X() + clampF(e.Velocity.X(), -0.35, 0.35)
			pz := e.Pos.Z() + clampF(e.Velocity.Z(), -0.35, 0.35)
			py := (feetY + topY) / 2
			if sx, sy, _, ok := cam.Project(mgl32.Vec3{px, py, pz}); ok {
				r.Line(cx, cy, float32(sx), float32(sy), stroke, color)
				rad := maxF(2, stroke*1.5)
				r.StrokeCircle(float32(sx), float32(sy), rad, maxF(1, stroke/2), color)
			}
		}

		if nameTags && isPlayer && e.Username != "" {
			tw, th := r.Measure(e.Username, nameTagSize, true)
			tx := int(cx) - tw/2
			ty := int(by) - 6 - th
			r.FillRoundRect(float32(tx-5), float32(ty-3), float32(tw+10), float32(th+6), 4, RGBA{0, 0, 0, 160})
			r.Text(tx, ty, e.Username, nameTagSize, true, colText)
		}
	}
}

func clampF(v, lo, hi float32) float32 {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxF(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// ---------------------------------------------------------------------------
// HUD: Watermark
// ---------------------------------------------------------------------------

// DrawWatermark draws the client watermark at (pos_x, pos_y) in the classic
// style: animated rainbow gradient text (color_mode Gradient) or a solid custom
// colour (color_mode Custom).
func DrawWatermark(r *Renderer, vals modules.Values) {
	x := vals.Int("pos_x", 20)
	y := vals.Int("pos_y", 20)
	size := vals.Int("font_size", 14)
	if size < 6 {
		size = 6
	}
	bold := styleBold(vals.String("font_style", "Bold"))
	text := clientName + " v" + clientVersion

	if strings.EqualFold(vals.String("color_mode", "Gradient"), "Custom") {
		c := parseColor(vals.String("custom_color", "#D97757"))
		r.TextShadow(x, y, text, size, bold, c)
		return
	}
	speed := float64(vals.Float("rainbow_speed", 1))
	t := float64(time.Now().UnixNano()) / 1e9
	cursor := x
	for i, ch := range []rune(text) {
		hue := t*0.22*speed + float64(i)*0.035
		c := hsvColor(float32(hue), 0.78, 1)
		r.TextShadow(cursor, y, string(ch), size, bold, c)
		cw, _ := r.Measure(string(ch), size, bold)
		cursor += cw
	}
}

// ---------------------------------------------------------------------------
// HUD: ArrayList
// ---------------------------------------------------------------------------

var listCategoryOrder = map[string]int{
	"Combat": 0, "Motion": 1, "Visual": 2, "HUD": 3, "Misc": 4, "Chat": 5, "Debug": 6,
}

// DrawArrayList draws the list of enabled modules in the classic ArrayList style:
// sorted, anchored to a screen corner or custom position, with background,
// per-side borders and an accent colour (rainbow, custom or fixed hue).
func DrawArrayList(r *Renderer, list []modules.Info, vals modules.Values, anim *AnimState) {
	type entry struct {
		name string
		cat  string
	}
	entries := make([]entry, 0, len(list))
	present := map[string]bool{}
	for _, it := range list {
		if it.Enabled && it.Name != "" && it.Name != "ArrayList" {
			entries = append(entries, entry{it.Name, it.Category})
			present[it.Name] = true
		}
	}
	anim.prune(present)
	if len(entries) == 0 {
		return
	}
	switch vals.String("sort_mode", "Length") {
	case "Alphabetical":
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	case "Category":
		sort.SliceStable(entries, func(i, j int) bool {
			ci, cj := listCategoryOrder[entries[i].cat], listCategoryOrder[entries[j].cat]
			if ci != cj {
				return ci < cj
			}
			return entries[i].name < entries[j].name
		})
	default: // Length: longest names at the top
		sort.SliceStable(entries, func(i, j int) bool {
			if len(entries[i].name) != len(entries[j].name) {
				return len(entries[i].name) > len(entries[j].name)
			}
			return entries[i].name < entries[j].name
		})
	}

	size := vals.Int("font_size", 14)
	if size < 6 {
		size = 6
	}
	bold := styleBold(vals.String("font_style", "Bold"))
	spacing := vals.Int("spacing", 2)
	if spacing < 0 {
		spacing = 0
	}
	_, th := r.Measure("Ag", size, bold)
	rowH := float32(th + spacing)
	padX := float32(6)

	anims := vals.Bool("animations", true)
	animSpeed := time.Duration(vals.Int("animation_speed", 300)) * time.Millisecond
	now := time.Now()

	n := len(entries)
	totalH := rowH * float32(n)
	offX := float32(vals.Int("custom_x", 20))
	offY := float32(vals.Int("custom_y", 20))
	pos := vals.String("position", "Top Right")
	rightAligned := true
	var startX, startY float32
	switch pos {
	case "Top Left":
		rightAligned = false
		startX, startY = offX, offY
	case "Bottom Right":
		startX, startY = float32(r.W)-offX, float32(r.H)-offY-totalH
	case "Bottom Left":
		rightAligned = false
		startX, startY = offX, float32(r.H)-offY-totalH
	case "Custom":
		rightAligned = false
		startX, startY = offX, offY
	default: // Top Right
		startX, startY = float32(r.W)-offX, offY
	}

	showBg := vals.Bool("show_background", true)
	bg := parseColor(vals.String("background_color", "#B2000000"))
	showBorder := vals.Bool("show_border", true)
	bTop := vals.Bool("border_top", false)
	bBottom := vals.Bool("border_bottom", false)
	bLeft := vals.Bool("border_left", true)
	bRight := vals.Bool("border_right", false)

	colorMode := vals.String("color_mode", "Rainbow")
	customColor := parseColor(vals.String("custom_color", "#6200EE"))
	rainbowSpeed := float64(vals.Float("rainbow_speed", 1))
	fixedHue := float32(vals.Float("hue", 0.5))
	// Border thickness scales with the font size a bit (2px at 14).
	bw := maxF(2, float32(size)/7)

	var palette []RGBA
	if showBorder {
		palette = make([]RGBA, n)
		t := float64(now.UnixNano()) / 1e9
		for i := range entries {
			switch colorMode {
			case "Custom":
				palette[i] = customColor
			case "Hue":
				palette[i] = hsvColor(fixedHue, 0.85, 0.95)
			default: // Rainbow
				hue := t*0.25*rainbowSpeed + float64(i)*0.035
				palette[i] = hsvColor(float32(hue), 0.85, 1)
			}
		}
	}

	for i, e := range entries {
		tw, _ := r.Measure(e.name, size, bold)
		w := float32(tw) + padX*2
		y := startY + float32(i)*rowH
		var slide float32
		if anims {
			slide = (1 - anim.progress(e.name, animSpeed, now)) * w
		}
		var x float32
		if rightAligned {
			x = startX - w + slide
		} else {
			x = startX - slide
		}
		if showBg {
			r.FillRect(x, y, w, rowH, bg)
		}
		if showBorder {
			c := palette[i]
			if bTop {
				r.FillRect(x, y, w, bw, c)
			}
			if bBottom {
				r.FillRect(x, y+rowH-bw, w, bw, c)
			}
			if bLeft {
				r.FillRect(x, y, bw, rowH, c)
			}
			if bRight {
				r.FillRect(x+w-bw, y, bw, rowH, c)
			}
		}
		textX := x + padX
		if rightAligned {
			textX = x + w - padX - float32(tw)
		}
		textY := int(y + (rowH-float32(th))/2)
		r.TextShadow(int(textX), textY, e.name, size, bold, colText)
	}
}

// ---------------------------------------------------------------------------
// HUD: Coordinates
// ---------------------------------------------------------------------------

// DrawCoordinates draws the local player's XYZ coordinates and rotation in the
// bottom-left corner.
func DrawCoordinates(r *Renderer, w World, vals modules.Values) {
	if !w.HasLocal {
		return
	}
	size := vals.Int("font_size", 14)
	if size < 6 {
		size = 6
	}
	color := namedColor(vals.String("color", "Accent"))
	offX := vals.Int("offset_x", 12)
	offY := vals.Int("offset_y", 12)

	// Packet positions are at eye level; show the feet position like the game.
	posLine := fmt.Sprintf("XYZ %.1f  %.1f  %.1f", w.Pos.X(), w.Pos.Y()-standingEyeHeight, w.Pos.Z())
	rotLine := fmt.Sprintf("Yaw %.1f  Pitch %.1f", w.Yaw, w.Pitch)
	showRot := vals.Bool("show_rotation", true)
	tw, th := r.Measure(posLine, size, true)
	rh := 0
	rw := tw
	if showRot {
		rw2, rh2 := r.Measure(rotLine, maxInt(size-2, 8), false)
		rh = rh2 + 2
		if rw2 > rw {
			rw = rw2
		}
	}
	boxW := float32(rw + 24)
	boxH := float32(th + rh + 12)
	x := float32(offX)
	y := float32(r.H-offY) - boxH
	r.FillRect(x, y, boxW, boxH, RGBA{20, 19, 18, 150})
	r.FillRect(x, y, 4, boxH, color)
	r.TextShadow(int(x)+14, int(y)+6, posLine, size, true, colText)
	if showRot {
		r.Text(int(x)+14, int(y)+6+th+2, rotLine, maxInt(size-2, 8), false, colDim)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
