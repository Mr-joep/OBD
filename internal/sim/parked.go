package sim

import (
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

// The invented identity of the parked car. Tests check that none of it ends up
// in a scan file.
const (
	ParkedVIN    = "WVWZZZAUZJW274913"
	ParkedSerial = "VWZ7Z0F83K41" // of the engine control unit
	parkedABS    = "\x18\x03\x27\x93\x51"
)

func text(s string) string { return fmt.Sprintf("%X", s) }

// parked is a Golf that stands still. The replies are invented.
func parked(running bool) func(car) network {
	return func(c car) network {
		var asked atomic.Int64
		var cleared atomic.Bool
		engine := map[string]string{
			"010D": "410D00", "0900": "490050000000", "0902": "490201" + text(ParkedVIN), "03": "430203 00C100", "07": "4700", "0A": "4A00",
			"020000": "42000008100000", "020200": "4202000300", "020500": "42050082", "020C00": "420C000C80",
			"0600": "460080000000", "0601": "4601810A0BB80000FFFF",
			"22F190": "62F190" + text(ParkedVIN), "22F18C": "62F18C" + text(ParkedSerial), "22F17C": "62F17C" + text("BPD-A0114.09.1800274913"),
			// Blocks that contain them somewhere in the middle.
			"221234": "6212340102" + text(ParkedVIN) + "0304", "221300": "62130000" + text(ParkedSerial) + "00",
			"3E00":   "7E00",
			"22F15B": "62F15B" + strings.Repeat("00", 40), // longer than a poor reader can handle
			"0142":   "414230D4", "010C": "410C0000",
		}
		if running {
			engine["0142"] = "41423778"
			delete(engine, "010C")
		}
		one := func(req []byte) [][]byte {
			if string(req) == "\x04" {
				if running { // most real cars also want the engine off
					return [][]byte{{0x7F, 0x04, 0x22}}
				}
				cleared.Store(true)
				return [][]byte{{0x44}}
			}
			if string(req) == "\x03" && cleared.Load() {
				return [][]byte{{0x43, 1, 0xC1, 0x00}} // this fault is still there, so it comes back
			}
			if s, ok := engine[fmt.Sprintf("%X", req)]; ok {
				return [][]byte{bytesOf(s)}
			}
			if string(req) == "\x01\x0C" { // 780 to 820 rpm
				n := 780 + asked.Add(7)%40
				return [][]byte{binary.BigEndian.AppendUint16([]byte{0x41, 0x0C}, uint16(n*4))}
			}
			if req[0] == 0x02 || req[0] == 0x06 {
				return [][]byte{{0x7F, req[0], 0x12}}
			}
			return c.reply(req)
		}
		module := func(replies map[string]string) func([]byte) [][]byte {
			return waiting(grouped(present(table(replies))))
		}
		dashboard := func(replies map[string]string) func([]byte) [][]byte {
			return waiting(grouped(writable(replies, present(table(replies)))))
		}
		return network{protocol: '6', units: []unit{
			{0x7E0, 0x7E8, waiting(grouped(one))},
			{0x710, 0x77A, module(map[string]string{"22F187": "62F187" + text("SIM907530  "), "22F190": "62F190" + text(ParkedVIN), "190209": "5902FF",
				"220286": "6202868E", "222A07": "622A0720D0", "222A09": "622A09FFFFF254", "222A0B": "622A0B33", "222A0C": "622A0C4B", "2204A1": "6204A1" + text(ParkedSerial) + fmt.Sprintf("%X", parkedABS)})},
			{0x713, 0x77D, clearable(module(map[string]string{"22F187": "62F187" + text("SIM614517  "), "22F18C": "62F18C" + fmt.Sprintf("%X", parkedABS),
				"190209": "5902FF 40351309", "190440351309": "", "1904403513FF": "5904403513090102F40D00", "1906403513FF": "590640351309 0102010265 01E0DC 0000 6AC683C0",
				"221000": "62100000000000", "221800": "621800000080FFFFFFFFFFFF", "221801": "621801000080FFFFFFFFFFFF", "221802": "621802000080FFFFFFFFFFFF", "221803": "621803000020FFFFFFFFFFFF"}))},
			// The last digits of the VIN as a number and as separate digits.
			{0x714, 0x77E, dashboard(map[string]string{"22F187": "62F187" + text("SIM920740  "), "190209": "5902FF", "222203": "62220301E240", "221014": "62101472", "2222A7": "6222A70183", "2222A5": "6222A5016D", "2222A6": "6222A6006A", "2222A4": "6222A4012C", "222243": "622243002968", "222244": "6222440183", "222247": "62224702DA",
				"222206": "6222062D", "220601": "62060100274913FF", "220602": "620602000431E1"})},
			{0x715, 0x77F, module(map[string]string{"22F190": "62F190" + text("WAUZZZ8V8KA308652"), "190209": "5902FF"})},
		}}
	}
}

// writable accepts new values for the inspection, in the mode for changes. The
// oil change is locked.
func writable(replies map[string]string, answer func([]byte) [][]byte) func([]byte) [][]byte {
	var mu sync.Mutex
	change, shop, date := false, false, false
	now := map[string][]byte{}
	return func(req []byte) [][]byte {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case len(req) == 2 && req[0] == 0x10:
			change = req[1] == 0x03
			return [][]byte{{0x50, req[1], 0, 50, 1, 0xF4}}
		case len(req) > 3 && req[0] == 0x2E && !change:
			return [][]byte{{0x7F, 0x2E, 0x7F}}
		case len(req) == 9 && req[0] == 0x2E && req[1] == 0xF1 && req[2] == 0x98:
			shop = true
			return [][]byte{{0x6E, 0xF1, 0x98}}
		case len(req) == 6 && req[0] == 0x2E && req[1] == 0xF1 && req[2] == 0x99:
			date = true
			return [][]byte{{0x6E, 0xF1, 0x99}}
		case len(req) > 3 && req[0] == 0x2E && !(shop && date): // like a Caddy
			return [][]byte{{0x7F, 0x2E, 0x24}}
		case len(req) > 3 && req[0] == 0x2E && req[2]&0xF0 == 0x40:
			return [][]byte{{0x7F, 0x2E, 0x33}}
		case len(req) > 3 && req[0] == 0x2E:
			now[string(req[1:3])] = append([]byte(nil), req[3:]...)
			return [][]byte{{0x7F, 0x2E, 0x78}, {0x6E, req[1], req[2]}}
		case len(req) == 3 && req[0] == 0x22 && now[string(req[1:])] != nil:
			return [][]byte{append([]byte{0x62, req[1], req[2]}, now[string(req[1:])]...)}
		}
		return answer(req)
	}
}

