package overlay

import (
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"kaxiom/internal/modules"
	"kaxiom/internal/modules/impl/all"
)

func testModules() *modules.Manager {
	mm := modules.NewManager()
	all.Register(mm)
	return mm
}

func TestStoreRoundTrip(t *testing.T) {
	s := NewStore()
	if w := s.Get(); w.HasLocal {
		t.Fatal("new store must be empty")
	}
	s.Set(World{HasLocal: true, Pos: mgl32.Vec3{1, 2, 3}, Yaw: 45})
	w := s.Get()
	if !w.HasLocal || w.Pos != (mgl32.Vec3{1, 2, 3}) || w.Yaw != 45 {
		t.Fatalf("unexpected world: %+v", w)
	}
	s.Clear()
	if s.Get().HasLocal {
		t.Fatal("Clear must empty the store")
	}
}

func TestCameraProjection(t *testing.T) {
	w := World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0}
	cam := NewCamera(w, 800, 600)
	// Straight ahead at eye height → screen center.
	sx, sy, depth, ok := cam.Project(mgl32.Vec3{0, 64 + eyeHeight, 10})
	if !ok || math.Abs(sx-400) > 0.01 || math.Abs(sy-300) > 0.01 || math.Abs(depth-10) > 0.01 {
		t.Fatalf("center projection = (%.2f, %.2f, %.2f, %v), want (400, 300, 10, true)", sx, sy, depth, ok)
	}
	// Above the camera → smaller screen y (up).
	_, upY, _, ok := cam.Project(mgl32.Vec3{0, 64 + eyeHeight + 1, 10})
	if !ok || upY >= 300 {
		t.Errorf("point above camera should project above center, got y=%.2f", upY)
	}
	// Yaw 0 faces +Z; right on screen is -X.
	rx, _, _, ok := cam.Project(mgl32.Vec3{-1, 64 + eyeHeight, 10})
	if !ok || rx <= 400 {
		t.Errorf("point at -X should project right of center, got x=%.2f", rx)
	}
	// Behind the camera is not projected.
	if _, _, _, ok := cam.Project(mgl32.Vec3{0, 64 + eyeHeight, -5}); ok {
		t.Error("point behind camera must not project")
	}

	// Looking east (yaw -90): forward is +X.
	w.Yaw = -90
	cam = NewCamera(w, 800, 600)
	sx, sy, _, ok = cam.Project(mgl32.Vec3{10, 64 + eyeHeight, 0})
	if !ok || math.Abs(sx-400) > 0.01 || math.Abs(sy-300) > 0.01 {
		t.Errorf("east projection = (%.2f, %.2f, %v), want center", sx, sy, ok)
	}
}

func TestFrameDrawsESPAndHUD(t *testing.T) {
	mm := testModules()
	if !mm.SetEnabled("ESP", true) || !mm.SetEnabled("HUD", true) {
		t.Fatal("ESP/HUD not registered")
	}
	world := World{
		HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0,
		Players: []modules.TrackedEntity{{RuntimeID: 7, Username: "Alex", Pos: mgl32.Vec3{0, 64, 8}}},
	}
	pix := make([]byte, 800*600*4)
	r := NewRenderer(pix, 800, 600, nil)
	layout := Frame(r, world, mm.List(), &GUIState{Open: false})
	if layout != nil {
		t.Fatal("closed GUI must return no layout")
	}
	// Alpha at the center (ESP box edges around the player straight ahead).
	alphaAt := func(x, y int) byte { return pix[(y*800+x)*4+3] }
	found := false
	for y := 200; y < 400 && !found; y++ {
		for x := 380; x < 420; x++ {
			if alphaAt(x, y) > 200 {
				found = true
				break
			}
		}
	}
	if !found {
		t.Error("ESP box was not drawn around the player in front")
	}
	// HUD watermark top-left.
	hudFound := false
	for y := 10; y < 60 && !hudFound; y++ {
		for x := 10; x < 200; x++ {
			if alphaAt(x, y) > 100 {
				hudFound = true
				break
			}
		}
	}
	if !hudFound {
		t.Error("HUD watermark was not drawn")
	}

	// Disabled modules draw nothing.
	mm.SetEnabled("ESP", false)
	mm.SetEnabled("HUD", false)
	Frame(r, world, mm.List(), &GUIState{Open: false})
	for i, b := range pix {
		if b != 0 && i%4 == 3 {
			t.Fatalf("overlay drew pixels with all visual modules disabled (pixel %d)", i/4)
		}
	}

	// ESP FOV filter: a player behind the camera is skipped.
	mm.SetEnabled("ESP", true)
	behind := World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0,
		Players: []modules.TrackedEntity{{RuntimeID: 8, Username: "Behind", Pos: mgl32.Vec3{0, 64, -8}}}}
	Frame(r, behind, mm.List(), &GUIState{Open: false})
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 0 {
			t.Fatal("player behind the camera must not be drawn by ESP")
		}
	}
}

