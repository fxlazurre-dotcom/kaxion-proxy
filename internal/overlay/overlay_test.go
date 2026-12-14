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

// fakeText is a headless TextDrawer that draws a solid block for every string,
// so tests can check that text (watermark, ArrayList rows, name tags) is drawn.
type fakeText struct{}

func (fakeText) Measure(text string, size int, bold bool) (int, int) {
	if size <= 0 {
		size = 14
	}
	return len([]rune(text))*size*3/5 + 1, size + 3
}

func (fakeText) Draw(pix []byte, stride, canvasW, canvasH, x, y int, text string, size int, bold bool, c RGBA, alpha float32) {
	w, h := fakeText{}.Measure(text, size, bold)
	for yy := y; yy < y+h; yy++ {
		if yy < 0 || yy >= canvasH {
			continue
		}
		for xx := x; xx < x+w; xx++ {
			if xx < 0 || xx >= canvasW {
				continue
			}
			i := yy*stride + xx*4
			// simple opaque-ish fill (BGRA)
			pix[i+0] = c.B
			pix[i+1] = c.G
			pix[i+2] = c.R
			pix[i+3] = 255
		}
	}
}

func testModules() *modules.Manager {
	mm := modules.NewManager()
	all.Register(mm)
	return mm
}

func alphaAt(pix []byte, w, x, y int) byte {
	if x < 0 || y < 0 || x >= w {
		return 0
	}
	i := (y*w+x)*4 + 3
	if i < 0 || i >= len(pix) {
		return 0
	}
	return pix[i]
}

