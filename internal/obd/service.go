package obd

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Resetting the service counters of the instrument cluster, for cars of the
// Volkswagen Group. Like clearing, this is kept apart from Allowed: a link only
// writes the counters below and, if it is asked for, a neutral signature. Only to
// the instrument cluster.

// serviceCounters are what was driven and how long ago, since the last time.
// Workshop tools set the same ones to zero.
var serviceCounters = map[string][]uint16{
	"inspection": {0x22A6, 0x22A7}, // in steps of 100 km; days
	"oil":        {0x2243, 0x2244}, // km, or steps of 100 km; days
}

const wrongOrder = 0x24

func isCounter(id uint16) bool {
	for _, ids := range serviceCounters {
		if slices.Contains(ids, id) {
			return true
		}
	}
	return false
}

// Counter is one counter with its value, as the car gives it.
type Counter struct {
	ID    uint16
	Value []byte
}

type serviceWriter interface {
	// SessionTo switches the instrument cluster to the mode in which it accepts
	// changes, or back. It goes back by itself after some seconds.
	SessionTo(change bool) error
	WriteCounter(c Counter) error
	// Sign writes who makes the change, see signShop.
	Sign(shop int) error
}

func sessionRequest(change bool) []byte {
	if change {
		return []byte{0x10, 0x03}
	}
	return []byte{0x10, 0x01}
}

func counterRequest(c Counter) ([]byte, error) {
	if !isCounter(c.ID) || len(c.Value) < 2 || len(c.Value) > 3 {
		return nil, ErrNotAllowed
	}
	return append([]byte{0x2E, byte(c.ID >> 8), byte(c.ID)}, c.Value...), nil
}

func (e *ELM) SessionTo(change bool) error {
	return e.change(publicUnits[vagDash], sessionRequest(change))
}

// WriteCounter is sent once and never repeated by itself.
func (e *ELM) WriteCounter(c Counter) error {
	req, err := counterRequest(c)
	if err != nil {
		return err
	}
	return e.change(publicUnits[vagDash], req)
}

func (l *CANLink) SessionTo(change bool) error {
	_, err := l.exchange(publicUnits[vagDash], sessionRequest(change))
	return err
}

func (l *CANLink) WriteCounter(c Counter) error {
	req, err := counterRequest(c)
	if err != nil {
		return err
	}
	_, err = l.exchange(publicUnits[vagDash], req)
	return err
}

// Counters reads the counters of "inspection" or "oil".
func (r *Reader) Counters(kind string) ([]Counter, error) {
	r.mu.Lock()
	vag := r.make.vag
	r.mu.Unlock()
	if !vag || serviceCounters[kind] == nil {
		return nil, errors.New("the app cannot reset the service of this car")
	}
	var out []Counter
	for _, id := range serviceCounters[kind] {
		msg, err := requestTo(r.link, publicUnits[vagDash], []byte{0x22, byte(id >> 8), byte(id)}, 0)
		if err != nil {
			return nil, fmt.Errorf("the instrument cluster does not tell this: %w", err)
		}
		if len(msg) < 5 || len(msg) > 6 {
			return nil, errors.New("the instrument cluster gives this in a way that the app does not know")
		}
		out = append(out, Counter{id, slices.Clone(msg[3:])})
	}
	return out, nil
}

// Zero returns the same counters with the value 0.
func Zero(cs []Counter) []Counter {
	out := slices.Clone(cs)
	for i := range out {
		out[i].Value = make([]byte, len(out[i].Value))
	}
	return out
}

