package sim

import (
	"fmt"
	"strings"
	"time"
)

// golf is a Volkswagen Golf 7 1.5 TSI of 2018, warm and on the road. The
// replies come from a real one at idle. Not from that car are the VIN, the
// distances, the counters, the moments of the faults and what changes while
// driving. The gateway, the brakes and the air conditioning were never asked
// for their values: those follow the public lists.
func golf(c car) network {
	engine := map[string]string{
		"0100": "BE3FA813", "0101": "0007E100", "0103": "0200", "0105": "82", "0106": "82", "0107": "84", "010F": "37",
		"0113": "03", "0115": "83FF", "011C": "06",
		"0120": "8007B011", "0121": "0000", "012E": "3C", "012F": "65", "0130": "28", "0131": "04B0", "0133": "63", "0134": "81587FFE", "013C": "1194",
		"0140": "FED08401", "0141": "0007E1E1", "0142": "33CC", "0144": "8000", "0146": "2F", "0151": "01", "0156": "7F",
		"0160": "02080000", "0167": "038280", "016D": "020000069E280000000028",
		"03": "00", "07": "00", "0902": "01" + text("WVWZZZAUZJW000000"), "0904": "01" + text("05E906018   8018"),
		"22F187": text("05E906018  "), "22F189": text("8018"), "22F191": text("05E907309  "), "22F197": text("R4 1.5l TFSI  "), "22F1A3": text("H22"),
		"2210E0": "000001E240",
		"22101C": "105B", "2210E2": "00", "2210E3": "00", "2210E4": "00", "2210E5": "00", "221130": "03F7", "221135": "0E7A",
		"221147": "0000", "221148": "0000", "221149": "0000", "22114A": "0000", "221161": "05DC", "2211A4": "8264", "2211BA": "3313",
		"2211BD": "0E61", "2211CE": "0D48", "2211D7": "2134", "22120E": "00002409", "22120F": "00001626", "221210": "000033C0", "221211": "00003269",
		"22128A": "73", "221290": "A57E", "221291": "0B21", "22136C": "F9EB", "22136E": "0582", "221371": "F9E4", "221373": "056F",
		"22159F": "2133", "2215C1": "0B4D", "2216EE": "0000", "221722": "0003", "221723": "0002", "221724": "0004", "221725": "0005",
		"22177D": "083D", "222998": "0BB8", "222999": "01F4", "2251D4": "0E43", "22F433": "63", "190209": "FF", "3E00": "",
	}
	// What was read while driving, or what would be.
	road := func(id string) string {
		now := time.Now()
		rpm := float64(c.rpm(now)) / 4
		pull := (rpm - 800) / 2000 // how hard the engine works, 0 to 1
		one := func(x float64) string { return fmt.Sprintf("%02X", byte(x+0.5)) }
		two := func(x float64) string { return fmt.Sprintf("%04X", uint16(x+0.5)) }
		air := 2.5 + 57.5*pull // g/s
		switch id {
		case "0104":
			return one(50 + 180*pull)
		case "010B":
			return one(30 + 185*pull)
		case "010C":
			return two(rpm * 4)
		case "010D":
			return one(float64(c.speed(now)))
		case "010E", "22F40E":
			return one((8 + 12*pull + 64) * 2)
		case "0110":
			return two(air * 100)
		case "0111", "0147":
			return one(30 + 130*pull)
		case "0145", "014C":
			return one(3 + 130*pull)
		case "0149", "014A":
			return one(40 + 110*pull)
		case "011F":
			return two(600 + now.Sub(c.start).Seconds())
		case "0143":
			return two(48 + 400*pull)
		case "221010":
			return two((20 + 200*pull) * 10)
		case "22113F":
			return two((0.8 + 17*pull) * 100)
		case "2211AC", "2211AD":
			return two(air * 3.6 * 10)
		case "2211DD":
			return two((30 + 185*pull) * 128)
		case "2211F0":
			return two((100 + 120*pull) * 128)
		case "22139C":
			return two((450 + 250*pull + 273.1) * 10)
		case "22121C":
			return two((18 + 150*pull) / 0.023438)
		}
		return ""
	}
	// answer makes a reply of what comes after the repeated question.
	answer := func(ids map[string]string, live func(string) string) func([]byte) [][]byte {
		return waiting(grouped(func(req []byte) [][]byte {
			id := fmt.Sprintf("%X", req)
			data, ok := ids[id]
			if s := live(id); s != "" {
				data, ok = s, true
			}
			switch {
			case id == "0A":
				return nil
			case !ok && req[0] == 0x01:
				return [][]byte{{0x7F, 0x01, 0x12}}
			case !ok:
				return [][]byte{{0x7F, req[0], 0x31}}
			}
			echo := req[1:]
			if req[0] == 0x19 || req[0] == 0x3E { // these repeat only what is asked for
				echo = req[1:2]
				if req[1] == 0x06 {
					echo = req[1:5]
				}
			}
			return [][]byte{append(append([]byte{req[0] + 0x40}, echo...), bytesOf(data)...)}
		}))
	}
	still := func(string) string { return "" }
	named := func(request, reply uint32, part, software, hardware, name string, more map[string]string, live func(string) string) unit {
		ids := map[string]string{"22F187": text(part), "22F189": text(software), "190209": "19", "3E00": ""}
		if hardware != "" {
			ids["22F191"] = text(hardware)
		}
		if name != "" {
			ids["22F197"] = text(name)
		}
		for id, data := range more {
			ids[id] = data
		}
		return unit{request, reply, answer(ids, live)}
	}
	plain := func(request, reply uint32, part, software, hardware, name string) unit {
		return named(request, reply, part, software, hardware, name, nil, still)
	}
	wheels := func(id string) string {
		if !strings.HasPrefix(id, "22180") || id > "221803" {
			return ""
		}
		return fmt.Sprintf("%04X80", int(c.speed(time.Now()))*10)
	}
	return network{protocol: '6', units: []unit{
		{0x7E0, 0x7E8, answer(engine, road)},
		plain(0x70A, 0x774, "5QA919294E ", "0443", "5QA919294  ", "PDC 8 Kanal"),
		plain(0x70C, 0x776, "5Q0953507FT", "0140", "5Q0953549F ", "Lenks. Modul "),
		plain(0x70E, 0x778, "5Q0937084CN", "0253", "5Q0937084CE", "BCM MQBAB M  "),
		named(0x710, 0x77A, "3Q0907530L ", "4326", "3Q0907530C ", "GW MQB High  ",
			map[string]string{"222A07": "23F0", "222A09": "00001388", "222A0B": "33", "222A0C": "5A"}, still),
		plain(0x712, 0x77C, "5Q0909144AA", "1081", "5Q0909144AA", "EPS_MQB_ZFLS "),
		named(0x713, 0x77D, "5Q0614517CQ", "0423", "", "", nil, wheels),
		named(0x714, 0x77E, "5G1920740C ", "1440", "5G1920740C ", "KOMBI        ", map[string]string{
			"190209": "99 903E1108 904A0008",
			// Mileage, then year, month, day, hour, minute and second.
			"1906903E11FF": "08 0102010265 01DFF8 0000 69451A0C", "1906904A00FF": "08 0101010102 01DC83 0000 68DC8540",
			"222203": "01E240", "221014": "72", "222243": "1F40", "222244": "0064", "222247": "02DA",
			"2222A4": "012C", "2222A5": "016D", "2222A6": "0050", "2222A7": "0064"}, still),
		plain(0x715, 0x77F, "5Q0959655BJ", "0339", "5Q0959655BJ", "AirbagVW21   "),
		named(0x746, 0x7B0, "5G0907044CE", "1801", "5G0907044CE", "Climatronic  ", map[string]string{"222613": "00D7", "222605": "28"}, still),
		plain(0x74A, 0x7B4, "5Q0959593E ", "0041", "5Q0959593B ", "TSG FS       "),
		plain(0x74B, 0x7B5, "5Q0959592E ", "0041", "5Q0959592B ", "TSG BFS      "),
		plain(0x757, 0x7C1, "5Q0907572J ", "0654", "3QF907572  ", "ACC BOSCH MQB"),
		plain(0x773, 0x7DD, "3Q0035874C ", "0883", "3Q0035874C ", "MU-S-ND-ER   "),
	}}
}
