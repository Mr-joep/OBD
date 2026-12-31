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
}

func (n network) can() bool      { return n.protocol >= '6' }
func (n network) extended() bool { return n.protocol == '7' || n.protocol == '9' }

// reach returns the control units that listen to a CAN ID.
func (n network) reach(id uint32) []unit {
	if id == 0x7DF && !n.extended() || id == 0x18DB33F1 && n.extended() {
		return n.units
	}
	for _, u := range n.units {
		if u.request == id {
			return []unit{u}
		}
	}
	return nil
}

func golf(c car) network {
	return network{'6', []unit{{0x7E0, 0x7E8, c.reply}}}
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
		if len(req) > 1 && req[0] == 0x01 || len(req) > 0 && req[0] == 0x07 {
			return c.reply(req)
		}
		return table(map[string]string{"03": "4300", "0904": calibration("37805-RMX-E040"),
			"0902": "490201" + fmt.Sprintf("%X", "JHMFD30008S000000")})(req)
	}
	at := func(a uint32, f func([]byte) [][]byte) unit { return unit{0x18DA00F1 | a<<8, 0x18DAF100 | a, f} }
	return network{'7', []unit{at(0x01, battery), at(0x02, small("1K001-RMX-E050", "00")), at(0x11, engine), at(0x1D, small("37806-RMX-E030", "00"))}}
}

// old is a car from before CAN (ISO 9141).
func old(c car) network {
	return network{'3', []unit{{0, 0, func(req []byte) [][]byte {
		switch {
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
