package obd

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

// Clearing the fault codes and resetting the service (service.go) are the only
// things in this package that change something in the car. They are kept apart
// from Allowed: nothing else can be sent this way, because ClearTo and
// ClearModuleTo take no request.

// clearRequest is the standard OBD-II request to clear the emission-related
// fault codes. It does not reach ABS, airbag and other control units.
var clearRequest = []byte{0x04}

// clearModule clears all faults of one control unit, in the general diagnosis
// standard (UDS).
var clearModule = []byte{0x14, 0xFF, 0xFF, 0xFF}

type clearer interface {
	ClearTo(u Unit) error
	ClearModuleTo(u Unit) error
}

// ClearTo is sent once and never repeated by itself.
func (e *ELM) ClearTo(u Unit) error { return e.change(u, clearRequest) }

// ClearModuleTo is sent once and never repeated by itself.
func (e *ELM) ClearModuleTo(u Unit) error { return e.change(u, clearModule) }

// change sends a request that changes something. Only ClearTo, ClearModuleTo,
// SessionTo, WriteCounter and Sign use it.
func (e *ELM) change(u Unit, req []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.reach(u); err != nil {
		return err
	}
	_, err := e.ask(req, "")
	return err
}

func (l *CANLink) ClearTo(u Unit) error {
	_, err := l.exchange(u, clearRequest)
	return err
}

func (l *CANLink) ClearModuleTo(u Unit) error {
	_, err := l.exchange(u, clearModule)
	return err
}

// Check is something that must be right before anything is cleared.
type Check struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// lowestVoltage is enough for clearing, which takes a moment. A healthy
// battery with the ignition on is often just below 12.5 V, and an older one
// falls below 12. Control units work down to about 9 V.
const lowestVoltage = 11.4

// idle is the highest engine speed that counts as idling, in rpm.
const idle = 1500

// ClearChecks looks whether the car stands still, with the engine off and
// enough battery. With idling the engine may also run: that is fine for the
// brakes and so on, but not for the codes of the engine itself. What the car
// does not tell counts as not right, except the voltage. off tells whether the
// engine really is off.
func (r *Reader) ClearChecks(idling bool) (checks []Check, off bool, err error) {
	ask := func(pid uint16, size int) ([]byte, error) {
		got, err := r.request(Unit{}, 0x01, []part{{id: pid, size: size}}, true)
		var refused Refused
		if errors.As(err, &refused) || errors.Is(err, ErrNoAnswer) {
			return nil, nil
		}
		return got[pid], err
	}
	speed, err := ask(0x0D, 1)
	if err != nil {
		return nil, false, err
	}
	rpm, err := ask(0x0C, 2)
	if err != nil {
		return nil, false, err
	}
	volt, err := ask(0x42, 2)
	if err != nil {
		return nil, false, err
	}
	still := Check{"The car stands still", false, "the car does not tell its speed"}
	if speed != nil {
		still.OK, still.Text = speed[0] == 0, fmt.Sprintf("%d km/h", speed[0])
	}
	engine := Check{"The engine is off, the ignition is on", false, "the car does not tell its engine speed"}
	if idling {
		engine.Name = "The engine is off or idles, the ignition is on"
	}
	if rpm != nil {
		off = ab(rpm) == 0
		engine.OK, engine.Text = off || idling && ab(rpm)/4 <= idle, fmt.Sprintf("%.0f rpm", ab(rpm)/4)
	}
	v, known := math.NaN(), false
	if volt != nil {
		v, known = ab(volt)/1000, true
	} else {
		v, known = r.AdapterVoltage()
	}
	battery := Check{"The battery has enough voltage", true, "not known"}
	if known {
		battery.OK, battery.Text = v >= lowestVoltage, fmt.Sprintf("%.1f V", v)
	}
	return []Check{still, engine, battery}, off, nil
}

// ClearModules names the other control units of which the faults can be cleared.
// Only of the Volkswagen Group, where it was tried. Never the airbag: what it
// stored after a crash must stay for somebody who repairs it.
func (r *Reader) ClearModules() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	if r.make.vag {
		for _, m := range r.modules {
			if _, standard := sameUnit(m.unit, r.units); !standard && m.unit.Request != vagAirbag {
				out = append(out, m.name)
			}
		}
	}
	return out
}

const vagAirbag = 0x715

// ClearUnits names the control units with the standard codes.
func (r *Reader) ClearUnits() []string {
	units := r.known()
	var out []string
	for _, u := range units {
		out = append(out, u.name)
	}
	return out
}

