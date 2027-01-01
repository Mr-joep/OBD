package obd

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The replies come from real cars, out of the OBDb lists (CC BY-SA 4.0) and
// from a Golf 7 of 2018.
func TestPublicFormulas(t *testing.T) {
	for _, c := range []struct {
		id, data string
		want     float64
	}{
		{"vag:outside", "72", 7}, {"vag:inspection-days-left", "016D0183", -22}, {"vag:inspection-km-left", "012C006A", 19400}, {"vag:inspection-days-left", "00000183", math.NaN()}, {"vag:battery-v", "28E5", 14.469}, {"vag:battery-a", "FFFFCA05", -13.819}, {"vag:battery-t", "30", 8},
		{"vag:battery-soc", "64", 100}, {"vag:wheel-fl", "009180", 14.5}, {"vag:wheel-fl", "009130", 14.5}, {"vag:wheel-fl", "385020", math.NaN()}, {"vag:wheel-fl", "0000FF", math.NaN()},
		{"ford:battery-v", "A4", 14.2}, {"ford:tyre-fl", "02FE", 2.6407}, {"ford:head", "15EB", 87.672}, {"ford:battery-t", "44", 28},
		{"mazda:oil", "24FE", 54.7}, {"mazda:tyre-fl", "A0", 2.1968},
	} {
		v, ok := find(c.id)
		var d []byte
		fmt.Sscanf(c.data, "%X", &d)
		if !ok || len(d) != size(v) {
			t.Fatalf("%s: %+v", c.id, v)
		}
		if got := v.calc(d); math.Abs(got-c.want) > 0.001 && !(math.IsNaN(got) && math.IsNaN(c.want)) {
			t.Errorf("%s %s = %v, want %v", c.id, c.data, got, c.want)
		}
	}
}

func size(v Value) (n int) {
	for _, p := range v.parts {
		n += p.size
	}
	return n
}

