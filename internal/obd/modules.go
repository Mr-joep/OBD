package obd

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Control units such as ABS and airbag are not part of the OBD2 standard. Every
// maker has its own addresses for them. The addresses below come from public
// sources (OBDb, openpilot, arduino-psa-diag). A control unit that is not in
// the car simply does not answer.

type module struct {
	unit Unit
	name string
}

// table reads lines of "request[:reply] name", in hex.
func table(reply func(request uint32) uint32, text string) []module {
	var out []module
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		address, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		req, rep, own := strings.Cut(address, ":")
		n, err := strconv.ParseUint(req, 16, 32)
		if err != nil {
			panic(line)
		}
		if n < 0x100 { // 29-bit: only the address of the control unit
			out = append(out, module{Unit{0x18DA00F1 | uint32(n)<<8, 0x18DAF100 | uint32(n), true}, name})
			continue
		}
		m := module{Unit{Request: uint32(n)}, name}
		if own {
			r, err := strconv.ParseUint(rep, 16, 32)
			if err != nil {
				panic(line)
			}
			m.unit.Reply = uint32(r)
		} else {
			m.unit.Reply = reply(uint32(n))
		}
		out = append(out, m)
	}
	return out
}

func plus(n uint32) func(uint32) uint32 { return func(r uint32) uint32 { return r + n } }

// psaReply is how the former PSA group numbers its replies.
func psaReply(r uint32) uint32 {
	if r < 0x700 {
		return r - 0x20
	}
	return r - 0x100
}

// The name of a Volkswagen Group control unit is followed by its number in
// tools such as VCDS. Units without a sure name tell their own.
var vagModules = append(table(plus(8), `
7E0 Engine (01)
7E1 Gearbox (02)
7E5 High-voltage battery (8C)
7E6 Electric drive (51)`), table(plus(0x6A), `
70A Park assist (10)
70B
70C Steering column electronics (16)
70D
70E Central electrics (09)
70F
710 Gateway (19)
711 Immobilizer (25)
712 Steering assist (44)
713 Brakes, ABS and ESP (03)
714 Instrument cluster (17)
715 Airbag (15)
716 Steering wheel electronics (16)
717
718
719
71A
71B
71C
71D
71E
71F
742
744 Battery charger (C6)
746 Air conditioning (08)
747 Trailer hitch (69)
748
749
74A Driver door (42)
74B Passenger door (52)
74C
74D
74E
74F Front camera (A5)
750
751
752
753
754 Headlight control (55)
755
756
757 Distance radar (13)
758
759
75A
75B
75C
765
767 Telematics (75)
76B
76C
76D Tailgate (6D)
773 Infotainment (5F)`)...)

var psaModules = table(psaReply, `
6A8 Engine
6A9 Gearbox
6AD Brakes, ABS and ESP
6B5 Steering assist
744 Airbag
752 Body control unit (BSI)
75F Instrument cluster
76D Air conditioning
764 Infotainment
765 Display
760 Radio
773 Hands-free access
75C Alarm
75D Parking sensors
731:711 Additional heater
732:712 Rear lights
733:713 Body equipment
730:710 Rain and light sensor
736:716 Display or controls
742 Steering column switches
74A Camera or rain sensor
74B Sliding door
74C Touch screen
743 Rear-view display
741 Lights
745 Lights control
746 Rear seat controls
74F Pedestrian sound or steering lock
759 Battery and start-stop
75E Driving school box
763 Remote unit
76B Tailgate
770 Head-up display
771 CD changer
772 Seat memory
778 Rear air conditioning
779 Wipers
77B Control panel
77C Telematics
77D Audio amplifier
6A1 AdBlue system
6A2 Vehicle control unit (electric)
6A6 Electric motor
6A7 Hybrid control unit
6AA Gear selector
6AF Tyre pressure
6B0 Seat belts
6B3 Electric parking brake
6B4 High-voltage battery
6B6 Distance radar
6B7 Headlights
6B8 Suspension
6BA Voltage converter
6BC Starter-generator
6BD Traction control
6BE Fuse box
6C1:601 Diesel additive
6C3:603 Seat belt warning
6C4:604 Battery fuse box
6E5:625 Siren
6E6:626 Alarm sensors
6C8:628 Gateway`)

var hondaModules = table(nil, `
01 Hybrid battery
02 Electric motor
0B Gear selector
0E Engine (second address)
10 Engine
11 Engine
15 Control unit 15
16 Control unit 16
17 Control unit 17
1D Gearbox
1E Gearbox
26 Control unit 26
28 Brakes, ABS and VSA
2A Control unit 2A
2B Brake booster
30 Steering assist
3A Head-up display
40 Control unit 40
53 Airbag
60 Instrument cluster
B0 Distance radar
B5 Front camera
EF Gateway`)

