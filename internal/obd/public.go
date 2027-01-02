package obd

import (
	"encoding/binary"
	"errors"
	"math"
	"time"
)

// Values that come from the public OBDb lists (CC BY-SA 4.0) and were not read
// by us, except where it says so. Every formula was compared with replies of
// real cars in those lists. The app offers a value only if this car answers,
// with something plausible.

// Names of the addresses below, for Value.in.
const (
	vagDash    = "vag:714"
	vagGateway = "vag:710"
	vagBrakes  = "vag:713"
	vagClimate = "vag:746"
	otherPCM   = "7E0"
	otherTCM   = "7E1"
	fordBody   = "ford:726"
	mazdaDash  = "mazda:720"
)

var publicUnits = map[string]Unit{
	vagDash:    {0x714, 0x77E, false},
	vagGateway: {0x710, 0x77A, false},
	vagBrakes:  {0x713, 0x77D, false},
	vagClimate: {0x746, 0x7B0, false},
	otherPCM:   {0x7E0, 0x7E8, false},
	otherTCM:   {0x7E1, 0x7E9, false},
	fordBody:   {0x726, 0x72E, false},
	mazdaDash:  {0x720, 0x728, false},
}

const (
	wheels  = "Wheels and tyres"
	climate = "Climate"
	service = "Service"
)

func public(id, in string, did uint16, size int, name, unit, group string, low, high float64, calc func([]byte) float64) Value {
	return Value{ID: id, Name: name, Unit: unit, Group: group, Warning: fromList, mode: 0x22, in: in, parts: []part{{did, size, true}}, alone: true, calc: calc, low: low, high: high}
}

func plusTo(x float64, f func([]byte) float64) func([]byte) float64 {
	return func(d []byte) float64 { return f(d) + x }
}

func signed8(d []byte) float64  { return float64(int8(d[0])) }
func signed32(d []byte) float64 { return float64(int32(binary.BigEndian.Uint32(d))) }

// wheelSpeed is only for the scale that we know. Cars since about 2020 (Golf 8,
// Leon 4) use another one; the third byte tells them apart.
func wheelSpeed(d []byte) float64 {
	switch d[2] {
	case 0x80, 0x30, 0x70, 0x02, 0x04, 0x06:
		return ab(d) / 10
	}
	return math.NaN()
}

// left is an interval minus what is used of it; negative when it is too late.
func left(id string, interval, used uint16, name, unit string, step float64) Value {
	v := public(id, vagDash, interval, 2, name, unit, service, -9999*step, 2000*step, func(d []byte) float64 {
		if ab(d) == 0 {
			return math.NaN() // no interval is set
		}
		return (ab(d) - ab(d[2:])) * step
	})
	v.parts = []part{{id: interval, size: 2}, {id: used, size: 2}}
	return v
}

// sure is a value that we did compare with a real car.
func sure(v Value) Value {
	v.Warning = ""
	return v
}

// vagUnitValues come from other control units than the engine.
var vagUnitValues = []Value{
	// Golf 7, Fabia 3 and Caddy 4: exactly what the dashboard showed.
	sure(public("vag:outside", vagDash, 0x1014, 1, "Outside temperature (dashboard)", "°C", temps, -50, 77, plusTo(-50, times(0.5, a)))),
	// The Golf, Fabia and Caddy agree with themselves: the distance is there
	// twice, in km and in steps of 100 km.
	public("vag:inspection-days", vagDash, 0x22A7, 2, "Inspection: days since the last one", "days", service, 0, 9999, ab),
	public("vag:inspection-km", vagDash, 0x22A6, 2, "Inspection: distance since the last one", "km", service, 0, 999_900, times(100, ab)),
	left("vag:inspection-days-left", 0x22A5, 0x22A7, "Inspection: days left", "days", 1),
	left("vag:inspection-km-left", 0x22A4, 0x22A6, "Inspection: distance left", "km", 100),
	public("vag:oil-days", vagDash, 0x2244, 2, "Oil change: days since the last one", "days", service, 0, 9999, ab),
	left("vag:oil-days-left", 0x2247, 0x2244, "Oil change: days left, at most", "days", 1),
	public("vag:battery-v", vagGateway, 0x2A07, 2, "Battery voltage (sensor)", "V", body, 6, 18, plusTo(4, times(0.001, ab))),
	public("vag:battery-a", vagGateway, 0x2A09, 4, "Battery current (+ charging)", "A", body, -1500, 1500, times(0.001, signed32)),
	public("vag:battery-t", vagGateway, 0x2A0B, 1, "Battery temperature", "°C", body, -39, 90, celsius),
	public("vag:battery-soc", vagGateway, 0x2A0C, 1, "Battery charge", "%", body, 1, 100, a),
	public("vag:wheel-fl", vagBrakes, 0x1800, 3, "Wheel speed, front left", "km/h", wheels, 0, 400, wheelSpeed),
	public("vag:wheel-fr", vagBrakes, 0x1801, 3, "Wheel speed, front right", "km/h", wheels, 0, 400, wheelSpeed),
	public("vag:wheel-rl", vagBrakes, 0x1802, 3, "Wheel speed, rear left", "km/h", wheels, 0, 400, wheelSpeed),
	public("vag:wheel-rr", vagBrakes, 0x1803, 3, "Wheel speed, rear right", "km/h", wheels, 0, 400, wheelSpeed),
	public("vag:cabin", vagClimate, 0x2613, 2, "Cabin temperature", "°C", climate, -50, 90, times(0.1, signed)),
	public("vag:refrigerant", vagClimate, 0x2605, 1, "Air conditioning pressure", "bar", climate, 0, 50, times(0.2, a)),
}

