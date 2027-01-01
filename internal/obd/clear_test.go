package obd_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"canmon/internal/can"
	"canmon/internal/monitor"
	"canmon/internal/obd"
	"canmon/internal/sim"
)

func quiet(string) {}

// parkedReader is the parked car, with everything that was sent to it.
func parkedReaders(t *testing.T, running bool) map[string]func() (*obd.Reader, func() int) {
	return map[string]func() (*obd.Reader, func() int){
		"ELM327": func() (*obd.Reader, func() int) {
			port := sim.NewParkedELM(running)
			l, err := obd.NewELM(port)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { l.Close() })
			return obd.NewReader(l), func() int {
				n := 0
				for _, s := range port.Lines {
					if s == "04" || strings.HasPrefix(s, "14") {
						n++
					}
				}
				return n
			}
		},
		"CAN": func() (*obd.Reader, func() int) {
			bus := sim.NewParkedBus(running)
			sent := make(chan struct{}, 100)
			bus.Requests = func(b []byte) {
				if b[0] == 0x04 || b[0] == 0x14 {
					sent <- struct{}{}
				}
			}
			var m *monitor.Monitor
			l := obd.NewCANLink(func(f can.Frame) error { return m.Send(f) })
			m = monitor.Start(bus, nil, l.Deliver, func(monitor.Batch) {}, func(error) {})
			t.Cleanup(func() { l.Close(); m.Stop() })
			return obd.NewReader(l), func() int { return len(sent) }
		},
	}
}

// The date and mileage of a fault, and the mileage of the car.
func TestFaultMoments(t *testing.T) {
	t.Parallel()
	for name, open := range parkedReaders(t, false) {
		r, _ := open()
		rep, err := r.Faults(quiet)
		if s := rep.Service; len(s) != 6 || s["oil-days-left"] != 343 || s["inspection-days"] != 387 || s["inspection-days-left"] != -22 || s["inspection-km-left"] != 19400 {
			t.Errorf("%s: %v", name, s)
		}
		if err != nil || rep.KM != 123456 {
			t.Errorf("%s: %d km, %v", name, rep.KM, err)
		}
		n := 0
		for _, f := range rep.Faults {
			if f.Code == "4207891" {
				n++
				if f.When != "2026-11-03 08:15" || f.KM != 123100 {
					t.Errorf("%s: %+v", name, f)
				}
			} else if f.When != "" || f.KM != 0 {
				t.Errorf("%s: invented a moment: %+v", name, f)
			}
		}
		if n != 1 {
			t.Errorf("%s: %+v", name, rep.Faults)
		}
	}
}

// Values of the gateway, the brakes and the dashboard, next to live ones.
func TestOtherUnitsLive(t *testing.T) {
	t.Parallel()
	for name, open := range parkedReaders(t, false) {
		r, _ := open()
		c, err := r.Detect()
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]float64{"vag:outside": 7, "vag:inspection-days": 387, "vag:inspection-days-left": -22, "vag:inspection-km": 10600, "vag:inspection-km-left": 19400, "vag:oil-days": 387, "vag:oil-days-left": 343, "vag:battery-v": 12.4, "vag:battery-a": -3.5, "vag:battery-t": 11, "vag:battery-soc": 75, "vag:wheel-fl": 0, "vag:wheel-fr": 0, "vag:wheel-rl": 0}
		ids := []string{"01:0C"}
		for _, v := range c.Values {
			if strings.HasPrefix(v.ID, "vag:") {
				ids = append(ids, v.ID)
				if _, ok := want[v.ID]; !ok {
					t.Errorf("%s: %s is offered", name, v.ID) // the last wheel has the unknown scale
				}
			}
		}
		if len(ids) != 1+len(want) {
			t.Errorf("%s: %v", name, ids)
		}
		for _, g := range r.Groups(ids) {
			got, err := r.Read(g)
			if err != nil {
				t.Fatalf("%s: %v %v", name, g, err)
			}
			for _, x := range got {
				if w, ok := want[x.ID]; ok && (x.Error != "" || x.Value-w > 0.01 || w-x.Value > 0.01) {
					t.Errorf("%s: %+v, want %v", name, x, w)
				}
			}
		}
	}
}

