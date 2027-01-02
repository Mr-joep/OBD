package obd

import "strings"

// Car is what the app found out about the car.
type Car struct {
	Maker    string   `json:"maker"`
	Model    string   `json:"model"`
	Year     int      `json:"year"` // model year, 0 if unknown
	Engine   string   `json:"engine"`
	ECU      string   `json:"ecu"`
	Software string   `json:"software"`
	VAG      bool     `json:"vag"`
	PSA      bool     `json:"psa"`
	Checked  bool     `json:"checked"`  // maker values were tested on this control unit
	Grouping bool     `json:"grouping"` // several values per request
	Note     string   `json:"note"`     // a warning about the maker values
	Units    []string `json:"units"`    // all control units
	Values   []Value  `json:"values"`
}

// checkedHardware are the control units on which vagValues were tested: a Golf 7
// 1.5 TSI, a Skoda Fabia 3 1.0 TSI and a Caddy 4 1.0 TSI.
var checkedHardware = map[string]bool{"05E907309": true, "04C907309BP": true, "04C907309AG": true}

type maker struct {
	name string
	vag  bool // Volkswagen Group
	psa  bool // the former PSA group
}

// makers are the first characters of a VIN.
var makers = func() map[string]maker {
	m := map[string]maker{}
	for name, starts := range map[string]string{
		"Honda":         "JHM JHL SHH SHS 1HG 2HG 5FN 5J6 19X 93H LHG NLA MRH",
		"BMW":           "WBA WBS WBX WBY 5UX 4US",
		"Mini":          "WMW",
		"Mercedes-Benz": "WDD WDB WDC W1K W1N W1V WDF 4JG",
		"Smart":         "WME",
		"Ford":          "WF0 1FA 1FM 1FT 3FA NM0 UN1 MAJ 6FP MNA MNB MNC",
		"Opel":          "W0L",
		"Renault":       "VF1 VF2 VF6",
		"Dacia":         "UU1 UU6",
		"Fiat":          "ZFA",
		"Alfa Romeo":    "ZAR",
		"Volvo":         "YV1 YV4 LYV",
		"Saab":          "YS3",
		"Hyundai":       "KMH TMA NLH 5NP MAL KM8 5NM",
		"Kia":           "KNA KND KNE U5Y U6Y",
		"Toyota":        "JTD JTE JTH JTJ JTM JTN SB1 VNK NMT 2T1 2T3 4T1 5TD MR0 AHT",
		"Mazda":         "JMZ JM1 JM3 3MZ MM8",
		"Nissan":        "JN1 JN8 SJN VSK 1N4 3N1 5N1 VNV",
		"Mitsubishi":    "JMB JA3 JA4 XMC",
		"Subaru":        "JF1 JF2 4S3 4S4",
		"Suzuki":        "JSA TSM MA3",
		"Tesla":         "5YJ 7SA LRW XP7",
		"Land Rover":    "SAL",
		"Jaguar":        "SAJ",
		"Chevrolet":     "1G1 KL1",
		"Jeep":          "1C4 1J4 1J8",
	} {
		for _, start := range strings.Fields(starts) {
			m[start] = maker{name: name}
		}
	}
	for name, starts := range map[string]string{
		"Volkswagen":   "WVW WVG WV1 WV2 WV3 1VW 3VW 9BW AAV VWV 3VV",
		"Audi":         "WAU WA1 WUA TRU",
		"Skoda":        "TMB",
		"SEAT / Cupra": "VSS",
	} {
		for _, start := range strings.Fields(starts) {
			m[start] = maker{name: name, vag: true}
		}
	}
	for name, starts := range map[string]string{
		"Opel":          "VXE VXK W0V",
		"Peugeot":       "VF3 VR3",
		"Citroën":       "VF7 VR7",
		"DS":            "VR1",
		"Toyota ProAce": "YAR",
	} {
		for _, start := range strings.Fields(starts) {
			m[start] = maker{name: name, psa: true}
		}
	}
	return m
}()

func makerOf(vin string) (maker, bool) {
	if len(vin) != 17 {
		return maker{}, false
	}
	m, ok := makers[vin[:3]]
	return m, ok
}

// models are characters 7 and 8 of a European Volkswagen Group VIN.
var models = map[string]string{
	"Volkswagen AU": "Golf 7", "Volkswagen 5G": "Golf 7", "Volkswagen CD": "Golf 8", "Volkswagen A1": "T-Roc",
	"Volkswagen AW": "Polo", "Volkswagen 2K": "Caddy", "Volkswagen 3G": "Passat", "Volkswagen 5T": "Touran", "Volkswagen AD": "Tiguan",
	"Audi 8V": "A3", "Audi GY": "A3", "Audi GA": "Q2", "Audi GB": "A1", "Audi F3": "Q3",
	"Skoda NJ": "Fabia", "Skoda PJ": "Fabia", "Skoda 3V": "Superb", "Skoda 5E": "Octavia", "Skoda NX": "Octavia", "Skoda NU": "Karoq", "Skoda NS": "Kodiaq",
	"SEAT / Cupra 5F": "Leon", "SEAT / Cupra KL": "Leon", "SEAT / Cupra KH": "Ateca", "SEAT / Cupra AA": "Mii",
}

func describeCar(items []Item) Car {
	text := map[string]string{}
	for _, i := range items {
		if i.Text != notAvailable {
			text[i.Name] = strings.TrimSpace(i.Text)
		}
	}
	c := Car{Engine: text["System name"], ECU: text["Part number"], Software: text["Software version"]}
	c.Checked = checkedHardware[strings.ReplaceAll(text["Hardware number"], " ", "")]
	vin := text["VIN"]
	if len(vin) != 17 {
		return c
	}
	m, _ := makerOf(vin)
	c.Maker, c.VAG, c.PSA = m.name, m.vag, m.psa
	if vin[:4] == "VXEV" || vin[:4] == "W0VV" {
		c.Model = "Vivaro"
	}
	if c.Maker == "Honda" {
		if vin[3:6] == "FD3" {
			c.Model = "Civic Hybrid"
		}
		c.Year = modelYear(vin[9])
	}
	if c.VAG && vin[3:6] == "ZZZ" { // the European layout
		c.Model = models[c.Maker+" "+vin[6:8]]
		c.Year = modelYear(vin[9])
	}
	return c
}

func modelYear(code byte) int {
	if i := strings.IndexByte("123456789ABCDEFGHJKLMNPRSTVWXY", code); i >= 0 {
		return 2001 + i
	}
	return 0
}

// note tells how far the values of the car maker can be trusted.
func (c Car) note(units []namedUnit) string {
	for _, v := range c.Values {
		switch {
		case v.in == psaEngine:
			if strings.HasPrefix(units[0].calibration, "9697785380") {
				return "The PSA values were only tested on this engine at idle, not while driving yet."
			}
			return "The PSA values were only tested on an Opel Vivaro 2023 diesel. Compare them with another tool before you rely on them."
		case v.mode == 0x22 && c.VAG && !c.Checked:
			return "The VAG values were not tested on this engine control unit. Compare them with another tool before you rely on them."
		case v.in != "" && !c.VAG && !c.PSA && publicUnits[v.in] != (Unit{}):
			return "The extra values of this make come from public lists. We have not tested them on a real car. Compare them with another tool before you rely on them."
		case v.in == hybridUnit:
			for _, u := range units {
				if u.name == hybridUnit && strings.HasPrefix(u.calibration, "1K101-RMX") {
					return ""
				}
			}
			return "The hybrid battery values were only tested on a Civic Hybrid 2008. Compare them with another tool before you rely on them."
		}
	}
	return ""
}
