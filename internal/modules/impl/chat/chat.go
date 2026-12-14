// Package chat contains modules that modify the chat.
package chat

import (
	"math/rand/v2"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Register adds the chat modules to m.
func Register(m *modules.Manager) {
	m.Register(&ChatBypass{}, false)
	m.Register(&ChatSuffix{}, false)
}

// ---------------------------------------------------------------------------
// ChatBypass
// ---------------------------------------------------------------------------

// ChatBypass replaces ASCII characters of outgoing chat messages with their
// full-width Unicode look-alikes (U+FF01..) so simple word filters do not match.
// Mode "Unicode" converts every convertible character, "RandomUnicode" converts
// each one with the configured probability.
type ChatBypass struct{}

func (*ChatBypass) Name() string     { return "ChatBypass" }
func (*ChatBypass) Category() string { return "Chat" }
func (*ChatBypass) Description() string {
	return "Converts ASCII characters of outgoing chat to full-width Unicode look-alikes so chat filters do not match. Unicode = every character, RandomUnicode = each character with the configured chance."
}
func (*ChatBypass) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "mode", Label: "Mode", Type: modules.TypeEnum, Default: "Unicode", Options: []string{"Unicode", "RandomUnicode"}},
		{Key: "chance", Label: "Chance", Type: modules.TypeFloat, Default: 0.4, Min: 0.05, Max: 1, Step: 0.05},
	}
}

func (*ChatBypass) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	t, ok := pk.(*packet.Text)
	if !ok || !IsOutgoingChat(t) || t.Message == "" {
		return nil, modules.Pass
	}
	mode := vals.String("mode", "Unicode")
	chance := vals.Float("chance", 0.4)
	random := mode == "RandomUnicode"
	var b strings.Builder
	b.Grow(len(t.Message) * 3)
	changed := false
	for _, r := range t.Message {
		if r >= '!' && r <= 128 && (!random || rand.Float64() < chance) {
			b.WriteRune(r + 65248)
			changed = true
		} else {
			b.WriteRune(r)
		}
	}
	if !changed {
		return nil, modules.Pass
	}
	out := b.String()
	cp := *t
	cp.Message = out
	if _, present := cp.FilteredMessage.Value(); present {
		cp.FilteredMessage = protocol.Option(out)
	}
	return []packet.Packet{&cp}, modules.Replace
}

// IsOutgoingChat reports whether a Text packet is a chat/whisper typed by the
// local player: chat or whisper without a source name, XUID or platform chat id.
func IsOutgoingChat(t *packet.Text) bool {
	return (t.TextType == packet.TextTypeChat || t.TextType == packet.TextTypeWhisper) &&
		t.SourceName == "" && t.XUID == "" && t.PlatformChatID == ""
}

// ---------------------------------------------------------------------------
// ChatSuffix
// ---------------------------------------------------------------------------

// ChatSuffix appends a watermark to every chat message the client sends.
type ChatSuffix struct{}

const defaultChatSuffix = " ᴋᴀxɪᴏᴍ"

func (*ChatSuffix) Name() string     { return "Chat Suffix" }
func (*ChatSuffix) Category() string { return "Chat" }
func (*ChatSuffix) Description() string {
	return "Appends a watermark to every chat message sent from the game. Configure it with /set chatsuffix suffix <text> or the in-game form (.openconfig)."
}
func (*ChatSuffix) Settings() []modules.Setting {
	return []modules.Setting{{
		Key: "suffix", Label: "Suffix", Type: modules.TypeString, Default: defaultChatSuffix,
	}}
}

func (*ChatSuffix) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	t, ok := pk.(*packet.Text)
	if !ok || t.TextType != packet.TextTypeChat || t.Message == "" {
		return nil, modules.Pass
	}
	suffix := vals.String("suffix", defaultChatSuffix)
	if suffix == "" {
		return nil, modules.Pass
	}
	cp := *t
	cp.Message += suffix
	return []packet.Packet{&cp}, modules.Replace
}