func TestStoreInterpolation(t *testing.T) {
	s := NewStore()
	t0 := time.Unix(1000, 0)
	s.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0}, t0)
	if w := s.GetAt(t0); !w.HasLocal || w.Pos != (mgl32.Vec3{0, 64, 0}) {
		t.Fatalf("initial world = %+v", w)
	}
	// Next tick 50 ms later: moved +0.5 Z and turned 10°.
	t1 := t0.Add(50 * time.Millisecond)
	s.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0.5}, Yaw: 10, Pitch: 0}, t1)
	w := s.GetAt(t1)
	if math.Abs(float64(w.Pos.Z()-0.5)) > 1e-4 || math.Abs(float64(w.Yaw-10)) > 1e-4 {
		t.Fatalf("at curT: pos=%v yaw=%v", w.Pos, w.Yaw)
	}
	// Half a tick later: extrapolated halfway to the next tick.
	w = s.GetAt(t1.Add(25 * time.Millisecond))
	if math.Abs(float64(w.Pos.Z()-0.75)) > 1e-3 {
		t.Errorf("mid-tick Z = %v, want 0.75 (smooth between ticks)", w.Pos.Z())
	}
	if math.Abs(float64(w.Yaw-15)) > 1e-3 {
		t.Errorf("mid-tick yaw = %v, want 15", w.Yaw)
	}
	// Yaw wrap: extrapolating across the ±180° boundary must take the short
	// way round (10° → -175° is a +175° step; halfway past cur is -87.5°).
	t2 := t1.Add(50 * time.Millisecond)
	s.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 1.0}, Yaw: -175, Pitch: 0}, t2)
	w = s.GetAt(t2.Add(25 * time.Millisecond))
	if math.Abs(wrapDeg(float64(w.Yaw-(-87.5)))) > 1e-2 {
		t.Errorf("wrapped mid-tick yaw = %v, want -87.5", w.Yaw)
	}
	// Stream silence: no further samples, extrapolation must not run away.
	w = s.GetAt(t2.Add(2 * time.Second))
	if math.Abs(float64(w.Pos.Z()-1.0)) > 1e-4 || math.Abs(float64(w.Yaw-(-175))) > 1e-4 {
		t.Errorf("stale stream must hold current values, got pos=%v yaw=%v", w.Pos, w.Yaw)
	}
	// Stationary tick resets velocity: a sample with the same value after
	// ~one interval zeroes the extrapolation.
	t3 := t2.Add(50 * time.Millisecond)
	s.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 1.0}, Yaw: -175, Pitch: 0}, t3)
	w = s.GetAt(t3.Add(25 * time.Millisecond))
	if math.Abs(float64(w.Pos.Z()-1.0)) > 1e-4 || math.Abs(float64(w.Yaw-(-175))) > 1e-4 {
		t.Errorf("stationary sample should stop extrapolation, got pos=%v yaw=%v", w.Pos, w.Yaw)
	}

	// Near ±180°: turning 175° → -175° is +10°, half a tick later = -170°.
	wrapStore := NewStore()
	tw := time.Unix(2000, 0)
	wrapStore.SetAt(World{HasLocal: true, Yaw: 175}, tw)
	wrapStore.SetAt(World{HasLocal: true, Yaw: -175}, tw.Add(50*time.Millisecond))
	if wy := wrapStore.GetAt(tw.Add(75 * time.Millisecond)).Yaw; math.Abs(wrapDeg(float64(wy-(-170)))) > 1e-2 {
		t.Errorf("wrap crossing yaw = %v, want -170", wy)
	}

	// Entities are interpolated independently of the local player. Seq 2 at
	// +60 ms marks an entity that did not receive a new packet (only the local
	// player moved), so its velocity must be kept.
	now := t0.Add(time.Second)
	s.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Players: []modules.TrackedEntity{{RuntimeID: 7, Username: "A", Pos: mgl32.Vec3{0, 64, 5}, UpdateSeq: 1}}}, now)
	s.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Players: []modules.TrackedEntity{{RuntimeID: 7, Username: "A", Pos: mgl32.Vec3{1, 64, 5}, UpdateSeq: 2}}}, now.Add(50*time.Millisecond))
	s.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0.25}, Players: []modules.TrackedEntity{{RuntimeID: 7, Username: "A", Pos: mgl32.Vec3{1, 64, 5}, UpdateSeq: 2}}}, now.Add(60*time.Millisecond))
	w = s.GetAt(now.Add(75 * time.Millisecond)) // 25 ms after the entity's 50 ms tick
	if len(w.Players) != 1 {
		t.Fatalf("players = %v", w.Players)
	}
	if math.Abs(float64(w.Players[0].Pos.X()-1.5)) > 1e-3 {
		t.Errorf("entity mid-tick X = %v, want 1.5", w.Players[0].Pos.X())
	}
	if w.Players[0].Velocity.X() < 0.9 || w.Players[0].Velocity.X() > 1.1 {
		t.Errorf("entity velocity = %v, want ≈1 block/tick", w.Players[0].Velocity)
	}
	// A snapshot published for an entity packet must not be treated as a new
	// local tick: with the same LocalSeq the local velocity stays intact.
	seqStore := NewStore()
	base := time.Unix(3000, 0)
	seqStore.SetAt(World{HasLocal: true, LocalSeq: 1, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0}, base)
	seqStore.SetAt(World{HasLocal: true, LocalSeq: 2, Pos: mgl32.Vec3{0, 64, 0.5}, Yaw: 10}, base.Add(50*time.Millisecond))
	// Entity-only snapshot 35 ms later with the same local seq 2 (would have
	// wrongly zeroed the velocity with the old time heuristic).
	seqStore.SetAt(World{HasLocal: true, LocalSeq: 2, Pos: mgl32.Vec3{0, 64, 0.5}, Yaw: 10}, base.Add(85*time.Millisecond))
	if lw := seqStore.GetAt(base.Add(100 * time.Millisecond)); math.Abs(float64(lw.Pos.Z()-1.0)) > 1e-3 || math.Abs(float64(lw.Yaw-20)) > 1e-3 {
		t.Errorf("entity-only snapshot disturbed local smoothing: z=%v yaw=%v", lw.Pos.Z(), lw.Yaw)
	}
	// The next local tick (seq 3) with the same value means "stopped" and
	// zeroes the extrapolation.
	seqStore.SetAt(World{HasLocal: true, LocalSeq: 3, Pos: mgl32.Vec3{0, 64, 0.5}, Yaw: 10}, base.Add(100*time.Millisecond))
	if lw := seqStore.GetAt(base.Add(120 * time.Millisecond)); math.Abs(float64(lw.Pos.Z()-0.5)) > 1e-3 || math.Abs(float64(lw.Yaw-10)) > 1e-3 {
		t.Errorf("stopped local tick should hold: z=%v yaw=%v", lw.Pos.Z(), lw.Yaw)
	}

	// Sneaking / swimming camera eye offset is smoothed towards its target.
	eyeStore := NewStore()
	eyeStore.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}}, base)
	eyeStore.SetAt(World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Sneaking: true}, base.Add(50*time.Millisecond))
	if ew := eyeStore.GetAt(base.Add(50 * time.Millisecond)); ew.EyeOffset != 0 {
		t.Errorf("eye offset should start moving from 0, got %v", ew.EyeOffset)
	}
	if ew := eyeStore.GetAt(base.Add(100 * time.Millisecond)); math.Abs(float64(ew.EyeOffset-(-0.175))) > 1e-3 {
		t.Errorf("halfway eye offset = %v, want -0.175", ew.EyeOffset)
	}
	if ew := eyeStore.GetAt(base.Add(200 * time.Millisecond)); math.Abs(float64(ew.EyeOffset-(-0.35))) > 1e-3 {
		t.Errorf("final sneak eye offset = %v, want -0.35", ew.EyeOffset)
	}

	s.Clear()
	if w := s.Get(); w.HasLocal || len(w.Players) != 0 {
		t.Fatal("Clear must empty the store")
	}
}

