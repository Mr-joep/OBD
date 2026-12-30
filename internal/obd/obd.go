// Package obd asks the engine control unit for data. Only the requests in
// Allowed can be sent; they read data and change nothing in the car.
package obd

import (
	"errors"
	"fmt"
	"strings"
)

// Link carries one request to the engine control unit and returns its reply.
type Link interface {
	Request(req []byte) ([]byte, error)
	Close() error
}

var (
	ErrNoAnswer   = errors.New("the engine control unit does not answer; switch on the ignition")
	ErrNotAllowed = errors.New("this request is not on the read-only list")
	// ErrLost means that the connection to the adapter is gone.
	ErrLost = errors.New("connection to the adapter lost")
)

// Refused is a negative reply from the control unit.
type Refused struct{ Code byte }

func (r Refused) Error() string {
	return fmt.Sprintf("refused by the control unit (code %02X)", r.Code)
}

// identifiers are the UDS data identifiers that may be read.
var identifiers = []struct {
	did  uint16
	name string
}{
	{0xF187, "Part number"},
	{0xF189, "Software version"},
	{0xF191, "Hardware number"},
	{0xF1A3, "Hardware version"},
	{0xF197, "System name"},
}

// Allowed reports whether a request is on the read-only list. Every link checks
// it, so no other part of the program can send anything else.
func Allowed(req []byte) bool {
	switch {
	case len(req) == 1:
		// Stored, pending and permanent fault codes. Clearing is 04: not here.
		return req[0] == 0x03 || req[0] == 0x07 || req[0] == 0x0A
	case len(req) == 2 && req[0] == 0x01:
		return true // current values
	case len(req) == 2 && req[0] == 0x09:
		return req[1] == 0x02 || req[1] == 0x04 // VIN, calibration ID
	case len(req) == 3 && req[0] == 0x22:
		for _, d := range identifiers {
			if d.did == uint16(req[1])<<8|uint16(req[2]) {
				return true
			}
		}
	}
	return false
}

// match checks whether msg answers req. final is false for "please wait" and
// for messages that belong to another request.
func match(req, msg []byte) (final bool, err error) {
	if len(msg) >= 3 && msg[0] == 0x7F && msg[1] == req[0] {
		if msg[2] == 0x78 { // reply follows later
			return false, nil
		}
		return true, Refused{msg[2]}
	}
	if len(msg) < len(req) || msg[0] != req[0]+0x40 {
		return false, nil
	}
	for i := 1; i < len(req); i++ {
		if msg[i] != req[i] {
			return false, nil
		}
	}
	return true, nil
}

// Value describes a live value.
type Value struct {
	PID  uint8  `json:"pid"`
	Name string `json:"name"`
	Unit string `json:"unit"`
	size int
	calc func(d []byte) float64
}

func a(d []byte) float64  { return float64(d[0]) }
func ab(d []byte) float64 { return float64(d[0])*256 + float64(d[1]) }

var values = []Value{
	{0x0C, "Engine speed", "rpm", 2, func(d []byte) float64 { return ab(d) / 4 }},
	{0x0D, "Vehicle speed", "km/h", 1, a},
	{0x04, "Engine load", "%", 1, func(d []byte) float64 { return a(d) * 100 / 255 }},
	{0x11, "Throttle position", "%", 1, func(d []byte) float64 { return a(d) * 100 / 255 }},
	{0x0B, "Intake manifold pressure", "kPa", 1, a},
	{0x33, "Outside air pressure", "kPa", 1, a},
	{0x10, "Air mass flow", "g/s", 2, func(d []byte) float64 { return ab(d) / 100 }},
	{0x0E, "Ignition timing", "° before TDC", 1, func(d []byte) float64 { return a(d)/2 - 64 }},
	{0x05, "Coolant temperature", "°C", 1, func(d []byte) float64 { return a(d) - 40 }},
	{0x5C, "Oil temperature", "°C", 1, func(d []byte) float64 { return a(d) - 40 }},
	{0x0F, "Intake air temperature", "°C", 1, func(d []byte) float64 { return a(d) - 40 }},
	{0x46, "Outside temperature", "°C", 1, func(d []byte) float64 { return a(d) - 40 }},
	{0x06, "Short-term fuel trim", "%", 1, func(d []byte) float64 { return a(d)*100/128 - 100 }},
	{0x07, "Long-term fuel trim", "%", 1, func(d []byte) float64 { return a(d)*100/128 - 100 }},
	{0x2F, "Fuel level", "%", 1, func(d []byte) float64 { return a(d) * 100 / 255 }},
	{0x42, "Control unit voltage", "V", 2, func(d []byte) float64 { return ab(d) / 1000 }},
	{0x1F, "Time since engine start", "s", 2, ab},
}

