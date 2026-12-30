package obd

import "strings"

// Car is what the app found out about the car.
type Car struct {
	Maker    string  `json:"maker"`
	Model    string  `json:"model"`
	Year     int     `json:"year"` // model year, 0 if unknown
	Engine   string  `json:"engine"`
	ECU      string  `json:"ecu"`
	Software string  `json:"software"`
	VAG      bool    `json:"vag"`
	Checked  bool    `json:"checked"`  // maker values were tested on this control unit
	Grouping bool    `json:"grouping"` // several values per request
	Values   []Value `json:"values"`
}

// checkedHardware are the control units on which vagValues were tested.
var checkedHardware = map[string]bool{"05E907309": true}

// makers are the first characters of a VIN.
var makers = []struct {
	start, name string
	vag         bool
}{
	{"WVW", "Volkswagen", true}, {"WVG", "Volkswagen", true}, {"WV1", "Volkswagen", true}, {"WV2", "Volkswagen", true},
	{"1VW", "Volkswagen", true}, {"3VW", "Volkswagen", true}, {"9BW", "Volkswagen", true},
	{"WAU", "Audi", true}, {"WA1", "Audi", true}, {"WUA", "Audi", true}, {"TRU", "Audi", true},
	{"TMB", "Skoda", true}, {"VSS", "SEAT / Cupra", true},
	{"WBA", "BMW", false}, {"WBS", "BMW", false}, {"WDD", "Mercedes-Benz", false}, {"WDB", "Mercedes-Benz", false},
	{"WF0", "Ford", false}, {"W0L", "Opel", false}, {"VF1", "Renault", false}, {"VF3", "Peugeot", false},
	{"VF7", "Citroën", false}, {"ZFA", "Fiat", false}, {"YV1", "Volvo", false}, {"KMH", "Hyundai", false},
}

// models are characters 7 and 8 of a European Volkswagen Group VIN.
var models = map[string]string{
	"Volkswagen AU": "Golf 7", "Volkswagen 5G": "Golf 7", "Volkswagen CD": "Golf 8", "Volkswagen A1": "T-Roc",
	"Volkswagen AW": "Polo", "Volkswagen 3G": "Passat", "Volkswagen 5T": "Touran", "Volkswagen AD": "Tiguan",
	"Audi 8V": "A3", "Audi GY": "A3", "Audi GA": "Q2", "Audi GB": "A1", "Audi F3": "Q3",
	"Skoda 5E": "Octavia", "Skoda NX": "Octavia", "Skoda NU": "Karoq", "Skoda NS": "Kodiaq",
	"SEAT / Cupra 5F": "Leon", "SEAT / Cupra KL": "Leon", "SEAT / Cupra KH": "Ateca",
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
	for _, m := range makers {
		if strings.HasPrefix(vin, m.start) {
			c.Maker, c.VAG = m.name, m.vag
		}
	}
	if c.VAG && vin[3:6] == "ZZZ" { // the European layout
		c.Model = models[c.Maker+" "+vin[6:8]]
		if i := strings.IndexByte("ABCDEFGHJKLMNPRSTVWXY", vin[9]); i >= 0 {
			c.Year = 2010 + i
		}
	}
	return c
}
