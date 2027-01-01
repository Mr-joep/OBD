package sim

import (
	"fmt"
	"time"
)

// kia is a hybrid. The replies of its own values come from several real
// Hyundais and Kias, out of the OBDb lists (CC BY-SA 4.0); the VIN is invented.
func kia(c car) network {
	other := func(replies map[string]string) func([]byte) [][]byte {
		replies["190209"] = "5902FF"
		return present(table(replies))
	}
	own := table(map[string]string{
		"0902":   "490201" + fmt.Sprintf("%X", "KNAZZZSIMULATED00"),
		"03":     "4300",
		"22E001": "62E001DBF7DE0000000000005A000000002C03F264702C1000006300B3DA015C0000510173AF4400006700D717",
		"22E021": "62E021FE9FCE7F0000003F494B484B494C3C3B0A70406BAE37253A3B4BB759B71F000000006A01000029678E400001000000007065A0511BEA0E0F8D0E4066006B605BA050",
		"190209": "5902FF",
		"3E00":   "7E00",
	})
	engine := func(req []byte) [][]byte {
		if len(req) > 0 && (req[0] == 0x01 || req[0] == 0x07) || string(req) == "\x09\x04" {
			return c.reply(req)
		}
		return own(req)
	}
	return network{protocol: '6', units: []unit{
		{0x7E0, 0x7E8, several(engine)},
		{0x7E1, 0x7E9, other(map[string]string{"2201A0": "6201A0FFFF840006BC00000001A400006612C80D1697690A0E0EFFF0C0FF000000000000000000000000"})},
		{0x7E4, 0x7EC, other(map[string]string{
			"220101": "620101EFFBE7EF2E000000000000851A501B191B1A191B1B003BAF1FAF0C00008600000F000000107700000B4700000C060008F95A00029E0FFD00000BB8",
			"220105": "620105FFFB740F012C01012C131012101210126C346C340000500E0003B7554BF9007A0000000000000010120F12"})},
		{0x7A0, 0x7A8, other(map[string]string{"22C00B": "62C00BFFFF0000B54A0100BD4F0100A54A0100B44D0100"})},
		{0x7B3, 0x7BB, other(map[string]string{"220100": "6201007E100068FF65535205E41BFFFFFFFFE3FFFFFFFFFFFFFFFFFFFFFFFFFF0070FF01FF"})},
		{0x7C6, 0x7CE, other(map[string]string{"22B002": "62B002E00000000FB100BBDC000000"})},
		{0x7D1, 0x7D9, other(map[string]string{"220104": "620104FBF7FFF811A42A0004E6FF2A2A2B2ACFCCFF00F0D5FD000055000EF5000200010000006900A2FCFFF5"})},
	}}
}

// NewKiaELM is a Kia hybrid behind an ELM327.
func NewKiaELM() *ELM { return &ELM{net: kia(car{time.Now()}), protocol: '0', echo: true} }

// NewKiaBus is the same car behind a CAN adapter.
func NewKiaBus() *Bus { return newBus(kia, false) }
