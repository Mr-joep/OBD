package obd_test

import (
	"math"
	"strings"
	"testing"

	"canmon/internal/can"
	"canmon/internal/monitor"
	"canmon/internal/obd"
	"canmon/internal/sim"
)

// The whole way through both adapters: long replies, of several control units.
func TestKia(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func() obd.Link{
		"ELM327": func() obd.Link {
			l, err := obd.NewELM(sim.NewKiaELM())
			if err != nil {
				t.Fatal(err)
			}
			return l
		},
		"CAN": func() obd.Link {
			var m *monitor.Monitor
			l := obd.NewCANLink(func(f can.Frame) error { return m.Send(f) })
			m = monitor.Start(sim.NewKiaBus(), nil, l.Deliver, func(monitor.Batch) {}, func(error) {})
			t.Cleanup(m.Stop)
			return l
		},
	} {
		l := open()
		t.Cleanup(func() { l.Close() })
		r := obd.NewReader(l)
		c, err := r.Detect()
		if err != nil || c.Maker != "Kia" || !strings.Contains(c.Note, "public lists") {
			t.Fatalf("%s: %q %q %v", name, c.Maker, c.Note, err)
		}
		want := map[string]float64{"hy:oil": 83.25, "hy:boost": 134.32, "hy:gearbox": 62, "hy:tyre-fl": 2.496, "hy:tyre-t-rr": 27, "hy:wheel-rr": 43,
			"hy:cabin": 10.5, "hy:battery-v": 13.828, "hy:hv-soc": 23, "hy:hv-v": 673.6, "hy:hv-health": 95.1, "hy:hv-shown": 61}
		ids := []string{"01:0C"}
		for _, v := range c.Values {
			if strings.HasPrefix(v.ID, "hy:") {
				ids = append(ids, v.ID)
			}
		}
		if len(ids) != 1+26 {
			t.Errorf("%s: %d values: %v", name, len(ids)-1, ids)
		}
		groups, seen := r.Groups(ids), 0
		if len(groups) != 10 { // the engine speed, and 9 replies
			t.Errorf("%s: %d groups", name, len(groups))
		}
		for _, g := range groups {
			got, err := r.Read(g)
			if err != nil {
				t.Fatalf("%s: %v %v", name, g, err)
			}
			for _, x := range got {
				if w, ok := want[x.ID]; ok {
					seen++
					if x.Error != "" || math.Abs(x.Value-w) > 0.01 {
						t.Errorf("%s: %+v, want %v", name, x, w)
					}
				}
			}
		}
		if seen != len(want) {
			t.Errorf("%s: %d of %d", name, seen, len(want))
		}
		if f, err := r.Faults(func(string) {}); err != nil || f.KM != 48092 || len(f.Faults) != 0 || len(f.Clean) < 6 {
			t.Errorf("%s: %+v %v", name, f, err)
		}
	}
}