func TestClear(t *testing.T) {
	t.Parallel()
	for name, open := range parkedReaders(t, false) {
		r, sent := open()
		if _, err := r.Clear([]string{"Engine"}); !errors.Is(err, obd.ErrNotReady) || sent() != 0 {
			t.Errorf("%s: cleared an unknown car: %v", name, err)
		}
		before, err := r.Faults(quiet)
		if err != nil {
			t.Fatal(err)
		}
		checks, off, err := r.ClearChecks(false)
		if err != nil || !off || len(checks) != 3 || !checks[0].OK || !checks[1].OK || !checks[2].OK || checks[2].Text != "12.5 V" {
			t.Errorf("%s: %+v %v", name, checks, err)
		}
		if freeze, err := r.FreezeFrame(); err != nil || len(freeze) != 3 || freeze[0].Text != "P0300" || freeze[1] != (obd.Item{Name: "Engine speed", Text: "800 rpm"}) {
			t.Errorf("%s: %+v %v", name, freeze, err)
		}
		if sent() != 0 {
			t.Errorf("%s: reading cleared something", name)
		}
		if problems, err := r.Clear([]string{"Engine"}); err != nil || len(problems) != 0 || sent() != 1 {
			t.Errorf("%s: %v %v, sent %d times", name, problems, err, sent())
		}
		after, err := r.Faults(quiet)
		has := func(r obd.FaultReport, code string) bool {
			return slices.ContainsFunc(r.Faults, func(f obd.Fault) bool { return strings.HasPrefix(f.Code, code) })
		}
		if err != nil || !has(before, "P0300") || has(after, "P0300") || !has(after, "U0100") {
			t.Errorf("%s: %+v, then %+v %v", name, before.Faults, after.Faults, err)
		}
		if len(before.Faults)-len(after.Faults) != 1 {
			t.Errorf("%s: other control units were touched too", name)
		}
	}
}

// With the engine running or the car moving, nothing may be sent at all.
func TestClearNotReady(t *testing.T) {
	t.Parallel()
	for name, open := range parkedReaders(t, true) {
		r, sent := open()
		r.Detect()
		if _, err := r.Clear([]string{"Engine"}); !errors.Is(err, obd.ErrNotReady) || sent() != 0 {
			t.Errorf("%s, engine running: %v, sent %d times", name, err, sent())
		}
	}
	l, port := elmLink(t) // drives
	r := obd.NewReader(l)
	r.Detect()
	if _, err := r.Clear([]string{"Engine"}); !errors.Is(err, obd.ErrNotReady) || slices.Contains(port.Lines, "04") {
		t.Errorf("while driving: %v", err)
	}
}

// The brakes can also be cleared while the engine idles, and nothing else is.
func TestClearModule(t *testing.T) {
	t.Parallel()
	for name, open := range parkedReaders(t, true) {
		r, sent := open()
		before, err := r.Faults(quiet)
		if err != nil {
			t.Fatal(err)
		}
		brakes := "Brakes, ABS and ESP (03)"
		if m := r.ClearModules(); !slices.Contains(m, brakes) || slices.Contains(m, "Airbag (15)") || slices.Contains(m, "Engine") {
			t.Errorf("%s: %v", name, m)
		}
		for _, names := range [][]string{nil, {"Airbag (15)"}, {"nothing"}, {"Engine"}, {"Engine", brakes}} {
			if _, err := r.Clear(names); !errors.Is(err, obd.ErrNotReady) || sent() != 0 {
				t.Errorf("%s: %q: %v, sent %d times", name, names, err, sent())
			}
		}
		if problems, err := r.Clear([]string{brakes}); err != nil || len(problems) != 0 || sent() != 1 {
			t.Errorf("%s: %q %v, sent %d times", name, problems, err, sent())
		}
		after, err := r.Faults(quiet)
		if err != nil || len(before.Faults)-len(after.Faults) != 1 || slices.ContainsFunc(after.Faults, func(f obd.Fault) bool { return f.Unit == brakes }) {
			t.Errorf("%s: %+v, then %+v %v", name, before.Faults, after.Faults, err)
		}
	}
}

