package control

import (
	"strconv"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// tryCommand handles "." chat commands such as ".help", ".speed on" or
// ".openconfig". It returns true when the packet was a command and has been
// consumed.
func (h *Handler) tryCommand(env modules.Env, t *packet.Text) bool {
	if t.TextType != packet.TextTypeChat {
		return false
	}
	msg := strings.TrimSpace(t.Message)
	if len(msg) < 2 || msg[0] != '.' {
		return false
	}
	fields := strings.Fields(msg[1:])
	if len(fields) == 0 {
		return false
	}
	cmd := strings.ToLower(fields[0])
	args := fields[1:]
	h.debugf(env, "[%s] command .%s %s", env.PlayerName(), cmd, strings.Join(args, " "))
	h.runCommand(env, cmd, args)
	return true
}

// tryCommandRequest intercepts Minecraft slash commands ("/test-clickgui on")
// sent as CommandRequest. The Bedrock client does not parse the command line
// itself and sends unknown slash commands to the server, so without this hook
// "/test-clickgui on" typed in the game chat would never reach kaxiom. Only
// overlay commands are consumed; every other command is forwarded untouched.
func (h *Handler) tryCommandRequest(env modules.Env, p *packet.CommandRequest) bool {
	line := strings.TrimSpace(p.CommandLine)
	line = strings.TrimSpace(strings.TrimPrefix(line, "/"))
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	cmd := strings.ToLower(fields[0])
	switch cmd {
	case "test-clickgui", "clickgui", "overlay":
		h.debugf(env, "[%s] command /%s %s", env.PlayerName(), cmd, strings.Join(fields[1:], " "))
		h.runCommand(env, "test-clickgui", fields[1:])
		return true
	}
	return false
}

func (h *Handler) runCommand(env modules.Env, cmd string, args []string) {
	mm := h.Modules
	switch cmd {
	case "help", "h", "?":
		replyChat(env, "§b§lcommands")
		replyChat(env, "§f.help §7— this list")
		replyChat(env, "§f.modules §7— list modules with state and settings")
		replyChat(env, "§f.<module> [on|off] §7— toggle / enable / disable, e.g. §f.speed on")
		replyChat(env, "§f.set <module> <setting> <value> §7— change a setting, e.g. §f.set speed mode Motion")
		replyChat(env, "§f.settime [ticks] §7— set & enable SetTime, e.g. §f.settime 13000")
		replyChat(env, "§f.speed [value|on|off] §7— toggle Speed or set its speed (0.05–1.0)")
		replyChat(env, "§f.openconfig §7— open the interactive config: pick a module, tap to change")
		replyChat(env, "§f.test-clickgui [on|off] §7— enable / disable the Windows overlay (ESP, HUD); shown only while Minecraft is focused")

	case "modules", "mods", "list":
		list := mm.List()
		replyChat(env, "§b§lmodules §r§7(%d)", len(list))
		for _, it := range list {
			st := "§cOFF"
			if it.Enabled {
				st = "§aON "
			}
			line := "§f" + it.Name + " §7[" + st + "§7]"
			if sum := modules.SummarizeValues(it.Settings, it.Values); sum != "" {
				line += " §7" + sum
			}
			replyChat(env, "%s", line)
		}

	case "openconfig", "config", "gui", "menu":
		h.openFormMenu(env)

	case "test-clickgui", "clickgui", "overlay":
		if h.SetOverlay == nil {
			replyChat(env, "§cOverlay is not available in this build.")
			return
		}
		cur := false
		if h.OverlayEnabled != nil {
			cur = h.OverlayEnabled()
		}
		on := !cur
		if len(args) > 0 {
			switch strings.ToLower(args[0]) {
			case "on", "true", "1":
				on = true
			case "off", "false", "0":
				on = false
			case "toggle":
				on = !cur
			default:
				replyChat(env, "§cUsage: .test-clickgui [on|off]")
				return
			}
		}
		on = h.SetOverlay(on)
		if on {
			replyChat(env, "§aOverlay §7enabled — ESP / HUD draw while Minecraft is focused; use §f.openconfig §7for the GUI")
		} else {
			replyChat(env, "§cOverlay §7disabled")
		}

	case "set":
		// .set <module> <setting> <value...>
		if len(args) < 3 {
			replyChat(env, "§cUsage: .set <module> <setting> <value> §7(e.g. .set speed speed 0.3)")
			return
		}
		name, ok := mm.Resolve(args[0])
		if !ok {
			replyChat(env, "§cModule not found: §f%s§c. Try .modules", args[0])
			return
		}
		key := args[1]
		raw := strings.Join(args[2:], " ")
		val, err := mm.SetValue(name, key, raw)
		if err != nil {
			replyChat(env, "§c%s", err.Error())
			return
		}
		env.Logf("info", "[%s] .set %s.%s = %s", env.PlayerName(), name, key, modules.FormatValue(val))
		replyChat(env, "§a%s§7.§a%s §7= §f%s", name, key, modules.FormatValue(val))

	case "settime":
		if len(args) == 0 {
			state := "§cOFF"
			if mm.Enabled("SetTime") {
				state = "§aON"
			}
			replyChat(env, "SetTime is %s§7, time=§f%s §7ticks. Usage: §f.settime <0-24000>", state, modules.FormatValue(mm.Value("SetTime", "time")))
			return
		}
		switch strings.ToLower(args[0]) {
		case "on", "off", "toggle":
			h.setModuleEnabled(env, "SetTime", strings.ToLower(args[0]))
			return
		}
		n, err := strconv.Atoi(args[0])
		if err != nil {
			replyChat(env, "§cUsage: .settime <ticks 0-24000> §7(6000 = noon, 13000 = sunset, 18000 = midnight)")
			return
		}
		val, err := mm.SetValue("SetTime", "time", n)
		if err != nil {
			replyChat(env, "§c%s", err.Error())
			return
		}
		mm.SetEnabled("SetTime", true)
		env.Logf("info", "[%s] .settime %d (SetTime enabled)", env.PlayerName(), val)
		replyChat(env, "§aSetTime §7enabled, time = §f%s §7ticks", modules.FormatValue(val))

	case "speed":
		if len(args) == 0 {
			onOff := "§cOFF"
			if mm.Enabled("Speed") {
				onOff = "§aON"
			}
			info, _ := mm.Info("Speed")
			replyChat(env, "Speed is %s§7: §f%s", onOff, modules.SummarizeValues(info.Settings, info.Values))
			replyChat(env, "§7Usage: §f.speed on|off §7· §f.speed <0.05-1.0> §7· §f.set speed jump 0.2")
			return
		}
		switch strings.ToLower(args[0]) {
		case "on", "off", "toggle":
			h.setModuleEnabled(env, "Speed", strings.ToLower(args[0]))
		default:
			val, err := mm.SetValue("Speed", "speed", args[0])
			if err != nil {
				replyChat(env, "§c%s", err.Error())
				return
			}
			mm.SetEnabled("Speed", true)
			env.Logf("info", "[%s] .speed %s (Speed enabled)", env.PlayerName(), modules.FormatValue(val))
			replyChat(env, "§aSpeed §7enabled, speed = §f%s", modules.FormatValue(val))
		}

	default:
		// .<module> [on|off|toggle] — generic toggle by module name.
		name, ok := mm.Resolve(cmd)
		if !ok {
			replyChat(env, "§cModule not found: §f.%s§c. Try §f.help §cor §f.modules", cmd)
			return
		}
		mode := "toggle"
		if len(args) > 0 {
			mode = strings.ToLower(args[0])
		}
		if mode != "toggle" && mode != "on" && mode != "off" {
			replyChat(env, "§cUsage: .%s [on|off] §7or §f.set %s <setting> <value>", cmd, name)
			return
		}
		h.setModuleEnabled(env, name, mode)
	}
}

func (h *Handler) setModuleEnabled(env modules.Env, name, mode string) {
	mm := h.Modules
	var on bool
	switch mode {
	case "on":
		on = true
		if mm.Enabled(name) {
			replyChat(env, "§a%s §7is already enabled", name)
			return
		}
		mm.SetEnabled(name, true)
	case "off":
		on = false
		if !mm.Enabled(name) {
			replyChat(env, "§c%s §7is already disabled", name)
			return
		}
		mm.SetEnabled(name, false)
	default:
		on, _ = mm.Toggle(name)
	}
	env.Logf("info", "[%s] module %s → %v (in-game command)", env.PlayerName(), name, on)
	if on {
		replyChat(env, "§a%s §7enabled", name)
	} else {
		replyChat(env, "§c%s §7disabled", name)
	}
}
