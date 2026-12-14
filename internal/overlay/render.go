package overlay

import (
	"fmt"
	"math"
	"sort"

	"github.com/go-gl/mathgl/mgl32"

	"kaxiom/internal/modules"
)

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

// Frame draws everything the overlay shows for one frame: ESP, name tags, HUD
// and, when open, the ClickGUI. It returns the ClickGUI layout of this frame so
// the caller can hit-test mouse input against it.
func Frame(r *Renderer, world World, list []modules.Info, gui *GUIState) *GUILayout {
	r.Clear()
	if gui != nil && gui.Open {
		// Slightly dim the game while the ClickGUI is open, like a menu scrim.
		r.FillRect(0, 0, float32(r.W), float32(r.H), colScrim)
	}
	if world.HasLocal && r.W > 0 && r.H > 0 {
		cam := NewCamera(world, r.W, r.H)
		if it, vals, ok := valuesOf(list, "ESP"); ok && it.Enabled {
			DrawESP(r, cam, world, vals)
		}
		if it, vals, ok := valuesOf(list, "NameTags"); ok && it.Enabled {
			DrawNameTags(r, cam, world, vals)
		}
		if it, vals, ok := valuesOf(list, "HUD"); ok && it.Enabled {
			DrawHUD(r, world, list, vals)
		}
	}
	if gui != nil && gui.Open {
		layout := BuildLayout(list, gui, r.W, r.H)
		DrawGUI(r, layout, gui)
		return layout
	}
	return nil
}

// playerVisible reports whether p is within maxDistance and inside the
// horizontal field-of-view cone of half-angle fov/2 around the camera yaw.
func playerVisible(cam Camera, w World, p modules.TrackedEntity, maxDistance, fov float32) (dist float32, ok bool) {
	d := p.Pos.Add(mgl32.Vec3{0, 0.9, 0}).Sub(cam.Eye)
	dist = float32(d.Len())
	if dist < 0.5 || (maxDistance > 0 && dist > maxDistance) {
		return dist, false
	}
	if fov > 0 {
		yawTo := float32(math.Atan2(float64(-d.X()), float64(d.Z())) * 180 / math.Pi)
		if math.Abs(wrapDeg(float64(yawTo-w.Yaw))) > float64(fov)/2 {
			return dist, false
		}
	}
	return dist, true
}

// DrawESP draws boxes or corner brackets around other players.
func DrawESP(r *Renderer, cam Camera, w World, vals modules.Values) {
	mode := vals.String("mode", "Box")
	color := namedColor(vals.String("color", "Accent"))
	fov := float32(vals.Float("fov", 60))
	maxDist := float32(vals.Float("max_distance", 60))
	lineW := float32(vals.Int("line_width", 2))
	fill := vals.Bool("fill", false)
	showName := vals.Bool("show_name", true)
	showDist := vals.Bool("show_distance", true)
	right := cam.Right()

	for _, p := range w.Players {
		if p.Username == "" {
			continue
		}
		dist, ok := playerVisible(cam, w, p, maxDist, fov)
		if !ok {
			continue
		}
		head := p.Pos.Add(mgl32.Vec3{0, 1.8, 0})
		_, hy, _, okH := cam.Project(head)
		fx, fy, _, okF := cam.Project(p.Pos)
		if !okH || !okF {
			continue
		}
		// Box width from the horizontal extent of the player (0.7 blocks),
		// falling back to a proportional width when the sides are off-screen.
		side := right.Mul(0.35)
		lx, _, _, okL := cam.Project(p.Pos.Sub(side))
		rx, _, _, okR := cam.Project(p.Pos.Add(side))
		var x0, x1 float64
		switch {
		case okL && okR && lx < rx:
			x0, x1 = lx, rx
		case okL && okR:
			x0, x1 = rx, lx
		default:
			width := math.Abs(fy-hy) * 0.45
			x0, x1 = fx-width/2, fx+width/2
		}
		y0, y1 := math.Min(hy, fy), math.Max(hy, fy)
		if y1-y0 < 2 {
			continue
		}
		bw, bh := float32(x1-x0), float32(y1-y0)
		bx, by := float32(x0), float32(y0)
		// Skip players completely off-screen.
		if x1 < 0 || x0 > float64(cam.W) || y1 < 0 || y0 > float64(cam.H) {
			continue
		}

		if fill {
			r.FillRect(bx, by, bw, bh, withAlpha(color, 0.14))
		}
		if mode == "Corners" {
			cl := bw * 0.24
			if ch := bh * 0.16; ch < cl {
				cl = ch
			}
			if cl < 4 {
				cl = 4
			}
			// top-left
			r.Line(bx, by+cl, bx, by, lineW, color)
			r.Line(bx, by, bx+cl, by, lineW, color)
			// top-right
			r.Line(bx+bw-cl, by, bx+bw, by, lineW, color)
			r.Line(bx+bw, by, bx+bw, by+cl, lineW, color)
			// bottom-left
			r.Line(bx, by+bh-cl, bx, by+bh, lineW, color)
			r.Line(bx, by+bh, bx+cl, by+bh, lineW, color)
			// bottom-right
			r.Line(bx+bw-cl, by+bh, bx+bw, by+bh, lineW, color)
			r.Line(bx+bw, by+bh-cl, bx+bw, by+bh, lineW, color)
		} else {
			r.StrokeRect(bx, by, bw, bh, lineW, color)
		}

		label := ""
		if showName {
			label = p.Username
		}
		if showDist {
			dtxt := fmt.Sprintf("%.1fm", dist)
			if label != "" {
				label += " " + dtxt
			} else {
				label = dtxt
			}
		}
		if label != "" {
			tw, _ := r.Measure(label, 13, false)
			r.TextShadow(int(fx)-tw/2, int(y1)+4, label, 13, false, colText)
		}
	}
}

