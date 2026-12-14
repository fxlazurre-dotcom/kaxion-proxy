package control

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// ---------------------------------------------------------------------------
// Config forms: module list → module screen → setting popup
// ---------------------------------------------------------------------------

type menuForm struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Buttons []struct {
		Text string `json:"text"`
	} `json:"buttons"`
}

type settingForm struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Content []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Min     float64
		Max     float64
		Step    float64
		Default any      `json:"default"`
		Options []string `json:"options"`
	} `json:"content"`
}

func (f menuForm) buttonTexts() []string {
	out := make([]string, len(f.Buttons))
	for i, b := range f.Buttons {
		out[i] = b.Text
	}
	return out
}

func lastForm(t *testing.T, env *cmdEnv) *packet.ModalFormRequest {
	t.Helper()
	for i := len(env.toClient) - 1; i >= 0; i-- {
		if req, ok := env.toClient[i].(*packet.ModalFormRequest); ok {
			if req.FormID != configFormID {
				t.Fatalf("form has foreign ID %d", req.FormID)
			}
			return req
		}
	}
	t.Fatalf("no ModalFormRequest was sent to the client (%d packets)", len(env.toClient))
	return nil
}

func formCount(env *cmdEnv) int {
	n := 0
	for _, pk := range env.toClient {
		if _, ok := pk.(*packet.ModalFormRequest); ok {
			n++
		}
	}
	return n
}

func parseMenu(t *testing.T, req *packet.ModalFormRequest) menuForm {
	t.Helper()
	var f menuForm
	if err := json.Unmarshal(req.FormData, &f); err != nil {
		t.Fatalf("menu form JSON: %v (%s)", err, req.FormData)
	}
	if f.Type != "form" {
		t.Fatalf("expected a menu form (type \"form\"), got %q: %s", f.Type, req.FormData)
	}
	return f
}

func parseSettingForm(t *testing.T, req *packet.ModalFormRequest) settingForm {
	t.Helper()
	var f settingForm
	if err := json.Unmarshal(req.FormData, &f); err != nil {
		t.Fatalf("setting form JSON: %v (%s)", err, req.FormData)
	}
	if f.Type != "custom_form" {
		t.Fatalf("expected custom_form, got %q", f.Type)
	}
	return f
}

// buttonIndex finds the first button whose label contains substr.
func buttonIndex(t *testing.T, f menuForm, substr string) int {
	t.Helper()
	for i, b := range f.Buttons {
		if strings.Contains(b.Text, substr) {
			return i
		}
	}
	t.Fatalf("no button containing %q in %q", substr, f.buttonTexts())
	return -1
}

func formResponse(payload string) *packet.ModalFormResponse {
	return &packet.ModalFormResponse{FormID: configFormID, ResponseData: protocol.Option([]byte(payload))}
}

func nullResponse() *packet.ModalFormResponse {
	return &packet.ModalFormResponse{FormID: configFormID, ResponseData: protocol.Option([]byte("null"))}
}

// respond sends a form response to the handler and fails if it is not consumed.
func respond(t *testing.T, h *Handler, env *cmdEnv, resp *packet.ModalFormResponse) {
	t.Helper()
	env.toClient = nil
	if !h.Handle(env, resp) {
		t.Fatal("kaxiom form response was not consumed")
	}
}

// tap simulates tapping a button of the current menu: it answers with the
// button index and returns the form the handler sent back.
func tap(t *testing.T, h *Handler, env *cmdEnv, idx int) *packet.ModalFormRequest {
	t.Helper()
	respond(t, h, env, formResponse(strconv.Itoa(idx)))
	return lastForm(t, env)
}

func openMenu(t *testing.T, h *Handler, env *cmdEnv) menuForm {
	t.Helper()
	env.toClient = nil
	if !h.Handle(env, chatText(".openconfig")) {
		t.Fatal(".openconfig must be consumed")
	}
	return parseMenu(t, lastForm(t, env))
}

// openCategory opens .openconfig and taps the category button, returning the
// module list form of that category.
func openCategory(t *testing.T, h *Handler, env *cmdEnv, category string) menuForm {
	t.Helper()
	cats := openMenu(t, h, env)
	if !strings.Contains(cats.Title, "config") {
		t.Fatalf("root form title = %q, want category list", cats.Title)
	}
	return parseMenu(t, tap(t, h, env, buttonIndex(t, cats, category)))
}