// FreezeFrame reads what the engine stored at the moment of a fault. Clearing
// removes that too. It is empty when there is none.
func (r *Reader) FreezeFrame() ([]Item, error) {
	ask := func(pid byte) ([]byte, error) {
		msg, err := r.Ask(Unit{}, []byte{0x02, pid, 0x00})
		if errors.Is(err, ErrLost) {
			return nil, err
		}
		if err != nil || len(msg) < 4 {
			return nil, nil
		}
		return msg[3:], nil
	}
	code, err := ask(0x02)
	if err != nil || len(code) < 2 || code[0] == 0 && code[1] == 0 {
		return []Item{}, err
	}
	out := []Item{{"Stored with fault", faultCode(code[0], code[1])}}
	for _, v := range values {
		if v.mode != 0x01 || len(v.parts) != 1 || v.parts[0].id > 0x11 && v.parts[0].id != 0x42 && v.parts[0].id != 0x5C {
			continue
		}
		b, err := ask(byte(v.parts[0].id))
		if err != nil {
			return out, err
		}
		if n := v.parts[0].size; len(b) >= n {
			if x := v.calc(b[:n]); !math.IsNaN(x) {
				out = append(out, Item{v.Name, fmt.Sprintf("%.4g %s", x, v.Unit)})
			}
		}
	}
	return out, nil
}

// ErrNotReady means that nothing was sent, because a check was not right.
var ErrNotReady = errors.New("nothing was cleared")

// refusals explains the usual reasons.
var refusals = map[byte]string{0x11: "not supported", 0x12: "not supported", 0x22: "the conditions are not right", 0x24: "it expects another step first, which the app does not know", 0x31: "it does not accept this value", 0x33: "access denied", 0x7E: "only in a special diagnostic mode", 0x7F: "only in a special diagnostic mode"}

// Clear removes the fault codes of the named control units, from ClearUnits and
// ClearModules, after checking the car once more. Those of ClearUnits always go
// together. problems tells which control units did not do it. After an error it is
// unknown what was cleared, unless it is ErrNotReady.
func (r *Reader) Clear(names []string) (problems []string, err error) {
	l, ok := r.link.(clearer)
	if !ok {
		return nil, fmt.Errorf("%w: this adapter cannot do that", ErrNotReady)
	}
	r.mu.Lock()
	detected := r.detected
	r.mu.Unlock()
	if !detected {
		return nil, fmt.Errorf("%w: it is not known yet which car this is", ErrNotReady)
	}
	units, modules := r.known(), []module{}
	standard := slices.ContainsFunc(r.ClearUnits(), func(n string) bool { return slices.Contains(names, n) })
	can := r.ClearModules()
	r.mu.Lock()
	for _, m := range r.modules {
		if slices.Contains(names, m.name) && slices.Contains(can, m.name) {
			modules = append(modules, m)
		}
	}
	r.mu.Unlock()
	if !standard && len(modules) == 0 {
		return nil, fmt.Errorf("%w: nothing to clear", ErrNotReady)
	}
	checks, _, err := r.ClearChecks(!standard)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotReady, err)
	}
	for _, c := range checks {
		if !c.OK {
			return nil, fmt.Errorf("%w: %s: %s", ErrNotReady, c.Name, c.Text)
		}
	}
	result := func(name string, err error) error {
		var refused Refused
		switch {
		case errors.As(err, &refused):
			why := refusals[refused.Code]
			if why == "" {
				why = fmt.Sprintf("code %02X", refused.Code)
			}
			problems = append(problems, fmt.Sprintf("%s refused: %s", name, why))
		case errors.Is(err, ErrLost):
			return err
		case errors.Is(err, ErrNoAnswer):
			problems = append(problems, name+" did not answer")
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
		}
		return nil
	}
	if !standard {
		units = nil
	}
	for _, u := range units {
		if err := result(u.name, l.ClearTo(u.Unit)); err != nil {
			return problems, err
		}
		if u.isBroadcast() {
			break // this went to all of them at once
		}
	}
	for _, m := range modules {
		if err := result(m.name, l.ClearModuleTo(m.unit)); err != nil {
			return problems, err
		}
	}
	time.Sleep(2 * waits.Quiet) // until the control units have done it
	if len(modules) > 0 {
		time.Sleep(4 * waits.Quiet) // the brakes do not like questions while they work
	}
	return problems, nil
}