var hyundaiModules = table(plus(8), `
7E0 Engine
7E1 Gearbox
7E2 Vehicle control unit
7E4 High-voltage battery
7E5 Battery charger
7D0 Distance radar
7D1 Brakes, ABS and ESC
7D2 Airbag
7D4 Steering assist
7C4 Front camera
7C6 Instrument cluster
7A0 Body control unit
7B3 Air conditioning
770 Gateway and fuse box
730 Control unit 730
740 Control unit 740
744 Control unit 744
794 Control unit 794`)

var fordModules = table(plus(8), `
7E0 Engine
7E1 Gearbox
7E2 Control unit 7E2
7E4 High-voltage battery
7E6 Electric motor
703 All-wheel drive
706 Front camera
716 Gateway
720 Instrument cluster
726 Body control unit
730 Steering assist
733 Air conditioning
737 Airbag
745 Control unit 745
746 Voltage converter
754 Telematics
760 Brakes, ABS and ESP
764 Distance radar
7D0 Infotainment`)

var renaultModules = append(table(plus(8), `
7E0 Engine
7E1 Gearbox
7E4 High-voltage battery`), table(plus(0x20), `
740 Brakes, ABS and ESP
742 Steering assist
743 Instrument cluster
744 Air conditioning
745 Body control unit
74D Fuse box
752 Airbag
79B High-voltage battery (second address)`)...)

var toyotaModules = table(plus(8), `
7E0 Engine
7E1 Gearbox
7E2 Hybrid system
700 Gearbox or hybrid
701 Gearbox (second address)
720 Control unit 720
745 High-voltage battery charger
747 High-voltage battery
760 Control unit 760
780 Airbag
7A1 Steering assist
7A2 Tyre pressure or steering
7B0 Brakes, ABS and VSC
7C0 Instrument cluster
7C4 Air conditioning
7D2 Hybrid control unit`)

var mazdaModules = table(plus(8), `
7E0 Engine
7E1 Gearbox
706 Front camera
720 Instrument cluster
726 Body control unit
730 Steering assist
737 Airbag
760 Brakes, ABS and DSC
764 Distance radar`)

func modulesOf(m maker) []module {
	switch {
	case m.vag:
		return vagModules
	case m.psa:
		return psaModules
	}
	switch m.name {
	case "Honda":
		return hondaModules
	case "Hyundai", "Kia":
		return hyundaiModules
	case "Ford":
		return fordModules
	case "Renault", "Dacia", "Nissan":
		return renaultModules
	case "Toyota", "Subaru", "Suzuki":
		return toyotaModules
	case "Mazda":
		return mazdaModules
	}
	return nil
}

// scanner is a Link that can find out quickly which control units there are.
type scanner interface {
	Present(units []Unit) ([]Unit, error)
}

const scanAtOnce = 6 // so that live values continue in between

// scan finds the control units of the maker, once per connection.
func (r *Reader) scan(progress func(string)) ([]module, error) {
	r.mu.Lock()
	done, have, all := r.scanned, r.modules, modulesOf(r.make)
	r.mu.Unlock()
	s, ok := r.link.(scanner)
	if done || !ok || len(all) == 0 {
		return have, nil
	}
	for i := 0; i < len(all); i += scanAtOnce {
		progress(fmt.Sprintf("Looking for control units: %d of %d addresses, %d found…", i, len(all), len(have)))
		part := all[i:min(i+scanAtOnce, len(all))]
		var units []Unit
		for _, m := range part {
			units = append(units, m.unit)
		}
		present, err := s.Present(units)
		if err != nil {
			return nil, err
		}
		for _, u := range present {
			for _, m := range part {
				if m.unit == u {
					have = append(have, m)
				}
			}
		}
	}
	for i := range have {
		if have[i].name == "" {
			have[i].name = have[i].unit.String()
			if s := r.text(have[i].unit, 0xF197); s != "" {
				have[i].name += ", " + s
			}
		}
	}
	r.mu.Lock()
	r.modules, r.scanned = have, true
	r.mu.Unlock()
	return have, nil
}

// text reads an identifier with text, or returns "".
func (r *Reader) text(u Unit, id uint16) string {
	msg, err := requestTo(r.link, u, []byte{0x22, byte(id >> 8), byte(id)}, 0)
	if err != nil || len(msg) < 4 {
		return ""
	}
	return printable(msg[3:])
}

// partNumber asks a control unit who it is.
func (r *Reader) partNumber(u Unit) string {
	r.mu.Lock()
	psa := r.make.psa
	r.mu.Unlock()
	if psa {
		msg, err := requestTo(r.link, u, []byte{0x22, 0xF0, 0x80}, 0)
		if err != nil || len(msg) < 8 {
			return ""
		}
		return fmt.Sprintf("%X", msg[3:8])
	}
	s := r.text(u, 0xF187)
	if v := r.text(u, 0xF189); s != "" && v != "" {
		s += ", software " + v
	}
	return s
}