// openModule navigates .openconfig → category → module and returns the module
// screen.
func openModule(t *testing.T, h *Handler, env *cmdEnv, module string) menuForm {
	t.Helper()
	cat := ""
	for _, it := range h.Modules.List() {
		if it.Name == module {
			cat = it.Category
		}
	}
	if cat == "" {
		t.Fatalf("unknown module %q", module)
	}
	menu := openCategory(t, h, env, cat)
	return parseMenu(t, tap(t, h, env, buttonIndex(t, menu, module)))
}

func TestFormOpenDelayDefaults(t *testing.T) {
	h := NewHandler(modules.NewManager())
	if h.openDelay <= 0 || h.transitionDelay <= 0 || h.retryDelay <= 0 {
		t.Errorf("form delays must be positive: open=%v transition=%v retry=%v", h.openDelay, h.transitionDelay, h.retryDelay)
	}
	// The player gets 10 seconds to close the chat / any other screen.
	if h.openWindow != 10*time.Second {
		t.Errorf("form open window = %v, want 10s", h.openWindow)
	}
	if want := int(10*time.Second/(450*time.Millisecond)) + 1; maxBusyRetries < want {
		t.Errorf("maxBusyRetries = %d, want at least %d to cover the 10s window", maxBusyRetries, want)
	}
	// NewHandler(nil) must not panic and still work.
	if NewHandler(nil).Modules == nil {
		t.Error("NewHandler(nil) should create a module manager")
	}
}

func TestOpenConfigBusyAutoCancelIsRetried(t *testing.T) {
	h, _, env := newTestHandler()

	h.Handle(env, chatText(".openconfig"))
	if formCount(env) != 1 {
		t.Fatalf("expected initial form, got %d packets", len(env.toClient))
	}
	busy := func() *packet.ModalFormResponse {
		return &packet.ModalFormResponse{
			FormID:       configFormID,
			CancelReason: protocol.Option(uint8(packet.ModalFormCancelReasonUserBusy)),
		}
	}
	// Busy answers keep being retried silently (no chat spam) within the window.
	for i := 1; i <= 5; i++ {
		env.toClient = nil
		if !h.Handle(env, busy()) {
			t.Fatal("busy response must be consumed")
		}
		if replies := env.textReplies(); len(replies) != 0 {
			t.Errorf("retry %d must not spam chat, got %v", i, replies)
		}
		if forms := formCount(env); forms != 1 {
			t.Fatalf("retry %d: expected the form to be re-sent once, got %d forms (%d packets)", i, forms, len(env.toClient))
		}
	}

	// Once the 10-second window has run out, stop with an explanatory message.
	h.mu.Lock()
	h.formDeadline["Steve"] = time.Now().Add(-time.Millisecond)
	h.mu.Unlock()
	env.toClient = nil
	h.Handle(env, busy())
	if forms := formCount(env); forms != 0 {
		t.Errorf("after the window expired the form must not be re-sent, got %d", forms)
	}
	if got := env.lastText(); !strings.Contains(got, "within 10s") || !strings.Contains(got, ".openconfig") {
		t.Errorf("give-up reply = %q", got)
	}

	// A fresh .openconfig starts a new window and sends the form again.
	env.toClient = nil
	h.Handle(env, chatText(".openconfig"))
	if formCount(env) != 1 {
		t.Fatal("openconfig after give-up should send the form again")
	}
	env.toClient = nil
	h.Handle(env, busy())
	if formCount(env) != 1 {
		t.Fatal("the fresh window should retry busy answers again")
	}

	// Hard attempt cap: even inside the window, retries stop eventually.
	env.toClient = nil
	h.Handle(env, chatText(".openconfig"))
	for i := 1; i <= maxBusyRetries; i++ {
		env.toClient = nil
		h.Handle(env, busy())
		if formCount(env) != 1 {
			t.Fatalf("attempt cap: retry %d/%d should still resend the form", i, maxBusyRetries)
		}
	}
	env.toClient = nil
	h.Handle(env, busy())
	if formCount(env) != 0 || !strings.Contains(env.lastText(), "within 10s") {
		t.Errorf("attempt cap: expected give-up, forms=%d reply=%q", formCount(env), env.lastText())
	}

	// A fresh .openconfig resets the counter and sends the form again.
	env.toClient = nil
	h.Handle(env, chatText(".openconfig"))
	if formCount(env) != 1 {
		t.Fatal("openconfig after give-up should send the form again")
	}

	// User closed the form (no cancel reason, data "null"): single message, no retry.
	env.toClient = nil
	h.Handle(env, nullResponse())
	if formCount(env) != 0 {
		t.Error("user-closed form must not be re-sent")
	}
	if !strings.Contains(env.lastText(), "Config closed") {
		t.Errorf("user close reply = %q", env.lastText())
	}
}

