package motion

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// ClickTP teleports the client-side player onto a block when it is clicked
// (UseItem transaction with ClickBlock action): a MovePlayer teleport to the
// block centre + 2.62 blocks up is sent to the client.
type ClickTP struct{}

func (*ClickTP) Name() string                { return "ClickTP" }
func (*ClickTP) Category() string            { return "Motion" }
func (*ClickTP) Settings() []modules.Setting { return nil }
func (*ClickTP) Description() string {
	return "Teleports you onto a block when you click it: clicking a block sends a client-side teleport (MovePlayer, command cause) to the block centre + 2.62 blocks up. The server does not validate the move, so it can rubber-band you back."
}

func (*ClickTP) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, _ modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	tx, ok := pk.(*packet.InventoryTransaction)
	if !ok {
		return nil, modules.Pass
	}
	use, ok := tx.TransactionData.(*protocol.UseItemTransactionData)
	if !ok || use.ActionType != protocol.UseItemActionClickBlock {
		return nil, modules.Pass
	}
	runtimeID := env.LocalRuntimeID()
	if runtimeID == 0 {
		return nil, modules.Pass
	}
	pitch, yaw, headYaw := env.Local().Rotation()
	block := use.BlockPosition
	move := &packet.MovePlayer{
		EntityRuntimeID: runtimeID,
		Position:        mgl32.Vec3{float32(block.X()) + 0.5, float32(block.Y()) + 2.62, float32(block.Z()) + 0.5},
		Pitch:           pitch,
		Yaw:             yaw,
		HeadYaw:         headYaw,
		Mode:            packet.MoveModeTeleport,
		OnGround:        true,
		TeleportData:    protocol.Option(protocol.TeleportData{TeleportCause: packet.TeleportCauseCommand}),
	}
	if err := env.SendToClient(move); err != nil {
		env.Logf("error", "clicktp: send teleport: %v", err)
		return nil, modules.Pass
	}
	env.Logf("debug", "clicktp: teleport to (%.1f, %.1f, %.1f)", move.Position[0], move.Position[1], move.Position[2])
	return nil, modules.Pass
}
