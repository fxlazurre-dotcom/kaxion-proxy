package overlay

import (
	"math"
	"sort"

	"kaxiom/internal/modules"
)

// GUIState is the persistent state of the in-overlay ClickGUI. It lives in the
// overlay window thread only.
type GUIState struct {
	Open     bool
	Category string
	Expanded string
	Scroll   float32
	MouseX   float32
	MouseY   float32
	MouseIn  bool
	Dragging bool
	DragKey  string
	DragMod  string
}

// Rect is an axis-aligned rectangle in overlay pixels.
type Rect struct{ X, Y, W, H float32 }

// Contains reports whether (x, y) lies inside r.
func (r Rect) Contains(x, y float32) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

// Right / Bottom helpers.
func (r Rect) Right() float32  { return r.X + r.W }
func (r Rect) Bottom() float32 { return r.Y + r.H }

// HitKind identifies what a mouse click on a Hit does.
type HitKind int

const (
	HitCategory HitKind = iota
	HitModuleToggle
	HitModuleExpand
	HitSettingBool
	HitSettingEnum
	HitSettingSlider
)

// Hit is an interactive region of the ClickGUI.
type Hit struct {
	Rect     Rect
	Kind     HitKind
	Category string
	Module   string
	Key      string
	Min, Max float64
	Step     float64
}

// guiItemKind distinguishes rows drawn by DrawGUI.
type guiItemKind int

const (
	itemCategory guiItemKind = iota
	itemModule
	itemSetting
)

// guiItem is one drawable row of the ClickGUI.
type guiItem struct {
	Kind     guiItemKind
	Rect     Rect
	Category string
	Active   bool
	Module   string
	Name     string
	Enabled  bool
	Selected bool
	Setting  modules.Setting
	Value    any
	Toggle   Rect
	ValueBox Rect
	Slider   Rect
}

// GUILayout is the computed geometry of one ClickGUI frame.
type GUILayout struct {
	Panel    Rect
	Sidebar  float32
	HeaderH  float32
	ViewTop  float32
	ViewBot  float32
	RightX   float32
	RightW   float32
	Items    []guiItem
	Hits     []Hit
	ContentH float32
	ViewH    float32
	Empty    bool
}

