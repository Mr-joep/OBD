package obd

import "math"

// Hyundai, Kia, Toyota, Nissan and Renault, from the public OBDb lists like
// public.go. Compared with replies of 45 model years per question where there
// were that many: 11 for Renault and 9 for the Toyota hybrid battery.

const (
	hyDash    = "hyundai:7C6"
	hyTyres   = "hyundai:7A0"
	hyBrakes  = "hyundai:7D1"
	hyClimate = "hyundai:7B3"
	hyBattery = "hyundai:7E4"
	toEngine  = "toyota:700"
	toBrakes  = "toyota:7B0"
	toDash    = "toyota:7C0"
	toClimate = "toyota:7C4"
	toHybrid  = "toyota:7E2"
	niDash    = "nissan:743"
	niClimate = "nissan:744"
)

func init() {
	for name, u := range map[string]Unit{
		hyDash:    {0x7C6, 0x7CE, false},
		hyTyres:   {0x7A0, 0x7A8, false},
		hyBrakes:  {0x7D1, 0x7D9, false},
		hyClimate: {0x7B3, 0x7BB, false},
		hyBattery: {0x7E4, 0x7EC, false},
		toEngine:  {0x700, 0x708, false},
		toBrakes:  {0x7B0, 0x7B8, false},
		toDash:    {0x7C0, 0x7C8, false},
		toClimate: {0x7C4, 0x7CC, false},
		toHybrid:  {0x7E2, 0x7EA, false},
		niDash:    {0x743, 0x763, false},
		niClimate: {0x744, 0x764, false},
	} {
		publicUnits[name] = u
	}
}

// from uses a part of a longer reply.
func from(at int, calc func([]byte) float64) func([]byte) float64 {
	return func(d []byte) float64 { return calc(d[at:]) }
}

// hyTyre finds wheel n. The length of the reply tells how far apart the wheels
// are. Without a sensor that is awake everything is 0.
func hyTyre(n int, temperature bool) func([]byte) float64 {
	return func(d []byte) float64 {
		step := 4
		if len(d) >= 33 {
			step = 5
		}
		p, t := d[4+n*step], d[5+n*step]
		switch {
		case p == 0 || p == 0xFF:
			return math.NaN()
		case temperature:
			return float64(t) - 50
		}
		return float64(p) / 5 * psi
	}
}

// hyWheel finds wheel n: front left, front right, rear right, rear left.
func hyWheel(n int) func([]byte) float64 {
	return func(d []byte) float64 {
		at := 11
		if len(d) >= 42 {
			at = 10
		}
		return float64(d[at+n])
	}
}

// hyOil is not in the much longer reply of some cars.
func hyOil(d []byte) float64 {
	if len(d) > 100 {
		return math.NaN()
	}
	return float64(d[34])*0.75 - 48
}

func half(d []byte) float64 { return a(d) / 2 }

