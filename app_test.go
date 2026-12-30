package main

import (
	"errors"
	"strings"
	"testing"

	"canmon/internal/can"
)

// TestLocks checks the locks in the program itself, not in the window.
func TestLocks(t *testing.T) {
	for _, c := range []struct {
		id                string
		listen            bool
		traffic, requests bool
	}{
		{"sim-can", true, true, false},
		{"sim-can", false, true, true},
		{"sim-elm", false, false, true},
	} {
		a := &App{}
		s, err := a.StartLive(c.id, 500000, c.listen, false)
		if err != nil {
			t.Fatal(err)
		}
		if s.Rights.Traffic != c.traffic || s.Rights.Requests != c.requests {
			t.Errorf("%+v: rights %+v", c, s.Rights)
		}
		if (a.cur.mon != nil) != c.traffic {
			t.Errorf("%+v: traffic lock", c)
		}
		_, e1 := a.Car()
		_, e2 := a.ReadValues([]string{"01:0C", "01:05"})
		_, e3 := a.Faults()
		_, e4 := a.Identify()
		for _, err := range []error{e1, e2, e3, e4} {
			if c.requests && err != nil || !c.requests && !errors.Is(err, errLocked) {
				t.Errorf("%+v: %v", c, err)
			}
		}
		if c.id == "sim-can" && c.listen {
			if err := a.cur.mon.Send(can.Frame{ID: 0x7E0, Len: 1}); err != can.ErrListenOnly {
				t.Errorf("listen-only bus accepted a frame: %v", err)
			}
		}
		a.Stop()
		if _, err := a.Faults(); err == nil {
			t.Error("works after stop")
		}
	}
	a := &App{}
	if _, err := a.StartLive("sim-elm", 500000, true, false); err == nil || !strings.Contains(err.Error(), "listen only") {
		t.Errorf("ELM327 in listen-only mode: %v", err)
	}
}
