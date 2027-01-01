package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"canmon/internal/sim"
)

func TestClearFaults(t *testing.T) {
	a := testApp(t)
	if _, err := a.StartLive("sim-parked", 500000, false); err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	if _, err := a.Car(); err != nil {
		t.Fatal(err)
	}
	s, _ := a.SaveCar("Test")
	if _, err := a.ClearFaults(""); err == nil {
		t.Error("cleared without permission")
	}
	p, err := a.PrepareClear()
	if err != nil || p.Token == "" || len(p.Clears) != 3 || len(p.Report.Faults) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, token := range []string{"", "wrong"} {
		if _, err := a.ClearFaults(token); err == nil {
			t.Errorf("cleared with %q", token)
		}
	}
	if _, err := a.ClearFaults(p.Token); err == nil {
		t.Error("a wrong attempt must end the permission")
	}
	p, _ = a.PrepareClear()
	a.cur.clear.until = time.Now().Add(-time.Second)
	if _, err := a.ClearFaults(p.Token); err == nil {
		t.Error("cleared with an old permission")
	}
	p, _ = a.PrepareClear()
	r, err := a.ClearFaults(p.Token)
	if err != nil || len(r.Gone) != 2 || r.Gone[0].Code != "P0300" || r.Gone[1].Code != "4207891" || len(r.Report.Faults) != 1 || len(r.Problems) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := a.ClearFaults(p.Token); err == nil {
		t.Error("cleared twice")
	}
	b, _ := os.ReadFile(p.File)
	text := string(b)
	for _, want := range []string{"Volkswagen", "P0300", "U0100", "Engine speed: 800 rpm", "Mileage: 123456 km", "4207891 | Active now | 2026-11-03 08:15 at 123100 km", "Cleared:", "Faults afterwards:"} {
		if !strings.Contains(text, want) {
			t.Errorf("the backup misses %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, sim.ParkedVIN) || strings.Contains(text, sim.ParkedVIN[11:]) {
		t.Error("the VIN is in the backup")
	}
	page, _ := a.CarPage(s.Current)
	if len(page.History) < 2 || !strings.Contains(page.History[0].Note, "P0300") {
		t.Errorf("%+v", page.History)
	}
}

func TestClearNotPossible(t *testing.T) {
	for id, why := range map[string]string{"sim-elm": "not ready"} {
		a := testApp(t)
		if _, err := a.StartLive(id, 500000, false); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Car(); err != nil {
			t.Fatal(err)
		}
		if p, err := a.PrepareClear(); err != nil || p.Token != "" || p.File != "" || !strings.Contains(p.Why, why) {
			t.Errorf("%s: %+v %v", id, p, err)
		}
		a.Stop()
	}
	// With the engine idling only the brakes, not the engine.
	b := testApp(t)
	if _, err := b.StartLive("sim-idling", 500000, false); err != nil {
		t.Fatal(err)
	}
	b.Car()
	p, err := b.PrepareClear()
	if err != nil || p.Token == "" || len(p.Clears) != 1 || p.Clears[0].Code != "4207891" {
		t.Errorf("%+v %v", p, err)
	}
	if r, err := b.ClearFaults(p.Token); err != nil || len(r.Gone) != 1 || len(r.Report.Faults) != 2 || len(r.Problems) != 0 {
		t.Errorf("%+v %v", r, err)
	}
	b.Stop()
	// No backup, no clearing.
	a := testApp(t)
	if _, err := a.StartLive("sim-parked", 500000, false); err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	a.Car()
	a.dir += "-gone"
	if p, err := a.PrepareClear(); err == nil || p.Token != "" {
		t.Errorf("%+v %v", p, err)
	}
}