func TestOpenConfigMenuListsModules(t *testing.T) {
	h, mm, env := newTestHandler()

	env.toClient = nil
	if !h.Handle(env, chatText(".openconfig")) {
		t.Fatal(".openconfig must be consumed")
	}
	if formCount(env) != 1 {
		t.Fatalf("expected exactly one form, got %d", formCount(env))
	}
	cats := parseMenu(t, lastForm(t, env))

	// Root form lists categories (like the ClickGUI) plus a Close button.
	wantCats := []string{"Combat", "Motion", "Visual", "HUD", "Misc", "Debug", "Chat"}
	for _, cat := range wantCats {
		idx := buttonIndex(t, cats, cat)
		if !strings.Contains(cats.Buttons[idx].Text, "ON") {
			t.Errorf("category button %s = %q, want module/ON counts", cat, cats.Buttons[idx].Text)
		}
	}
	if len(cats.Buttons) != len(wantCats)+1 {
		t.Errorf("category form has %d buttons, want %d categories + Close: %v", len(cats.Buttons), len(wantCats), cats.buttonTexts())
	}
	closeIdx := buttonIndex(t, cats, "Close")

	// Close button: closes with a message, no new form.
	respond(t, h, env, formResponse(strconv.Itoa(closeIdx)))
	if formCount(env) != 0 {
		t.Error("Close must not send another form")
	}
	if !strings.Contains(env.lastText(), "Config closed") {
		t.Errorf("Close reply = %q", env.lastText())
	}

	// A quoted index (some client builds) opens the category module list too;
	// the category list contains exactly its modules plus Back and Close.
	cats = openMenu(t, h, env)
	motionIdx := buttonIndex(t, cats, "Motion")
	respond(t, h, env, formResponse(`"`+strconv.Itoa(motionIdx)+`"`))
	menu := parseMenu(t, lastForm(t, env))
	if !strings.Contains(menu.Title, "Motion") {
		t.Fatalf("quoted category index opened %q", menu.Title)
	}
	nMotion := 0
	for _, it := range mm.List() {
		if it.Category == "Motion" {
			nMotion++
			idx := buttonIndex(t, menu, it.Name)
			if !strings.Contains(menu.Buttons[idx].Text, "OFF") {
				t.Errorf("button for %s = %q", it.Name, menu.Buttons[idx].Text)
			}
		}
	}
	if len(menu.Buttons) != nMotion+2 {
		t.Errorf("Motion menu has %d buttons, want %d modules + Back + Close: %v", len(menu.Buttons), nMotion, menu.buttonTexts())
	}
	// Tapping a module opens its screen.
	mod := parseMenu(t, tap(t, h, env, buttonIndex(t, menu, "Speed")))
	if !strings.Contains(mod.Title, "Speed") {
		t.Fatalf("module screen title = %q", mod.Title)
	}

	// ESC: module screen → category list → categories → closed.
	respond(t, h, env, nullResponse())
	menu = parseMenu(t, lastForm(t, env))
	if !strings.Contains(menu.Title, "Motion") {
		t.Errorf("ESC from module should return to the Motion list, got %q", menu.Title)
	}
	respond(t, h, env, nullResponse())
	cats = parseMenu(t, lastForm(t, env))
	if !strings.Contains(cats.Title, "config") {
		t.Errorf("ESC from category list should return to categories, got %q", cats.Title)
	}
	respond(t, h, env, nullResponse())
	if formCount(env) != 0 || !strings.Contains(env.lastText(), "Config closed") {
		t.Errorf("ESC on categories should close the config, forms=%d reply=%q", formCount(env), env.lastText())
	}
	// After the form is closed, stale responses are swallowed (not forwarded upstream).
	if !h.Handle(env, formResponse("0")) {
		t.Error("stale kaxiom form response must be consumed")
	}
	// Responses to the real server's forms (other IDs) are never touched.
	if h.Handle(env, &packet.ModalFormResponse{FormID: 777, ResponseData: protocol.Option([]byte("0"))}) {
		t.Error("foreign form response must be forwarded")
	}

	// Out-of-range / garbage category selection is answered with an error and
	// the category list is reopened.
	openMenu(t, h, env)
	env.toClient = nil
	h.Handle(env, formResponse("999"))
	if !strings.Contains(strings.Join(env.textReplies(), "\n"), "Unexpected category selection") {
		t.Errorf("out-of-range selection reply = %v", env.textReplies())
	}
	if got := parseMenu(t, lastForm(t, env)); !strings.Contains(got.Title, "config") {
		t.Errorf("after bad selection the category list should reopen, got %q", got.Title)
	}
	env.toClient = nil
	h.Handle(env, formResponse("garbage"))
	if formCount(env) != 1 {
		t.Error("garbage selection should reopen the category list")
	}

	// Back to categories from a module list works too.
	menu = openCategory(t, h, env, "Motion")
	cats = parseMenu(t, tap(t, h, env, buttonIndex(t, menu, "Back to categories")))
	if !strings.Contains(cats.Title, "config") {
		t.Errorf("Back to categories returned %q", cats.Title)
	}
}