// The fuel pressure has the scale that agrees with the standard value, as read
// from a Caddy (0.005) and a Skoda Fabia (0.02).
func TestRailScale(t *testing.T) {
	for name, c := range map[string]struct {
		standard, id string
		replies      map[string]string
		want         float64
	}{
		"caddy":   {"01:23", "vag:rail", map[string]string{"0123": "412304A3", "22159F": "62159F5E43"}, 120.655},
		"fabia":   {"01:6D", "22:159F", map[string]string{"016D": "416D02000004B6280000000028", "22159F": "62159F17E3"}, 122.3},
		"unknown": {"01:0C", "", map[string]string{"22159F": "62159F17E3"}, 0},
	} {
		r := NewReader(&byUnit{replies: map[uint32]map[string]string{0: c.replies}})
		v, _ := find(c.standard)
		car := Car{VAG: true, Values: []Value{v}}
		if err := r.detectList(&car, []Value{must("22:159F"), must("vag:rail")}); err != nil {
			t.Fatal(err)
		}
		if c.id == "" {
			if len(car.Values) != 1 {
				t.Errorf("%s: %v", name, car.Values[1:])
			}
			continue
		}
		if len(car.Values) != 2 || car.Values[1].ID != c.id {
			t.Errorf("%s: %+v", name, car.Values)
			continue
		}
		if got, err := r.Read([]string{c.id}); err != nil || math.Abs(got[0].Value-c.want) > 0.1 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func must(id string) Value {
	v, ok := find(id)
	if !ok {
		panic(id)
	}
	return v
}

// later is busy a few times.
type later struct {
	byUnit
	busy int
}

func (l *later) RequestTo(u Unit, req []byte, size int) ([]byte, error) {
	if l.busy--; l.busy >= 0 {
		return nil, Refused{busy}
	}
	return l.byUnit.RequestTo(u, req, size)
}

func TestBusyUnit(t *testing.T) {
	link := &later{byUnit{replies: map[uint32]map[string]string{0x715: {"190209": "5902990000D409"}}}, 4}
	if fs, err := moduleFaults(link, Unit{0x715, 0x77F, false}, true); err != nil || len(fs) != 1 || fs[0].Code != "0212" {
		t.Errorf("%+v %v", fs, err)
	}
	link.busy = 1000
	if _, err := moduleFaults(link, Unit{0x715, 0x77F, false}, true); err == nil {
		t.Error("busy is not the same as no faults")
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

// slowPort is an ELM327 that gives up after "please wait", until it is told to
// wait longer. The control unit dies if it is asked again too soon, like the
// brakes of a Caddy.
type slowPort struct {
	lines   []string
	out     []byte
	patient bool
	dead    bool
}

func (p *slowPort) Write(b []byte) (int, error) {
	s := strings.TrimSpace(string(b))
	if s == "" {
		return len(b), nil
	}
	p.lines = append(p.lines, s)
	r := "OK"
	switch {
	case s == "ATZ":
		r = "ELM327 v1.4"
	case s == "ATAT0":
		p.patient = true
	case s == "ATAT1":
		p.patient = false
	case s == "0100":
		r = "7E8064100983B8013"
	case s == "190209" && !p.patient:
		r, p.dead = "7F1978", true
	case p.dead && !strings.HasPrefix(s, "AT"):
		r = "NO DATA"
	case s == "190209":
		r = "7F1978\r59029900012908"
	case s == "221800":
		r = "621800000080"
	}
	p.out = append(p.out, r+"\r\r>"...)
	return len(b), nil
}
func (p *slowPort) Read(b []byte) (int, error) {
	n := copy(b, p.out)
	p.out = p.out[n:]
	return n, nil
}
func (p *slowPort) Close() error { return nil }

func TestPleaseWait(t *testing.T) {
	p := &slowPort{}
	e, err := NewELM(p)
	if err != nil {
		t.Fatal(err)
	}
	e.units = []Unit{{0x7E0, 0x7E8, false}}
	fs, err := moduleFaults(e, Unit{0x715, 0x77F, false}, true)
	if err != nil || len(fs) != 1 || fs[0].Code != "0297" {
		t.Errorf("%v %v %q", fs, err, p.lines)
	}
	// Live values are quick again, and the control unit still answers.
	if _, err := e.RequestTo(Unit{0x715, 0x77F, false}, []byte{0x22, 0x18, 0x00}, 0); err != nil || p.patient {
		t.Errorf("%v %q", err, p.lines)
	}
}

// Values of a silent control unit must not slow down the rest.
func TestSilentUnitIsLeftAlone(t *testing.T) {
	link := &byUnit{}
	r := NewReader(link)
	for range 3 {
		got, err := r.Read([]string{"vag:wheel-fl"})
		if err != nil || got[0].Error == "" {
			t.Errorf("%+v %v", got, err)
		}
	}
	if len(link.asked) != 1 {
		t.Errorf("asked %v", link.asked)
	}
}

func TestSignature(t *testing.T) {
	if got := fmt.Sprintf("%X", shopRequest(NeutralShop)); got != "2EF198"+"0181C8F63039" || len(shopRequest(99999)) != 9 {
		t.Errorf("%s", got)
	}
	if got := fmt.Sprintf("%X", dateRequest(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))); got != "2EF199270101" {
		t.Errorf("%s", got)
	}
	r := NewReader(&byUnit{replies: map[uint32]map[string]string{0x714: {"22F199": "62F199180625", "22F198": "62F198" + "0181C8F63039"}}})
	if got := r.Signature(); got != "date 180625, number 0181C8F63039 (12345 123 12345)" {
		t.Errorf("%s", got)
	}
}

// Live values go on while the faults are read.
func TestReadAtTheSameTime(t *testing.T) {
	r := NewReader(&quietUnits{})
	var wg sync.WaitGroup
	for _, id := range []string{"vag:wheel-fl", "vag:outside", "vag:battery-v", "vag:cabin"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5000 {
				r.Read([]string{id})
				r.mu.Lock()
				clear(r.silent)
				r.mu.Unlock()
			}
		}()
	}
	wg.Wait()
}

type quietUnits struct{}

func (quietUnits) Request([]byte) ([]byte, error)              { return nil, ErrNoAnswer }
func (quietUnits) Close() error                                { return nil }
func (quietUnits) Units() ([]Unit, error)                      { return nil, nil }
func (quietUnits) RequestTo(Unit, []byte, int) ([]byte, error) { return nil, ErrNoAnswer }
