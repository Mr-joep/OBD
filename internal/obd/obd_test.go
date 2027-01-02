package obd_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"canmon/internal/can"
	"canmon/internal/monitor"
	"canmon/internal/obd"
	"canmon/internal/sim"
)

func canLink(t *testing.T) (obd.Link, *sim.Bus) {
	bus := sim.NewBus(false)
	var m *monitor.Monitor
	l := obd.NewCANLink(func(f can.Frame) error { return m.Send(f) })
	m = monitor.Start(bus, nil, l.Deliver, func(monitor.Batch) {}, func(error) {})
	t.Cleanup(func() { l.Close(); m.Stop() })
	return l, bus
}

func elmLink(t *testing.T) (*obd.ELM, *sim.ELM) {
	port := sim.NewELM()
	l, err := obd.NewELM(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, port
}

// Both adapters must give the same answers.
func TestBothLinks(t *testing.T) {
	t.Parallel()
	c, _ := canLink(t)
	e, _ := elmLink(t)
	if e.Version != "ELM327 v1.5" {
		t.Errorf("version %q", e.Version)
	}
	for name, l := range map[string]obd.Link{"can": c, "elm": e} {
		t.Run(name, func(t *testing.T) {
			r := obd.NewReader(l)
			car, err := r.Detect()
			if err != nil || car.Maker != "Volkswagen" || car.Model != "Golf 7" || car.Year != 2018 || car.Engine != "R4 1.5l TFSI" || !car.Checked || car.Note != "" || !car.Grouping || len(car.Values) != 100 {
				t.Fatalf("%+v, %v", car, err)
			}
			var ids []string
			for _, v := range car.Values {
				ids = append(ids, v.ID)
			}
			groups := r.Groups(ids)
			if len(groups) != 40 { // those of the engine together, the others one by one
				t.Errorf("%d groups: %q", len(groups), groups)
			}
			got := map[string]float64{}
			for _, g := range groups {
				rs, err := r.Read(g)
				if err != nil {
					t.Fatal(err)
				}
				for _, x := range rs {
					if x.Error != "" {
						t.Errorf("%s: %s", x.Name, x.Error)
					}
					got[x.ID] = x.Value
				}
			}
			for id, want := range map[string]float64{"01:05": 90, "01:42": 13.26, "01:6D": 169.4, "22:11BD": 95, "22:159F": 169.98, "22:10E2": 0,
				"vag:outside": 7, "vag:battery-v": 13.2, "vag:cabin": 21.5, "vag:inspection-km-left": 22000} {
				if d := got[id] - want; len(got) != 100 || d > 0.051 || d < -0.051 {
					t.Errorf("%s = %v", id, got[id])
				}
			}
			if x := got["01:0C"]; x < 790 || x > 2810 {
				t.Errorf("engine speed %v", x)
			}
			if x := got["boost"]; x < -0.02 || x > 1.21 {
				t.Errorf("boost %v", x)
			}
			if x := got["vag:wheel-fl"]; x < 20 || x > 100 {
				t.Errorf("wheel speed %v", x)
			}
			rep, err := r.Faults(func(string) {})
			if err != nil || len(rep.Faults) != 2 || len(rep.Clean) != 13 || rep.KM != 123456 {
				t.Fatalf("%+v %v", rep, err)
			}
			for i, want := range []obd.Fault{{Code: "9453073", When: "2026-05-02 17:40", KM: 122872}, {Code: "9456128", When: "2026-03-14 08:21", KM: 121987}} {
				if x := rep.Faults[i]; x.Unit != "Instrument cluster (17)" || x.Kind != "Stored" || x.Code != want.Code || x.When != want.When || x.KM != want.KM {
					t.Errorf("%+v", x)
				}
			}
			info, err := obd.Identify(l)
			want := []obd.Item{{"VIN", "WVWZZZAUZJW000000"}, {"Part number", "05E906018"}, {"Software version", "8018"},
				{"Hardware number", "05E907309"}, {"Hardware version", "H22"}, {"System name", "R4 1.5l TFSI"}, {"Calibration ID", "05E906018   8018"}}
			if err != nil || !reflect.DeepEqual(info, want) {
				t.Errorf("%v %v", info, err)
			}
		})
	}
}

func TestOnlyReadRequests(t *testing.T) {
	t.Parallel()
	c, bus := canLink(t)
	e, port := elmLink(t)
	sent := 0
	bus.Requests = func([]byte) { sent++ }
	before := len(port.Lines)
	bad := [][]byte{nil, {}, {0x01}, {0x04}, {0x08, 1}, {0x09, 0x0A}, {0x10, 0x03}, {0x11, 0x01}, {0x14, 0xFF, 0xFF, 0xFF},
		{0x22, 0x03, 0x00}, {0x23, 0x11, 0}, {0x27, 0x01}, {0x2E, 0xF1, 0x90}, {0x2F, 1, 2}, {0x31, 1, 2}, {0x34, 0}, {0x35, 0}, {0x36, 1}, {0x3D, 1}, {0x22, 0xF1, 0x87, 0xF1}, {0x22, 0xF1, 0x87, 0xF1, 0x90}, {0x01, 1, 2, 3, 4, 5, 6, 7}, {0x3E, 0x80}, {0x19, 0x01, 0xFF}, {0x19, 0x06, 1, 2, 3, 4}, {0x19, 0x04, 1, 2, 3, 0xFF}, {0x14, 0xFF, 0x00}, {0x18, 0x00, 0xFF, 0x00}, {0x3B, 1, 2}, {0x22, 0x11, 0xF0, 0x11, 0xBD, 0x11, 0xCE, 0x11, 0xD7}}
	for _, req := range bad {
		for _, l := range []obd.Link{c, e} {
			if _, err := l.Request(req); err != obd.ErrNotAllowed {
				t.Errorf("% X: %v", req, err)
			}
		}
	}
	if sent != 0 || len(port.Lines) != before {
		t.Error("a forbidden request reached the car")
	}
	// Whatever the first byte, only these services can ever pass.
	for s := 0; s < 256; s++ {
		for n := 1; n <= 4; n++ {
			req := make([]byte, n)
			req[0] = byte(s)
			if obd.Allowed(req) && !strings.ContainsRune("\x01\x03\x07\x09\x0A\x21\x22\x3E", rune(s)) {
				t.Errorf("service %02X is allowed", s)
			}
		}
	}
}

func TestELMRecoversAfterSilence(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	t.Parallel()
	l, port := elmLink(t)
	port.Mute = true
	if _, err := l.Request([]byte{0x01, 0x0C}); err == nil {
		t.Error("no error from a silent adapter")
	}
	port.Mute = false
	if _, err := l.Request([]byte{0x01, 0x0C}); err != nil {
		t.Errorf("after recovery: %v", err)
	}
	port.Close()
	if _, err := l.Request([]byte{0x01, 0x0C}); !errors.Is(err, obd.ErrLost) {
		t.Errorf("unplugged: %v", err)
	}
}

func TestCANSilenceAndStop(t *testing.T) {
	t.Parallel()
	l := obd.NewCANLink(func(can.Frame) error { return nil })
	if _, err := l.Request([]byte{0x03}); err != obd.ErrNoAnswer {
		t.Error(err)
	}
	time.AfterFunc(50*time.Millisecond, func() { l.Close() })
	begin := time.Now()
	if _, err := l.Request([]byte{0x03}); err != can.ErrClosed || time.Since(begin) > 500*time.Millisecond {
		t.Errorf("stop during a request: %v after %v", err, time.Since(begin))
	}
}

func TestCANLostPart(t *testing.T) {
	t.Parallel()
	var l *obd.CANLink
	f := func(b ...byte) {
		x := can.Frame{ID: 0x7E8, Len: 8}
		copy(x.Data[:], b)
		l.Deliver(x)
	}
	l = obd.NewCANLink(func(q can.Frame) error {
		if q.Data[0] == 2 {
			f(0x03, 0x41, 0x0C, 0x00)                      // reply to another tester
			f(0x10, 0x14, 0x49, 0x02, 0x01, 'W', 'V', 'W') // first part
		} else {
			f(0x22, 1, 2, 3, 4, 5, 6, 7) // part 1 never arrives
		}
		return nil
	})
	if m, err := l.Request([]byte{0x09, 0x02}); err == nil {
		t.Errorf("accepted a reply with a gap: % X", m)
	}
}

// checkCivic is a Honda: 29-bit IDs, four control units and data blocks.
func checkCivic(t *testing.T, l obd.Link) {
	r := obd.NewReader(l)
	car, err := r.Detect()
	if err != nil {
		t.Fatal(err)
	}
	if car.Maker != "Honda" || car.Model != "Civic Hybrid" || car.Year != 2008 || car.Note != "" || car.ECU != "37805-RMX-E040" ||
		!reflect.DeepEqual(car.Units, []string{"Engine", "Hybrid battery", "Electric motor", "Gearbox"}) {
		t.Errorf("%+v", car)
	}
	var ids []string
	for _, v := range car.Values {
		ids = append(ids, v.ID)
	}
	got := map[string]float64{}
	for _, g := range r.Groups(ids) {
		rs, err := r.Read(g)
		if err != nil {
			t.Fatalf("%q: %v", g, err)
		}
		for _, x := range rs {
			if x.Error != "" {
				t.Errorf("%s: %s", x.Name, x.Error)
			}
			got[x.ID] = x.Value
		}
	}
	for id, want := range map[string]float64{"honda:soc": 74, "honda:voltage": 167.44, "honda:current": 0.44, "honda:part1": 15,
		"honda:part11": 15.1, "honda:spread": 0.4, "honda:capacity": 19, "honda:temp3": 28, "honda:dcdc": 18, "01:05": 90} {
		if d := got[id] - want; d > 1e-6 || d < -1e-6 {
			t.Errorf("%s = %v, want %v", id, got[id], want)
		}
	}
	if _, ok := got["honda:part12"]; ok {
		t.Error("this battery has 11 parts")
	}
	rep, err := r.Faults(func(string) {})
	fs := rep.Faults
	if err != nil || len(fs) != 4 || fs[1] != (obd.Fault{Unit: "Hybrid battery", Code: "P0A7F", Kind: "Stored"}) {
		t.Errorf("%+v %v", fs, err)
	}
	info, err := r.Identify(func(string) {})
	if err != nil || len(info) != 6 || info[3] != (obd.Item{Name: "Control unit: Hybrid battery", Text: "1K101-RMX-E030"}) {
		t.Errorf("%+v %v", info, err)
	}
}

func TestCivicELM(t *testing.T) {
	t.Parallel()
	l, err := obd.NewELM(sim.NewCivicELM())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	checkCivic(t, l)
}

func TestCivicCAN(t *testing.T) {
	t.Parallel()
	var m *monitor.Monitor
	l := obd.NewCANLink(func(f can.Frame) error { return m.Send(f) })
	m = monitor.Start(sim.NewCivicBus(), nil, l.Deliver, func(monitor.Batch) {}, func(error) {})
	defer func() { l.Close(); m.Stop() }()
	checkCivic(t, l)
}

// A car from before CAN gives other replies to the same questions.
func TestOldCar(t *testing.T) {
	t.Parallel()
	l, err := obd.NewELM(sim.NewOldELM())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	r := obd.NewReader(l)
	car, err := r.Detect()
	if err != nil || car.Maker != "Toyota" || car.Grouping || len(car.Values) != 16 {
		t.Fatalf("%d values, %+v %v", len(car.Values), car, err)
	}
	rs, err := r.Read([]string{"01:05"})
	if err != nil || rs[0].Value != 90 {
		t.Errorf("%v %v", rs, err)
	}
	rep, err := r.Faults(func(string) {})
	fs := rep.Faults
	if err != nil || len(fs) != 4 || fs[3].Code != "P0442" || fs[0].Kind != "Stored" {
		t.Errorf("%+v %v", fs, err)
	}
}

// The Opel only reacts to questions for everyone, and has a second address.
func TestVivaro(t *testing.T) {
	bus := func(t *testing.T) obd.Link {
		var m *monitor.Monitor
		l := obd.NewCANLink(func(f can.Frame) error { return m.Send(f) })
		m = monitor.Start(sim.NewVivaroBus(), nil, l.Deliver, func(monitor.Batch) {}, func(error) {})
		t.Cleanup(func() { l.Close(); m.Stop() })
		return l
	}
	elm := func(t *testing.T) obd.Link {
		l, err := obd.NewELM(sim.NewVivaroELM())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	for name, link := range map[string]func(*testing.T) obd.Link{"can": bus, "elm": elm} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := obd.NewReader(link(t))
			car, err := r.Detect()
			if err != nil || car.Maker != "Opel" || car.Model != "Vivaro" || !car.PSA || car.ECU != "9697785380" || len(car.Units) != 1 {
				t.Fatalf("%+v %v", car, err)
			}
			var ids []string
			for _, v := range car.Values {
				ids = append(ids, v.ID)
			}
			got := map[string]float64{}
			for _, g := range r.Groups(ids) {
				rs, err := r.Read(g)
				if err != nil {
					t.Fatalf("%q %v", g, err)
				}
				for _, x := range rs {
					if x.Error != "" {
						t.Errorf("%s: %s", x.Name, x.Error)
					}
					got[x.ID] = x.Value
				}
			}
			for id, want := range map[string]float64{"01:05": 46, "01:85": 85.098, "22:D415": 47.26, "22:D446": 244.8, "psa:boost": -0.005,
				"22:D558": 16.2, "22:D497": 0.896, "22:D49C": 10000, "22:D4E3": -19.25, "22:D547": 0.954} {
				if d := got[id] - want; d > 0.001 || d < -0.001 {
					t.Errorf("%s = %v, want %v", id, got[id], want)
				}
			}
			rep, err := r.Faults(func(string) {})
			if err != nil || !reflect.DeepEqual(rep.Clean, []string{"Engine", "Steering assist"}) || len(rep.Faults) != 4 {
				t.Fatalf("%+v %v", rep, err)
			}
			for i, want := range []obd.Fault{
				{Unit: "Brakes, ABS and ESP", Code: "C0035-13", Kind: "Active now"},
				{Unit: "Brakes, ABS and ESP", Code: "U0100-87", Kind: "Stored"},
			} {
				if rep.Faults[i] != want {
					t.Errorf("%+v, want %+v", rep.Faults[i], want)
				}
			}
			if x := rep.Faults[3]; x != (obd.Fault{Unit: "Body control unit (BSI)", Code: "B1234", Kind: "Stored"}) {
				t.Errorf("%+v", x)
			}
			if x := rep.Faults[2]; x.Unit != "Airbag" || x.Kind != "Not read" {
				t.Errorf("%+v", x)
			}
			info, err := r.Identify(func(string) {})
			if err != nil || !slices.Contains(info, obd.Item{Name: "Control unit: Brakes, ABS and ESP", Text: "9812345680"}) {
				t.Errorf("%+v %v", info, err)
			}
		})
	}
}