func TestOpenConfigModuleScreenTapsApplyInstantly(t *testing.T) {
	h, mm, env := newTestHandler()
	mod := openModule(t, h, env, "Speed")
	if !strings.Contains(mod.Title, "Speed") {
		t.Fatalf("module screen title = %q", mod.Title)
	}
	// Buttons: Enabled + one per setting + Back, all showing current values.
	for label, value := range map[string]string{
		"Enabled:": "OFF", "Mode:": "Simple", "Speed:": "0.1", "Jump:": "0",
		"Fake Sprint:": "ON", "Reset Motion:": "ON", "Back to modules": "",
	} {
		idx := buttonIndex(t, mod, label)
		if value != "" && !strings.Contains(mod.Buttons[idx].Text, value) {
			t.Errorf("button %q = %q, want value %q", label, mod.Buttons[idx].Text, value)
		}
	}

	// Enabled: one tap flips the module and re-sends the screen with ON.
	mod = parseMenu(t, tap(t, h, env, buttonIndex(t, mod, "Enabled")))
	if !mm.Enabled("Speed") {
		t.Fatal("tapping Enabled did not enable Speed")
	}
	if !strings.Contains(mod.Buttons[0].Text, "Enabled: ON") {
		t.Errorf("updated screen = %q", mod.Buttons[0].Text)
	}
	if reply := env.lastText(); !strings.Contains(reply, "Speed") || !strings.Contains(reply, "ON") {
		t.Errorf("tap reply = %q", reply)
	}

	// Mode (enum) cycles through options on every tap and wraps around.
	mod = parseMenu(t, tap(t, h, env, buttonIndex(t, mod, "Mode:")))
	if got := mm.Value("Speed", "mode"); got != "Motion" {
		t.Fatalf("mode after tap = %v, want Motion", got)
	}
	if btn := mod.Buttons[buttonIndex(t, mod, "Mode:")].Text; !strings.Contains(btn, "Motion") || !strings.Contains(btn, "Simple") {
		t.Errorf("mode button = %q (should show current Motion and next Simple)", btn)
	}
	mod = parseMenu(t, tap(t, h, env, buttonIndex(t, mod, "Mode:")))
	if got := mm.Value("Speed", "mode"); got != "Simple" {
		t.Fatalf("mode after second tap = %v, want Simple", got)
	}

	// Bool setting toggles instantly.
	mod = parseMenu(t, tap(t, h, env, buttonIndex(t, mod, "Fake Sprint")))
	if got := mm.Value("Speed", "fake_sprint"); got != false {
		t.Fatalf("fake_sprint after tap = %v, want false", got)
	}
	if !strings.Contains(mod.Buttons[buttonIndex(t, mod, "Fake Sprint")].Text, "OFF") {
		t.Errorf("fake sprint button = %q", mod.Buttons[buttonIndex(t, mod, "Fake Sprint")].Text)
	}

	// Back → Motion module list, which now shows Speed as ON.
	menu := parseMenu(t, tap(t, h, env, buttonIndex(t, mod, "Back to modules")))
	if !strings.Contains(menu.Title, "Motion") {
		t.Errorf("Back should return to the Motion list, got %q", menu.Title)
	}
	if !strings.Contains(menu.Buttons[buttonIndex(t, menu, "Speed")].Text, "ON") {
		t.Errorf("menu after Back = %q", menu.buttonTexts())
	}

	// Bad selection inside a module screen → error reply + screen reopened.
	_ = openModule(t, h, env, "Packet Logger")
	env.toClient = nil
	h.Handle(env, formResponse("77"))
	if !strings.Contains(strings.Join(env.textReplies(), "\n"), "Unexpected selection") {
		t.Errorf("bad module selection reply = %v", env.textReplies())
	}
	if got := parseMenu(t, lastForm(t, env)); !strings.Contains(got.Title, "Packet Logger") {
		t.Errorf("module screen should reopen, got %q", got.Title)
	}
}