// TestGDITextRenders checks that the GDI text path actually produces pixels
// (and that Measure reports a sensible size).
func TestGDITextRenders(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only GDI text")
	}
	td := newGDIText()
	if td == nil || td.dc == 0 {
		t.Skip("no GDI device context available")
	}
	defer td.close()
	w, h := td.Measure("Alex 8.0m", 14, true)
	if w < 20 || h < 8 {
		t.Fatalf("Measure = %dx%d, want a readable size", w, h)
	}
	pix := make([]byte, 240*48*4)
	r := NewRenderer(pix, 240, 48, td)
	r.Text(4, 4, "Alex 8.0m", 14, true, colWhite)
	lit := 0
	for i := 3; i < len(pix); i += 4 {
		if pix[i] > 32 {
			lit++
		}
	}
	if lit < 30 {
		t.Fatalf("GDI text produced only %d lit pixels", lit)
	}
	// Two different strings must not measure identically by accident.
	if w2, _ := td.Measure("W", 14, true); w2 <= 0 || w2 >= w {
		t.Errorf("Measure(\"W\") = %d, expected between 1 and %d", w2, w)
	}
}

// TestServiceSmoke exercises the real Windows overlay thread: window creation,
// GDI text, DIB rendering, UpdateLayeredWindow, the enable/disable cycle and
// shutdown. On other platforms the service is a no-op.
func TestServiceSmoke(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only overlay")
	}
	mm := testModules()
	for _, name := range []string{"ESP", "NameTags", "HUD"} {
		if !mm.SetEnabled(name, true) {
			t.Fatalf("%s not registered", name)
		}
	}
	world := NewStore()
	world.Set(World{
		HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0,
		Players: []modules.TrackedEntity{{RuntimeID: 7, Username: "Alex", Pos: mgl32.Vec3{0, 64, 8}}},
	})
	var logs []string
	svc := NewService(mm, world, func(level, format string, args ...any) {
		logs = append(logs, format)
	})
	if svc.Enabled() {
		t.Fatal("service must start disabled")
	}
	svc.SetEnabled(true)
	if !svc.Enabled() {
		t.Fatal("service must be enabled after SetEnabled(true)")
	}
	time.Sleep(120 * time.Millisecond)
	svc.SetEnabled(false)
	if svc.Enabled() {
		t.Fatal("service must be disabled after SetEnabled(false)")
	}
	svc.Close()
	svc.Close() // idempotent
}

