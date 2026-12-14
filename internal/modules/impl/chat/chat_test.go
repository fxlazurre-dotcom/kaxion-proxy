package chat

import (
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
	"kaxiom/internal/modules/moduletest"
)

func setup(t *testing.T, enabled string) (*modules.Manager, *moduletest.Env) {
	t.Helper()
	m := modules.NewManager()
	Register(m)
	if !m.SetEnabled(enabled, true) {
		t.Fatalf("no module %q", enabled)
	}
	return m, moduletest.New("Steve", 100)
}

func TestChatSuffixOnlyModifiesChat(t *testing.T) {
	m, env := setup(t, "Chat Suffix")

	in := &packet.Text{TextType: packet.TextTypeChat, Message: "gg"}
	out := m.Process(env, modules.Serverbound, in)
	if len(out) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(out))
	}
	if got := out[0].(*packet.Text).Message; got != "gg"+defaultChatSuffix {
		t.Errorf("message = %q", got)
	}
	if in.Message != "gg" {
		t.Errorf("original packet was mutated: %q", in.Message)
	}
	// Custom suffix from settings.
	if _, err := m.SetValue("Chat Suffix", "suffix", " | kx"); err != nil {
		t.Fatal(err)
	}
	out = m.Process(env, modules.Serverbound, &packet.Text{TextType: packet.TextTypeChat, Message: "hi"})
	if got := out[0].(*packet.Text).Message; got != "hi | kx" {
		t.Errorf("message with custom suffix = %q", got)
	}
	// Empty suffix disables the change.
	if _, err := m.SetValue("Chat Suffix", "suffix", ""); err != nil {
		t.Fatal(err)
	}
	same := &packet.Text{TextType: packet.TextTypeChat, Message: "hi"}
	if out := m.Process(env, modules.Serverbound, same); out[0] != same {
		t.Error("empty suffix must pass the packet through")
	}
	// Popup / clientbound text must pass through unchanged.
	popup := &packet.Text{TextType: packet.TextTypePopup, Message: "hello"}
	if out := m.Process(env, modules.Serverbound, popup); out[0] != popup {
		t.Error("non-chat text should not be replaced")
	}
	cb := &packet.Text{TextType: packet.TextTypeChat, Message: "hi"}
	if out := m.Process(env, modules.Clientbound, cb); out[0] != cb {
		t.Error("clientbound chat should not be modified")
	}
}

func TestChatBypassUnicode(t *testing.T) {
	m, env := setup(t, "ChatBypass")

	in := &packet.Text{TextType: packet.TextTypeChat, Message: "hello 123!"}
	out := m.Process(env, modules.Serverbound, in)
	if len(out) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(out))
	}
	got := out[0].(*packet.Text)
	var want strings.Builder
	for _, r := range "hello 123!" {
		if r >= '!' && r <= 128 {
			want.WriteRune(r + 65248)
		} else {
			want.WriteRune(r)
		}
	}
	if got.Message != want.String() {
		t.Errorf("bypassed = %q, want %q", got.Message, want.String())
	}
	if in.Message != "hello 123!" {
		t.Errorf("original packet was mutated: %q", in.Message)
	}
	// FilteredMessage is updated when the client sent one.
	filtered := &packet.Text{TextType: packet.TextTypeChat, Message: "abc", FilteredMessage: protocol.Option("abc")}
	out = m.Process(env, modules.Serverbound, filtered)
	text := out[0].(*packet.Text)
	if fm, _ := text.FilteredMessage.Value(); fm != text.Message {
		t.Errorf("FilteredMessage = %q, want %q", fm, text.Message)
	}

	// An outgoing whisper is bypassed too; text with a source name (a message
	// relayed by the server) is not.
	whisper := &packet.Text{TextType: packet.TextTypeWhisper, Message: "psst"}
	if out := m.Process(env, modules.Serverbound, whisper); out[0].(*packet.Text).Message == "psst" {
		t.Error("outgoing whisper was not bypassed")
	}
	fromServer := &packet.Text{TextType: packet.TextTypeChat, SourceName: "Alex", Message: "hi"}
	if out := m.Process(env, modules.Serverbound, fromServer); out[0] != fromServer {
		t.Error("chat with a source name must pass through untouched")
	}
	cb := &packet.Text{TextType: packet.TextTypeChat, Message: "hi"}
	if out := m.Process(env, modules.Clientbound, cb); out[0] != cb {
		t.Error("clientbound text must not be bypassed")
	}
	// A message without convertible characters passes through untouched.
	plain := &packet.Text{TextType: packet.TextTypeChat, Message: "привет"}
	if out := m.Process(env, modules.Serverbound, plain); out[0] != plain {
		t.Error("non-ASCII message must pass through untouched")
	}

	// RandomUnicode with chance 1 converts everything, chance 0.05 only some.
	if _, err := m.SetValue("ChatBypass", "mode", "RandomUnicode"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetValue("ChatBypass", "chance", 1.0); err != nil {
		t.Fatal(err)
	}
	out = m.Process(env, modules.Serverbound, &packet.Text{TextType: packet.TextTypeChat, Message: "go"})
	if got := out[0].(*packet.Text).Message; got != string(rune('g'+65248))+string(rune('o'+65248)) {
		t.Errorf("RandomUnicode chance=1 = %q", got)
	}
	if _, err := m.SetValue("ChatBypass", "chance", 0.05); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("a", 200)
	out = m.Process(env, modules.Serverbound, &packet.Text{TextType: packet.TextTypeChat, Message: long})
	msg := out[0].(*packet.Text).Message
	if len([]rune(msg)) != len(long) {
		t.Fatalf("RandomUnicode changed the character count: %d", len([]rune(msg)))
	}
	if msg == long || msg == strings.Repeat(string(rune('a'+65248)), 200) {
		t.Errorf("RandomUnicode chance=0.05 should convert only some characters")
	}
}

func TestChatBypassThenSuffix(t *testing.T) {
	// Pipeline order: ChatBypass runs before ChatSuffix, so the bypassed text
	// gets the readable watermark appended.
	m := modules.NewManager()
	Register(m)
	m.SetEnabled("ChatBypass", true)
	m.SetEnabled("Chat Suffix", true)
	env := moduletest.New("Steve", 100)
	out := m.Process(env, modules.Serverbound, &packet.Text{TextType: packet.TextTypeChat, Message: "gg"})
	got := out[0].(*packet.Text).Message
	if !strings.HasSuffix(got, defaultChatSuffix) {
		t.Errorf("suffix missing after bypass: %q", got)
	}
	if want := string(rune('g'+65248)) + string(rune('g'+65248)) + defaultChatSuffix; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}