const psi = 0.0689476 // bar

var fordValues = []Value{
	public("ford:head", otherPCM, 0x0334, 2, "Cylinder head temperature", "°C", temps, -50, 250, times(1./64, signed)),
	public("ford:timing", otherPCM, 0x116B, 2, "Ignition timing, cylinder 1", "° before TDC", knock, -64, 64, times(0.25, signed)),
	public("ford:knock", otherPCM, 0x03EC, 2, "Ignition correction, cylinder 1", "°", knock, -30, 30, times(1./512, signed)),
	public("ford:inlet", otherPCM, 0x033E, 2, "Pressure before throttle, absolute", "kPa", turbo, 40, 400, times(37./33441*psi*100, ab)),
	public("ford:throttle-want", otherPCM, 0x091A, 2, "Throttle angle, requested", "°", pedal, 0, 100, times(1./512, ab)),
	public("ford:throttle", otherPCM, 0x093C, 2, "Throttle angle", "°", pedal, 0, 100, times(1./512, ab)),
	public("ford:cam-in", otherPCM, 0x0318, 2, "Intake camshaft, actual", "°", engine, -100, 100, times(1./16, signed)),
	public("ford:cam-ex", otherPCM, 0x0319, 2, "Exhaust camshaft, actual", "°", engine, -100, 100, times(1./16, signed)),
	public("ford:pump", otherPCM, 0x0307, 2, "Fuel pump, requested", "%", fuel, 0, 100, times(25./8192, ab)),
	public("ford:rail", otherPCM, 0x03DC, 2, "Fuel high pressure, requested", "bar", fuel, 0, 3000, times(0.1, ab)),
	public("ford:oil-life", otherPCM, 0x054B, 1, "Oil life left", "%", oil, 0, 100, a),
	public("ford:gearbox", otherPCM, 0x1E1C, 2, "Gearbox oil temperature", "°C", temps, -50, 200, times(1./16, signed)),
	public("ford:battery-soc", fordBody, 0x4028, 1, "Battery charge", "%", body, 1, 100, a),
	public("ford:battery-v", fordBody, 0x402A, 1, "Battery voltage (sensor)", "V", body, 7, 18, plusTo(6, times(0.05, a))),
	public("ford:battery-t", fordBody, 0x4029, 1, "Battery temperature", "°C", body, -39, 90, celsius),
	public("ford:tyre-fl", fordBody, 0x2813, 2, "Tyre pressure, front left", "bar", wheels, 0.3, 8, times(psi/20, ab)),
	public("ford:tyre-fr", fordBody, 0x2814, 2, "Tyre pressure, front right", "bar", wheels, 0.3, 8, times(psi/20, ab)),
	public("ford:tyre-rr", fordBody, 0x2815, 2, "Tyre pressure, rear right", "bar", wheels, 0.3, 8, times(psi/20, ab)),
	public("ford:tyre-rl", fordBody, 0x2816, 2, "Tyre pressure, rear left", "bar", wheels, 0.3, 8, times(psi/20, ab)),
}

