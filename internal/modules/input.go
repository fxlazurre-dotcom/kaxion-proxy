package modules

import (
	"math"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// inputEpsilon is the dead zone below which a movement axis counts as zero.
const inputEpsilon = 1e-4

// MoveInput returns the local-space movement input of a PlayerAuthInput
// (X = strafe right, Y = forward) and the source it came from.
//
// Touch/controller input is reported in AnalogueMoveVector. Keyboard input on
// Windows/Linux often leaves it at zero, so the directional input flags
// (Up/Down/Left/Right and the diagonal combinations) are used as a fallback.
// The flag-derived vector is normalised to length 1 for diagonals, matching
// analogue input, and uses the same sign convention as the analogue vector:
// right (D) = negative X, left (A) = positive X. At yaw 0 forward is +Z, so
// strafing right must move towards -X.
func MoveInput(p *packet.PlayerAuthInput) (mx, my float32, source string) {
	mx, my = p.AnalogueMoveVector.X(), p.AnalogueMoveVector.Y()
	if Abs32(mx) > inputEpsilon || Abs32(my) > inputEpsilon {
		return mx, my, "analogue"
	}
	in := p.InputData
	up := in.Load(packet.InputFlagUp) || in.Load(packet.InputFlagUpLeft) || in.Load(packet.InputFlagUpRight) || in.Load(packet.InputFlagWantUp)
	down := in.Load(packet.InputFlagDown) || in.Load(packet.InputFlagDownLeft) || in.Load(packet.InputFlagDownRight) || in.Load(packet.InputFlagWantDown)
	left := in.Load(packet.InputFlagLeft) || in.Load(packet.InputFlagUpLeft) || in.Load(packet.InputFlagDownLeft)
	right := in.Load(packet.InputFlagRight) || in.Load(packet.InputFlagUpRight) || in.Load(packet.InputFlagDownRight)
	if up {
		my++
	}
	if down {
		my--
	}
	if right {
		mx--
	}
	if left {
		mx++
	}
	if mx == 0 && my == 0 {
		return 0, 0, ""
	}
	if l := float32(math.Hypot(float64(mx), float64(my))); l > 1 {
		mx /= l
		my /= l
	}
	return mx, my, "keys"
}

// WithInputFlag returns a copy of flags with flag idx set or cleared.
func WithInputFlag(flags protocol.InputFlags, idx int, on bool) protocol.InputFlags {
	size := flags.Len()
	if size <= idx {
		size = idx + 1
	}
	nf := protocol.NewInputFlags(size)
	for i := 0; i < flags.Len() && i < size; i++ {
		if flags.Load(i) {
			nf.Set(i)
		}
	}
	if on {
		nf.Set(idx)
	} else {
		nf.Unset(idx)
	}
	return nf
}

// Abs32 returns the absolute value of v.
func Abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