var hyundaiValues = []Value{
	public("hy:oil", otherPCM, 0xE001, 35, "Engine oil temperature", "°C", oil, -39, 140, hyOil),
	public("hy:boost", otherPCM, 0xE021, 9, "Boost pressure, absolute", "kPa", turbo, 40, 400, from(7, times(0.008291, ab))),
	public("hy:gearbox", otherTCM, 0x01A0, 14, "Gearbox oil temperature", "°C", temps, -39, 180, from(13, celsius)),
	public("hy:tyre-fl", hyTyres, 0xC00B, 20, "Tyre pressure, front left", "bar", wheels, 0.3, 4.5, hyTyre(0, false)),
	public("hy:tyre-fr", hyTyres, 0xC00B, 20, "Tyre pressure, front right", "bar", wheels, 0.3, 4.5, hyTyre(1, false)),
	public("hy:tyre-rl", hyTyres, 0xC00B, 20, "Tyre pressure, rear left", "bar", wheels, 0.3, 4.5, hyTyre(2, false)),
	public("hy:tyre-rr", hyTyres, 0xC00B, 20, "Tyre pressure, rear right", "bar", wheels, 0.3, 4.5, hyTyre(3, false)),
	public("hy:tyre-t-fl", hyTyres, 0xC00B, 20, "Tyre temperature, front left", "°C", wheels, -49, 120, hyTyre(0, true)),
	public("hy:tyre-t-fr", hyTyres, 0xC00B, 20, "Tyre temperature, front right", "°C", wheels, -49, 120, hyTyre(1, true)),
	public("hy:tyre-t-rl", hyTyres, 0xC00B, 20, "Tyre temperature, rear left", "°C", wheels, -49, 120, hyTyre(2, true)),
	public("hy:tyre-t-rr", hyTyres, 0xC00B, 20, "Tyre temperature, rear right", "°C", wheels, -49, 120, hyTyre(3, true)),
	public("hy:wheel-fl", hyBrakes, 0x0104, 15, "Wheel speed, front left", "km/h", wheels, 0, 254, hyWheel(0)),
	public("hy:wheel-fr", hyBrakes, 0x0104, 15, "Wheel speed, front right", "km/h", wheels, 0, 254, hyWheel(1)),
	public("hy:wheel-rr", hyBrakes, 0x0104, 15, "Wheel speed, rear right", "km/h", wheels, 0, 254, hyWheel(2)),
	public("hy:wheel-rl", hyBrakes, 0x0104, 15, "Wheel speed, rear left", "km/h", wheels, 0, 254, hyWheel(3)),
	public("hy:cabin", hyClimate, 0x0100, 7, "Cabin temperature", "°C", climate, -39, 80, from(5, plusTo(-40, half))),
	public("hy:outside", hyClimate, 0x0100, 7, "Outside temperature (climate control)", "°C", temps, -39, 60, from(6, plusTo(-40, half))),
	public("hy:battery-v", hyDash, 0xB002, 6, "Battery voltage (dashboard)", "V", body, 7, 18, from(5, times(1/12.8, a))),

	public("hy:hv-soc", hyBattery, 0x0101, 30, "Battery charge, of the battery itself", "%", hybrid, 0.5, 100, from(4, half)),
	public("hy:hv-shown", hyBattery, 0x0105, 32, "Battery charge, as on the dashboard", "%", hybrid, 0.5, 100, from(31, half)),
	public("hy:hv-v", hyBattery, 0x0101, 30, "Battery voltage", "V", hybrid, 50, 1000, from(12, times(0.1, ab))),
	public("hy:hv-a", hyBattery, 0x0101, 30, "Battery current (+ discharging)", "A", hybrid, -1500, 1500, from(10, times(0.1, signed))),
	public("hy:hv-kw", hyBattery, 0x0101, 30, "Battery power (+ discharging)", "kW", hybrid, -600, 600, func(d []byte) float64 { return ab(d[12:]) * signed(d[10:]) / 1e5 }),
	public("hy:hv-hot", hyBattery, 0x0101, 30, "Battery temperature, highest", "°C", hybrid, -39, 90, from(14, signed8)),
	public("hy:hv-cold", hyBattery, 0x0101, 30, "Battery temperature, lowest", "°C", hybrid, -39, 90, from(15, signed8)),
	public("hy:hv-health", hyBattery, 0x0105, 27, "Battery health", "%", hybrid, 30, 100, from(25, times(0.1, ab))),
}

// old21 is asked with service 21, the forerunner of 22.
func old21(v Value) Value {
	v.mode = 0x21
	return v
}