// The scan may ask more, but nothing that changes something.
func TestOnlyReadInScan(t *testing.T) {
	t.Parallel()
	c, bus := canLink(t)
	e, port := elmLink(t)
	sent := 0
	bus.Requests = func([]byte) { sent++ }
	before := len(port.Lines)
	bad := [][]byte{nil, {}, {0x01}, {0x04}, {0x08, 1}, {0x10, 0x03}, {0x11, 0x01}, {0x14, 0xFF, 0xFF, 0xFF}, {0x19, 0x02}, {0x19, 0x04, 1}, {0x19, 0x42, 1}, {0x1A}, {0x21},
		{0x22, 0x01}, {0x22, 1, 2, 3}, {0x22, 1, 2, 3, 4, 5, 6, 7, 8}, {0x23, 0x11, 0}, {0x27, 0x01}, {0x28, 0}, {0x2E, 0xF1, 0x90}, {0x2F, 1, 2}, {0x30, 1}, {0x31, 1, 2}, {0x32, 1}, {0x34, 0}, {0x35, 0},
		{0x36, 1}, {0x37}, {0x3B, 1, 2}, {0x3D, 1}, {0x3E, 0x80}, {0x85, 2}, {0x18, 0x00, 0xFF, 0x00}}
	for _, req := range bad {
		for _, l := range []interface {
			ScanTo(obd.Unit, []byte) ([]byte, error)
		}{c.(*obd.CANLink), e} {
			if _, err := l.ScanTo(obd.Unit{}, req); err != obd.ErrNotAllowed {
				t.Errorf("% X: %v", req, err)
			}
		}
	}
	if sent != 0 || len(port.Lines) != before {
		t.Error("a forbidden request reached the car")
	}
	for s := 0; s < 256; s++ {
		for n := 1; n <= 8; n++ {
			for _, second := range []byte{0, 1, 2, 4, 6, 0xF1, 0xFF} {
				req := make([]byte, n)
				req[0] = byte(s)
				if n > 1 {
					req[1] = second
				}
				if obd.AllowedInScan(req) && !slices.Contains([]byte{0x01, 0x02, 0x03, 0x06, 0x07, 0x09, 0x0A, 0x17, 0x18, 0x19, 0x1A, 0x21, 0x22, 0x3E}, req[0]) {
					t.Errorf("% X is allowed", req)
				}
				if obd.Allowed(req) && !obd.AllowedInScan(req) {
					t.Errorf("% X is only allowed outside a scan", req)
				}
			}
		}
	}
	if obd.Allowed([]byte{0x22, 0x12, 0x34}) || obd.Allowed([]byte{0x06, 0x00}) || obd.Allowed([]byte{0x02, 0x00, 0x00}) {
		t.Error("the list for normal use has become longer")
	}
}

