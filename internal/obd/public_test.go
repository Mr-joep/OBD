package obd

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

// The replies come from real cars, out of the OBDb lists (CC BY-SA 4.0) and
// from a Golf 7 of 2018.
func TestPublicFormulas(t *testing.T) {
	for _, c := range []struct {
		id, data string
		want     float64
	}{
		{"vag:outside", "72", 7}, {"vag:battery-v", "28E5", 14.469}, {"vag:battery-a", "FFFFCA05", -13.819}, {"vag:battery-t", "30", 8},
		{"vag:battery-soc", "64", 100}, {"vag:wheel-fl", "009180", 14.5}, {"vag:wheel-fl", "009130", 14.5}, {"vag:wheel-fl", "385020", math.NaN()}, {"vag:wheel-fl", "0000FF", math.NaN()},
		{"ford:battery-v", "A4", 14.2}, {"ford:tyre-fl", "02FE", 2.6407}, {"ford:head", "15EB", 87.672}, {"ford:battery-t", "44", 28},
		{"mazda:oil", "24FE", 54.7}, {"mazda:tyre-fl", "A0", 2.1968},
	} {
		v, ok := find(c.id)
		var d []byte
		fmt.Sscanf(c.data, "%X", &d)
		if !ok || len(d) != v.parts[0].size {
			t.Fatalf("%s: %+v", c.id, v)
		}
		if got := v.calc(d); math.Abs(got-c.want) > 0.001 && !(math.IsNaN(got) && math.IsNaN(c.want)) {
			t.Errorf("%s %s = %v, want %v", c.id, c.data, got, c.want)
		}
	}
}

// byUnit answers per control unit; the others stay silent.
type byUnit struct {
	replies map[uint32]map[string]string
	net     Network
	asked   []string
}

func (b *byUnit) Request(req []byte) ([]byte, error) {
	return b.RequestTo(Unit{Request: 0x7E0}, req, 0)
}
func (b *byUnit) Close() error           { return nil }
func (b *byUnit) Network() Network       { return b.net }
func (b *byUnit) Units() ([]Unit, error) { return []Unit{{0x7E0, 0x7E8, false}}, nil }
func (b *byUnit) ScanTo(u Unit, req []byte) ([]byte, error) {
	return b.RequestTo(u, req, 0)
}
func (b *byUnit) RequestTo(u Unit, req []byte, size int) ([]byte, error) {
	if !Allowed(req) {
		return nil, ErrNotAllowed
	}
	b.asked = append(b.asked, fmt.Sprintf("%03X %X %d", u.Request, req, size))
	unit, ok := b.replies[u.Request]
	if !ok {
		return nil, ErrNoAnswer
	}
	s, ok := unit[fmt.Sprintf("%X", req)]
	if !ok {
		return nil, Refused{0x31}
	}
	var msg []byte
	fmt.Sscanf(s, "%X", &msg)
	return msg, nil
}

func TestDetectPublic(t *testing.T) {
	link := &byUnit{replies: map[uint32]map[string]string{
		0x7E0: {"220334": "62033415EB", "22054B": "62054BFF", "22DD01": "62DD0101E240"}, // oil life 255 is not plausible
		0x726: {"222813": "62281302FE", "222814": "6228140BB8", "22402A": "62402AA4"},
	}}
	r := NewReader(link)
	c := Car{Maker: "Ford"}
	if err := r.detectPublic(&c, fordValues); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, v := range c.Values {
		ids = append(ids, v.ID)
	}
	if want := []string{"ford:head", "ford:battery-v", "ford:tyre-fl"}; !slices.Equal(ids, want) {
		t.Errorf("%v, want %v", ids, want)
	}
	if !strings.Contains(c.note([]namedUnit{{}}), "public lists") {
		t.Error("no warning")
	}
	// Each on its own, and without a promise how long the reply is.
	r.dids = maxDIDs
	if g := r.Groups(ids); len(g) != 3 {
		t.Errorf("%v", g)
	}
	link.asked = nil
	got, err := r.Read([]string{"ford:tyre-fl"})
	if err != nil || math.Abs(got[0].Value-2.6407) > 0.001 || link.asked[0] != "726 222813 0" {
		t.Errorf("%+v %v %v", got, err, link.asked)
	}
	// The mileage of a Ford comes from the engine.
	r.make = maker{name: "Ford"}
	if km, err := r.mileage(modulesOf(r.make)); km != 123456 || err != nil {
		t.Errorf("%d km %v", km, err)
	}

	// A control unit that is not there costs two questions, not one per value.
	link.replies, link.asked = nil, nil
	c = Car{}
	if err := r.detectPublic(&c, vagUnitValues); err != nil || len(c.Values) != 0 || len(link.asked) != 8 {
		t.Errorf("%v %v %v", c.Values, link.asked, err)
	}
	// Not on a car with 29-bit addresses.
	link.net.Extended, link.asked = true, nil
	if r.detectPublic(&c, fordValues); len(link.asked) != 0 {
		t.Errorf("%v", link.asked)
	}
}