func TestCameraProjectionAndFOV(t *testing.T) {
	w := World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0}
	cam := NewCamera(w, 800, 600, 60)
	sx, sy, depth, ok := cam.Project(mgl32.Vec3{0, 64, 10})
	if !ok || math.Abs(sx-400) > 0.01 || math.Abs(sy-300) > 0.01 || math.Abs(depth-10) > 0.01 {
		t.Fatalf("center projection = (%.2f, %.2f, %.2f, %v)", sx, sy, depth, ok)
	}
	// Point up appears above center.
	if _, upY, _, ok := cam.Project(mgl32.Vec3{0, 64 + 1, 10}); !ok || upY >= 300 {
		t.Errorf("point above camera should project above center, got y=%.2f", upY)
	}
	// Yaw 0 faces +Z; right on screen is -X.
	rx, _, _, ok := cam.Project(mgl32.Vec3{-1, 64, 10})
	if !ok || rx <= 400 {
		t.Errorf("point at -X should project right of center, got x=%.2f", rx)
	}
	// The ESP FOV drives the projection: a wider FOV pulls off-axis points
	// towards the centre.
	rx60 := rx
	rx90, _, _, _ := NewCamera(w, 800, 600, 90).Project(mgl32.Vec3{-1, 64, 10})
	if !(rx90 < rx60 && rx90 > 400) {
		t.Errorf("FOV 90 x=%.2f should be between centre 400 and FOV 60 x=%.2f", rx90, rx60)
	}
	// Behind / too far (projection far plane 128) is not projected.
	if _, _, _, ok := cam.Project(mgl32.Vec3{0, 64, -5}); ok {
		t.Error("point behind camera must not project")
	}
	if _, _, _, ok := cam.Project(mgl32.Vec3{0, 64, 200}); ok {
		t.Error("point beyond the 128 block far plane must not project")
	}

	// Looking east (yaw -90): forward is +X.
	w.Yaw = -90
	cam = NewCamera(w, 800, 600, 60)
	sx, sy, _, ok = cam.Project(mgl32.Vec3{10, 64, 0})
	if !ok || math.Abs(sx-400) > 0.01 || math.Abs(sy-300) > 0.01 {
		t.Errorf("east projection = (%.2f, %.2f, %v), want center", sx, sy, ok)
	}
}

