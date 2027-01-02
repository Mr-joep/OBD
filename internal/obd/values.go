package obd

import (
	"fmt"
	"math"
)

// part is one piece of data in a reply: a PID (mode 01) or an identifier
// (service 22), with the number of bytes that follow it.
type part struct {
	id   uint16
	size int
	// open means that size is the least, and the value gets all that follows.
	open bool
}

// Value describes a live value. All its parts come from one request, so they
// are measured at the same moment.
type Value struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Unit  string `json:"unit"`
	Group string `json:"group"` // heading in the pick menu
	// Warning says what is not certain about this value; empty if nothing.
	Warning string `json:"warning"`
	mode    byte
	in      string // the control unit that has it; empty: the engine
	parts   []part
	// Asked on its own: how long the reply is differs per car, and only the
	// start of it counts.
	alone bool
	calc  func(d []byte) float64 // gets the data of all parts; NaN: no value
	// A maker value outside this range is not offered: the car then probably
	// uses the identifier for something else.
	low, high float64
}

func std(pid uint8, size int, name, unit, group string, calc func([]byte) float64) Value {
	return Value{ID: fmt.Sprintf("01:%02X", pid), Name: name, Unit: unit, Group: group, mode: 0x01, parts: []part{{id: uint16(pid), size: size}}, calc: calc}
}

func vag(id uint16, size int, name, unit, group string, low, high float64, calc func([]byte) float64) Value {
	return Value{ID: fmt.Sprintf("22:%04X", id), Name: name, Unit: unit, Group: group, mode: 0x22, parts: []part{{id: id, size: size}}, calc: calc, low: low, high: high}
}

func finer(id string, v Value) Value {
	v.ID = id
	return v
}

func unsure(v Value, warning string) Value {
	v.Warning = warning
	return v
}

const (
	notConfirmed = "Not confirmed: meaning and cylinder number may be wrong"
	noScale      = "Scale unknown: only compare the cylinders with each other"
)

func a(d []byte) float64       { return float64(d[0]) }
func ab(d []byte) float64      { return float64(d[0])*256 + float64(d[1]) }
func signed(d []byte) float64  { return float64(int16(uint16(d[0])<<8 | uint16(d[1]))) }
func percent(d []byte) float64 { return a(d) * 100 / 255 }
func celsius(d []byte) float64 { return a(d) - 40 }
func trim(d []byte) float64    { return a(d)*100/128 - 100 }
func lambda(d []byte) float64  { return ab(d) / 32768 }
func kelvin(d []byte) float64  { return ab(d)/10 - 273.1 }

// bit returns x if the first byte says that this value is there.
func bit(d []byte, n int, x float64) float64 {
	if d[0]>>n&1 == 0 {
		return math.NaN()
	}
	return x
}

func knockRetard(d []byte) float64 { return float64(int8(d[0])) * 0.75 }
func knockLevel(d []byte) float64  { return (ab(d)*65536 + ab(d[2:])) / 1000 }

func times(x float64, f func([]byte) float64) func([]byte) float64 {
	return func(d []byte) float64 { return f(d) * x }
}

const (
	engine = "Engine"
	turbo  = "Turbo and air"
	pedal  = "Throttle and pedal"
	temps  = "Temperatures"
	fuel   = "Fuel and exhaust"
	oil    = "Oil"
	fire   = "Misfires and early ignition"
	knock  = "Ignition and knock"
	other  = "Other"
)

