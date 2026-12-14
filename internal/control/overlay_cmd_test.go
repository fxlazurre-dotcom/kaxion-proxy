package control

import (
	"strings"
	"testing"
)

func TestChatCommandTestClickGUI(t *testing.T) {
	h, _, env := newTestHandler()
	if !h.Handle(env, chatText(".test-clickgui on")) {
		t.Fatal(".test-clickgui must be consumed")
	}
	if !strings.Contains(env.lastText(), "not available") {
		t.Errorf("without overlay hook reply = %q", env.lastText())
	}

	on := false
	h.OverlayEnabled = func() bool { return on }
	h.SetOverlay = func(v bool) bool { on = v; return on }

	env.toClient = nil
	h.Handle(env, chatText(".test-clickgui on"))
	if !on || !strings.Contains(env.lastText(), "Overlay") || !strings.Contains(env.lastText(), "enabled") {
		t.Errorf("on: state=%v reply=%q", on, env.lastText())
	}
	h.Handle(env, chatText(".overlay off"))
	if on || !strings.Contains(env.lastText(), "disabled") {
		t.Errorf("off alias: state=%v reply=%q", on, env.lastText())
	}
	h.Handle(env, chatText(".clickgui"))
	if !on {
		t.Error("no-arg command should toggle the overlay")
	}
	h.Handle(env, chatText(".test-clickgui maybe"))
	if !on || !strings.Contains(env.lastText(), "Usage") {
		t.Errorf("invalid arg: state=%v reply=%q", on, env.lastText())
	}
	// Help mentions the command.
	env.toClient = nil
	h.Handle(env, chatText(".help"))
	found := false
	for _, r := range env.textReplies() {
		if strings.Contains(r, "test-clickgui") {
			found = true
		}
	}
	if !found {
		t.Error(".help must mention test-clickgui")
	}
}
