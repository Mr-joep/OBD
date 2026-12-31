package sim

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// unit is a control unit in a simulated car.
type unit struct {
	request, reply uint32
	answer         func(req []byte) [][]byte
}

// network is how the control units of a car can be reached.
type network struct {
	protocol byte // the number that an ELM327 gives it
	units    []unit
	deaf     bool // ignores standard questions to one control unit
}

func (n network) can() bool      { return n.protocol >= '6' }
func (n network) extended() bool { return n.protocol == '7' || n.protocol == '9' }

// reach returns the control units that listen to a CAN ID.
func (n network) reach(id uint32) []unit {
	if id == 0x7DF && !n.extended() || id == 0x18DB33F1 && n.extended() {
		var out []unit
		for _, u := range n.units {
			if n.extended() || u.request >= 0x7E0 {
				out = append(out, u)
			}
		}
		return out
	}
	if n.deaf && id >= 0x7E0 {
		return nil
	}
	for _, u := range n.units {
		if u.request == id {
			return []unit{u}
		}
	}
	return nil
}

func golf(c car) network {
	return network{protocol: '6', units: []unit{{0x7E0, 0x7E8, c.reply}}}
}

func bytesOf(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

// table answers requests from a list, in hex without spaces.
func table(replies map[string]string) func(req []byte) [][]byte {
	return func(req []byte) [][]byte {
		if len(req) == 0 {
			return nil
		}
		if s, ok := replies[fmt.Sprintf("%X", req)]; ok {
			if s == "" {
				return nil // stays silent
			}
			return [][]byte{bytesOf(s)}
		}
		if req[0] == 0x0A {
			return nil
		}
		return [][]byte{{0x7F, req[0], 0x31}}
	}
}

func calibration(id string) string {
	return "490401" + fmt.Sprintf("%X", append([]byte(id), make([]byte, 16-len(id))...))
}

// civic is a Honda Civic Hybrid 2008. The replies come from a real one, except
// for the VIN and the engine values.
func civic(c car) network {
	small := func(id, faults string) func([]byte) [][]byte {
		return table(map[string]string{"0100": "410098188001", "0120": "412080008001", "0140": "4140C0000000",
			"03": "43" + faults, "07": "47" + faults, "0904": calibration(id)})
	}
	battery := table(map[string]string{
		"0100": "410098188001", "03": "430214350A7F", "07": "470214350A7F", "0904": calibration("1K101-RMX-E030"),
		"222010": "622010FFFFFF00002C41680000 3101F300B40FA0 1A1A1C00E200E2 00B20300000000 0000000000",
		"222011": "622011FFE00000 9698999A9696 9A969698970000 00000000000000 00000000000000 0000000000",
		"222012": "622012FFF00000 134A058237C7 D12D37C7D12D00 00000000000000 00000000000000 0000000000",
	})
	engine := func(req []byte) [][]byte {
		if string(req) == "\x01\x0D" {
			return [][]byte{{0x41, 0x0D, 0}} // the real one was parked
		}
		if len(req) > 1 && req[0] == 0x01 || len(req) > 0 && req[0] == 0x07 {
			return c.reply(req)
		}
		return table(map[string]string{"03": "4300", "0904": calibration("37805-RMX-E040"),
			"0902": "490201" + fmt.Sprintf("%X", "JHMFD30008S000000")})(req)
	}
	at := func(a uint32, f func([]byte) [][]byte) unit { return unit{0x18DA00F1 | a<<8, 0x18DAF100 | a, f} }
	return network{protocol: '7', units: []unit{at(0x01, battery), at(0x02, small("1K001-RMX-E050", "00")), at(0x11, several(engine)), at(0x1D, small("37806-RMX-E030", "00"))}}
}

// old is a car from before CAN (ISO 9141).
func old(c car) network {
	return network{protocol: '3', units: []unit{{0, 0, func(req []byte) [][]byte {
		switch {
		case string(req) == "\x01\x0D":
			return [][]byte{{0x41, 0x0D, 0}}
		case req[0] == 0x01 && len(req) == 2:
			return c.reply(req)
		case req[0] == 0x03:
			return [][]byte{bytesOf("43 0300 0171 0420"), bytesOf("43 0442 0000 0000")}
		case req[0] == 0x07:
			return [][]byte{bytesOf("47 0000 0000 0000")}
		case req[0] == 0x09 && req[1] == 0x02:
			vin := append(make([]byte, 3), "JTD00000000000000"...)
			var out [][]byte
			for i := 0; i < 5; i++ {
				out = append(out, append([]byte{0x49, 0x02, byte(i + 1)}, vin[4*i:4*i+4]...))
			}
			return out
		}
		return nil
	}}}}
}

// request answers a line of hex like an ELM327 that is set to header.
func (n network) request(line, header string, headers bool) string {
	var req []byte
	if _, err := fmt.Sscanf(line, "%X", &req); err != nil || len(req) == 0 {
		return "?"
	}
	units := n.units
	all := true
	if n.can() && header != "" {
		id := uint32(0)
		fmt.Sscanf(header, "%X", &id)
		if n.extended() {
			id |= 0x18000000
		}
		units = n.reach(id)
		all = id == 0x7DF || id == 0x18DB33F1
	}
	var out []string
	for _, u := range units {
		for _, m := range u.answer(req) {
			if all && m[0] == 0x7F {
				continue // no refusals to a question for everyone
			}
			switch {
			case !n.can():
				out = append(out, fmt.Sprintf("%X", m))
			case headers && len(m) <= 7:
				id := fmt.Sprintf("%03X", u.reply)
				out = append(out, id+fmt.Sprintf("%02X%X", len(m), m))
			case len(m) <= 7:
				out = append(out, fmt.Sprintf("%X", m))
			default:
				out = append(out, fmt.Sprintf("%03X", len(m)), fmt.Sprintf("0:%X", m[:6]))
				m = m[6:]
				for i := 1; len(m) > 0; i++ {
					part := make([]byte, 7) // the last frame is padded, as in a car
					k := copy(part, m)
					m = m[k:]
					out = append(out, fmt.Sprintf("%X:%X", i%16, part))
				}
			}
		}
	}
	if len(out) == 0 {
		return "NO DATA"
	}
	return strings.Join(out, "\r")
}

// vivaro is an Opel Vivaro 2023 diesel. It ignores standard questions to one
// control unit, and gives its own values at another address. The replies come
// from a real one, except for the VIN, the distances and the counters.
func vivaro(c car) network {
	standard := table(map[string]string{
		"0100": "4100983B8013",
		"0101": "4101000EEB01",
		"0104": "41044B",
		"0105": "410556",
		"010B": "410B62",
		"010C": "410C0C3C",
		"010D": "410D00",
		"010F": "410F36",
		"0110": "4110023E",
		"0111": "4111FF",
		"011F": "411F0160",
		"0120": "4120A019A011",
		"0121": "41210000",
		"0123": "412309BC",
		"012C": "412C0D",
		"012D": "412D7D",
		"0130": "413010",
		"0131": "413105D4",
		"0133": "413363",
		"013C": "413C050B",
		"0140": "414044DF8005",
		"0142": "41423A48",
		"0146": "414630",
		"0149": "414900",
		"014A": "414A00",
		"014C": "414C00",
		"014D": "414D0000",
		"014E": "414E0482",
		"014F": "414F00000000",
		"0150": "415000000000",
		"0151": "415104",
		"015E": "415E000B",
		"0160": "416000008041",
		"0171": "417107E5E5000002",
		"017A": "417A003C00000000",
		"0180": "418029120008",
		"0183": "4183010014001400000000",
		"0185": "41850F00000017D9000022E4",
		"0188": "41880010110000271000C500EB0410",
		"018C": "418C11306100000000FFFF000000000000",
		"018F": "418F03000000000000",
		"019D": "419D000600060006",
		"03":   "4300",
		"07":   "4700",
		"0904": calibration("9697785380"),
		"0902": "490201" + fmt.Sprintf("%X", "VXEVJYHV700000000"),
	})
	own := map[string]string{
		"D400": "030E",
		"D402": "0000",
		"D407": "0000",
		"D40D": "005F",
		"D411": "0B35",
		"D415": "0C84",
		"D41F": "1429",
		"D421": "097E",
		"D429": "0C14",
		"D42A": "0B36",
		"D435": "0016",
		"D445": "00FA",
		"D446": "04C8",
		"D464": "0C0C",
		"D465": "03E2",
		"D467": "044B",
		"D47B": "2328",
		"D47D": "0C72",
		"D489": "0D0D",
		"D48E": "08A7",
		"D496": "0016",
		"D497": "00000395",
		"D49C": "00002710",
		"D4A5": "20",
		"D4D2": "01B6",
		"D4D4": "01BF",
		"D4D9": "03DD",
		"D4E2": "010F",
		"D4E3": "FECC",
		"D4EA": "2327",
		"D509": "05A2",
		"D510": "05C2",
		"D513": "64",
		"D519": "0E76",
		"D51F": "0007",
		"D520": "0007",
		"D521": "00",
		"D523": "07",
		"D525": "118C",
		"D52E": "0E17",
		"D531": "04E2",
		"D536": "9C40",
		"D543": "0584",
		"D545": "00C8",
		"D546": "85FC",
		"D547": "7A2B",
		"D548": "7E93",
		"D549": "81B5",
		"D54A": "16C3",
		"D54B": "0AAB",
		"D54D": "5D",
		"D54E": "0B54",
		"D555": "0E32",
		"D556": "0406",
		"D558": "A2",
		"D563": "002E",
		"D568": "0000",
		"D58C": "0149",
		"D71F": "00000064",
		"D728": "0012",
		"D766": "07A6",
		"D78A": "0785",
	}
	engine := func(req []byte) [][]byte {
		if len(req) == 0 {
			return nil
		}
		if string(req) == "\x3E\x00" {
			return [][]byte{{0x7E, 0}}
		}
		if string(req) == "\x19\x02\x09" {
			return [][]byte{{0x59, 2, 0xFF}}
		}
		if req[0] != 0x22 {
			return [][]byte{{0x7F, req[0], 0x11}}
		}
		out := []byte{0x62}
		for i := 1; i+1 < len(req); i += 2 { // what it does not know is left out
			if s, ok := own[fmt.Sprintf("%X", req[i:i+2])]; ok {
				out = append(append(out, req[i:i+2]...), bytesOf(s)...)
			}
		}
		if len(out) == 1 {
			return [][]byte{{0x7F, 0x22, 0x31}}
		}
		return [][]byte{out}
	}
	return network{protocol: '6', deaf: true, units: []unit{{0x7E0, 0x7E8, several(standard)}, {0x6A8, 0x688, engine},
		{0x6AD, 0x68D, present(table(map[string]string{"190209": "5902FF 40351309 C1008708", "22F080": "62F0809812345680"}))},
		{0x6B5, 0x695, present(table(map[string]string{"190209": "5902FF"}))},
		// An older one, that only knows the forerunner.
		{0x752, 0x652, present(table(map[string]string{"17FF00": "5701923460"}))},
		{0x744, 0x644, present(table(nil))},
	}}
}

// present also answers the question whether anyone is there.
func present(answer func([]byte) [][]byte) func([]byte) [][]byte {
	return func(req []byte) [][]byte {
		if string(req) == "\x3E\x00" {
			return [][]byte{{0x7E, 0}}
		}
		return answer(req)
	}
}

// several answers more than one PID in a request.
func several(one func([]byte) [][]byte) func([]byte) [][]byte {
	return func(req []byte) [][]byte {
		if len(req) < 3 || req[0] != 0x01 {
			return one(req)
		}
		out := []byte{0x41}
		for _, pid := range req[1:] {
			if m := one([]byte{0x01, pid})[0]; m[0] != 0x7F {
				out = append(out, m[1:]...)
			}
		}
		return [][]byte{out}
	}
}