func TestService(t *testing.T) {
	t.Parallel()
	for name, open := range parkedReaders(t, true) {
		r, sent := open()
		if _, err := r.Counters("inspection"); err == nil {
			t.Errorf("%s: an unknown car", name)
		}
		if _, err := r.Detect(); err != nil {
			t.Fatal(err)
		}
		old, err := r.Counters("inspection")
		if err != nil || len(old) != 2 || old[1].Value[0] != 1 || old[1].Value[1] != 0x83 {
			t.Fatalf("%s: %v %v", name, old, err)
		}
		// Only zero, or what was there before.
		for _, bad := range [][]obd.Counter{nil, {{ID: 0x22A6, Value: []byte{0, 1}}, {ID: 0x22A7, Value: []byte{0, 0}}}, {{ID: 0x2203, Value: []byte{0, 0}}, {ID: 0x22A7, Value: []byte{0, 0}}}} {
			if err := r.SetCounters(old, bad, obd.NeutralShop); !errors.Is(err, obd.ErrUnchanged) {
				t.Errorf("%s: %v: %v", name, bad, err)
			}
		}
		err = r.SetCounters(old, obd.Zero(old), obd.NeutralShop)
		if name == "CAN" { // it needs a workshop number, which goes in two messages
			if !errors.Is(err, obd.ErrUnchanged) || !strings.Contains(err.Error(), "ELM327") {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		now, err := r.Counters("inspection")
		if err != nil || !reflect.DeepEqual(now, obd.Zero(old)) {
			t.Errorf("%s: %v %v", name, now, err)
		}
		if err := r.SetCounters(now, old, obd.NeutralShop); err != nil { // put back
			t.Errorf("%s: %v", name, err)
		}
		if now, _ = r.Counters("inspection"); !reflect.DeepEqual(now, old) {
			t.Errorf("%s: %v, want %v", name, now, old)
		}
		// The oil change is locked here.
		oil, err := r.Counters("oil")
		if err != nil || len(oil) != 2 || len(oil[0].Value) != 3 {
			t.Fatalf("%s: %v %v", name, oil, err)
		}
		if err := r.SetCounters(oil, obd.Zero(oil), obd.NeutralShop); !errors.Is(err, obd.ErrUnchanged) || !strings.Contains(err.Error(), "login") {
			t.Errorf("%s: %v", name, err)
		}
		if sent() != 0 {
			t.Errorf("%s: cleared faults", name)
		}
	}
	// Whatever is asked of a link, only the counters can be written.
	l, _ := elmLink(t)
	for _, c := range []obd.Counter{{}, {ID: 0xF190, Value: []byte{0, 0}}, {ID: 0x2203, Value: []byte{0, 0, 0}}, {ID: 0x22A6}, {ID: 0x22A6, Value: []byte{0, 0, 0, 0}}} {
		if err := l.WriteCounter(c); err != obd.ErrNotAllowed {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// The adapter is pulled out: the program must not say that it worked.
func TestClearLost(t *testing.T) {
	t.Parallel()
	port := sim.NewParkedELM(false)
	l, err := obd.NewELM(port)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	r := obd.NewReader(l)
	r.Detect()
	port.BreakAt = "04"
	if _, err := r.Clear([]string{"Engine"}); !errors.Is(err, obd.ErrLost) {
		t.Errorf("%v", err)
	}
}
