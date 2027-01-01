package obd

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// AllowedInScan reports whether a request may be sent during a scan. Next to
// everything in Allowed it lets through reading of what the app does not know
// yet. Nothing on it changes anything in the car.
func AllowedInScan(req []byte) bool {
	if Allowed(req) {
		return true
	}
	if len(req) < 2 {
		return false
	}
	switch req[0] {
	case 0x02: // values at the moment of a fault: PID and which moment
		return len(req) == 3
	case 0x06, 0x09: // test results; information about the car
		return len(req) == 2
	case 0x19: // faults, and what was stored with a fault
		return len(req) == 3 && req[1] == 0x02 || len(req) == 6 && (req[1] == 0x04 || req[1] == 0x06)
	case 0x1A, 0x21: // the forerunners of service 22
		return len(req) == 2
	case 0x22:
		return len(req)%2 == 1 && len(req) <= 1+2*maxDIDs
	}
	return false
}

// Network is how the control units of a car are reached.
type Network struct {
	Protocol      int  `json:"protocol"` // the number that an ELM327 gives it
	Extended      bool `json:"extended"` // 29-bit IDs
	BroadcastOnly bool `json:"broadcast_only"`
	Older         bool `json:"older,omitempty"` // from before CAN
}

// Target is a control unit that can be scanned.
type Target struct {
	Unit
	Name     string
	Standard bool // answers the standard questions
	// Shared means that it is only reached with the address of everyone. Only
	// standard questions may go there.
	Shared bool
}

type scanLink interface {
	ScanTo(u Unit, req []byte) ([]byte, error)
	Network() Network
}

// Ask sends one request of a scan and returns the whole reply.
func (r *Reader) Ask(u Unit, req []byte) ([]byte, error) {
	l, ok := r.link.(scanLink)
	if !ok {
		return nil, errors.New("this adapter cannot scan")
	}
	return l.ScanTo(u, req)
}

func (r *Reader) Network() Network {
	if l, ok := r.link.(scanLink); ok {
		return l.Network()
	}
	return Network{}
}

// Adapter describes the ELM327; ok is false for a CAN adapter.
func (r *Reader) Adapter() (version string, countsLines bool, log []string, ok bool) {
	e, ok := r.link.(*ELM)
	if !ok {
		return "", false, nil, false
	}
	return e.Version, e.CountsLines(), e.Log(), true
}

// AdapterVoltage is the battery voltage as the adapter measures it.
func (r *Reader) AdapterVoltage() (float64, bool) {
	if e, ok := r.link.(*ELM); ok {
		return e.Voltage()
	}
	return 0, false
}

// Targets returns every control unit that can be scanned, after Detect. Of an
// unknown make only the standard addresses are tried.
func (r *Reader) Targets(progress func(string)) ([]Target, error) {
	units := r.known()
	var out []Target
	for _, u := range units {
		out = append(out, Target{u.Unit, u.name, true, u.isBroadcast()})
	}
	modules, err := r.scan(progress)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	unknown := modulesOf(r.make) == nil
	r.mu.Unlock()
	n := r.Network()
	if s, ok := r.link.(scanner); ok && unknown && !n.Extended && !n.BroadcastOnly && !n.Older {
		progress("Looking for control units at the standard addresses…")
		var ask []Unit
		for id := uint32(0x7E0); id <= 0x7E7; id++ {
			ask = append(ask, Unit{id, id + 8, false})
		}
		present, err := s.Present(ask)
		if err != nil {
			return nil, err
		}
		modules = slices.Clone(modules)
		for _, u := range present {
			modules = append(modules, module{u, nameUnit("", "", u, u.Request == 0x7E0)})
		}
	}
	for _, m := range modules {
		if !slices.ContainsFunc(out, func(t Target) bool { return t.Unit == m.unit }) {
			out = append(out, Target{Unit: m.unit, Name: m.name})
		}
	}
	return out, nil
}

// KnownIdentifiers returns the identifiers that the app knows for a control
// unit of this car, whether the car offers them or not.
func (r *Reader) KnownIdentifiers(t Target) []uint16 {
	r.mu.Lock()
	m := r.make
	r.mu.Unlock()
	var out []uint16
	add := func(list []Value) {
		for _, v := range list {
			for _, p := range v.parts {
				if !slices.Contains(out, p.id) {
					out = append(out, p.id)
				}
			}
		}
	}
	units := r.known()
	switch {
	case m.vag && t.Unit == units[0].Unit:
		add(vagValues)
	case m.psa && t.Unit == psaEngineUnit:
		add(psaValues)
	case m.name == "Honda" && t.Name == hybridUnit:
		add(hondaValues)
	}
	for _, v := range publicValues(m) {
		if publicUnits[v.in] == t.Unit && v.mode == 0x22 {
			add([]Value{v})
		}
	}
	slices.Sort(out)
	return out
}

// Family is how a maker numbers its identifiers.
func (c Car) Family() string {
	switch {
	case c.VAG:
		return "vag"
	case c.PSA:
		return "psa"
	}
	return strings.ToLower(c.Maker)
}

// Supported lists what a control unit offers according to its reply to the
// question for group base, which covers the 32 numbers after it. It is used by
// services 01, 02, 06 and 09. more tells that there is a next group.
func Supported(base byte, bits []byte) (list []byte, more bool) {
	for i := 0; i < 32 && i/8 < len(bits); i++ {
		if bits[i/8]&(0x80>>(i%8)) == 0 {
			continue
		}
		if i == 31 {
			return list, base < 0xE0
		}
		list = append(list, base+byte(i)+1)
	}
	return list, false
}

// Hex writes a request or reply the way a scan file does.
func Hex(b []byte) string { return fmt.Sprintf("%X", b) }

// Address writes a CAN ID with 3 or 8 digits; the zero Unit has none.
func (u Unit) Address() (request, reply string) {
	switch {
	case u == Unit{}:
		return "", ""
	case u.Extended:
		return fmt.Sprintf("%08X", u.Request), fmt.Sprintf("%08X", u.Reply)
	}
	return fmt.Sprintf("%03X", u.Request), fmt.Sprintf("%03X", u.Reply)
}

// IsVIN tells whether 17 characters look like a VIN.
func IsVIN(s string) bool {
	if len(s) != 17 {
		return false
	}
	digits, letters := 0, 0
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c >= 'A' && c <= 'Z' && !strings.ContainsRune("IOQ", c):
			letters++
		default:
			return false
		}
	}
	return digits >= 3 && letters >= 2
}

// KnownVIN tells whether 17 characters are the VIN of a make that the app
// knows.
func KnownVIN(s string) bool {
	_, ok := makerOf(s)
	return ok && IsVIN(s)
}