// values are the standard OBD-II values. A car offers only some of them.
var values = []Value{
	std(0x0C, 2, "Engine speed", "rpm", engine, times(0.25, ab)),
	std(0x0D, 1, "Vehicle speed", "km/h", engine, a),
	std(0x04, 1, "Engine load", "%", engine, percent),
	std(0x43, 2, "Absolute engine load", "%", engine, times(100./255, ab)),
	std(0x0E, 1, "Ignition timing", "° before TDC", engine, func(d []byte) float64 { return a(d)/2 - 64 }),
	std(0x61, 1, "Requested torque", "%", engine, func(d []byte) float64 { return a(d) - 125 }),
	std(0x62, 1, "Actual torque", "%", engine, func(d []byte) float64 { return a(d) - 125 }),
	std(0x63, 2, "Reference torque", "Nm", engine, ab),
	std(0x1F, 2, "Time since engine start", "s", engine, ab),

	{ID: "boost-map", Name: "Boost, from intake manifold", Unit: "bar", Group: turbo, mode: 0x01, parts: []part{{id: 0x0B, size: 1}, {id: 0x33, size: 1}},
		calc: func(d []byte) float64 { return (float64(d[0]) - float64(d[1])) / 100 }},
	std(0x0B, 1, "Intake manifold pressure", "kPa", turbo, a),
	std(0x33, 1, "Outside air pressure", "kPa", turbo, a),
	std(0x2C, 1, "Exhaust gas recirculation, requested", "%", turbo, percent),
	std(0x2D, 1, "Exhaust gas recirculation, error", "%", turbo, trim),
	std(0x10, 2, "Air mass flow", "g/s", turbo, times(0.01, ab)),

	std(0x11, 1, "Throttle position", "%", pedal, percent),
	std(0x45, 1, "Relative throttle position", "%", pedal, percent),
	std(0x47, 1, "Throttle position B", "%", pedal, percent),
	std(0x4C, 1, "Requested throttle position", "%", pedal, percent),
	std(0x49, 1, "Accelerator pedal D", "%", pedal, percent),
	std(0x4A, 1, "Accelerator pedal E", "%", pedal, percent),

	std(0x05, 1, "Coolant temperature", "°C", temps, celsius),
	std(0x67, 3, "Coolant temperature, second sensor", "°C", temps, func(d []byte) float64 {
		if d[0]&2 == 0 {
			return math.NaN()
		}
		return celsius(d[2:])
	}),
	std(0x5C, 1, "Oil temperature", "°C", temps, celsius),
	std(0x0F, 1, "Intake air temperature", "°C", temps, celsius),
	std(0x46, 1, "Outside temperature", "°C", temps, celsius),
	std(0x3C, 2, "Catalyst temperature", "°C", temps, func(d []byte) float64 { return ab(d)/10 - 40 }),

	std(0x06, 1, "Short-term fuel trim", "%", fuel, trim),
	std(0x07, 1, "Long-term fuel trim", "%", fuel, trim),
	std(0x08, 1, "Short-term fuel trim, bank 2", "%", fuel, trim),
	std(0x09, 1, "Long-term fuel trim, bank 2", "%", fuel, trim),
	// The standard has a second byte, for bank 3, but a Golf 7 leaves it out.
	std(0x56, 1, "Long-term trim, sensor after catalyst", "%", fuel, trim),
	std(0x34, 4, "Measured lambda", "λ", fuel, lambda),
	std(0x44, 2, "Requested lambda", "λ", fuel, lambda),
	std(0x15, 2, "Oxygen sensor after catalyst", "V", fuel, times(0.005, a)),
	std(0x23, 2, "Fuel rail pressure", "bar", fuel, times(0.1, ab)),
	std(0x59, 2, "Fuel rail pressure, absolute", "bar", fuel, times(0.1, ab)),
	std(0x0A, 1, "Fuel pressure", "kPa", fuel, times(3, a)),
	std(0x5D, 2, "Fuel injection timing", "° before TDC", fuel, func(d []byte) float64 { return ab(d)/128 - 210 }),
	std(0x6D, 11, "Fuel rail pressure, actual", "bar", fuel, func(d []byte) float64 {
		if d[0]&2 == 0 {
			return math.NaN()
		}
		return ab(d[3:]) / 10
	}),
	std(0x5E, 2, "Fuel consumption", "L/h", fuel, times(0.05, ab)),
	std(0x2E, 1, "Tank ventilation valve", "%", fuel, percent),
	std(0x2F, 1, "Fuel level", "%", fuel, percent),

	std(0x5B, 1, "Hybrid battery charge", "%", hybrid, percent),

	std(0x71, 6, "Turbo vane position A, requested", "%", turbo, func(d []byte) float64 { return bit(d, 0, percent(d[1:])) }),
	std(0x85, 10, "AdBlue level", "%", diesel, func(d []byte) float64 { return bit(d, 2, percent(d[5:])) }),
	std(0x9D, 4, "Fuel consumption by weight", "g/s", fuel, times(0.02, ab)),
	std(0x4D, 2, "Time with warning light on", "min", other, ab),
	std(0x4E, 2, "Time since faults cleared", "min", other, ab),
	std(0x42, 2, "Control unit voltage", "V", other, times(0.001, ab)),
	std(0x21, 2, "Distance with warning light on", "km", other, ab),
	std(0x31, 2, "Distance since faults cleared", "km", other, ab),
	std(0x30, 1, "Warm-ups since faults cleared", "times", other, a),
}