func TestESPRendersModesAtProjectedBox(t *testing.T) {
	mm := testModules()
	mm.SetEnabled("ESP", true)
	world := World{
		HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0,
		Players: []modules.TrackedEntity{{RuntimeID: 7, Username: "Alex", IsPlayer: true, Pos: mgl32.Vec3{0, 64, 8}}},
	}
	pix := make([]byte, 800*600*4)
	r := NewRenderer(pix, 800, 600, fakeText{})
	r.Font = fakeText{}
	Frame(r, world, mm.List(), nil)

	// Expected box with FOV 60, 8 blocks ahead: feet sy ≈ 405, top sy ≈ 288,
	// near-side corners widen the box to x ≈ 380..420 (exact 8-corner projection).
	lit := func(x, y int) bool { return alphaAt(pix, 800, x, y) > 100 }
	foundLeft, foundRight := false, false
	for y := 295; y <= 360; y++ {
		for x := 370; x <= 430; x++ {
			if lit(x, y) {
				if x < 400 {
					foundLeft = true
				} else {
					foundRight = true
				}
			}
		}
	}
	if !foundLeft || !foundRight {
		t.Errorf("ESP box not drawn around the projected player (left=%v right=%v)", foundLeft, foundRight)
	}
	// Exact edges: the box's left edge is near x≈380 (near side of the 0.6 box
	// at z=7.7) and must be drawn there.
	if !lit(379, 340) && !lit(380, 340) && !lit(381, 340) {
		t.Errorf("ESP left edge not at the projected x≈380")
	}
	// Name tag is drawn above the box top (rounded dark plate + text).
	nameFound := false
	for y := 250; y < 292; y++ {
		for x := 360; x < 440; x++ {
			if lit(x, y) {
				nameFound = true
			}
		}
	}
	if !nameFound {
		t.Error("ESP name tag was not drawn above the box")
	}
	// No pixels far outside (the old wrong-FOV box would be misplaced).
	if alphaAt(pix, 800, 40, 40) != 0 {
		t.Error("unexpected ESP pixels in the top-left corner")
	}

	// FOV comes from the module setting: with FOV 90 the same off-axis player
	// is projected closer to the centre. Check a player at x=-2, z=8.
	off := World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0,
		Players: []modules.TrackedEntity{{RuntimeID: 8, Username: "Bob", IsPlayer: true, Pos: mgl32.Vec3{-2, 64, 8}}}}
	centerOfMass := func() float64 {
		pix = make([]byte, 800*600*4)
		r = NewRenderer(pix, 800, 600, fakeText{})
		Frame(r, off, mm.List(), nil)
		sum, n := 0, 0
		for y := 0; y < 600; y++ {
			for x := 401; x < 800; x++ { // right half only (player is right of centre)
				if alphaAt(pix, 800, x, y) > 100 {
					sum += x
					n++
				}
			}
		}
		if n == 0 {
			return -1
		}
		return float64(sum) / float64(n)
	}
	mm.SetValue("ESP", "name_tags", false)
	mm.SetValue("ESP", "fov", 60.0)
	c60 := centerOfMass()
	mm.SetValue("ESP", "fov", 100.0)
	c100 := centerOfMass()
	if c60 < 400 || c100 < 400 || !(c100 < c60) {
		t.Errorf("FOV setting must control projection: fov60 center=%.1f fov100 center=%.1f (want 400 < fov100 < fov60)", c60, c100)
	}

	// Every classic mode draws something, and None draws nothing (no tracers/tags).
	for _, mode := range []string{"Brackets", "RoundBox", "Glow"} {
		mm.SetValue("ESP", "mode", mode)
		pix = make([]byte, 800*600*4)
		r = NewRenderer(pix, 800, 600, nil)
		Frame(r, world, mm.List(), nil)
		any := false
		for i := 3; i < len(pix); i += 4 {
			if pix[i] > 20 {
				any = true
				break
			}
		}
		if !any {
			t.Errorf("ESP mode %s drew nothing", mode)
		}
	}
	mm.SetValue("ESP", "mode", "None")
	mm.SetValue("ESP", "name_tags", true) // name tags still draw in None mode
	pix = make([]byte, 800*600*4)
	r = NewRenderer(pix, 800, 600, fakeText{})
	Frame(r, world, mm.List(), nil)
	boxFound := false
	for y := 300; y < 370; y++ {
		for x := 380; x < 420; x++ {
			// the name tag is above y<292, so anything in the box band means a box was drawn
			if alphaAt(pix, 800, x, y) > 100 {
				boxFound = true
			}
		}
	}
	if boxFound {
		t.Error("ESP mode None must not draw boxes")
	}
}