const busy = 0x21 // "ask again later"

// patient asks again while a control unit says that it is busy. The airbag of a
// Caddy does that for its faults.
func patient(l Link, u Unit, req []byte) ([]byte, error) {
	for try := 0; ; try++ {
		msg, err := requestTo(l, u, req, 0)
		if err != (Refused{busy}) || try >= 12 {
			return msg, err
		}
		time.Sleep(2 * waits.Present)
	}
}

// moduleFaults reads the faults of one control unit, with the general
// diagnosis standard (UDS) or its forerunner (KWP2000).
func moduleFaults(l Link, u Unit, vag bool) ([]Fault, error) {
	var err error
	var refused Refused
	// Active or stored; then only stored. The instrument cluster and the radar
	// of a Skoda Fabia 2021 stay silent on the first one.
	for _, which := range []byte{0x09, 0x08} {
		var msg []byte
		if msg, err = patient(l, u, []byte{0x19, 0x02, which}); err != nil {
			if errors.As(err, &refused) || errors.Is(err, ErrNoAnswer) {
				continue
			}
			return nil, err
		}
		out := []Fault{}
		for d := msg[min(3, len(msg)):]; len(d) >= 4; d = d[4:] {
			if d[3]&0x0D != 0 && (d[0] != 0 || d[1] != 0 || vag && d[2] != 0) { // a number can be small
				out = append(out, newModuleFault([3]byte(d[:3]), d[3], vag))
			}
		}
		return out, nil
	}
	if !errors.As(err, &refused) {
		return nil, err
	}
	for _, req := range [][]byte{{0x18, 0x02, 0xFF, 0x00}, {0x17, 0xFF, 0x00}} {
		msg, e := requestTo(l, u, req, 0)
		if errors.As(e, &refused) || errors.Is(e, ErrNoAnswer) {
			continue
		}
		if e != nil {
			return nil, e
		}
		out := []Fault{}
		for d := msg[min(2, len(msg)):]; len(d) >= 3; d = d[3:] {
			if d[0] != 0 || d[1] != 0 {
				out = append(out, Fault{Code: faultCode(d[0], d[1]), Kind: "Stored"})
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("does not give faults in a way this app knows (%w)", err)
}

const mostDetails = 20 // faults of one control unit

// stored adds when and at which mileage the faults happened, for control units
// of the Volkswagen Group. What they do not tell stays empty.
func stored(l Link, u Unit, fs []Fault) error {
	for i := range fs[:min(len(fs), mostDetails)] {
		raw := fs[i].raw
		if raw == ([3]byte{}) {
			continue
		}
		msg, err := requestTo(l, u, []byte{0x19, 0x06, raw[0], raw[1], raw[2], 0xFF}, 0)
		if errors.Is(err, ErrLost) {
			return err
		}
		if errors.Is(err, ErrNoAnswer) {
			return nil // do not wait for every fault
		}
		if err == nil {
			fs[i].When, fs[i].KM = moment(msg, time.Now())
		}
	}
	return nil
}

// moment reads what is stored with a fault. After the fault and its status come
// 5 bytes with counters, 3 bytes mileage, 2 others, and 4 bytes date and time;
// some control units add more. Seen on a Golf 7 (instrument cluster) and a
// Skoda Fabia (radar). Others may have another layout, so anything that is not
// plausible counts as unknown.
func moment(msg []byte, now time.Time) (when string, km int) {
	if len(msg) < 20 || msg[6] != 0x01 {
		return "", 0
	}
	d := msg[11:20]
	km = int(d[0])<<16 | int(d[1])<<8 | int(d[2])
	if d[4] == 1 && plausibleKM(km) {
		return "", km // older cars, such as a Caddy of 2018, have a counter instead of a date
	}
	x := binary.BigEndian.Uint32(d[5:])
	year, month, day, hour, minute, second := int(2000+x>>26), time.Month(x>>22&15), int(x>>17&31), int(x>>12&31), int(x>>6&63), int(x&63)
	t := time.Date(year, month, day, hour, minute, second, 0, now.Location())
	if t.Month() != month || t.Day() != day || hour > 23 || minute > 59 || second > 59 ||
		year < 2008 || t.After(now.AddDate(0, 0, 2)) || !plausibleKM(km) {
		return "", 0
	}
	return fmt.Sprintf("%04d-%02d-%02d %02d:%02d", year, month, day, hour, minute), km
}

func plausibleKM(km int) bool { return km > 0 && km <= 2_000_000 }

// Where makes keep the mileage.
const (
	vagOdometer       = 0x2203 // instrument cluster, 3 bytes
	vagEngineOdometer = 0x10E0 // engine, 4 bytes
	fordOdometer      = 0xDD01 // engine of Ford and Mazda, 3 bytes
)

// mileage asks the car how far it has driven; 0 if it does not tell.
func (r *Reader) mileage(modules []module) (int, error) {
	r.mu.Lock()
	standard, m, vin := r.odometer, r.make, r.vin
	r.mu.Unlock()
	if standard { // newer cars, in steps of 0.1 km
		got, err := r.request(Unit{}, 0x01, []part{{id: 0xA6, size: 4}}, true)
		if errors.Is(err, ErrLost) {
			return 0, err
		}
		if b := got[0xA6]; err == nil && len(b) == 4 {
			if km := int(binary.BigEndian.Uint32(b) / 10); plausibleKM(km) {
				return km, nil
			}
		}
	}
	type place struct {
		request uint32
		id      uint16
		size    int
	}
	var places []place
	switch {
	case m.vag:
		places = []place{{0x714, vagOdometer, 3}, {0x7E0, vagEngineOdometer, 4}}
	case m.name == "Ford" || m.name == "Mazda":
		places = []place{{0x7E0, fordOdometer, 3}}
	case m.name == "Nissan" && (strings.HasPrefix(vin, "SJN") || strings.HasPrefix(vin, "VSK")):
		places = []place{{0x743, niOdometer, 3}} // the American ones count in miles
	case m.name == "Hyundai" || m.name == "Kia":
		msg, err := requestTo(r.link, publicUnits[hyDash], []byte{0x22, hyOdometer >> 8, hyOdometer & 0xFF}, 0)
		if errors.Is(err, ErrLost) {
			return 0, err
		}
		if err == nil && len(msg) > 3 && plausibleKM(hyMileage(msg[3:])) {
			return hyMileage(msg[3:]), nil
		}
	}
	for _, x := range places {
		at := slices.IndexFunc(modules, func(m module) bool { return m.unit.Request == x.request })
		if at < 0 {
			continue
		}
		msg, err := requestTo(r.link, modules[at].unit, []byte{0x22, byte(x.id >> 8), byte(x.id)}, 0)
		if errors.Is(err, ErrLost) {
			return 0, err
		}
		if err != nil || len(msg) != 3+x.size {
			continue
		}
		km := 0
		for _, b := range msg[3:] {
			km = km<<8 | int(b)
		}
		if plausibleKM(km) {
			return km, nil
		}
	}
	return 0, nil
}

// newModuleFault makes a fault of the 3 bytes that a control unit gives. The
// Volkswagen Group uses them as a number of its own, which tools such as VCDS
// also show. The code that belongs to it, such as U1123, is only in lists of
// the maker: it cannot be calculated.
func newModuleFault(raw [3]byte, status byte, vag bool) Fault {
	f := Fault{Kind: "Stored"}
	switch {
	case status&0x01 != 0:
		f.Kind = "Active now"
	case status&0x08 == 0:
		f.Kind = "Pending"
	}
	if vag {
		f.raw = raw
		f.Code = fmt.Sprintf("%04d", int(raw[0])<<16|int(raw[1])<<8|int(raw[2]))
		return f
	}
	f.Code = faultCode(raw[0], raw[1])
	if raw[2] != 0 {
		f.Code += fmt.Sprintf("-%02X", raw[2])
	}
	return f
}

// failures is the standard meaning of the last part of a fault code.
var failures = map[byte]string{
	0x01: "electrical fault", 0x02: "signal fault", 0x04: "internal fault", 0x07: "mechanical fault",
	0x11: "short to ground", 0x12: "short to battery", 0x13: "open circuit", 0x14: "short to ground or open circuit",
	0x15: "short to battery or open circuit", 0x16: "voltage too low", 0x17: "voltage too high", 0x18: "current too low",
	0x19: "current too high", 0x1A: "resistance too low", 0x1B: "resistance too high", 0x1C: "voltage out of range",
	0x29: "signal invalid", 0x2F: "signal erratic", 0x31: "no signal", 0x46: "calibration memory fault", 0x49: "internal electronic fault",
	0x4B: "too hot", 0x54: "not calibrated", 0x55: "not configured", 0x62: "signals do not match", 0x64: "signal not plausible",
	0x71: "actuator stuck", 0x81: "invalid data received", 0x86: "invalid signal received", 0x87: "no message received", 0x92: "performance not correct",
	0x96: "component has an internal fault", 0x98: "component too hot",
}

// FaultReport is the result of asking every control unit.
type FaultReport struct {
	Faults []Fault  `json:"faults"`
	Clean  []string `json:"clean"` // control units without faults
	Note   string   `json:"note"`
	KM     int      `json:"km"` // mileage of the car; 0 if it does not tell
	// Service has the values of the group Service by the end of their ID, such
	// as "inspection-days-left". Empty if the car does not tell.
	Service map[string]int `json:"service"`
}
