package control

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"kaxiom/internal/modules"
)

// This file builds the config forms (module list, module screen, setting
// popup) and decodes the values the client sends back.

// categoryOrder is the category sidebar order used by ".openconfig" (same as
// the ClickGUI category order). Categories that are not listed here follow
// alphabetically.
var categoryOrder = []string{"Combat", "Motion", "Visual", "HUD", "Misc", "Chat", "Debug"}

// categories returns the categories that currently have at least one module,
// plus the modules of each category.
func (h *Handler) categories() ([]string, map[string][]modules.Info) {
	byCat := map[string][]modules.Info{}
	present := map[string]bool{}
	for _, it := range h.Modules.List() {
		byCat[it.Category] = append(byCat[it.Category], it)
		present[it.Category] = true
	}
	out := make([]string, 0, len(present))
	for _, c := range categoryOrder {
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
	return append(out, rest...), byCat
}

// buildCategoriesForm renders the root form: one button per module category
// (with module/enabled counts) plus a Close button.
func (h *Handler) buildCategoriesForm() []byte {
	cats, byCat := h.categories()
	buttons := make([]map[string]any, 0, len(cats)+1)
	for _, cat := range cats {
		mods := byCat[cat]
		on := 0
		for _, it := range mods {
			if it.Enabled {
				on++
			}
		}
		buttons = append(buttons, map[string]any{
			"text": fmt.Sprintf("§l%s§r §7— %d modules, §a%d ON", cat, len(mods), on),
		})
	}
	buttons = append(buttons, map[string]any{"text": "§7Close"})
	form := map[string]any{
		"type":    "form",
		"title":   "kaxiom • config",
		"content": "§7Pick a category.\n§7Every tap applies instantly — ESC just goes back.",
		"buttons": buttons,
	}
	data, _ := json.Marshal(form)
	return data
}

// categoryTargets returns, in button order, the category behind every button
// of the categories form. An empty string is the Close button.
func (h *Handler) categoryTargets() []string {
	cats, _ := h.categories()
	return append(cats, "")
}

// buildMenuForm renders the module list of one category: one button per module
// (with ON/OFF state in the label), then "Back to categories" and "Close".
func (h *Handler) buildMenuForm(category string) []byte {
	_, byCat := h.categories()
	mods := byCat[category]
	buttons := make([]map[string]any, 0, len(mods)+2)
	for _, it := range mods {
		state := "§cOFF"
		if it.Enabled {
			state = "§aON"
		}
		buttons = append(buttons, map[string]any{
			"text": fmt.Sprintf("§l%s§r %s", it.Name, state),
		})
	}
	buttons = append(buttons,
		map[string]any{"text": "§7← Back to categories"},
		map[string]any{"text": "§7Close"},
	)
	form := map[string]any{
		"type":    "form",
		"title":   "kaxiom • " + category,
		"content": fmt.Sprintf("§7Pick a module in §f%s§7 to configure.\n§7Every tap applies instantly — ESC just goes back.", category),
		"buttons": buttons,
	}
	data, _ := json.Marshal(form)
	return data
}

// menuTarget describes one button of a category module list.
type menuTarget struct {
	kind   string // "module", "back" or "close"
	module string
}

// menuTargets returns, in button order, what every button of the module list
// of a category does.
func (h *Handler) menuTargets(category string) []menuTarget {
	_, byCat := h.categories()
	mods := byCat[category]
	out := make([]menuTarget, 0, len(mods)+2)
	for _, it := range mods {
		out = append(out, menuTarget{kind: "module", module: it.Name})
	}
	out = append(out, menuTarget{kind: "back"}, menuTarget{kind: "close"})
	return out
}

// moduleAction describes what one button of a module screen does.
type moduleAction struct {
	kind    string // "enabled", "setting" or "back"
	setting modules.Setting
}

// buildModuleForm renders the screen of one module: a button for Enabled, one
// button per setting and a Back button. Each button's current value is shown in
// its label.
func (h *Handler) buildModuleForm(name string) (data []byte, actions []moduleAction, ok bool) {
	info, ok := h.Modules.Info(name)
	if !ok {
		return nil, nil, false
	}
	buttons := make([]map[string]any, 0, len(info.Settings)+2)

	enabledText := "§cEnabled: OFF §7(tap to turn on)"
	if info.Enabled {
		enabledText = "§aEnabled: ON §7(tap to turn off)"
	}
	buttons = append(buttons, map[string]any{"text": enabledText})
	actions = append(actions, moduleAction{kind: "enabled"})

	for _, s := range info.Settings {
		label := s.Label
		if label == "" {
			label = s.Key
		}
		cur := info.Values[s.Key]
		var text string
		switch s.Type {
		case modules.TypeBool:
			st := "§cOFF"
			if cur == true {
				st = "§aON"
			}
			text = fmt.Sprintf("§f%s: %s §7(tap to toggle)", label, st)
		case modules.TypeEnum:
			text = fmt.Sprintf("§f%s: §b%v §7(tap → %s)", label, cur, nextOption(s.Options, fmt.Sprint(cur)))
		default: // numeric and string settings open a slider / text popup
			text = fmt.Sprintf("§f%s: §b%s §7(tap to change)", label, displaySettingValue(s, cur))
		}
		buttons = append(buttons, map[string]any{"text": text})
		actions = append(actions, moduleAction{kind: "setting", setting: s})
	}

	buttons = append(buttons, map[string]any{"text": "§7← Back to modules"})
	actions = append(actions, moduleAction{kind: "back"})

	desc := info.Description
	if len(desc) > 200 {
		desc = strings.TrimSpace(desc[:197]) + "…"
	}
	form := map[string]any{
		"type":    "form",
		"title":   "kaxiom • " + info.Name,
		"content": "§7" + desc,
		"buttons": buttons,
	}
	data, err := json.Marshal(form)
	if err != nil {
		return nil, nil, false
	}
	return data, actions, true
}

// buildSettingForm renders the popup for one numeric or string setting. The
// custom form contains exactly one control and no labels, so the response is
// always a single-element array [value] — there is nothing to mis-align.
func buildSettingForm(module string, s modules.Setting, cur any) ([]byte, error) {
	label := s.Label
	if label == "" {
		label = s.Key
	}
	control := map[string]any{
		"text": fmt.Sprintf("%s (%s)", label, s.Key),
	}
	switch s.Type {
	case modules.TypeInt, modules.TypeFloat:
		step := s.Step
		if step <= 0 {
			step = 1
			if s.Type == modules.TypeFloat {
				step = 0.01
			}
		}
		control["type"] = "slider"
		control["min"] = s.Min
		control["max"] = s.Max
		control["step"] = step
		control["default"] = toFloat(cur)
	case modules.TypeString:
		str, _ := cur.(string)
		control["type"] = "input"
		control["placeholder"] = "text"
		control["default"] = str
	default:
		return nil, fmt.Errorf("setting %s.%s is toggled with a tap, not a popup", module, s.Key)
	}
	form := map[string]any{
		"type":    "custom_form",
		"title":   fmt.Sprintf("kaxiom • %s • %s", module, label),
		"content": []map[string]any{control},
	}
	return json.Marshal(form)
}

func displaySettingValue(s modules.Setting, cur any) string {
	if s.Type == modules.TypeString {
		str, _ := cur.(string)
		if len(str) > 24 {
			str = strings.TrimSpace(str[:23]) + "…"
		}
		return fmt.Sprintf("§7%q§b", str)
	}
	return modules.FormatValue(cur)
}

func nextOption(options []string, cur string) string {
	if len(options) == 0 {
		return cur
	}
	for i, opt := range options {
		if opt == cur {
			return options[(i+1)%len(options)]
		}
	}
	return options[0]
}

// parseIndex reads a menu-form response: the index of the tapped button. It
// accepts a JSON number as well as a numeric string ("2").
func parseIndex(raw json.RawMessage) (int, bool) {
	v, ok := decodeScalar(raw)
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(math.Round(n)), true
	case string:
		s := strings.TrimSpace(n)
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int(math.Round(f)), true
		}
	}
	return 0, false
}