func TestESPTracersMovePredictionAndColors(t *testing.T) {
	mm := testModules()
	mm.SetEnabled("ESP", true)
	mm.SetValue("ESP", "name_tags", false)
	mm.SetValue("ESP", "mode", "None")
	mm.SetValue("ESP", "tracers", true)
	mm.SetValue("ESP", "tracer_position", "Bottom")
	world := World{HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0,
		Players: []modules.TrackedEntity{{RuntimeID: 7, Username: "Alex", IsPlayer: true, Pos: mgl32.Vec3{0, 64, 8}}}}
	pix := make([]byte, 800*600*4)
	Frame(NewRenderer(pix, 800, 600, nil), world, mm.List(), nil)
	// Tracer goes from bottom-centre (400, 599) towards the box centre (400, ~327).
	if alphaAt(pix, 800, 400, 590) == 0 {
		t.Error("bottom tracer not drawn at bottom-centre")
	}
	if alphaAt(pix, 800, 400, 100) != 0 {
		t.Error("bottom tracer must not draw in the top half")
	}
	mm.SetValue("ESP", "mode", "Brackets")
	mm.SetValue("ESP", "tracers", false)
	mm.SetValue("ESP", "move_prediction", true)
	world.Players[0].Velocity = mgl32.Vec3{0.3, 0, 0}
	pix = make([]byte, 800*600*4)
	Frame(NewRenderer(pix, 800, 600, nil), world, mm.List(), nil)
	// Prediction line goes from the box centre rightwards; some pixels right of
	// the box (x > 420) must be lit.
	right := false
	for y := 300; y < 360; y++ {
		for x := 420; x < 460; x++ {
			if alphaAt(pix, 800, x, y) > 100 {
				right = true
			}
		}
	}
	if !right {
		t.Error("move prediction line/circle not drawn to the right of the box")
	}

	// Rainbow changes the colour over time; Custom uses the hex colour.
	custom := parseColor("#FF0000")
	red := RGBA{255, 0, 0, 255}
	if custom != red {
		t.Errorf("parseColor(#FF0000) = %+v", custom)
	}
	if parseColor("#B2000000") != (RGBA{0, 0, 0, 178}) {
		t.Errorf("parseColor(#B2000000) = %+v", parseColor("#B2000000"))
	}
	if parseColor("garbage") != colAccent {
		t.Error("invalid colour should fall back to accent")
	}
}