// BuildLayout computes the ClickGUI layout for the given screen size. The
// layout is pure (no drawing), so hit-testing and drawing always agree.
func BuildLayout(list []modules.Info, gui *GUIState, sw, sh int) *GUILayout {
	swf, shf := float32(sw), float32(sh)
	panelW := swf - 40
	if panelW > 520 {
		panelW = 520
	}
	if panelW < 280 {
		panelW = swf - 16
	}
	if panelW < 120 {
		panelW = swf
	}
	panelH := shf - 48
	if panelH > 660 {
		panelH = 660
	}
	if panelH < 200 {
		panelH = shf - 16
	}
	if panelH < 80 {
		panelH = shf
	}
	panel := Rect{(swf - panelW) / 2, (shf - panelH) / 2, panelW, panelH}
	const headerH = 44.0
	sidebarW := float32(112.0)
	if panelW < 360 {
		sidebarW = 88
	}
	rightX := panel.X + sidebarW + 12
	rightW := panelW - sidebarW - 24
	viewTop := panel.Y + headerH
	viewBot := panel.Bottom() - 26

	cats := guiCategories(list)
	if gui.Category == "" || !containsStr(cats, gui.Category) {
		if len(cats) > 0 {
			gui.Category = cats[0]
		} else {
			gui.Category = ""
		}
		gui.Expanded = ""
	}

	layout := &GUILayout{
		Panel: panel, Sidebar: sidebarW, HeaderH: headerH,
		ViewTop: viewTop, ViewBot: viewBot, RightX: rightX, RightW: rightW,
		ViewH: viewBot - viewTop,
	}

	// Sidebar category buttons (fixed, not scrolled).
	sy := viewTop + 8
	for _, cat := range cats {
		rect := Rect{panel.X + 8, sy, sidebarW - 16, 26}
		layout.Items = append(layout.Items, guiItem{
			Kind: itemCategory, Rect: rect, Category: cat, Active: cat == gui.Category,
		})
		layout.Hits = append(layout.Hits, Hit{Rect: rect, Kind: HitCategory, Category: cat})
		sy += 30
	}

	// Right column content is built relative to y=0, then scrolled.
	var (
		relItems []guiItem
		relHits  []Hit
		y        float32
	)
	mods := modulesInCategory(list, gui.Category)
	if len(mods) == 0 {
		layout.Empty = true
	}
	for _, mod := range mods {
		expanded := gui.Expanded == mod.Name
		row := Rect{rightX, y, rightW, 28}
		toggle := Rect{row.Right() - 44, y + 5, 36, 18}
		rowItem := guiItem{
			Kind: itemModule, Rect: row, Module: mod.Name, Name: mod.Name,
			Enabled: mod.Enabled, Selected: expanded, Toggle: toggle,
		}
		relItems = append(relItems, rowItem)
		relHits = append(relHits, Hit{
			Rect: Rect{row.X, row.Y, row.W - 48, row.H}, Kind: HitModuleExpand, Module: mod.Name,
		})
		relHits = append(relHits, Hit{Rect: toggle, Kind: HitModuleToggle, Module: mod.Name})
		y += 28
		if !expanded {
			continue
		}
		for _, s := range mod.Settings {
			val := mod.Values[s.Key]
			switch s.Type {
			case modules.TypeBool:
				sr := Rect{rightX, y, rightW, 28}
				tr := Rect{sr.Right() - 40, y + 6, 32, 16}
				relItems = append(relItems, guiItem{
					Kind: itemSetting, Rect: sr, Module: mod.Name, Setting: s, Value: val, Toggle: tr,
				})
				relHits = append(relHits, Hit{Rect: tr, Kind: HitSettingBool, Module: mod.Name, Key: s.Key})
				y += 28
			case modules.TypeEnum:
				sr := Rect{rightX, y, rightW, 28}
				vw := float32(150)
				if rightW < 300 {
					vw = rightW * 0.45
				}
				vb := Rect{sr.Right() - vw, y + 3, vw, 22}
				relItems = append(relItems, guiItem{
					Kind: itemSetting, Rect: sr, Module: mod.Name, Setting: s, Value: val, ValueBox: vb,
				})
				relHits = append(relHits, Hit{Rect: vb, Kind: HitSettingEnum, Module: mod.Name, Key: s.Key})
				y += 28
			case modules.TypeInt, modules.TypeFloat:
				sr := Rect{rightX, y, rightW, 38}
				sx := rightX + 128
				if rightW < 300 {
					sx = rightX + rightW*0.36
				}
				swTrack := sr.Right() - 54 - sx
				if swTrack < 30 {
					swTrack = 30
				}
				track := Rect{sx, y + 22, swTrack, 8}
				relItems = append(relItems, guiItem{
					Kind: itemSetting, Rect: sr, Module: mod.Name, Setting: s, Value: val, Slider: track,
				})
				relHits = append(relHits, Hit{
					Rect: Rect{sx - 6, y + 12, swTrack + 12, 24}, Kind: HitSettingSlider,
					Module: mod.Name, Key: s.Key, Min: s.Min, Max: s.Max, Step: s.Step,
				})
				y += 38
			default: // string
				sr := Rect{rightX, y, rightW, 28}
				relItems = append(relItems, guiItem{
					Kind: itemSetting, Rect: sr, Module: mod.Name, Setting: s, Value: val,
				})
				y += 28
			}
		}
		y += 6
	}
	layout.ContentH = y + 6
	maxScroll := layout.ContentH - layout.ViewH
	if maxScroll < 0 {
		maxScroll = 0
	}
	if gui.Scroll > maxScroll {
		gui.Scroll = maxScroll
	}
	if gui.Scroll < 0 {
		gui.Scroll = 0
	}
	scroll := gui.Scroll

	// Translate, clip to the scroll viewport and append hits.
	for _, it := range relItems {
		r := it.Rect
		r.Y = viewTop + r.Y - scroll
		if r.Bottom() <= viewTop || r.Y >= viewBot {
			continue
		}
		clip := r
		if clip.Y < viewTop {
			clip.H -= viewTop - clip.Y
			clip.Y = viewTop
		}
		if clip.Bottom() > viewBot {
			clip.H = viewBot - clip.Y
		}
		it.Rect = clip
		// Translate the sub-rectangles.
		it.Toggle = shiftRect(it.Toggle, viewTop-scroll, viewTop, viewBot)
		it.ValueBox = shiftRect(it.ValueBox, viewTop-scroll, viewTop, viewBot)
		it.Slider = shiftRect(it.Slider, viewTop-scroll, viewTop, viewBot)
		layout.Items = append(layout.Items, it)
	}
	for _, h := range relHits {
		hr := h.Rect
		hr.Y = viewTop + hr.Y - scroll
		if hr.Bottom() <= viewTop || hr.Y >= viewBot {
			continue
		}
		if hr.Y < viewTop {
			hr.H -= viewTop - hr.Y
			hr.Y = viewTop
		}
		if hr.Bottom() > viewBot {
			hr.H = viewBot - hr.Y
		}
		h.Rect = hr
		layout.Hits = append(layout.Hits, h)
	}
	return layout
}

