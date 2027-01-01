package obd

import "math"

// Honda sends blocks with many values. A block starts with a bit for every
// value that it really contains. Read from a Civic Hybrid 2008 (1K101-RMX).

const hybrid = "Hybrid battery"

func honda(id string, block uint16, name, unit string, low, high float64, warning string, calc func(b []byte) float64) Value {
	return Value{ID: "honda:" + id, Name: name, Unit: unit, Group: hybrid, Warning: warning, mode: 0x22, in: hybridUnit,
		parts: []part{{id: block, size: 36}}, calc: calc, low: low, high: high}
}

const (
	fromList     = "Not confirmed: from a public list, not compared with another tool"
	guessedPlace = "Not confirmed: recognised by its likely value, may be something else"
)

// has reports whether value n is in the block.
func has(b []byte, n int) bool { return b[n/8]&(0x80>>(n%8)) != 0 }

func packVoltage(b []byte) float64 { return ab(b[6:]) / 100 }
func packCurrent(b []byte) float64 { return signed(b[4:]) / 100 }

// batteryPart returns the voltage of one part of the hybrid battery.
func batteryPart(n int) func(b []byte) float64 {
	return func(b []byte) float64 {
		if !has(b, n) {
			return math.NaN()
		}
		return a(b[4+n:]) / 10
	}
}

const maxModules = 14

var hondaValues = func() []Value {
	vs := []Value{
		// The engine control unit reports the same charge.
		honda("soc", 0x2012, "Battery charge", "%", 1, 100, "", func(b []byte) float64 { return a(b[5:]) }),
		// The separate parts add up to this voltage.
		honda("voltage", 0x2010, "Battery voltage", "V", 50, 400, "", packVoltage),
		// Checked on a drive: plus when the motor helps, minus when braking.
		honda("current", 0x2010, "Battery current (+ discharging)", "A", -300, 300, "", packCurrent),
		honda("power", 0x2010, "Battery power (+ discharging)", "kW", -60, 60, "", func(b []byte) float64 { return packVoltage(b) * packCurrent(b) / 1000 }),
		honda("capacity", 0x2012, "Usable battery capacity", "%", 1, 100, fromList, func(b []byte) float64 { return a(b[4:]) }),
		honda("spread", 0x2011, "Difference between battery parts", "V", 0, 20, "", func(b []byte) float64 {
			lo, hi := math.Inf(1), math.Inf(-1)
			for n := 0; n < maxModules; n++ {
				if v := batteryPart(n)(b); !math.IsNaN(v) {
					lo, hi = min(lo, v), max(hi, v)
				}
			}
			if hi < lo {
				return math.NaN()
			}
			return hi - lo
		}),
	}
	for n := 0; n < maxModules; n++ {
		name := "Battery part " + string(rune('1'+n))
		if n >= 9 {
			name = "Battery part 1" + string(rune('0'+n-9))
		}
		vs = append(vs, honda("part"+name[13:], 0x2011, name, "V", 2, 25, "", batteryPart(n)))
	}
	for n := 0; n < 3; n++ {
		vs = append(vs, honda("temp"+string(rune('1'+n)), 0x2010, "Battery temperature "+string(rune('1'+n)), "°C", -40, 100, guessedPlace,
			func(b []byte) float64 { return a(b[17+n:]) }))
	}
	return append(vs, honda("dcdc", 0x2010, "DC-DC converter temperature", "°C", -40, 150, fromList, func(b []byte) float64 { return signed(b[13:]) / 10 }))
}()