var toyotaValues = []Value{
	old21(public("to:wheel-fr", toBrakes, 0x03, 4, "Wheel speed, front right", "km/h", wheels, 0, 320, times(1.28, a))),
	old21(public("to:wheel-fl", toBrakes, 0x03, 4, "Wheel speed, front left", "km/h", wheels, 0, 320, from(1, times(1.28, a)))),
	old21(public("to:wheel-rr", toBrakes, 0x03, 4, "Wheel speed, rear right", "km/h", wheels, 0, 320, from(2, times(1.28, a)))),
	old21(public("to:wheel-rl", toBrakes, 0x03, 4, "Wheel speed, rear left", "km/h", wheels, 0, 320, from(3, times(1.28, a)))),
	old21(public("to:fuel", toDash, 0x29, 1, "Fuel in the tank", "L", fuel, 0.5, 120, half)),
	old21(public("to:cabin", toClimate, 0x21, 1, "Cabin temperature", "°C", climate, -6, 57, plusTo(-6.5, times(0.25, a)))),
	old21(public("to:outside", toClimate, 0x22, 1, "Outside temperature (climate control)", "°C", temps, -23, 65, plusTo(-23.3, times(0.35, a)))),
	old21(public("to:hv-a", toHybrid, 0x98, 2, "Battery current (+ discharging)", "A", hybrid, -320, 320, plusTo(-327.68, times(0.01, ab)))),
	public("to:battery-v", toEngine, 0x1002, 2, "Battery voltage (engine)", "V", body, 7, 18, times(0.0012207, ab)),
}

var renaultValues = []Value{
	public("re:oil", otherPCM, 0x2007, 2, "Engine oil temperature (calculated)", "°C", oil, -39, 180, plusTo(-273, times(0.1, ab))),
	public("re:coolant", otherPCM, 0x2001, 2, "Coolant temperature (Renault)", "°C", temps, -39, 150, plusTo(-273, times(0.1, ab))),
	public("re:boost", otherPCM, 0x2401, 2, "Boost pressure, absolute", "bar", turbo, 0.5, 4, times(0.001, ab)),
	public("re:manifold", otherPCM, 0x240B, 2, "Intake manifold pressure (Renault)", "kPa", turbo, 10, 400, times(0.1, ab)),
	public("re:torque", otherPCM, 0x2004, 2, "Engine torque", "Nm", engine, -300, 900, plusTo(-400, times(1./32, ab))),
	public("re:pedal", otherPCM, 0x202E, 2, "Accelerator pedal (Renault)", "%", pedal, 0, 110, times(1./8, ab)),
	public("re:ac", otherPCM, 0x222A, 2, "Air conditioning pressure", "bar", climate, 0, 40, times(0.1, ab)),
	public("re:battery-v", otherPCM, 0x2005, 2, "Battery voltage (engine)", "V", body, 7, 18, times(0.01, ab)),
	public("re:alternator", otherPCM, 0x2057, 2, "Alternator power", "W", body, 0, 5000, times(10, ab)),
}

var nissanValues = []Value{
	public("ni:oil", otherPCM, 0x111F, 1, "Engine oil temperature", "°C", oil, -40, 180, plusTo(-50, a)),
	public("ni:outside", niClimate, 0x4008, 1, "Outside temperature (climate control)", "°C", temps, -39, 60, celsius),
	public("ni:tyre-fr", niDash, 0x0E25, 1, "Tyre pressure, front right", "bar", wheels, 0.3, 4.3, times(psi/4, a)),
	public("ni:tyre-fl", niDash, 0x0E26, 1, "Tyre pressure, front left", "bar", wheels, 0.3, 4.3, times(psi/4, a)),
	public("ni:tyre-rr", niDash, 0x0E27, 1, "Tyre pressure, rear right", "bar", wheels, 0.3, 4.3, times(psi/4, a)),
	public("ni:tyre-rl", niDash, 0x0E28, 1, "Tyre pressure, rear left", "bar", wheels, 0.3, 4.3, times(psi/4, a)),
}

// publicLists are all lists with fixed addresses.
var publicLists = [][]Value{vagUnitValues, fordValues, mazdaValues, hyundaiValues, toyotaValues, renaultValues, nissanValues}

const hyOdometer, niOdometer = 0xB002, 0x0E01

// hyMileage reads the mileage of a Hyundai or Kia. Cars that count in miles
// have 0 km.
func hyMileage(d []byte) int {
	if len(d) < 12 {
		return 0
	}
	n := func(at int) int { return int(d[at])<<16 | int(d[at+1])<<8 | int(d[at+2]) }
	if km := n(6); km > 0 {
		return km
	}
	return int(math.Round(float64(n(9)) * 1.609344))
}