// SetCounters writes counters that were read from this car: zero, or what they
// were before. now is what they are at this moment. If one is refused, the ones
// before it are put back. shop is the workshop number, for a car that asks who
// makes the change. An error that is ErrUnchanged means that nothing is
// different.
func (r *Reader) SetCounters(now, want []Counter, shop int) error {
	if !ValidShop(shop) {
		return fmt.Errorf("%w: the workshop number must be from 1 to 99999", ErrUnchanged)
	}
	l, ok := r.link.(serviceWriter)
	if !ok || len(now) != len(want) || len(now) == 0 {
		return fmt.Errorf("%w: this adapter cannot do that", ErrUnchanged)
	}
	for i, c := range want {
		zero := bytes.Equal(c.Value, make([]byte, len(c.Value)))
		if c.ID != now[i].ID || len(c.Value) != len(now[i].Value) || !isCounter(c.ID) || !zero && !r.seen(c) {
			return fmt.Errorf("%w: %w", ErrUnchanged, ErrNotAllowed)
		}
	}
	checks, _, err := r.ClearChecks(true)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnchanged, err)
	}
	for _, c := range checks {
		if !c.OK {
			return fmt.Errorf("%w: %s: %s", ErrUnchanged, c.Name, c.Text)
		}
	}
	for _, c := range now { // so that they can be put back later
		r.counters = append(r.counters, Counter{c.ID, slices.Clone(c.Value)})
	}
	if err := l.SessionTo(true); err != nil {
		return fmt.Errorf("%w: the instrument cluster does not go into the mode for changes: %w", ErrUnchanged, explained(err))
	}
	defer l.SessionTo(false)
	for i, c := range want {
		err := l.WriteCounter(c)
		if i == 0 && errors.Is(err, Refused{wrongOrder}) {
			if err = l.Sign(shop); err != nil {
				return fmt.Errorf("%w: writing the date and the workshop number first did not work: %w", ErrUnchanged, explained(err))
			}
			err = l.WriteCounter(c)
		}
		if err == nil {
			continue
		}
		if errors.Is(err, ErrLost) {
			return err
		}
		why := explained(err)
		back := now[:i]
		if !errors.As(err, new(Refused)) {
			back = now[:i+1] // it may have been written
		}
		for _, old := range back {
			if e := l.WriteCounter(old); e != nil {
				return fmt.Errorf("%w; and putting back the old value failed: %w", why, e)
			}
		}
		return fmt.Errorf("%w: %w", ErrUnchanged, why)
	}
	time.Sleep(waits.Quiet)
	for _, c := range want {
		msg, err := requestTo(r.link, publicUnits[vagDash], []byte{0x22, byte(c.ID >> 8), byte(c.ID)}, 0)
		if err != nil {
			return fmt.Errorf("it was written, but could not be checked: %w", err)
		}
		if len(msg) < 3 || !bytes.Equal(msg[3:], c.Value) {
			return errors.New("the instrument cluster said yes, but the value is not what was written")
		}
	}
	return nil
}

func (r *Reader) seen(c Counter) bool {
	return slices.ContainsFunc(r.counters, func(x Counter) bool { return x.ID == c.ID && bytes.Equal(x.Value, c.Value) })
}

// ErrUnchanged means that the counters are as they were.
var ErrUnchanged = errors.New("nothing was changed")

func explained(err error) error {
	var refused Refused
	if errors.As(err, &refused) {
		switch why := refusals[refused.Code]; {
		case refused.Code == 0x33:
			return fmt.Errorf("it is locked and needs a login that the app does not have (%w)", err)
		case why != "":
			return fmt.Errorf("%s (%w)", why, err)
		}
	}
	if errors.Is(err, ErrNoAnswer) {
		return errUnitSilent
	}
	return err
}

// Some instrument clusters first want to know who makes a change, and refuse
// with "wrong order" until then, such as a Caddy of 2018. Workshop tools write
// the date and the number of the workshop. 12345 is what VCDS and OBDeleven use without one; the number
// of a real workshop would look as if they did it.
const (
	signDate = 0xF199 // year, month and day in BCD
	signShop = 0xF198 // equipment, importer and workshop: 21, 10 and 17 bits
)