// Supported returns the known values that this car offers.
func Supported(l Link) ([]Value, error) {
	have := map[uint8]bool{}
	for base := 0; base <= 0x40; base += 0x20 {
		r, err := l.Request([]byte{0x01, byte(base)})
		var refused Refused
		if base > 0 && errors.As(err, &refused) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(r) < 6 {
			return nil, fmt.Errorf("unexpected reply % X", r)
		}
		for i := 0; i < 32; i++ {
			if r[2+i/8]&(0x80>>(i%8)) != 0 {
				have[uint8(base+i+1)] = true
			}
		}
		if !have[uint8(base+0x20)] {
			break // the next group does not exist
		}
	}
	out := []Value{}
	for _, v := range values {
		if have[v.PID] {
			out = append(out, v)
		}
	}
	return out, nil
}

// Read reads one live value.
func Read(l Link, pid uint8) (Value, float64, error) {
	for _, v := range values {
		if v.PID != pid {
			continue
		}
		r, err := l.Request([]byte{0x01, pid})
		if err != nil {
			return v, 0, err
		}
		if len(r) < 2+v.size {
			return v, 0, fmt.Errorf("unexpected reply % X", r)
		}
		return v, v.calc(r[2:]), nil
	}
	return Value{}, 0, fmt.Errorf("unknown value %02X", pid)
}

// Fault is a stored fault code.
type Fault struct {
	Code string `json:"code"`
	Kind string `json:"kind"`
}

// Faults reads all emission-related fault codes of the engine.
func Faults(l Link) ([]Fault, error) {
	out := []Fault{}
	for _, k := range []struct {
		mode byte
		name string
	}{{0x03, "Stored"}, {0x07, "Pending"}, {0x0A, "Permanent"}} {
		r, err := l.Request([]byte{k.mode})
		var refused Refused
		if errors.As(err, &refused) && k.mode != 0x03 {
			continue // optional in some cars
		}
		if k.mode == 0x0A && errors.Is(err, ErrNoAnswer) {
			continue // cars without permanent codes may stay silent
		}
		if err != nil {
			return nil, err
		}
		if len(r) < 2 || len(r) < 2+2*int(r[1]) {
			return nil, fmt.Errorf("unexpected reply % X", r)
		}
		for i := 0; i < int(r[1]); i++ {
			out = append(out, Fault{faultCode(r[2+2*i], r[3+2*i]), k.name})
		}
	}
	return out, nil
}

func faultCode(hi, lo byte) string {
	return fmt.Sprintf("%c%X%X%02X", "PCBU"[hi>>6], hi>>4&3, hi&0x0F, lo)
}

// Item is a piece of information about the control unit.
type Item struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Identify reads who the engine control unit is.
func Identify(l Link) ([]Item, error) {
	out := []Item{}
	add := func(name string, req []byte, skip int) error {
		r, err := l.Request(req)
		var refused Refused
		if errors.As(err, &refused) {
			out = append(out, Item{name, "not available"})
			return nil
		}
		if err != nil {
			return err
		}
		out = append(out, Item{name, printable(r[min(skip, len(r)):])})
		return nil
	}
	if err := add("VIN", []byte{0x09, 0x02}, 3); err != nil {
		return nil, err
	}
	for _, d := range identifiers {
		if err := add(d.name, []byte{0x22, byte(d.did >> 8), byte(d.did)}, 3); err != nil {
			return nil, err
		}
	}
	return out, add("Calibration ID", []byte{0x09, 0x04}, 3)
}

func printable(b []byte) string {
	s := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return ' '
		}
		return r
	}, string(b2latin(b))))
	if s == "" && len(b) > 0 {
		return fmt.Sprintf("% X", b)
	}
	return s
}

// b2latin keeps one rune per byte, so that odd bytes do not merge.
func b2latin(b []byte) []rune {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return r
}
