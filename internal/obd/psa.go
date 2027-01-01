package obd

// Values of the former PSA group: Peugeot, Citroën, DS, and Opel and Vauxhall
// since about 2017. The engine gives them at an address of its own. The
// identifiers and formulas come from the public OBDb lists; they were read
// from an Opel Vivaro 2023 diesel at idle and compared with the standard
// values where there is one.

const psaEngine = "Engine (PSA)"

// psaEngineUnit does not follow the rule that a reply comes 8 higher.
var psaEngineUnit = Unit{0x6A8, 0x688, false}

const (
	diesel = "Diesel exhaust and AdBlue"
	body   = "Battery and vehicle"
)

func psa(id uint16, size int, name, unit, group string, low, high float64, calc func([]byte) float64) Value {
	v := vag(id, size, name, unit, group, low, high, calc)
	v.in = psaEngine
	return v
}

func long(d []byte) float64      { return ab(d)*65536 + ab(d[2:]) }
func celsius10(d []byte) float64 { return signed(d)/10 - 273.14 }

var psaValues = []Value{
	psa(0xD400, 2, "Engine speed (PSA)", "rpm", engine, 0, 8000, ab),
	psa(0xD402, 2, "Vehicle speed (PSA)", "km/h", engine, 0, 300, times(1./128, ab)),
	psa(0xD407, 2, "Accelerator pedal (PSA)", "%", pedal, 0, 101, times(1./128, ab)),
	psa(0xD4E3, 2, "Torque requested by driver", "Nm", engine, -500, 1500, times(1./16, signed)),
	psa(0xD4D2, 2, "Engine torque", "Nm", engine, 0, 1500, times(1./16, ab)),
	psa(0xD4E2, 2, "Engine friction torque", "Nm", engine, 0, 500, times(1./16, ab)),
	psa(0xD728, 2, "Alternator torque", "Nm", body, -200, 200, times(1./16, signed)),

	{ID: "psa:boost", Name: "Boost pressure", Unit: "bar", Group: turbo, mode: 0x22, in: psaEngine, parts: []part{{id: 0xD4D9, size: 2}, {id: 0xD465, size: 2}}, low: -1, high: 3,
		calc: func(d []byte) float64 { return (ab(d) - ab(d[2:])) / 1000 }},
	psa(0xD4D9, 2, "Boost pressure, absolute", "mbar", turbo, 300, 4500, ab),
	psa(0xD556, 2, "Boost pressure, requested (absolute)", "mbar", turbo, 0, 4500, ab),
	psa(0xD465, 2, "Outside air pressure (PSA)", "mbar", turbo, 500, 1200, ab),
	psa(0xD47B, 2, "Turbo vane position, requested", "%", turbo, -10, 110, times(0.01, signed)),
	psa(0xD4EA, 2, "Turbo vane position", "%", turbo, 0, 110, times(0.01, ab)),
	psa(0xD48E, 2, "Air per stroke, requested", "mg", turbo, 0, 3000, times(0.1, signed)),
	unsure(psa(0xD489, 2, "Air per stroke", "mg", turbo, 0, 3000, times(0.1, signed)), "Not confirmed: about 1.5 times what the standard air mass says"),
	psa(0xD509, 2, "Exhaust gas recirculation valve", "%", turbo, -20, 110, times(0.01, signed)),
	psa(0xD510, 2, "Exhaust gas recirculation valve, requested", "%", turbo, -20, 110, times(0.01, signed)),

	psa(0xD429, 2, "Oil pressure", "bar", oil, 0, 15, times(0.001, ab)),
	psa(0xD464, 2, "Oil pressure, requested", "bar", oil, 0, 15, times(0.001, ab)),
	psa(0xD47D, 2, "Oil temperature (PSA)", "°C", oil, -50, 200, celsius10),
	psa(0xD51F, 2, "Oil dilution by fuel", "%", oil, 0, 100, times(1./16, ab)),
	psa(0xD523, 1, "Soot in oil", "%", oil, 0, 8, times(1./32, a)),
	unsure(psa(0xD536, 2, "Distance to next oil change", "km", oil, 0, 65535, ab), "Not confirmed: may be the interval instead of what is left"),

	psa(0xD415, 2, "Coolant temperature (PSA)", "°C", temps, -50, 200, celsius10),
	psa(0xD40D, 2, "Coolant temperature, requested", "°C", temps, -50, 200, signed),
	psa(0xD411, 2, "Air temperature after intercooler", "°C", temps, -50, 250, celsius10),
	psa(0xD54E, 2, "Air temperature at air mass sensor", "°C", temps, -50, 150, celsius10),
	psa(0xD42A, 2, "Fuel temperature", "°C", temps, -50, 200, celsius10),
	psa(0xD435, 2, "Engine control unit temperature", "°C", temps, -50, 200, signed),
	psa(0xD52E, 2, "Exhaust gas before catalyst", "°C", temps, -50, 1200, celsius10),
	psa(0xD555, 2, "Exhaust gas after catalyst", "°C", temps, -50, 1200, celsius10),
	psa(0xD543, 2, "NOx catalyst temperature", "°C", temps, -50, 1200, times(1./16, signed)),

	// The lists divide by 10. Next to PID 23 this engine clearly needs 5.
	psa(0xD446, 2, "Fuel rail pressure, measured", "bar", fuel, 0, 3500, times(0.2, ab)),
	psa(0xD445, 2, "Fuel rail pressure, requested", "bar", fuel, 0, 3500, ab),
	psa(0xD41F, 2, "Fuel supply pressure", "bar", fuel, 0, 20, times(0.001, signed)),
	psa(0xD563, 2, "Fuel per injection", "mg", fuel, 0, 300, times(0.1, signed)),
	psa(0xD546, 2, "Injector correction, cylinder 1", "×", fuel, 0.2, 1.99, lambda),
	psa(0xD547, 2, "Injector correction, cylinder 2", "×", fuel, 0.2, 1.99, lambda),
	psa(0xD548, 2, "Injector correction, cylinder 3", "×", fuel, 0.2, 1.99, lambda),
	psa(0xD549, 2, "Injector correction, cylinder 4", "×", fuel, 0.2, 1.99, lambda),

	psa(0xD54B, 2, "Particulate filter soot, measured", "g/L", diesel, 0, 50, times(1./1024, ab)),
	psa(0xD54A, 2, "Particulate filter soot, calculated", "g/L", diesel, 0, 50, times(1./1024, ab)),
	psa(0xD520, 2, "Particulate filter pressure difference", "mbar", diesel, -500, 2000, signed),
	psa(0xD521, 1, "Particulate filter cleaning (0 = no)", "state", diesel, 0, 20, a),
	psa(0xD519, 2, "Distance since filter cleaning", "km", diesel, 0, 4096, times(1./16, ab)),
	psa(0xD525, 2, "Average distance between cleanings", "km", diesel, 0, 4096, times(1./16, ab)),
	psa(0xD54D, 1, "Filter cleaning ability, long term", "%", diesel, 0, 100, a),
	psa(0xD531, 2, "Distance with this particulate filter", "km", diesel, 0, 524280, times(8, ab)),
	psa(0xD558, 1, "AdBlue in tank", "L", diesel, 0, 25.5, times(0.1, a)),
	unsure(psa(0xD513, 1, "Distance until AdBlue is empty", "km", diesel, 0, 12750, times(50, a)), "Not confirmed: 5000 km may be the highest value it shows"),
	psa(0xD58C, 2, "AdBlue strength", "%", diesel, 0, 100, times(0.1, ab)),
	psa(0xD568, 2, "AdBlue injection", "raw", diesel, 0, 65535, ab),
	psa(0xD545, 2, "NOx before catalyst", "ppm", diesel, -100, 5000, times(0.1, signed)),

	psa(0xD78A, 2, "Battery voltage", "V", body, 5, 20, times(1./128, ab)),
	psa(0xD766, 2, "Battery voltage, requested", "V", body, 5, 20, times(1./128, ab)),
	psa(0xD497, 4, "Battery current", "A", body, -1500, 1500, func(d []byte) float64 {
		return float64(int32(uint32(d[0])<<24|uint32(d[1])<<16|uint32(d[2])<<8|uint32(d[3]))) / 1024
	}),
	psa(0xD467, 2, "Battery charge", "%", body, 1, 101, times(1./16, ab)),
	psa(0xD496, 2, "Battery temperature", "°C", body, -40, 120, times(0.5, signed)),
	psa(0xD4D4, 2, "Lowest battery voltage while starting", "V", body, 0, 20, times(0.02, signed)),
	psa(0xD4A5, 1, "Alternator load", "%", body, 0, 100, a),
	psa(0xD421, 2, "Air conditioning pressure", "bar", body, 0, 50, times(0.001, ab)),
	psa(0xD49C, 4, "Total distance", "km", body, 0, 2e6, long),
	psa(0xD71F, 4, "Engine starts by starter", "times", body, 0, 1e6, long),
}
