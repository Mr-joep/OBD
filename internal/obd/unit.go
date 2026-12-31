package obd

import (
	"fmt"
	"math/bits"
	"strings"
)

// Unit is the address of a control unit on the CAN bus. The zero Unit is the
// engine, whatever its address is.
type Unit struct {
	Request, Reply uint32
	Extended       bool // 29-bit IDs
}

// everyone is the address that all control units listen to.
var everyone = map[bool]uint32{false: 0x7DF, true: 0x18DB33F1}

// unitOf returns the control unit that sends with this ID.
func unitOf(reply uint32, extended bool) (Unit, bool) {
	switch {
	case !extended && reply >= 0x7E8 && reply <= 0x7EF:
		return Unit{reply - 8, reply, false}, true
	case extended && reply&0xFFFFFF00 == 0x18DAF100:
		return Unit{0x18DA00F1 | reply&0xFF<<8, reply, true}, true
	}
	return Unit{}, false
}

// broadcast is u for cars that ignore questions to one control unit: they are
// asked with the address of everyone, and only the reply of u counts.
func (u Unit) broadcast() Unit {
	u.Request = everyone[u.Extended]
	return u
}

func (u Unit) isBroadcast() bool { return u.Request == everyone[u.Extended] }

// flow is the address for flow control. That never goes to everyone.
func (u Unit) flow() uint32 {
	if v, ok := unitOf(u.Reply, u.Extended); ok && u.Request == everyone[u.Extended] {
		return v.Request
	}
	return u.Request
}

func (u Unit) String() string {
	switch {
	case u == Unit{}:
		return "Engine"
	case u.Extended:
		return fmt.Sprintf("Control unit %02X", u.Reply&0xFF)
	}
	return fmt.Sprintf("Control unit %03X", u.flow())
}

// found is a control unit that answered the question which PIDs it has.
type found struct {
	unit Unit
	pids int // how many standard values it offers
}

func newFound(u Unit, reply []byte) (found, bool) {
	if len(reply) < 6 || reply[0] != 0x41 || reply[1] != 0 {
		return found{}, false
	}
	n := 0
	for _, b := range reply[2:6] {
		n += bits.OnesCount8(b)
	}
	return found{u, n}, true
}

// engineFirst sorts the engine to the front: it offers the most values.
func engineFirst(fs []found) []Unit {
	best := 0
	for i, f := range fs {
		if f.pids > fs[best].pids || f.pids == fs[best].pids && f.unit.Request < fs[best].unit.Request {
			best = i
		}
	}
	var out []Unit
	if len(fs) > 0 {
		out = append(out, fs[best].unit)
	}
	for i, f := range fs {
		if i != best {
			out = append(out, f.unit)
		}
	}
	return out
}

// addressed is a Link that can reach more than the engine.
type addressed interface {
	// Units returns the control units that answer, the engine first.
	Units() ([]Unit, error)
	// RequestTo asks one control unit. size is the length of the reply, or 0
	// if it is unknown.
	RequestTo(u Unit, req []byte, size int) ([]byte, error)
}

func requestTo(l Link, u Unit, req []byte, size int) ([]byte, error) {
	if a, ok := l.(addressed); ok {
		return a.RequestTo(u, req, size)
	}
	return l.Request(req)
}

// unitNames tells what a control unit is from the start of its calibration ID.
var unitNames = []struct{ maker, start, name string }{
	{"Honda", "37805", "Engine"},
	{"Honda", "37806", "Gearbox"},
	{"Honda", "1K101", hybridUnit},
	{"Honda", "1K001", "Electric motor"},
}

const hybridUnit = "Hybrid battery"

func nameUnit(maker, calibration string, u Unit, engine bool) string {
	for _, n := range unitNames {
		if n.maker == maker && strings.HasPrefix(calibration, n.start) {
			return n.name
		}
	}
	switch {
	case engine:
		return "Engine"
	case !u.Extended && u.flow() == 0x7E1:
		return "Gearbox" // by convention
	}
	return u.String()
}