// A cheap copy that hangs on long requests and loses parts of long replies
// still reads everything, one by one.
func TestPoorELM(t *testing.T) {
	t.Parallel()
	for name, port := range map[string]*sim.ELM{"Volkswagen": sim.NewELM(), "Honda": sim.NewCivicELM()} {
		port.Poor = true
		l, err := obd.NewELM(port)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		r := obd.NewReader(l)
		car, err := r.Detect()
		if err != nil || car.Maker != name || car.Grouping || len(car.Values) < 20 || name == "Volkswagen" && len(car.Values) != 100 {
			t.Fatalf("%s: %+v %v", name, car, err)
		}
		var ids []string
		for _, v := range car.Values {
			ids = append(ids, v.ID)
		}
		for range 2 {
			for _, g := range r.Groups(ids) {
				rs, err := r.Read(g)
				if err != nil {
					t.Fatalf("%s %q: %v", name, g, err)
				}
				for _, x := range rs {
					if x.Error != "" {
						t.Errorf("%s %s: %s", name, x.Name, x.Error)
					}
				}
			}
		}
		rep, err := r.Faults(func(string) {})
		if err != nil || name == "Volkswagen" && (len(rep.Faults) != 2 || len(rep.Clean) != 13) {
			t.Errorf("%s: %+v %v", name, rep, err)
		}
		hung := 0
		for _, line := range port.Lines {
			if !strings.HasPrefix(line, "AT") && len(line) >= 14 {
				hung++
			}
		}
		if hung != 1 {
			t.Errorf("%s: %d requests that it hangs on", name, hung)
		}
	}
}