func shopNumber(equipment, importer, shop uint64) []byte {
	v := equipment<<27 | importer<<17 | shop
	return []byte{byte(v >> 40), byte(v >> 32), byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

func bcd(n int) byte { return byte(n/10%10<<4 | n%10) }

// NeutralShop is the workshop number if the user does not choose one.
const NeutralShop = 12345

// ValidShop tells whether it can be a workshop number: at most 5 digits.
func ValidShop(n int) bool { return n >= 1 && n <= 99999 }

func shopRequest(shop int) []byte {
	return append([]byte{0x2E, 0xF1, 0x98}, shopNumber(12345, 123, uint64(shop))...)
}

func dateRequest(t time.Time) []byte {
	return []byte{0x2E, 0xF1, 0x99, bcd(t.Year()), bcd(int(t.Month())), bcd(t.Day())}
}

// Sign writes the workshop number and today's date.
func (e *ELM) Sign(shop int) error {
	if !ValidShop(shop) {
		return ErrNotAllowed
	}
	if err := e.changeLong(publicUnits[vagDash], shopRequest(shop)); err != nil {
		return err
	}
	return e.change(publicUnits[vagDash], dateRequest(time.Now()))
}

func (l *CANLink) Sign(int) error {
	return errors.New("the instrument cluster wants a workshop number first, and the app can only write that through an ELM327")
}

// changeLong sends a request of 8 to 13 bytes. An ELM327 cannot divide that over
// two messages itself, so here it is done by hand. The second part must follow
// within a second.
func (e *ELM) changeLong(u Unit, req []byte) (err error) {
	if len(req) < 8 || len(req) > 13 {
		return ErrNotAllowed
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.reach(u); err != nil {
		return err
	}
	if err := e.setPatient(true); err != nil {
		return err
	}
	frame := func(b ...byte) string {
		for len(b) < 8 {
			b = append(b, 0x55)
		}
		return fmt.Sprintf("%X", b)
	}
	defer func() {
		for _, c := range []string{"ATSTFF", "ATCAF1", "ATNL"} {
			if _, e := e.command(c, 2*time.Second); e != nil && err == nil {
				err = e
			}
		}
	}()
	for _, c := range []string{"ATAL", "ATCAF0", "ATST32"} { // 200 ms: enough for "go on"
		if _, err := e.command(c, 2*time.Second); err != nil {
			return err
		}
	}
	first, err := e.command(frame(append([]byte{0x10, byte(len(req))}, req[:6]...)...), 2*time.Second)
	if err != nil {
		return err
	}
	goOn := false
	for _, m := range rawFrames(first) {
		if m[0]>>4 == 3 {
			goOn = m[0] == 0x30
		} else if n := int(m[0]); n > 0 && n < len(m) {
			if final, err := match(req, m[1:1+n]); final && err != nil {
				return err
			}
		}
	}
	if !goOn {
		return ErrNoAnswer
	}
	if _, err := e.command("ATSTFF", 2*time.Second); err != nil {
		return err
	}
	lines, err := e.command(frame(append([]byte{0x21}, req[6:]...)...), waits.Longest)
	if err != nil {
		return err
	}
	for _, m := range rawFrames(lines) {
		if n := int(m[0]); n > 0 && n < len(m) {
			if final, err := match(req, m[1:1+n]); final {
				return err
			}
		}
	}
	return ErrNoAnswer
}

// rawFrames reads CAN messages that the ELM327 shows as they are.
func rawFrames(lines []string) (out [][]byte) {
	for _, l := range lines {
		var b []byte
		if _, err := fmt.Sscanf(l, "%X", &b); err == nil && len(b) > 1 && len(b) <= 8 {
			out = append(out, b)
		}
	}
	return out
}

// Signature tells who made the last change according to the instrument cluster,
// for the file with the old values.
func (r *Reader) Signature() string {
	read := func(id uint16) []byte {
		msg, err := requestTo(r.link, publicUnits[vagDash], []byte{0x22, byte(id >> 8), byte(id)}, 0)
		if err != nil || len(msg) < 4 {
			return nil
		}
		return msg[3:]
	}
	date, shop := read(signDate), read(signShop)
	text := fmt.Sprintf("date %X, number %X", date, shop)
	if len(shop) == 6 {
		v := uint64(0)
		for _, b := range shop {
			v = v<<8 | uint64(b)
		}
		text += fmt.Sprintf(" (%05d %03d %05d)", v&0x1FFFF, v>>17&0x3FF, v>>27)
	}
	return text
}
