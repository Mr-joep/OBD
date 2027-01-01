package obd

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

// Replies of real cars, out of the OBDb lists (CC BY-SA 4.0).
func TestBlocks(t *testing.T) {
	for _, c := range []struct {
		reply string
		want  map[string]float64
	}{
		// Three layouts of the tyres: Elantra 2016, Telluride 2021 and Kona 2026.
		{"62C00BFFFF0000B54A0100BD4F0100A54A0100B44D0100", map[string]float64{"hy:tyre-fl": 2.496, "hy:tyre-fr": 2.606, "hy:tyre-rl": 2.275, "hy:tyre-rr": 2.482, "hy:tyre-t-fl": 24, "hy:tyre-t-rr": 27}},
		{"62C00BFFFFFF80943C0400823F0400963E0400953D0400FB83AA83AA83AA83AA", map[string]float64{"hy:tyre-fl": 2.041, "hy:tyre-rr": 2.055, "hy:tyre-t-fr": 13}},
		{"62C00BFFFFFFF894270100009E3001000094240100009B2D0100003B82A282A282A282A2", map[string]float64{"hy:tyre-fl": 2.041, "hy:tyre-fr": 2.179, "hy:tyre-rr": 2.137, "hy:tyre-t-rl": -14}},
		{"62C00BFFFFFFF800000000020000000002000000000200000000023BFFFFFFFFFFFFFFFF", map[string]float64{"hy:tyre-fl": math.NaN(), "hy:tyre-t-rr": math.NaN()}}, // asleep
		// Two layouts of the wheels: Palisade 2024 and IONIQ 6.
		{"620104FBF7FFF811A42A0004E6FF2A2A2B2ACFCCFF00F0D5FD000055000EF5000200010000006900A2FCFFF5", map[string]float64{"hy:wheel-fl": 42, "hy:wheel-fr": 42, "hy:wheel-rr": 43, "hy:wheel-rl": 42}},
		{"620104FFFEFFFC4530371704A337373738FFFAFFF47FFF00F0F3F0FCD5FC000011D00001F5000B00000000FCFFFF", map[string]float64{"hy:wheel-fl": 55, "hy:wheel-rl": 56}},
		// IONIQ 5.
		{"620101EFFBE7EF2E000000000000851A501B191B1A191B1B003BAF1FAF0C00008600000F000000107700000B4700000C060008F95A00029E0FFD00000BB8", map[string]float64{"hy:hv-soc": 23, "hy:hv-a": 13.3, "hy:hv-v": 673.6, "hy:hv-kw": 8.959, "hy:hv-hot": 27, "hy:hv-cold": 25}},
		{"620105FFFB740F012C01012C131012101210126C346C340000500E0003B7554BF9007A0000000000000010120F12", map[string]float64{"hy:hv-health": 95.1, "hy:hv-shown": 61}},
		{"62E001DBF7DE0000000000005A000000002C03F264702C1000006300B3DA015C0000510173AF4400006700D717", map[string]float64{"hy:oil": 83.25}},
		{"62E021FE9FCE7F0000003F494B484B494C3C3B0A70406BAE37253A3B4BB759B71F000000006A01000029678E400001000000007065A0511BEA0E0F8D0E4066006B605BA050", map[string]float64{"hy:boost": 134.32}},
		{"6201A0FFFF840006BC00000001A400006612C80D1697690A0E0EFFF0C0FF000000000000000000000000", map[string]float64{"hy:gearbox": 62}},
		{"6201007E100068FF65535205E41BFFFFFFFFE3FFFFFFFFFFFFFFFFFFFFFFFFFF0070FF01FF", map[string]float64{"hy:cabin": 10.5, "hy:outside": 1.5}},
		{"62B002E00000000FB100BBDC000000", map[string]float64{"hy:battery-v": 13.828}},
		// Sienna 2018 and CT 200h.
		{"610355555454", map[string]float64{"to:wheel-fr": 108.8, "to:wheel-fl": 108.8, "to:wheel-rr": 107.52, "to:wheel-rl": 107.52}},
		{"6198615859AA00608B5C", map[string]float64{"to:hv-a": -78.48}},
	} {
		var msg []byte
		fmt.Sscanf(c.reply, "%X", &msg)
		for id, want := range c.want {
			v := must(id)
			got := v.decode(split(v.mode, msg[1:], v.parts))
			if math.Abs(got-want) > 0.01 && !(math.IsNaN(got) && math.IsNaN(want)) {
				t.Errorf("%s = %v, want %v", id, got, want)
			}
		}
		// Too short must give nothing, and never crash.
		for id := range c.want {
			v := must(id)
			for n := 1; n < len(msg); n++ {
				v.decode(split(v.mode, msg[1:n], v.parts))
			}
		}
	}
	for reply, want := range map[string]int{"E00000000FB100BBDC000000": 48092, "D000000005A8000000000840": 3399, "": 0} {
		var d []byte
		fmt.Sscanf(reply, "%X", &d)
		if got := hyMileage(d); got != want {
			t.Errorf("%s: %d km, want %d", reply, got, want)
		}
	}
}

// Values in one reply are asked once.
func TestBlockIsAskedOnce(t *testing.T) {
	link := &byUnit{replies: map[uint32]map[string]string{
		0x7A0: {"22C00B": "62C00BFFFF0000B54A0100BD4F0100A54A0100B44D0100"},
		0x7C6: {"22B002": "62B002E00000000FB100BBDC000000"},
	}}
	r := NewReader(link)
	r.make = maker{name: "Kia"}
	c := Car{Maker: "Kia"}
	if err := r.detectPublic(&c, publicValues(r.make)); err != nil || len(c.Values) != 9 {
		t.Fatalf("%v %v", c.Values, err)
	}
	if n := len(slices.DeleteFunc(slices.Clone(link.asked), func(s string) bool { return !strings.HasPrefix(s, "7A0") })); n != 1 {
		t.Errorf("asked %d times: %v", n, link.asked)
	}
	var ids []string
	for _, v := range c.Values {
		ids = append(ids, v.ID)
	}
	groups := r.Groups(ids)
	if len(groups) != 2 || len(groups[0]) != 8 {
		t.Fatalf("%v", groups)
	}
	link.asked = nil
	got, err := r.Read(groups[0])
	if err != nil || len(got) != 8 || math.Abs(got[0].Value-2.496) > 0.01 || got[7].Value != 27 || len(link.asked) != 1 {
		t.Errorf("%+v %v %v", got, err, link.asked)
	}
	if km, err := r.mileage(nil); km != 48092 || err != nil {
		t.Errorf("%d km %v", km, err)
	}
}

// Toyota wants service 21, and only for what is on the list.
func TestService21(t *testing.T) {
	link := &byUnit{replies: map[uint32]map[string]string{0x7B0: {"2103": "610355555454"}, 0x7C4: {"2121": "617178"}}}
	c := Car{}
	r := NewReader(link)
	if err := r.detectPublic(&c, toyotaValues); err != nil || len(c.Values) != 4 {
		t.Errorf("%v %v", c.Values, err) // the reply of the climate belongs to another question
	}
	if got, err := r.Read([]string{"to:wheel-fr", "to:wheel-rl"}); err != nil || got[0].Value != 108.8 || math.Abs(got[1].Value-107.52) > 0.01 {
		t.Errorf("%+v %v", got, err)
	}
	for _, req := range [][]byte{{0x21}, {0x21, 0x01}, {0x21, 0xB0}, {0x21, 0x03, 0x00}} {
		if Allowed(req) {
			t.Errorf("% X is allowed", req)
		}
	}
}