func TestHUDModulesSeparate(t *testing.T) {
	mm := testModules()
	// The three HUD elements are separate modules.
	for _, name := range []string{"Watermark", "ArrayList", "Coordinates"} {
		info, ok := mm.Info(name)
		if !ok || info.Category != "HUD" {
			t.Fatalf("module %s missing or wrong category: %+v", name, info)
		}
	}
	if _, ok := mm.Info("HUD"); ok {
		t.Error("the old combined HUD module must be gone")
	}
	if _, ok := mm.Info("NameTags"); ok {
		t.Error("NameTags is now part of ESP and must not exist as a separate module")
	}
	world := World{HasLocal: true, Pos: mgl32.Vec3{1, 64, -2}, Yaw: 90, Pitch: 10, Players: nil}
	pix := make([]byte, 800*600*4)

	// Watermark only: pixels around (21,21).
	mm.SetEnabled("Watermark", true)
	Frame(NewRenderer(pix, 800, 600, fakeText{}), world, mm.List(), nil)
	if alphaAt(pix, 800, 25, 25) == 0 {
		t.Error("Watermark not drawn at pos_x/pos_y")
	}
	if alphaAt(pix, 800, 780, 25) != 0 || alphaAt(pix, 800, 25, 570) != 0 {
		t.Error("other HUD elements should not draw while their modules are off")
	}
	// Move watermark with pos_x/pos_y.
	mm.SetValue("Watermark", "pos_x", 300)
	mm.SetValue("Watermark", "pos_y", 100)
	pix = make([]byte, 800*600*4)
	Frame(NewRenderer(pix, 800, 600, fakeText{}), world, mm.List(), nil)
	if alphaAt(pix, 800, 310, 105) == 0 || alphaAt(pix, 800, 30, 25) != 0 {
		t.Error("Watermark position settings not honored")
	}
	mm.SetEnabled("Watermark", false)

	// ArrayList only: enabled modules listed top-right (Watermark/ESP not enabled).
	mm.SetEnabled("ArrayList", true)
	mm.SetEnabled("Speed", true)
	mm.SetEnabled("AimAssist", true)
	pix = make([]byte, 800*600*4)
	anim := NewAnimState()
	// two frames so the entrance animation finishes
	Frame(NewRenderer(pix, 800, 600, fakeText{}), world, mm.List(), anim)
	time.Sleep(5 * time.Millisecond)
	mm.SetValue("ArrayList", "animations", false)
	pix = make([]byte, 800*600*4)
	Frame(NewRenderer(pix, 800, 600, fakeText{}), world, mm.List(), anim)
	if alphaAt(pix, 800, 770, 25) == 0 {
		t.Error("ArrayList rows not drawn at top-right")
	}
	if alphaAt(pix, 800, 25, 570) != 0 {
		t.Error("Coordinates should not draw while off")
	}
	// Position Bottom Left puts the rows bottom-left.
	mm.SetValue("ArrayList", "position", "Bottom Left")
	pix = make([]byte, 800*600*4)
	Frame(NewRenderer(pix, 800, 600, fakeText{}), world, mm.List(), anim)
	if alphaAt(pix, 800, 30, 570) == 0 {
		t.Error("ArrayList Bottom Left not drawn bottom-left")
	}
	mm.SetEnabled("ArrayList", false)

	// Coordinates only: bottom-left plate.
	mm.SetEnabled("Coordinates", true)
	pix = make([]byte, 800*600*4)
	Frame(NewRenderer(pix, 800, 600, fakeText{}), world, mm.List(), anim)
	if alphaAt(pix, 800, 25, 580) == 0 {
		t.Error("Coordinates not drawn bottom-left")
	}
	// No local player → no ESP/HUD pixels at all.
	mm.SetEnabled("Watermark", true)
	pix = make([]byte, 800*600*4)
	Frame(NewRenderer(pix, 800, 600, fakeText{}), World{}, mm.List(), anim)
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 0 {
			t.Fatal("empty world must render nothing")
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
	if w2, _ := td.Measure("W", 14, true); w2 <= 0 || w2 >= w {
		t.Errorf("Measure(\"W\") = %d, expected between 1 and %d", w2, w)
	}
}

// TestServiceSmoke exercises the real Windows overlay thread: window creation,
// GDI text, DIB rendering, the enable/disable cycle and shutdown. Rendering
// itself stays hidden while Minecraft is not the foreground window. On other
// platforms the service is a no-op.
func TestServiceSmoke(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only overlay")
	}
	mm := testModules()
	for _, name := range []string{"ESP", "Watermark", "ArrayList", "Coordinates"} {
		if !mm.SetEnabled(name, true) {
			t.Fatalf("%s not registered", name)
		}
	}
	world := NewStore()
	world.Set(World{
		HasLocal: true, Pos: mgl32.Vec3{0, 64, 0}, Yaw: 0, Pitch: 0,
		Players: []modules.TrackedEntity{{RuntimeID: 7, Username: "Alex", IsPlayer: true, Pos: mgl32.Vec3{0, 64, 8}}},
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