// vagValues are specific to the Volkswagen Group. The identifiers and formulas
// come from the public OBDb lists. They were read from a 1.5 TSI (Bosch MG1,
// 05E907309) at idle, where they agreed with the standard values as far as
// there is one to compare with.
var vagValues = []Value{
	{ID: "boost", Name: "Boost pressure", Unit: "bar", Group: turbo, mode: 0x22, parts: []part{{id: 0x11F0, size: 2}, {id: 0xF433, size: 1}}, low: -1, high: 3,
		calc: func(d []byte) float64 { return (ab(d)/128 - float64(d[2])) / 100 }},
	vag(0x11F0, 2, "Boost pressure, absolute", "kPa", turbo, 40, 400, times(1./128, ab)),
	vag(0x11DD, 2, "Intake manifold pressure, requested", "kPa", turbo, 0, 400, times(1./128, ab)),
	vag(0x16EE, 2, "Boost actuator, requested", "%", turbo, -110, 110, times(0.0122068184, signed)),
	vag(0x11AC, 2, "Air mass through throttle", "kg/h", turbo, 0, 2000, times(0.1, ab)),
	vag(0x11AD, 2, "Air mass, requested", "kg/h", turbo, 0, 2000, times(0.1, ab)),
	vag(0x121C, 2, "Cylinder filling", "%", turbo, 0, 400, times(0.023438, ab)),
	vag(0x15C1, 2, "Air temperature before throttle", "°C", turbo, -50, 200, kelvin),

	vag(0x1010, 2, "Engine torque", "Nm", engine, -500, 1500, times(0.1, signed)),
	vag(0x1161, 2, "Idle speed, requested", "rpm", engine, 300, 3000, times(0.5, ab)),
	vag(0x136E, 2, "Intake camshaft, actual", "°", engine, -100, 100, times(1./125, signed)),
	vag(0x1373, 2, "Intake camshaft, requested", "°", engine, -100, 100, times(1./125, signed)),
	vag(0x136C, 2, "Exhaust camshaft, actual", "°", engine, -100, 100, times(1./125, signed)),
	vag(0x1371, 2, "Exhaust camshaft, requested", "°", engine, -100, 100, times(1./125, signed)),

	vag(0x11BD, 2, "Engine oil temperature", "°C", oil, -50, 200, kelvin),
	vag(0x177D, 2, "Oil pressure", "bar", oil, -0.5, 12, times(0.001, signed)),
	vag(0x11BA, 2, "Oil level", "mm", oil, 1, 200, times(1./250, ab)),

	vag(0x51D4, 2, "Cylinder block temperature", "°C", temps, -50, 200, kelvin),
	// The public lists call it the temperature at the radiator outlet, but with
	// cold oil (2 °C) it already says 95 °C on a Caddy.
	unsure(vag(0x1135, 2, "Coolant temperature, requested", "°C", temps, -50, 200, kelvin), "Not confirmed: probably what the engine aims for, not a measurement"),
	vag(0x1291, 2, "Coolant at engine start", "°C", temps, -50, 200, kelvin),
	vag(0x139C, 2, "Exhaust gas before catalyst (calculated)", "°C", temps, -50, 1300, kelvin),
	vag(0x1290, 2, "Lambda sensor temperature", "°C", temps, -50, 1200, func(d []byte) float64 { return ab(d)*0.023437 - 273.15 }),
	vag(0x128A, 1, "Fuel temperature", "°C", temps, -47, 143, func(d []byte) float64 { return a(d)*0.75 - 48 }),

	// Checked against PID 6D: 8495 is 169.9 bar.
	vag(0x159F, 2, "Fuel high pressure, actual", "bar", fuel, 0, 600, times(0.02, ab)),
	vag(0x11D7, 2, "Fuel high pressure, requested", "bar", fuel, 0, 600, times(0.02, ab)),
	// The same with another scale, as in the public lists and a Caddy 1.0 TSI.
	// fits chooses, by comparing with the standard value.
	finer("vag:rail", vag(0x159F, 2, "Fuel high pressure, actual", "bar", fuel, 0, 600, times(0.005, ab))),
	finer("vag:rail-want", vag(0x11D7, 2, "Fuel high pressure, requested", "bar", fuel, 0, 600, times(0.005, ab))),
	vag(0x11CE, 2, "Fuel low pressure, requested", "bar", fuel, 0, 20, times(0.001, ab)),
	vag(0x11A4, 2, "Fuel pump, requested", "%", fuel, 0, 100, times(100./65535, ab)),
	vag(0x113F, 2, "Fuel consumption (VAG)", "L/h", fuel, 0, 200, times(0.01, ab)),

	// Standard value 0E, but in the same request as the knock values.
	vag(0xF40E, 1, "Ignition timing, cylinder 1", "° before TDC", knock, -64, 64, func(d []byte) float64 { return a(d)/2 - 64 }),
	// Not confirmed: one byte per cylinder, as an engine with three has 10E2 to
	// 10E4 only. But on a real car they were always 0, also in seven pulls with
	// full pedal. The order is not certain either: other values of this engine go
	// 1, 3, 4, 2.
	unsure(vag(0x10E2, 1, "Knock retard, cylinder 1", "°", knock, -96, 96, knockRetard), notConfirmed),
	unsure(vag(0x10E3, 1, "Knock retard, cylinder 2", "°", knock, -96, 96, knockRetard), notConfirmed),
	unsure(vag(0x10E4, 1, "Knock retard, cylinder 3", "°", knock, -96, 96, knockRetard), notConfirmed),
	unsure(vag(0x10E5, 1, "Knock retard, cylinder 4", "°", knock, -96, 96, knockRetard), notConfirmed),
	// The scale is unknown, so only compare the cylinders with each other.
	unsure(vag(0x120E, 4, "Knock sensor level, cylinder 1", "level", knock, 0, 1e7, knockLevel), noScale),
	unsure(vag(0x1211, 4, "Knock sensor level, cylinder 2", "level", knock, 0, 1e7, knockLevel), noScale),
	unsure(vag(0x120F, 4, "Knock sensor level, cylinder 3", "level", knock, 0, 1e7, knockLevel), noScale),
	unsure(vag(0x1210, 4, "Knock sensor level, cylinder 4", "level", knock, 0, 1e7, knockLevel), noScale),

	vag(0x1147, 2, "Misfires, cylinder 1", "per 1000 rev", fire, 0, 65535, ab),
	vag(0x114A, 2, "Misfires, cylinder 2", "per 1000 rev", fire, 0, 65535, ab),
	vag(0x1148, 2, "Misfires, cylinder 3", "per 1000 rev", fire, 0, 65535, ab),
	vag(0x1149, 2, "Misfires, cylinder 4", "per 1000 rev", fire, 0, 65535, ab),
	vag(0x1722, 2, "Early ignition, cylinder 1", "times", fire, 0, 65535, ab),
	vag(0x1725, 2, "Early ignition, cylinder 2", "times", fire, 0, 65535, ab),
	vag(0x1723, 2, "Early ignition, cylinder 3", "times", fire, 0, 65535, ab),
	vag(0x1724, 2, "Early ignition, cylinder 4", "times", fire, 0, 65535, ab),

	vag(0x101C, 2, "Alternator load", "%", other, 0, 100, times(0.01, ab)),
	vag(0x1130, 2, "Radiator fan", "%", other, 0, 100, times(0.01, ab)),
	vag(0x2998, 2, "Engine starts, by the driver", "times", other, 0, 65535, ab),
	vag(0x2999, 2, "Engine starts, by start-stop", "times", other, 0, 65535, ab),
}

func find(id string) (Value, bool) {
	for _, list := range append([][]Value{values, vagValues, hondaValues, psaValues}, publicLists...) {
		for _, v := range list {
			if v.ID == id {
				return v, true
			}
		}
	}
	return Value{}, false
}