// decodeSingleValue reads the value of the single-control setting popup. The
// response is [value]; value itself may be a JSON number, a string or (on some
// client builds) an object wrapping the value. A leading/trailing wrapper is
// unwrapped defensively so a format change cannot break the slider again.
func decodeSingleValue(raw json.RawMessage) (any, bool) {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, "[") {
		var arr []json.RawMessage
		if err := json.Unmarshal(raw, &arr); err != nil || len(arr) == 0 {
			return nil, false
		}
		return decodeScalar(arr[0])
	}
	return decodeScalar(raw)
}

// decodeScalar converts one JSON value to a Go scalar: float64 for numbers,
// string for strings. Objects with a "value"/"index"/"selected"/"text"/"result"
// field and single-element arrays are unwrapped.
func decodeScalar(raw json.RawMessage) (any, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil, false
	}
	if strings.HasPrefix(s, "{") {
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) == nil {
			for _, key := range []string{"value", "index", "selected", "result", "text"} {
				if v, exists := obj[key]; exists {
					return decodeScalar(v)
				}
			}
		}
		return nil, false
	}
	if strings.HasPrefix(s, "[") {
		var arr []json.RawMessage
		if json.Unmarshal(raw, &arr) == nil && len(arr) == 1 {
			return decodeScalar(arr[0])
		}
		return nil, false
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f, true
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str, true
	}
	return nil, false
}

func truncateText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}