// clearable forgets its faults when asked. That takes a moment.
func clearable(answer func([]byte) [][]byte) func([]byte) [][]byte {
	var empty atomic.Bool
	return func(req []byte) [][]byte {
		if string(req) == "\x14\xFF\xFF\xFF" {
			empty.Store(true)
			return [][]byte{{0x7F, 0x14, 0x78}, {0x54}}
		}
		if empty.Load() && len(req) == 3 && req[0] == 0x19 {
			return [][]byte{{0x59, 0x02, 0xFF}}
		}
		return answer(req)
	}
}

// grouped answers several PIDs or identifiers in a request. What it does not
// know is left out.
func grouped(one func([]byte) [][]byte) func([]byte) [][]byte {
	return func(req []byte) [][]byte {
		n := 1
		if req[0] == 0x22 {
			n = 2
		}
		if req[0] != 0x01 && req[0] != 0x22 || len(req) <= 1+n {
			return one(req)
		}
		out := []byte{req[0] + 0x40}
		for i := 1; i+n <= len(req); i += n {
			m := one(append([]byte{req[0]}, req[i:i+n]...))
			if last := m[len(m)-1]; last[0] != 0x7F {
				out = append(out, last[1:]...)
			}
		}
		if len(out) == 1 {
			return [][]byte{{0x7F, req[0], 0x31}}
		}
		return [][]byte{out}
	}
}

// waiting says "please wait" before every refusal of an identifier, like the
// real Golf.
func waiting(answer func([]byte) [][]byte) func([]byte) [][]byte {
	return func(req []byte) [][]byte {
		out := answer(req)
		if req[0] == 0x22 && len(out) == 1 && out[0][0] == 0x7F {
			return append([][]byte{{0x7F, 0x22, 0x78}}, out...)
		}
		return out
	}
}
