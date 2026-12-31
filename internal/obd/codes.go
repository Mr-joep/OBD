package obd

import "strings"

// describe explains a fault code. Only codes with a standard meaning are
// listed; the maker decides what the others mean.
func describe(maker, code string) string {
	if s := makerCodes[maker+" "+code]; s != "" {
		return s
	}
	if s := codes[code]; s != "" {
		return s
	}
	if strings.HasPrefix(code, "P03") && code > "P0300" && code <= "P0312" {
		return "Misfire in cylinder " + strings.TrimPrefix(code[3:], "0")
	}
	if len(code) == 5 && (code[1] == '1' || code[0] != 'P' && code[1] == '2') {
		return "Meaning is specific to the car maker"
	}
	return "No description in this app"
}

var makerCodes = map[string]string{
	"Honda P1435": "Honda: related to the hybrid battery (sources disagree on the exact meaning)",
}

var codes = map[string]string{
	"P0A1F": "Hybrid battery control unit: fault",
	"P0A78": "Inverter of electric motor A: performance",
	"P0A7E": "Hybrid battery too hot",
	"P0A7F": "Hybrid battery deterioration",
	"P0A80": "Hybrid battery must be replaced",
	"P0A94": "DC-DC converter: performance",
	"P0AA6": "High voltage system: insulation fault",
	"P0010": "Intake camshaft adjuster, bank 1: circuit fault",
	"P0011": "Intake camshaft, bank 1: timing too far advanced",
	"P0012": "Intake camshaft, bank 1: timing too far retarded",
	"P0013": "Exhaust camshaft adjuster, bank 1: circuit fault",
	"P0014": "Exhaust camshaft, bank 1: timing too far advanced",
	"P0015": "Exhaust camshaft, bank 1: timing too far retarded",
	"P0016": "Crankshaft and intake camshaft positions do not match, bank 1",
	"P0017": "Crankshaft and exhaust camshaft positions do not match, bank 1",
	"P0030": "Oxygen sensor before catalyst, bank 1: heater circuit",
	"P0036": "Oxygen sensor after catalyst, bank 1: heater circuit",
	"P0087": "Fuel rail pressure too low",
	"P0088": "Fuel rail pressure too high",
	"P0100": "Air mass sensor: circuit fault",
	"P0101": "Air mass sensor: signal not plausible",
	"P0102": "Air mass sensor: signal too low",
	"P0103": "Air mass sensor: signal too high",
	"P0106": "Intake manifold pressure sensor: signal not plausible",
	"P0107": "Intake manifold pressure sensor: signal too low",
	"P0108": "Intake manifold pressure sensor: signal too high",
	"P0111": "Intake air temperature sensor: signal not plausible",
	"P0112": "Intake air temperature sensor: signal too low",
	"P0113": "Intake air temperature sensor: signal too high",
	"P0116": "Coolant temperature sensor: signal not plausible",
	"P0117": "Coolant temperature sensor: signal too low",
	"P0118": "Coolant temperature sensor: signal too high",
	"P0121": "Throttle position sensor A: signal not plausible",
	"P0122": "Throttle position sensor A: signal too low",
	"P0123": "Throttle position sensor A: signal too high",
	"P0125": "Coolant too cold for closed-loop fuel control",
	"P0128": "Coolant stays below thermostat temperature",
	"P0130": "Oxygen sensor before catalyst, bank 1: circuit fault",
	"P0133": "Oxygen sensor before catalyst, bank 1: slow response",
	"P0135": "Oxygen sensor before catalyst, bank 1: heater fault",
	"P0136": "Oxygen sensor after catalyst, bank 1: circuit fault",
	"P0140": "Oxygen sensor after catalyst, bank 1: no activity",
	"P0141": "Oxygen sensor after catalyst, bank 1: heater fault",
	"P0171": "Mixture too lean, bank 1",
	"P0172": "Mixture too rich, bank 1",
	"P0190": "Fuel rail pressure sensor: circuit fault",
	"P0191": "Fuel rail pressure sensor: signal not plausible",
	"P0201": "Injector, cylinder 1: circuit fault",
	"P0202": "Injector, cylinder 2: circuit fault",
	"P0203": "Injector, cylinder 3: circuit fault",
	"P0204": "Injector, cylinder 4: circuit fault",
	"P0234": "Turbo: boost pressure too high",
	"P0236": "Boost pressure sensor A: signal not plausible",
	"P0237": "Boost pressure sensor A: signal too low",
	"P0238": "Boost pressure sensor A: signal too high",
	"P0243": "Turbo wastegate solenoid A: circuit fault",
	"P0299": "Turbo: boost pressure too low",
	"P0300": "Misfires in several cylinders",
	"P0324": "Knock control system fault",
	"P0325": "Knock sensor 1: circuit fault",
	"P0327": "Knock sensor 1: signal too low",
	"P0328": "Knock sensor 1: signal too high",
	"P0335": "Crankshaft position sensor A: circuit fault",
	"P0336": "Crankshaft position sensor A: signal not plausible",
	"P0340": "Camshaft position sensor A, bank 1: circuit fault",
	"P0341": "Camshaft position sensor A, bank 1: signal not plausible",
	"P0351": "Ignition coil A: circuit fault",
	"P0352": "Ignition coil B: circuit fault",
	"P0353": "Ignition coil C: circuit fault",
	"P0354": "Ignition coil D: circuit fault",
	"P0420": "Catalyst efficiency too low, bank 1",
	"P0441": "Fuel tank ventilation: wrong flow",
	"P0442": "Fuel vapour system: small leak",
	"P0444": "Fuel tank ventilation valve: open circuit",
	"P0455": "Fuel vapour system: large leak",
	"P0456": "Fuel vapour system: very small leak",
	"P0500": "Vehicle speed sensor A fault",
	"P0506": "Idle speed lower than expected",
	"P0507": "Idle speed higher than expected",
	"P0562": "System voltage too low",
	"P0563": "System voltage too high",
	"P0601": "Engine control unit: memory checksum error",
	"P0602": "Engine control unit: programming error",
	"P0605": "Engine control unit: read-only memory error",
	"P0606": "Engine control unit: processor fault",
	"P0700": "Gearbox control unit asks for the warning light",
	"P2004": "Intake manifold runner flap stuck open, bank 1",
	"P2015": "Intake manifold runner position sensor, bank 1: signal not plausible",
	"P2096": "Mixture after catalyst too lean, bank 1",
	"P2097": "Mixture after catalyst too rich, bank 1",
	"P2187": "Mixture too lean at idle, bank 1",
	"P2188": "Mixture too rich at idle, bank 1",
	"P2195": "Oxygen sensor before catalyst, bank 1: signal stuck lean",
	"P2196": "Oxygen sensor before catalyst, bank 1: signal stuck rich",
	"U0001": "High-speed CAN bus fault",
	"U0100": "No communication with the engine control unit",
	"U0101": "No communication with the gearbox control unit",
	"U0121": "No communication with the ABS control unit",
	"U0140": "No communication with the body control unit",
	"U0155": "No communication with the instrument cluster",
}