func TestSpeed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		speed      obd.Speed
		poor       bool
		want       string // part of the error
		grouping   bool
		mostInLine int // digits of a request
	}{
		{obd.Automatic, false, "", true, 14}, {"", false, "", true, 14}, {obd.Fast, false, "", true, 14},
		{obd.Slow, false, "", false, 7}, {obd.Slow, true, "", false, 7}, {obd.Fast, true, "Reading speed", false, 14},
	} {
		port := sim.NewELM()
		port.Poor = c.poor
		l, err := obd.NewELM(port)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		r := obd.NewReader(l)
		r.SetSpeed(c.speed)
		car, err := r.Detect()
		if c.want != "" {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%+v: %v", c, err)
			}
			continue
		}
		if err != nil || car.Grouping != c.grouping || len(car.Values) != 100 {
			t.Errorf("%+v: grouping %v, %d values, %v", c, car.Grouping, len(car.Values), err)
		}
		if _, err := r.Read([]string{"boost"}); err != nil { // of two parts
			t.Errorf("%+v: %v", c, err)
		}
		most := 0
		for _, line := range port.Lines {
			if !strings.HasPrefix(line, "AT") {
				most = max(most, len(line))
			}
		}
		if most < c.mostInLine || most > c.mostInLine+1 { // and the number of lines
			t.Errorf("%+v: the longest request has %d digits", c, most)
		}
	}
}
