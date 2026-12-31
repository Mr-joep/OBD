package obd

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Clearing the fault codes is the only thing in this package that changes
// something in the car. It is kept apart from Allowed: nothing else can be
// sent this way, because ClearTo takes no request.

// clearRequest is the standard OBD-II request to clear the emission-related
// fault codes. It does not reach ABS, airbag and other control units.
var clearRequest = []byte{0x04}

type clearer interface{ ClearTo(u Unit) error }

// ClearTo is sent once and never repeated by itself.
func (e *ELM) ClearTo(u Unit) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.reach(u); err != nil {
		return err
	}
	_, err := e.ask(clearRequest, "")
	return err
}

func (l *CANLink) ClearTo(u Unit) error {
	_, err := l.exchange(u, clearRequest)
	return err
}

// Check is something that must be right before anything is cleared.
type Check struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// lowestVoltage is enough for clearing, which takes a moment. A healthy
// battery with the ignition on is often just below 12.5 V.
const lowestVoltage = 12.0

// ClearChecks looks whether the car stands still, with the engine off and
// enough battery. What the car does not tell counts as not right, except the
// voltage.
func (r *Reader) ClearChecks() ([]Check, error) {
	ask := func(pid uint16, size int) ([]byte, error) {
		got, err := r.request(Unit{}, 0x01, []part{{pid, size}}, true)
		var refused Refused
		if errors.As(err, &refused) || errors.Is(err, ErrNoAnswer) {
			return nil, nil
		}
		return got[pid], err
	}
	speed, err := ask(0x0D, 1)
	if err != nil {
		return nil, err
	}
	rpm, err := ask(0x0C, 2)
	if err != nil {
		return nil, err
	}
	volt, err := ask(0x42, 2)
	if err != nil {
		return nil, err
	}
	still := Check{"The car stands still", false, "the car does not tell its speed"}
	if speed != nil {
		still.OK, still.Text = speed[0] == 0, fmt.Sprintf("%d km/h", speed[0])
	}
	off := Check{"The engine is off, the ignition is on", false, "the car does not tell its engine speed"}
	if rpm != nil {
		off.OK, off.Text = rpm[0] == 0 && rpm[1] == 0, fmt.Sprintf("%.0f rpm", ab(rpm)/4)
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
	return []Check{still, off, battery}, nil
}

// ClearUnits names the control units that Clear reaches.
func (r *Reader) ClearUnits() []string {
	units, _ := r.known()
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
var refusals = map[byte]string{0x11: "not supported", 0x12: "not supported", 0x22: "the conditions are not right", 0x33: "access denied"}

// Clear removes the emission-related fault codes, after checking the car once
// more. problems tells which control units did not do it. After an error it is
// unknown what was cleared, unless it is ErrNotReady.
func (r *Reader) Clear() (problems []string, err error) {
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
	checks, err := r.ClearChecks()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotReady, err)
	}
	for _, c := range checks {
		if !c.OK {
			return nil, fmt.Errorf("%w: %s: %s", ErrNotReady, c.Name, c.Text)
		}
	}
	units, _ := r.known()
	for _, u := range units {
		err := l.ClearTo(u.Unit)
		var refused Refused
		switch {
		case errors.As(err, &refused):
			why := refusals[refused.Code]
			if why == "" {
				why = fmt.Sprintf("code %02X", refused.Code)
			}
			problems = append(problems, fmt.Sprintf("%s refused: %s", u.name, why))
		case errors.Is(err, ErrLost):
			return problems, err
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %v", u.name, err))
		}
		if u.isBroadcast() {
			break // this went to all of them at once
		}
	}
	time.Sleep(2 * waits.Quiet) // until the control units have done it
	return problems, nil
}
