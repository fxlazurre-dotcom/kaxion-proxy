package control

import (
	"fmt"
	"strings"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// This file holds the config form flow: which form is active per player, when
// it is (re)sent, how responses are dispatched and what the buttons do.
//
// Config UI ("NPC GUI", the in-game counterpart of the ClickGUI): category list
// → module list of that category → module screen → single-setting popup.
//
// Every tap on a button (enable/disable, toggle, cycle enum, Back) is applied
// immediately and the screen is re-sent with the updated state. That is what
// makes closing the config (ESC / X) safe: there is no pending "Save" step —
// whatever was tapped is already applied, and ESC simply goes one level up
// (setting popup → module screen → module list → category list → closed).
// Bedrock does not send the edited values when a custom form is dismissed, only
// "null", so a slider/text popup needs its Submit button; ESC there cancels
// just that value.

// configFormID identifies kaxiom's own modal forms. Responses with this ID are
// consumed by the handler and never forwarded to the upstream server.
const configFormID uint32 = 0x6B617869 // "kaxi"

// showForm makes ctx the player's active form, starts a fresh retry window and
// sends the form after delay (synchronously when delay <= 0, which tests use).
func (h *Handler) showForm(env modules.Env, ctx formCtx, delay time.Duration) {
	name := env.PlayerName()
	h.mu.Lock()
	cp := ctx
	h.formCur[name] = &cp
	h.formBusy[name] = 0
	h.formDeadline[name] = time.Now().Add(h.openWindow)
	h.mu.Unlock()
	h.scheduleFormSend(env, delay, 0)
}

func (h *Handler) scheduleFormSend(env modules.Env, delay time.Duration, attempt int) {
	if delay <= 0 {
		h.sendCurrentForm(env, attempt)
		return
	}
	go func() {
		time.Sleep(delay)
		h.sendCurrentForm(env, attempt)
	}()
}

// sendCurrentForm builds and sends the player's active form.
func (h *Handler) sendCurrentForm(env modules.Env, attempt int) {
	name := env.PlayerName()
	ctx := h.currentForm(name)
	if ctx == nil {
		return
	}
	var (
		data []byte
		err  error
		what string
	)
	switch ctx.kind {
	case "categories":
		data = h.buildCategoriesForm()
		what = "category list"
	case "menu":
		data = h.buildMenuForm(ctx.category)
		what = ctx.category + " modules"
	case "module":
		var ok bool
		data, _, ok = h.buildModuleForm(ctx.module)
		if !ok {
			h.clearFormWindow(name)
			return
		}
		what = ctx.module + " settings"
	case "setting":
		info, ok := h.Modules.Info(ctx.module)
		if !ok {
			h.clearFormWindow(name)
			return
		}
		setting, found := modules.FindSetting(info.Settings, ctx.key)
		if !found {
			h.clearFormWindow(name)
			return
		}
		data, err = buildSettingForm(ctx.module, setting, info.Values[setting.Key])
		what = ctx.module + "." + setting.Key
	default:
		h.clearFormWindow(name)
		return
	}
	if err != nil {
		env.Logf("warn", "[%s] config form: build %s: %v", name, what, err)
		return
	}
	if err := env.SendToClient(&packet.ModalFormRequest{FormID: configFormID, FormData: data}); err != nil {
		env.Logf("warn", "[%s] config form: send %s: %v", name, what, err)
		return
	}
	if attempt == 0 {
		env.Logf("debug", "[%s] config form sent: %s (%d bytes)", name, what, len(data))
	} else {
		h.debugf(env, "[%s] config form re-sent: %s (attempt %d, %d bytes)", name, what, attempt+1, len(data))
	}
}

func (h *Handler) openFormMenu(env modules.Env) {
	h.showForm(env, formCtx{kind: "categories"}, h.openDelay)
}

// tryFormResponse handles a response to kaxiom's category list, module list,
// module screen or setting popup. It reports whether the response belonged to
// kaxiom (and was consumed); responses to the real server's forms have other
// IDs and pass.
func (h *Handler) tryFormResponse(env modules.Env, resp *packet.ModalFormResponse) bool {
	if resp.FormID != configFormID {
		return false
	}
	player := env.PlayerName()
	ctx := h.currentForm(player)
	if ctx == nil {
		// Response to a form that is no longer active (e.g. double-submit).
		h.debugf(env, "[%s] config form response ignored: no active form", player)
		return true
	}
	raw, hasData := resp.ResponseData.Value()
	reason, hasReason := resp.CancelReason.Value()
	trimmed := strings.TrimSpace(string(raw))

	// Closed without submitting: ESC / X, or the game auto-cancelled it as busy.
	if !hasData || len(raw) == 0 || trimmed == "null" {
		h.debugf(env, "[%s] config form not submitted: kind=%s category=%q module=%q reason=%d (present=%v) data=%q",
			player, ctx.kind, ctx.category, ctx.module, reason, hasReason, trimmed)
		if hasReason && reason == packet.ModalFormCancelReasonUserBusy {
			// The game had another screen open (chat still closing, another
			// form, …) and silently dropped the form. Keep retrying until the
			// open window runs out, so the chat has time to close.
			h.mu.Lock()
			attempt := h.formBusy[player] + 1
			h.formBusy[player] = attempt
			deadline := h.formDeadline[player]
			h.mu.Unlock()
			if time.Now().Before(deadline) && attempt <= maxBusyRetries {
				h.debugf(env, "[%s] config form auto-cancelled (busy), retry %d in %v (window left %v)",
					player, attempt, h.retryDelay, time.Until(deadline).Round(100*time.Millisecond))
				h.scheduleFormSend(env, h.retryDelay, attempt)
				return true
			}
			h.clearFormWindow(player)
			replyChat(env, "§cThe game did not show the config form within %s — run §f.openconfig §cagain.", h.openWindow)
			return true
		}
		// ESC / X: everything tapped so far is already applied, so just go one
		// level up: setting popup → module screen → module list → categories → closed.
		h.resetFormWindow(player)
		switch ctx.kind {
		case "setting":
			h.showForm(env, formCtx{kind: "module", category: ctx.category, module: ctx.module}, h.transitionDelay)
		case "module":
			h.showForm(env, formCtx{kind: "menu", category: ctx.category}, h.transitionDelay)
		case "menu":
			h.showForm(env, formCtx{kind: "categories"}, h.transitionDelay)
		default:
			h.clearFormWindow(player)
			replyChat(env, "§7Config closed — changes were applied as you tapped them.")
		}
		return true
	}

	h.resetFormWindow(player)
	h.debugf(env, "[%s] config form submit: kind=%s category=%q module=%q key=%q data=%s",
		player, ctx.kind, ctx.category, ctx.module, ctx.key, truncateText(trimmed, 300))

	switch ctx.kind {
	case "categories":
		targets := h.categoryTargets()
		idx, ok := parseIndex(raw)
		if !ok || idx < 0 || idx >= len(targets) {
			replyChat(env, "§cUnexpected category selection (%s) — reopening.", truncateText(trimmed, 40))
			h.showForm(env, formCtx{kind: "categories"}, h.transitionDelay)
			return true
		}
		if targets[idx] == "" { // Close
			h.clearFormWindow(player)
			replyChat(env, "§7Config closed — changes were applied as you tapped them.")
			return true
		}
		h.showForm(env, formCtx{kind: "menu", category: targets[idx]}, h.transitionDelay)

	case "menu":
		targets := h.menuTargets(ctx.category)
		idx, ok := parseIndex(raw)
		if !ok || idx < 0 || idx >= len(targets) {
			replyChat(env, "§cUnexpected module list selection (%s) — reopening.", truncateText(trimmed, 40))
			h.showForm(env, formCtx{kind: "menu", category: ctx.category}, h.transitionDelay)
			return true
		}
		t := targets[idx]
		switch t.kind {
		case "close":
			h.clearFormWindow(player)
			replyChat(env, "§7Config closed — changes were applied as you tapped them.")
		case "back":
			h.showForm(env, formCtx{kind: "categories"}, h.transitionDelay)
		default:
			h.showForm(env, formCtx{kind: "module", category: ctx.category, module: t.module}, h.transitionDelay)
		}

	case "module":
		_, actions, ok := h.buildModuleForm(ctx.module)
		idx, parsed := parseIndex(raw)
		if !ok || !parsed || idx < 0 || idx >= len(actions) {
			replyChat(env, "§cUnexpected selection in the %s screen (%s) — reopening.", ctx.module, truncateText(trimmed, 40))
			h.showForm(env, formCtx{kind: "module", category: ctx.category, module: ctx.module}, h.transitionDelay)
			return true
		}
		h.handleModuleAction(env, ctx.category, ctx.module, actions[idx])

	case "setting":
		info, ok := h.Modules.Info(ctx.module)
		if !ok {
			h.clearFormWindow(player)
			return true
		}
		setting, found := modules.FindSetting(info.Settings, ctx.key)
		if !found {
			h.showForm(env, formCtx{kind: "module", category: ctx.category, module: ctx.module}, h.transitionDelay)
			return true
		}
		val, ok := decodeSingleValue(raw)
		if !ok {
			replyChat(env, "§cCould not read the value for %s.%s from the form (%s).", ctx.module, ctx.key, truncateText(trimmed, 40))
			h.showForm(env, formCtx{kind: "module", category: ctx.category, module: ctx.module}, h.transitionDelay)
			return true
		}
		stored, err := h.Modules.SetValue(ctx.module, setting.Key, val)
		if err != nil {
			replyChat(env, "§c%s", err.Error())
		} else {
			env.Logf("info", "[%s] .openconfig: %s.%s = %s", player, ctx.module, setting.Key, modules.FormatValue(stored))
			replyChat(env, "§a%s.%s §7= §f%s", ctx.module, setting.Key, modules.FormatValue(stored))
		}
		h.showForm(env, formCtx{kind: "module", category: ctx.category, module: ctx.module}, h.transitionDelay)
	}
	return true
}

// handleModuleAction applies one tapped button of a module screen and re-sends
// the updated screen (or opens the setting popup).
func (h *Handler) handleModuleAction(env modules.Env, category, module string, act moduleAction) {
	mm := h.Modules
	player := env.PlayerName()
	transition := h.transitionDelay

	switch act.kind {
	case "back":
		h.showForm(env, formCtx{kind: "menu", category: category}, transition)

	case "enabled":
		on, _ := mm.Toggle(module)
		env.Logf("info", "[%s] .openconfig: %s → %v", player, module, on)
		state := "§cOFF"
		if on {
			state = "§aON"
		}
		replyChat(env, "§f%s §7→ %s", module, state)
		h.showForm(env, formCtx{kind: "module", category: category, module: module}, transition)

	case "setting":
		s := act.setting
		cur := mm.Value(module, s.Key)
		switch s.Type {
		case modules.TypeBool:
			next := !(cur == true)
			if _, err := mm.SetValue(module, s.Key, next); err != nil {
				replyChat(env, "§c%s", err.Error())
			} else {
				env.Logf("info", "[%s] .openconfig: %s.%s = %v", player, module, s.Key, next)
				replyChat(env, "§a%s.%s §7→ §f%v", module, s.Key, next)
			}
			h.showForm(env, formCtx{kind: "module", category: category, module: module}, transition)
		case modules.TypeEnum:
			next := nextOption(s.Options, fmt.Sprint(cur))
			if _, err := mm.SetValue(module, s.Key, next); err != nil {
				replyChat(env, "§c%s", err.Error())
			} else {
				env.Logf("info", "[%s] .openconfig: %s.%s = %s", player, module, s.Key, next)
				replyChat(env, "§a%s.%s §7→ §f%s", module, s.Key, next)
			}
			h.showForm(env, formCtx{kind: "module", category: category, module: module}, transition)
		default:
			// Numeric / string: open the slider / text popup for this value.
			h.showForm(env, formCtx{kind: "setting", category: category, module: module, key: s.Key}, transition)
		}
	}
}