func TestGUILayoutAndInteractions(t *testing.T) {
	mm := testModules()
	list := mm.List()
	gui := &GUIState{Open: true, Category: "Combat"}
	layout := BuildLayout(list, gui, 1280, 720)
	if layout.Panel.W <= 0 || layout.Panel.H <= 0 {
		t.Fatalf("bad panel rect: %+v", layout.Panel)
	}
	findHit := func(kind HitKind, module, key string) *Hit {
		t.Helper()
		for i := range layout.Hits {
			h := &layout.Hits[i]
			if h.Kind == kind && (module == "" || h.Module == module) && (key == "" || h.Key == key) {
				return h
			}
		}
		t.Fatalf("hit kind=%d module=%q key=%q not found in %d hits", kind, module, key, len(layout.Hits))
		return nil
	}

	// Category switching: click "Visual", then back to "Combat".
	vis := findHit(HitCategory, "", "")
	for i := range layout.Hits {
		if layout.Hits[i].Kind == HitCategory && layout.Hits[i].Category == "Visual" {
			vis = &layout.Hits[i]
		}
	}
	ApplyHit(mm, gui, vis, vis.Rect.X+2)
	if gui.Category != "Visual" {
		t.Fatalf("category after click = %q, want Visual", gui.Category)
	}
	layout = BuildLayout(list, gui, 1280, 720)
	for i := range layout.Hits {
		if layout.Hits[i].Kind == HitCategory && layout.Hits[i].Category == "Combat" {
			h := layout.Hits[i]
			ApplyHit(mm, gui, &h, h.Rect.X+2)
		}
	}
	if gui.Category != "Combat" {
		t.Fatalf("category after click = %q, want Combat", gui.Category)
	}
	layout = BuildLayout(list, gui, 1280, 720)

	// Toggle a module with its switch.
	toggle := findHit(HitModuleToggle, "Velocity", "")
	if mm.Enabled("Velocity") {
		t.Fatal("Velocity should start disabled")
	}
	if !ApplyHit(mm, gui, toggle, toggle.Rect.X+1) || !mm.Enabled("Velocity") {
		t.Fatal("clicking the switch must enable Velocity")
	}
	layout = BuildLayout(list, gui, 1280, 720)
	toggle = findHit(HitModuleToggle, "Velocity", "")
	ApplyHit(mm, gui, toggle, toggle.Rect.X+1)
	if mm.Enabled("Velocity") {
		t.Fatal("second click must disable Velocity")
	}

	// Expand AimAssist to show its settings.
	layout = BuildLayout(list, gui, 1280, 720)
	findHit(HitModuleExpand, "AimAssist", "")
	for i := range layout.Hits {
		h := layout.Hits[i]
		if h.Kind == HitModuleExpand && h.Module == "AimAssist" {
			ApplyHit(mm, gui, &h, h.Rect.X+2)
		}
	}
	if gui.Expanded != "AimAssist" {
		t.Fatalf("expanded = %q, want AimAssist", gui.Expanded)
	}
	layout = BuildLayout(list, gui, 1280, 720)

	// Enum cycles on click: Silent → Camera → Silent.
	enum := findHit(HitSettingEnum, "AimAssist", "mode")
	if got := mm.Value("AimAssist", "mode"); got != "Silent" {
		t.Fatalf("mode starts as %v", got)
	}
	ApplyHit(mm, gui, enum, enum.Rect.X+2)
	if got := mm.Value("AimAssist", "mode"); got != "Camera" {
		t.Fatalf("mode after click = %v, want Camera", got)
	}
	ApplyHit(mm, gui, enum, enum.Rect.X+2)
	if got := mm.Value("AimAssist", "mode"); got != "Silent" {
		t.Fatalf("mode after second click = %v, want Silent", got)
	}

	// Bool switch.
	bh := findHit(HitSettingBool, "AimAssist", "smooth_motion")
	if mm.Value("AimAssist", "smooth_motion") != true {
		t.Fatal("smooth_motion default should be true")
	}
	ApplyHit(mm, gui, bh, bh.Rect.X+2)
	if mm.Value("AimAssist", "smooth_motion") != false {
		t.Fatal("bool switch must flip smooth_motion")
	}

	// Slider: clicking the middle of the track sets Range to the midpoint.
	sl := findHit(HitSettingSlider, "AimAssist", "range")
	ApplyHit(mm, gui, &Hit{Rect: sl.Rect, Kind: HitSettingSlider, Module: "AimAssist", Key: "range", Min: 2, Max: 32, Step: 0.5}, sl.Rect.X+sl.Rect.W/2)
	got := mm.Value("AimAssist", "range").(float64)
	if math.Abs(got-17) > 0.51 {
		t.Errorf("range at track middle = %v, want ≈17", got)
	}
	// Clicking the left edge clamps to Min.
	ApplyHit(mm, gui, &Hit{Rect: sl.Rect, Kind: HitSettingSlider, Module: "AimAssist", Key: "range", Min: 2, Max: 32, Step: 0.5}, sl.Rect.X-50)
	if got := mm.Value("AimAssist", "range"); got != 2.0 {
		t.Errorf("range at left edge = %v, want 2", got)
	}

	// HitAt finds the top-most hit and misses outside.
	if h := layout.HitAt(enum.Rect.X+2, enum.Rect.Y+2); h == nil || h.Kind != HitSettingEnum || h.Key != "mode" {
		t.Errorf("HitAt enum = %+v", h)
	}
	if h := layout.HitAt(layout.Panel.X-5, layout.Panel.Y-5); h != nil {
		t.Errorf("HitAt outside panel = %+v, want nil", h)
	}

	// Drawing the open GUI fills the panel pixels and returns the layout.
	pix := make([]byte, 1280*720*4)
	r := NewRenderer(pix, 1280, 720, nil)
	gotLayout := Frame(r, World{}, mm.List(), gui)
	if gotLayout == nil {
		t.Fatal("open GUI must return its layout")
	}
	cx, cy := int(layout.Panel.X+layout.Panel.W/2), int(layout.Panel.Y+layout.Panel.H/2)
	if pix[(cy*1280+cx)*4+3] < 200 {
		t.Error("GUI panel center is not opaque")
	}

	// Scrolling changes Scroll but clamps at 0.
	gui.Scroll = 0
	ScrollGUI(gui, -30)
	if gui.Scroll != 0 {
		t.Errorf("scroll must clamp at 0, got %v", gui.Scroll)
	}
	ScrollGUI(gui, 100)
	if gui.Scroll != 100 {
		t.Errorf("scroll = %v, want 100", gui.Scroll)
	}
	// A tiny screen still produces a usable layout.
	small := BuildLayout(list, &GUIState{Open: true, Category: "Combat"}, 360, 260)
	if small.Panel.W <= 0 || small.Panel.H <= 0 || len(small.Hits) == 0 {
		t.Errorf("small layout invalid: %+v", small)
	}
}
