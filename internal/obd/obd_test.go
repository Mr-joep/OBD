package obd_test

import (
	"errors"
	"reflect"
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
	c, _ := canLink(t)
	e, _ := elmLink(t)
	if e.Version != "ELM327 v1.5" {
		t.Errorf("version %q", e.Version)
	}
	for name, l := range map[string]obd.Link{"can": c, "elm": e} {
		t.Run(name, func(t *testing.T) {
			r := obd.NewReader(l)
			car, err := r.Detect()
			if err != nil || car.Maker != "Volkswagen" || car.Engine != "Simulated engine" || car.Checked || !car.Grouping || len(car.Values) != 22 {
				t.Fatalf("%+v, %v", car, err)
			}
			var ids []string
			for _, v := range car.Values {
				ids = append(ids, v.ID)
			}
			groups := r.Groups(ids)
			if len(groups) != 5 { // 15 PIDs and 5 identifiers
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
			for id, want := range map[string]float64{"01:05": 90, "01:42": 14.2, "22:11BD": 95, "22:1010": 100, "22:10E2": -3, "boost-map": 0.39} {
				if d := got[id] - want; len(got) != 22 || d > 0.051 || d < -0.051 {
					t.Errorf("%s = %v", id, got[id])
				}
			}
			if x := got["01:0C"]; x < 790 || x > 2810 {
				t.Errorf("engine speed %v", x)
			}
			if x := got["boost"]; x < -0.02 || x > 1.21 {
				t.Errorf("boost %v", x)
			}
			fs, err := obd.Faults(l)
			if err != nil || !reflect.DeepEqual(fs, []obd.Fault{{"P0300", "Stored", "Misfires in several cylinders"}, {"U0100", "Stored", "No communication with the engine control unit"}}) {
				t.Errorf("%v %v", fs, err)
			}
			info, err := obd.Identify(l)
			want := []obd.Item{{"VIN", "WVWZZZSIMULATED00"}, {"Part number", "SIM906018"}, {"Software version", "0001"},
				{"Hardware number", "SIM907309"}, {"Hardware version", "not available"}, {"System name", "Simulated engine"}, {"Calibration ID", "SIM-CALIBRATION"}}
			if err != nil || !reflect.DeepEqual(info, want) {
				t.Errorf("%v %v", info, err)
			}
		})
	}
}

func TestOnlyReadRequests(t *testing.T) {
	c, bus := canLink(t)
	e, port := elmLink(t)
	sent := 0
	bus.Requests = func([]byte) { sent++ }
	before := len(port.Lines)
	bad := [][]byte{nil, {}, {0x01}, {0x04}, {0x08, 1}, {0x09, 0x0A}, {0x10, 0x03}, {0x11, 0x01}, {0x14, 0xFF, 0xFF, 0xFF},
		{0x22, 0x01, 0x00}, {0x23, 0x11, 0}, {0x27, 0x01}, {0x2E, 0xF1, 0x90}, {0x2F, 1, 2}, {0x31, 1, 2}, {0x34, 0}, {0x35, 0}, {0x36, 1}, {0x3D, 1}, {0x22, 0xF1, 0x87, 0xF1}, {0x22, 0xF1, 0x87, 0xF1, 0x90}, {0x01, 1, 2, 3, 4, 5, 6, 7}, {0x22, 0x11, 0xF0, 0x11, 0xBD, 0x11, 0xCE, 0x11, 0xD7}}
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
			if obd.Allowed(req) && !strings.ContainsRune("\x01\x03\x07\x09\x0A\x22", rune(s)) {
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