// DrawNameTags draws every player's name above their head with a dark plate.
func DrawNameTags(r *Renderer, cam Camera, w World, vals modules.Values) {
	scale := float32(vals.Int("scale", 100)) / 100
	if scale < 0.3 {
		scale = 0.3
	}
	color := namedColor(vals.String("color", "White"))
	showDist := vals.Bool("show_distance", true)
	bg := vals.Bool("background", true)
	maxDist := float32(vals.Float("max_distance", 60))
	size := int(math.Round(14 * float64(scale)))
	if size < 8 {
		size = 8
	}

	for _, p := range w.Players {
		if p.Username == "" {
			continue
		}
		dist, ok := playerVisible(cam, w, p, maxDist, 0)
		if !ok {
			continue
		}
		top := p.Pos.Add(mgl32.Vec3{0, 1.85, 0})
		sx, sy, _, ok := cam.Project(top)
		if !ok {
			continue
		}
		if sx < -200 || sx > float64(cam.W)+200 || sy < -60 || sy > float64(cam.H)+60 {
			continue
		}
		text := p.Username
		if showDist {
			text += fmt.Sprintf(" %.1fm", dist)
		}
		tw, th := r.Measure(text, size, true)
		px := int(sx) - tw/2
		py := int(sy) - th - 4
		if bg {
			r.FillRect(float32(px-6), float32(py-3), float32(tw+12), float32(th+6), RGBA{0, 0, 0, 150})
		}
		r.Text(px, py, text, size, true, color)
	}
}

// Measure returns the text size, or a rough estimate when there is no text
// drawer (headless tests).
func (r *Renderer) Measure(s string, size int, bold bool) (int, int) {
	if r.Font != nil {
		return r.Font.Measure(s, size, bold)
	}
	if size <= 0 {
		size = 14
	}
	w := len([]rune(s)) * size * 3 / 5
	return w, size + 4
}

// DrawHUD draws the watermark, the enabled module list (ArrayList) and the
// coordinates.
func DrawHUD(r *Renderer, w World, list []modules.Info, vals modules.Values) {
	color := namedColor(vals.String("color", "Accent"))
	if vals.Bool("watermark", true) {
		text := vals.String("watermark_text", "kaxiom")
		if text == "" {
			text = "kaxiom"
		}
		tw, th := r.Measure(text, 18, true)
		r.FillRect(12, 12, float32(tw+34), float32(th+12), RGBA{20, 19, 18, 170})
		r.FillRect(12, 12, 4, float32(th+12), color)
		r.Text(26, 17, text, 18, true, colText)
	}
	if vals.Bool("array_list", true) {
		enabled := make([]string, 0, len(list))
		for _, it := range list {
			if it.Enabled && it.Name != "HUD" && it.Name != "ESP" && it.Name != "NameTags" {
				enabled = append(enabled, it.Name)
			}
		}
		sort.SliceStable(enabled, func(i, j int) bool {
			wi, _ := r.Measure(enabled[i], 14, true)
			wj, _ := r.Measure(enabled[j], 14, true)
			return wi > wj
		})
		y := 12
		for _, name := range enabled {
			tw, th := r.Measure(name, 14, true)
			x := r.W - tw - 22
			r.FillRect(float32(x-8), float32(y), float32(tw+22), float32(th+6), RGBA{20, 19, 18, 150})
			r.FillRect(float32(r.W-4), float32(y), 4, float32(th+6), color)
			r.Text(x, y+3, name, 14, true, colText)
			y += th + 7
		}
	}
	if vals.Bool("coords", true) && w.HasLocal {
		text := fmt.Sprintf("XYZ %.1f  %.1f  %.1f", w.Pos.X(), w.Pos.Y(), w.Pos.Z())
		rot := fmt.Sprintf("Yaw %.1f  Pitch %.1f", w.Yaw, w.Pitch)
		tw, th := r.Measure(text, 14, true)
		_, rh := r.Measure(rot, 12, false)
		boxH := float32(th + rh + 18)
		r.FillRect(12, float32(r.H)-boxH-12, float32(maxInt(tw, 120)+24), boxH, RGBA{20, 19, 18, 150})
		r.FillRect(12, float32(r.H)-boxH-12, 4, boxH, color)
		r.Text(26, r.H-int(boxH)-8, text, 14, true, colText)
		r.Text(26, r.H-int(boxH)-8+th+2, rot, 12, false, colDim)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