func TestOpenConfigSliderAndInputPopups(t *testing.T) {
	h, mm, env := newTestHandler()
	mod := openModule(t, h, env, "Speed")

	// Tap the Speed setting → a popup with exactly one slider, no labels.
	req := tap(t, h, env, buttonIndex(t, mod, "Speed:"))
	popup := parseSettingForm(t, req)
	if len(popup.Content) != 1 || popup.Content[0].Type != "slider" {
		t.Fatalf("speed popup = %+v", popup.Content)
	}
	c := popup.Content[0]
	if c.Min != 0.05 || c.Max != 1 || c.Step != 0.01 || c.Default != 0.1 {
		t.Errorf("speed slider = %+v", c)
	}

	// Submit 0.35 → applied, confirmed in chat, module screen reopened with 0.35.
	respond(t, h, env, formResponse("[0.35]"))
	if got := mm.Value("Speed", "speed"); got != 0.35 {
		t.Fatalf("speed after submit = %v (%T), want 0.35", got, got)
	}
	if reply := env.lastText(); !strings.Contains(reply, "Speed.speed") || !strings.Contains(reply, "0.35") {
		t.Errorf("submit reply = %q", reply)
	}
	mod = parseMenu(t, lastForm(t, env))
	if btn := mod.Buttons[buttonIndex(t, mod, "Speed:")].Text; !strings.Contains(btn, "0.35") {
		t.Errorf("speed button after submit = %q", btn)
	}

	// A slider value quoted as a string is accepted.
	req = tap(t, h, env, buttonIndex(t, mod, "Speed:"))
	if parseSettingForm(t, req).Content[0].Default != 0.35 {
		t.Errorf("popup default should be the current value")
	}
	respond(t, h, env, formResponse(`["0.4"]`))
	if got := mm.Value("Speed", "speed"); got != 0.4 {
		t.Fatalf("speed after quoted submit = %v, want 0.4", got)
	}
	mod = parseMenu(t, lastForm(t, env))

	// An object-wrapped value is unwrapped too.
	req = tap(t, h, env, buttonIndex(t, mod, "Speed:"))
	if parseSettingForm(t, req).Content[0].Type != "slider" {
		t.Fatal("expected slider popup")
	}
	respond(t, h, env, formResponse(`[{"value":0.45}]`))
	if got := mm.Value("Speed", "speed"); got != 0.45 {
		t.Fatalf("speed after object submit = %v, want 0.45", got)
	}
	mod = parseMenu(t, lastForm(t, env))

	// Out-of-range slider values are clamped by SetValue, not rejected.
	req = tap(t, h, env, buttonIndex(t, mod, "Speed:"))
	respond(t, h, env, formResponse("[99]"))
	if got := mm.Value("Speed", "speed"); got != 1.0 {
		t.Fatalf("speed after 99 = %v, want clamped 1.0", got)
	}
	mod = parseMenu(t, lastForm(t, env))

	// ESC inside the slider popup cancels only that value and returns to the module screen.
	before := mm.Value("Speed", "speed")
	req = tap(t, h, env, buttonIndex(t, mod, "Speed:"))
	respond(t, h, env, nullResponse())
	if got := mm.Value("Speed", "speed"); got != before {
		t.Errorf("ESC in popup changed speed: %v → %v", before, got)
	}
	if !strings.Contains(parseMenu(t, lastForm(t, env)).Title, "Speed") {
		t.Error("ESC in the popup should return to the module screen")
	}

	// A malformed value reports an error and returns to the module screen.
	mod = parseMenu(t, lastForm(t, env))
	req = tap(t, h, env, buttonIndex(t, mod, "Speed:"))
	respond(t, h, env, formResponse("[true]"))
	if reply := env.lastText(); !strings.Contains(reply, "Speed.speed") || !strings.Contains(reply, "Could not read the value") {
		t.Errorf("malformed value reply = %q", reply)
	}
	if got := mm.Value("Speed", "speed"); got != 1.0 {
		t.Errorf("malformed value changed speed to %v", got)
	}
	mod = parseMenu(t, lastForm(t, env))

	// Jump popup: negative range, delta from current value.
	if _, err := mm.SetValue("Speed", "jump", 0.2); err != nil {
		t.Fatal(err)
	}
	req = tap(t, h, env, buttonIndex(t, mod, "Jump:"))
	popup = parseSettingForm(t, req)
	c = popup.Content[0]
	if c.Min != -1 || c.Max != 2 || c.Default != 0.2 {
		t.Errorf("jump slider = %+v", c)
	}
	respond(t, h, env, formResponse("[-0.5]"))
	if got := mm.Value("Speed", "jump"); got != -0.5 {
		t.Errorf("jump after submit = %v, want -0.5", got)
	}
	mod = parseMenu(t, lastForm(t, env))

	// SetTime slider: 0..24000, default = current, large value as quoted string.
	mod = openModule(t, h, env, "SetTime")
	req = tap(t, h, env, buttonIndex(t, mod, "Time (ticks)"))
	popup = parseSettingForm(t, req)
	c = popup.Content[0]
	if c.Type != "slider" || c.Min != 0 || c.Max != 24000 || c.Step != 1 || c.Default != float64(6000) {
		t.Errorf("settime slider = %+v", c)
	}
	respond(t, h, env, formResponse(`["13000"]`))
	if got := mm.Value("SetTime", "time"); got != 13000 {
		t.Fatalf("SetTime.time after submit = %v (%T), want 13000", got, got)
	}
	if reply := env.lastText(); !strings.Contains(reply, "SetTime.time") || !strings.Contains(reply, "13000") {
		t.Errorf("settime reply = %q", reply)
	}
	mod = parseMenu(t, lastForm(t, env))

	// Chat Suffix: string popup with a single input control.
	mod = openModule(t, h, env, "Chat Suffix")
	req = tap(t, h, env, buttonIndex(t, mod, "Suffix:"))
	popup = parseSettingForm(t, req)
	if len(popup.Content) != 1 || popup.Content[0].Type != "input" {
		t.Fatalf("suffix popup = %+v", popup.Content)
	}
	respond(t, h, env, formResponse(`[" | kx"]`))
	if got := mm.Value("Chat Suffix", "suffix"); got != " | kx" {
		t.Errorf("suffix after submit = %q", got)
	}

	// A setting popup for an unknown module is answered without panic.
	env.toClient = nil
	h.setFormCtx("Steve", &formCtx{kind: "setting", module: "Nope", key: "x"})
	h.Handle(env, formResponse("[1]"))
	if formCount(env) != 0 || len(env.textReplies()) != 0 {
		t.Errorf("unknown module popup submit should be ignored quietly, got %v", env.textReplies())
	}
	// Sending a form whose module disappeared simply clears the state.
	env.toClient = nil
	h.setFormCtx("Steve", &formCtx{kind: "module", module: "Nope"})
	h.sendCurrentForm(env, 0)
	if formCount(env) != 0 || h.currentForm("Steve") != nil {
		t.Error("sending a form for an unknown module should clear the state")
	}
	h.clearFormWindow("Steve")
}

