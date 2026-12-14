package modules

import (
	"fmt"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Describe renders a compact one-line summary of a packet for logs.
func Describe(pk packet.Packet) string {
	switch p := pk.(type) {
	case *packet.Text:
		return fmt.Sprintf("Text(type=%d src=%q msg=%q)", p.TextType, p.SourceName, p.Message)
	case *packet.PlayStatus:
		return fmt.Sprintf("PlayStatus(status=%d)", p.Status)
	case *packet.Disconnect:
		return fmt.Sprintf("Disconnect(reason=%q)", p.Message)
	case *packet.SetTime:
		return fmt.Sprintf("SetTime(time=%d)", p.Time)
	case *packet.Respawn:
		return fmt.Sprintf("Respawn(state=%d)", p.State)
	case *packet.SetActorMotion:
		return fmt.Sprintf("SetActorMotion(entity=%d velocity=(%.3f,%.3f,%.3f))", p.EntityRuntimeID, p.Velocity[0], p.Velocity[1], p.Velocity[2])
	case *packet.ModalFormRequest:
		return fmt.Sprintf("ModalFormRequest(formID=%d data=%d bytes)", p.FormID, len(p.FormData))
	case *packet.ModalFormResponse:
		return fmt.Sprintf("ModalFormResponse(formID=%d)", p.FormID)
	}
	return fmt.Sprintf("%T", pk)
}