// shiftRect translates a sub-rectangle by dy (viewTop-scroll); zero rects stay
// zero. The result is clipped to the viewport [top, bot].
func shiftRect(r Rect, dy, top, bot float32) Rect {
	if r.W <= 0 || r.H <= 0 {
		return Rect{}
	}
	r.Y += dy
	if r.Y < top {
		r.H -= top - r.Y
		r.Y = top
	}
	if r.Bottom() > bot {
		r.H = bot - r.Y
	}
	if r.H < 0 {
		r.H = 0
	}
	return r
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// guiCategoryOrder is the sidebar category order of the ClickGUI.
var guiCategoryOrder = []string{"Combat", "Motion", "Visual", "HUD", "Misc", "Chat", "Debug"}

func guiCategories(list []modules.Info) []string {
	present := map[string]bool{}
	for _, it := range list {
		present[it.Category] = true
	}
	out := make([]string, 0, len(present))
	for _, c := range guiCategoryOrder {
		if present[c] {
			out = append(out, c)
			delete(present, c)
		}
	}
	rest := make([]string, 0, len(present))
	for c := range present {
		rest = append(rest, c)
	}
	sort.Strings(rest)
	return append(out, rest...)
}

func modulesInCategory(list []modules.Info, cat string) []modules.Info {
	out := make([]modules.Info, 0, 8)
	for _, it := range list {
		if it.Category == cat {
			out = append(out, it)
		}
	}
	return out
}

// HitAt returns the top-most hit under (x, y), or nil.
func (l *GUILayout) HitAt(x, y float32) *Hit {
	if l == nil {
		return nil
	}
	for i := len(l.Hits) - 1; i >= 0; i-- {
		if l.Hits[i].Rect.Contains(x, y) {
			h := l.Hits[i]
			return &h
		}
	}
	return nil
}

// ApplyHit performs the action of a click (or slider drag at x) and reports
// whether anything changed. Slider hits use x to compute the new value.
func ApplyHit(mm *modules.Manager, gui *GUIState, hit *Hit, x float32) bool {
	if mm == nil || gui == nil || hit == nil {
		return false
	}
	switch hit.Kind {
	case HitCategory:
		if gui.Category != hit.Category {
			gui.Category = hit.Category
			gui.Expanded = ""
			gui.Scroll = 0
			return true
		}
	case HitModuleExpand:
		if gui.Expanded == hit.Module {
			gui.Expanded = ""
		} else {
			gui.Expanded = hit.Module
		}
		return true
	case HitModuleToggle:
		_, _ = mm.Toggle(hit.Module)
		return true
	case HitSettingBool:
		info, ok := mm.Info(hit.Module)
		if !ok {
			return false
		}
		cur, _ := info.Values[hit.Key].(bool)
		_, err := mm.SetValue(hit.Module, hit.Key, !cur)
		return err == nil
	case HitSettingEnum:
		info, ok := mm.Info(hit.Module)
		if !ok {
			return false
		}
		var setting modules.Setting
		found := false
		for _, s := range info.Settings {
			if s.Key == hit.Key {
				setting, found = s, true
				break
			}
		}
		if !found || len(setting.Options) == 0 {
			return false
		}
		cur, _ := info.Values[hit.Key].(string)
		idx := 0
		for i, o := range setting.Options {
			if o == cur {
				idx = i + 1
				break
			}
		}
		next := setting.Options[idx%len(setting.Options)]
		_, err := mm.SetValue(hit.Module, hit.Key, next)
		return err == nil
	case HitSettingSlider:
		if hit.Rect.W <= 0 || hit.Max <= hit.Min {
			return false
		}
		frac := (x - hit.Rect.X) / hit.Rect.W
		if frac < 0 {
			frac = 0
		}
		if frac > 1 {
			frac = 1
		}
		val := hit.Min + float64(frac)*(hit.Max-hit.Min)
		if hit.Step > 0 {
			n := math.Round((val - hit.Min) / hit.Step)
			val = hit.Min + n*hit.Step
		}
		if val < hit.Min {
			val = hit.Min
		}
		if val > hit.Max {
			val = hit.Max
		}
		if info, ok := mm.Info(hit.Module); ok {
			for _, s := range info.Settings {
				if s.Key != hit.Key {
					continue
				}
				var v any = val
				if s.Type == modules.TypeInt {
					v = int(math.Round(val))
				}
				_, err := mm.SetValue(hit.Module, hit.Key, v)
				return err == nil
			}
		}
	}
	return false
}

// ScrollGUI moves the module list by delta pixels (mouse wheel).
func ScrollGUI(gui *GUIState, delta float32) {
	if gui == nil {
		return
	}
	gui.Scroll += delta
	if gui.Scroll < 0 {
		gui.Scroll = 0
	}
}

// DrawGUI draws the ClickGUI panel from its layout.
func DrawGUI(r *Renderer, layout *GUILayout, gui *GUIState) {
	if layout == nil || gui == nil {
		return
	}
	p := layout.Panel
	// Drop shadow and panel body.
	r.FillRect(p.X+6, p.Y+6, p.W, p.H, colShadow)
	r.FillRect(p.X, p.Y, p.W, p.H, colBG)
	r.StrokeRect(p.X, p.Y, p.W, p.H, 1, colBorder)
	// Header.
	r.FillRect(p.X, p.Y, 4, layout.HeaderH-1, colAccent)
	r.Text(int(p.X+16), int(p.Y+11), "kaxiom", 19, true, colAccent)
	kw, _ := r.Measure("kaxiom", 19, true)
	r.Text(int(p.X+16)+kw+10, int(p.Y+15), "ClickGUI", 14, false, colText)
	closeHint := "RShift close"
	cw, _ := r.Measure(closeHint, 12, false)
	r.Text(int(p.Right())-cw-14, int(p.Y+16), closeHint, 12, false, colDim)
	r.FillRect(p.X, p.Y+layout.HeaderH-1, p.W, 1, colBorder)
	// Sidebar background.
	r.FillRect(p.X+1, p.Y+layout.HeaderH, layout.Sidebar-1, p.H-layout.HeaderH-1, RGBA{18, 17, 16, 170})

	for _, it := range layout.Items {
		switch it.Kind {
		case itemCategory:
			if it.Active {
				r.FillRect(it.Rect.X, it.Rect.Y, it.Rect.W, it.Rect.H, colAccent)
				r.Text(int(it.Rect.X+12), int(it.Rect.Y+4), it.Category, 14, true, colBlack)
			} else {
				hover := gui.MouseIn && it.Rect.Contains(gui.MouseX, gui.MouseY)
				if hover {
					r.FillRect(it.Rect.X, it.Rect.Y, it.Rect.W, it.Rect.H, colPanel)
				}
				r.Text(int(it.Rect.X+12), int(it.Rect.Y+4), it.Category, 14, false, colDim)
			}
		case itemModule:
			hover := gui.MouseIn && it.Rect.Contains(gui.MouseX, gui.MouseY)
			if it.Selected {
				r.FillRect(it.Rect.X, it.Rect.Y, it.Rect.W, it.Rect.H, colPanel)
				r.FillRect(it.Rect.X, it.Rect.Y, 3, it.Rect.H, colAccent)
			} else if hover {
				r.FillRect(it.Rect.X, it.Rect.Y, it.Rect.W, it.Rect.H, RGBA{49, 47, 43, 200})
			}
			nameCol := colDim
			if it.Enabled {
				nameCol = colText
			}
			r.Text(int(it.Rect.X+12), int(it.Rect.Y+6), it.Name, 14, it.Enabled, nameCol)
			drawSwitch(r, it.Toggle, it.Enabled, colAccent)
		case itemSetting:
			hover := gui.MouseIn && it.Rect.Contains(gui.MouseX, gui.MouseY)
			if hover {
				r.FillRect(it.Rect.X, it.Rect.Y, it.Rect.W, it.Rect.H, RGBA{49, 47, 43, 110})
			}
			r.Text(int(it.Rect.X+24), int(it.Rect.Y+6), it.Setting.Label, 13, false, colDim)
			switch it.Setting.Type {
			case modules.TypeBool:
				on, _ := it.Value.(bool)
				drawSwitch(r, it.Toggle, on, colGreen)
			case modules.TypeEnum:
				val := modules.FormatValue(it.Value)
				if it.ValueBox.W > 0 {
					r.FillRect(it.ValueBox.X, it.ValueBox.Y, it.ValueBox.W, it.ValueBox.H, RGBA{49, 47, 43, 220})
					tw, _ := r.Measure(val, 13, true)
					r.Text(int(it.ValueBox.X+(it.ValueBox.W-float32(tw))/2), int(it.ValueBox.Y+4), val, 13, true, colAccent)
				}
			case modules.TypeFloat, modules.TypeInt:
				drawSlider(r, it, hover)
			default:
				val := modules.FormatValue(it.Value)
				tw, _ := r.Measure(val, 13, false)
				r.Text(int(it.Rect.Right())-tw-4, int(it.Rect.Y+6), val, 13, false, colFaint)
			}
		}
	}
	if layout.Empty {
		r.Text(int(layout.RightX+8), int(layout.ViewTop+12), "No modules in this category.", 14, false, colFaint)
	}
	// Footer hint.
	fy := int(p.Bottom() - 20)
	r.FillRect(p.X+1, p.Bottom()-26, p.W-2, 1, colBorder)
	r.Text(int(p.X+14), fy, "click module to expand  ·  switches toggle  ·  drag sliders / click values  ·  wheel scroll", 11, false, colFaint)
}

func drawSwitch(r *Renderer, rect Rect, on bool, onColor RGBA) {
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	track := colTrack
	if on {
		track = onColor
	}
	r.FillRect(rect.X, rect.Y, rect.W, rect.H, track)
	knob := rect.H - 4
	kx := rect.X + 2
	if on {
		kx = rect.Right() - knob - 2
	}
	r.FillRect(kx, rect.Y+2, knob, knob, colWhite)
}

func drawSlider(r *Renderer, it guiItem, hover bool) {
	s := it.Setting
	frac := 0.0
	val := 0.0
	switch n := it.Value.(type) {
	case float64:
		val = n
	case int:
		val = float64(n)
	case int64:
		val = float64(n)
	}
	if s.Max > s.Min {
		frac = (val - s.Min) / (s.Max - s.Min)
	}
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	tr := it.Slider
	if tr.W <= 0 {
		return
	}
	r.FillRect(tr.X, tr.Y, tr.W, tr.H, colTrack)
	r.FillRect(tr.X, tr.Y, float32(frac)*tr.W, tr.H, withAlpha(colAccent, 0.9))
	kx := tr.X + float32(frac)*tr.W - 3
	r.FillRect(kx, tr.Y-4, 6, tr.H+8, colWhite)
	if hover {
		r.StrokeRect(kx-1, tr.Y-5, 8, tr.H+10, 1, colAccent)
	}
	vtext := modules.FormatValue(it.Value)
	tw, _ := r.Measure(vtext, 13, true)
	r.Text(int(it.Rect.Right())-tw-4, int(it.Rect.Y+8), vtext, 13, true, colText)
}
