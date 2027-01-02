// Package obd asks the engine control unit for data. The requests in Allowed
// and AllowedInScan read data and change nothing in the car. The only exception
// is clearing fault codes and resetting the service counters, which have their
// own way in clear.go and service.go.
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
	case len(req) >= 2 && len(req) <= 1+maxPIDs && req[0] == 0x01:
		return true // current values, one or several
	case len(req) == 2 && req[0] == 0x21:
		return readable21[req[1]] // some values of Toyota
	case string(req) == "\x3E\x00":
		return true // "is anyone there?"
	case string(req) == "\x19\x02\x09", string(req) == "\x19\x02\x08", string(req) == "\x18\x02\xFF\x00", string(req) == "\x17\xFF\x00":
		return true // list of faults; clearing is 14: not here
	case len(req) == 6 && req[0] == 0x19 && req[1] == 0x06 && req[5] == 0xFF:
		return true // what was stored with one fault
	case len(req) == 2 && req[0] == 0x09:
		return req[1] == 0x02 || req[1] == 0x04 // VIN, calibration ID
	case len(req) >= 3 && len(req) <= 1+2*maxDIDs && len(req)%2 == 1 && req[0] == 0x22:
		for i := 1; i < len(req); i += 2 {
			if !readable[uint16(req[i])<<8|uint16(req[i+1])] {
				return false
			}
		}
		return true
	}
	return false
}

// readable holds every identifier that may be read with service 22.
var readable = func() map[uint16]bool {
	m := map[uint16]bool{0xF080: true, vagOdometer: true, vagEngineOdometer: true, fordOdometer: true, niOdometer: true, 0x2243: true, signDate: true, signShop: true} // who a PSA control unit is, and the mileage
	for _, d := range identifiers {
		m[d.did] = true
	}
	for _, list := range append([][]Value{vagValues, hondaValues, psaValues}, publicLists...) {
		for _, v := range list {
			if v.mode != 0x22 {
				continue
			}
			for _, p := range v.parts {
				m[p.id] = true
			}
		}
	}
	return m
}()

// readable21 holds what may be read with service 21.
var readable21 = func() map[byte]bool {
	m := map[byte]bool{}
	for _, list := range publicLists {
		for _, v := range list {
			if v.mode == 0x21 {
				m[byte(v.parts[0].id)] = true
			}
		}
	}
	return m
}()

// match checks whether msg answers req. final is false for "please wait" and
// for messages that belong to another request.
func match(req, msg []byte) (final bool, err error) {
	if len(msg) >= 3 && msg[0] == 0x7F && msg[1] == req[0] {
		if msg[2] == 0x78 { // reply follows later
			return false, nil
		}
		return true, Refused{msg[2]}
	}
	if req[0] == 0x04 { // done, without anything behind it
		return len(msg) > 0 && msg[0] == 0x44, nil
	}
	if req[0] == 0x14 {
		return len(msg) > 0 && msg[0] == 0x54, nil
	}
	if req[0] == 0x2E { // only repeats what was written, not the value
		return len(msg) >= 3 && msg[0] == 0x6E && msg[1] == req[1] && msg[2] == req[2], nil
	}
	if len(msg) < 2 || msg[0] != req[0]+0x40 {
		return false, nil
	}
	if n := idSize(req[0]); (req[0] == 0x01 || req[0] == 0x22) && len(req) > 1+n {
		// Several questions at once: the car skips what it does not know.
		for i := 1; i < len(req) && len(msg) > n; i += n {
			if string(msg[1:1+n]) == string(req[i:i+n]) {
				return true, nil
			}
		}
		return false, nil
	}
	switch req[0] {
	case 0x17, 0x18:
		return true, nil // the rest is a count
	case 0x19: // then which kinds of faults it knows, or the fault itself
		return msg[1] == req[1] && (len(req) < 5 || len(msg) >= 5 && string(msg[2:5]) == string(req[2:5])), nil
	}
	if len(msg) < len(req) {
		return false, nil
	}
	for i := 1; i < len(req); i++ {
		if msg[i] != req[i] {
			return false, nil
		}
	}
	return true, nil
}

// Fault is a stored fault code.
type Fault struct {
	Unit string `json:"unit"` // the control unit that reports it
	Code string `json:"code"`
	Kind string `json:"kind"`
	Text string `json:"text"` // filled in by the program; here only why a unit was not read
	// What the control unit stored with the fault, by its own clock. Empty if
	// it is not known.
	When string  `json:"when,omitempty"` // such as "2026-12-19 19:46"
	KM   int     `json:"km,omitempty"`
	raw  [3]byte // only of the Volkswagen Group: as the control unit gave it
}

// Same tells whether it is the same fault, whatever its description is.
func (f Fault) Same(g Fault) bool { return f.Unit == g.Unit && f.Code == g.Code && f.Kind == g.Kind }

// faultsOf reads the emission-related fault codes of one control unit.
// permanent becomes false when the car does not know permanent codes.
func faultsOf(l Link, u Unit, permanent *bool) ([]Fault, error) {
	out := []Fault{}
	for _, k := range []struct {
		mode byte
		name string
	}{{0x03, "Stored"}, {0x07, "Pending"}, {0x0A, "Permanent"}} {
		if k.mode == 0x0A && !*permanent {
			continue
		}
		r, err := requestTo(l, u, []byte{k.mode}, 0)
		var refused Refused
		if errors.As(err, &refused) && k.mode != 0x03 {
			continue // optional in some cars
		}
		if k.mode == 0x0A && errors.Is(err, ErrNoAnswer) {
			*permanent = false
			continue // cars without permanent codes may stay silent
		}
		if err != nil {
			return nil, err
		}
		if len(r) < 2 || len(r) < 2+2*int(r[1]) {
			return nil, fmt.Errorf("unexpected reply % X", r)
		}
		for i := 0; i < int(r[1]); i++ {
			out = append(out, Fault{Code: faultCode(r[2+2*i], r[3+2*i]), Kind: k.name})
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

const notAvailable = "not available"

// Identify reads who the engine control unit is.
func Identify(l Link) ([]Item, error) {
	out := []Item{}
	add := func(name string, req []byte, skip int) error {
		r, err := l.Request(req)
		var refused Refused
		// Other makes may stay silent on service 22. A poor adapter may lose a
		// part every time; short replies, such as most values, still work then.
		if errors.As(err, &refused) || errors.Is(err, errMissing) || req[0] == 0x22 && errors.Is(err, ErrNoAnswer) {
			out = append(out, Item{name, notAvailable})
			return nil
		}
		if err != nil {
			return err
		}
		out = append(out, Item{name, printable(r[min(skip, len(r)):])})
		return nil
	}
	finish := func(err error) ([]Item, error) { return out, err }
	calibration := func() error {
		err := add("Calibration ID", []byte{0x09, 0x04}, 3)
		if errors.Is(err, ErrNoAnswer) {
			out = append(out, Item{"Calibration ID", notAvailable})
			return nil
		}
		return err
	}
	if err := add("VIN", []byte{0x09, 0x02}, 3); errors.Is(err, ErrNoAnswer) {
		out = append(out, Item{"VIN", notAvailable}) // cars before about 2005
	} else if err != nil {
		return nil, err
	}
	// These identifiers have this meaning in the Volkswagen Group.
	if m, ok := makerOf(out[0].Text); ok && !m.vag {
		return finish(calibration())
	}
	for _, d := range identifiers {
		if err := add(d.name, []byte{0x22, byte(d.did >> 8), byte(d.did)}, 3); err != nil {
			return nil, err
		}
	}
	return finish(calibration())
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