var mazdaValues = []Value{
	public("mazda:oil", otherPCM, 0x1310, 2, "Engine oil temperature", "°C", oil, -39, 200, plusTo(-40, times(0.01, ab))),
	public("mazda:oil-pressure", otherPCM, 0x0415, 2, "Oil pressure", "bar", oil, -0.5, 12, times(0.01, signed)),
	public("mazda:timing-fix", otherPCM, 0x03EC, 2, "Ignition correction, cylinder 1", "°", knock, -30, 30, times(1./512, signed)),
	public("mazda:throttle-want", otherPCM, 0x091A, 2, "Throttle angle, requested", "°", pedal, 0, 100, times(1./512, ab)),
	public("mazda:throttle", otherPCM, 0x093C, 2, "Throttle angle", "°", pedal, 0, 100, times(1./512, ab)),
	public("mazda:cam-in", otherPCM, 0x0318, 2, "Intake camshaft, actual", "°", engine, -100, 100, times(1./16, signed)),
	public("mazda:pump", otherPCM, 0x0307, 2, "Fuel pump, requested", "%", fuel, 0, 100, times(25./8192, ab)),
	public("mazda:gearbox", otherTCM, 0x1E1C, 2, "Gearbox oil temperature", "°C", temps, -50, 200, times(1./16, signed)),
	public("mazda:tyre-fl", mazdaDash, 0x2A05, 1, "Tyre pressure, front left", "bar", wheels, 0.3, 3.5, times(0.01373, a)),
	public("mazda:tyre-rl", mazdaDash, 0x2A06, 1, "Tyre pressure, rear left", "bar", wheels, 0.3, 3.5, times(0.01373, a)),
	public("mazda:tyre-fr", mazdaDash, 0x2A07, 1, "Tyre pressure, front right", "bar", wheels, 0.3, 3.5, times(0.01373, a)),
	public("mazda:tyre-rr", mazdaDash, 0x2A08, 1, "Tyre pressure, rear right", "bar", wheels, 0.3, 3.5, times(0.01373, a)),
}

func publicValues(m maker) []Value {
	switch {
	case m.vag:
		return vagUnitValues
	case m.name == "Ford":
		return fordValues
	case m.name == "Mazda":
		return mazdaValues
	case m.name == "Hyundai" || m.name == "Kia":
		return hyundaiValues
	case m.name == "Toyota":
		return toyotaValues
	case m.name == "Renault" || m.name == "Dacia":
		return renaultValues
	case m.name == "Nissan":
		return nissanValues
	}
	return nil
}

// detectPublic offers what this car answers. A control unit that stays silent
// on the first question is not there.
func (r *Reader) detectPublic(c *Car, list []Value) error {
	l, ok := r.link.(scanLink)
	if !ok || len(list) == 0 || l.Network().Extended || l.Network().Older {
		return nil // all addresses are for 11-bit CAN
	}
	answered, silent := map[string]bool{}, map[string]bool{}
	type question struct {
		in   string
		mode byte
		id   uint16
	}
	blocks := map[question]map[uint16][]byte{} // several values may be in one reply
	offer := func(v Value, got map[uint16][]byte) {
		if x := v.decode(got); !math.IsNaN(x) && x >= v.low && x <= v.high {
			c.Values = append(c.Values, v)
		}
	}
	for _, v := range list {
		if silent[v.in] {
			continue
		}
		q := question{v.in, v.mode, v.parts[0].id}
		if got, ok := blocks[q]; ok && len(v.parts) == 1 {
			offer(v, got)
			continue
		}
		got, err := r.request(publicUnits[v.in], v.mode, v.parts, false)
		if errors.Is(err, ErrNoAnswer) && !answered[v.in] {
			time.Sleep(20 * time.Millisecond)
			got, err = r.request(publicUnits[v.in], v.mode, v.parts, false)
		}
		var refused Refused
		switch {
		case err == nil || errors.As(err, &refused):
			answered[v.in] = true
		case errors.Is(err, ErrNoAnswer):
			silent[v.in] = !answered[v.in]
			continue
		case errors.Is(err, errMissing):
			answered[v.in] = true
			continue
		default:
			return err
		}
		if len(v.parts) == 1 {
			blocks[q] = got
		}
		offer(v, got)
	}
	return nil
}