func TestOpenConfigEscGoesBackAndKeepsAppliedChanges(t *testing.T) {
	h, mm, env := newTestHandler()
	mod := openModule(t, h, env, "SetTime")

	// Turn SetTime on with a tap — applied immediately, no Save needed.
	mod = parseMenu(t, tap(t, h, env, buttonIndex(t, mod, "Enabled")))
	if !mm.Enabled("SetTime") {
		t.Fatal("tapping Enabled did not enable SetTime")
	}
	// Slider popup: drag and Submit 18000.
	_ = tap(t, h, env, buttonIndex(t, mod, "Time (ticks)"))
	respond(t, h, env, formResponse("[18000]"))
	if got := mm.Value("SetTime", "time"); got != 18000 {
		t.Fatalf("time = %v, want 18000", got)
	}
	mod = parseMenu(t, lastForm(t, env))

	// ESC on the module screen → back to the Visual module list; SetTime is
	// still ON and the slider value is still applied.
	respond(t, h, env, nullResponse())
	menu := parseMenu(t, lastForm(t, env))
	if !strings.Contains(menu.Title, "Visual") {
		t.Errorf("ESC should return to the Visual list, got %q", menu.Title)
	}
	if !strings.Contains(menu.Buttons[buttonIndex(t, menu, "SetTime")].Text, "ON") {
		t.Errorf("menu after ESC = %q", menu.buttonTexts())
	}
	if !mm.Enabled("SetTime") || mm.Value("SetTime", "time") != 18000 {
		t.Errorf("changes lost after ESC: enabled=%v time=%v", mm.Enabled("SetTime"), mm.Value("SetTime", "time"))
	}

	// ESC on the category module list → category list; ESC there → config closes.
	respond(t, h, env, nullResponse())
	if got := parseMenu(t, lastForm(t, env)); !strings.Contains(got.Title, "config") {
		t.Errorf("ESC from module list should return to categories, got %q", got.Title)
	}
	respond(t, h, env, nullResponse())
	if formCount(env) != 0 {
		t.Error("ESC on the category list must not send another form")
	}
	if !strings.Contains(env.lastText(), "Config closed") || !strings.Contains(env.lastText(), "applied") {
		t.Errorf("close reply = %q", env.lastText())
	}
	if !mm.Enabled("SetTime") || mm.Value("SetTime", "time") != 18000 {
		t.Errorf("changes lost after closing the config: enabled=%v time=%v", mm.Enabled("SetTime"), mm.Value("SetTime", "time"))
	}
	_ = mod
}

func TestDecodeHelpers(t *testing.T) {
	for raw, want := range map[string]any{
		`[0.35]`:                  float64(0.35),
		`["0.4"]`:                 "0.4",
		`[{"value":0.45}]`:        float64(0.45),
		`[[7]]`:                   float64(7),
		`[{"selected":"Motion"}]`: "Motion",
		`[{"text":"hi"}]`:         "hi",
		`{"index":2}`:             float64(2),
	} {
		got, ok := decodeSingleValue(json.RawMessage(raw))
		if !ok || got != want {
			t.Errorf("decodeSingleValue(%s) = %v (%T), %v; want %v", raw, got, got, ok, want)
		}
	}
	for _, raw := range []string{`[]`, `[null]`, `[{"unknown":1}]`, `[true]`, `garbage`, ``} {
		if _, ok := decodeSingleValue(json.RawMessage(raw)); ok {
			t.Errorf("decodeSingleValue(%s) should fail", raw)
		}
	}
	for raw, want := range map[string]int{`2`: 2, `"2"`: 2, `2.0`: 2, `"1.0"`: 1, `{"index":3}`: 3} {
		if got, ok := parseIndex(json.RawMessage(raw)); !ok || got != want {
			t.Errorf("parseIndex(%s) = %d, %v; want %d", raw, got, ok, want)
		}
	}
	for _, raw := range []string{`"abc"`, `null`, `[]`, `[1,2]`} {
		if _, ok := parseIndex(json.RawMessage(raw)); ok {
			t.Errorf("parseIndex(%s) should fail", raw)
		}
	}
}
