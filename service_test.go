package main

import (
	"os"
	"strings"
	"testing"
)

func TestResetService(t *testing.T) {
	a := testApp(t)
	if _, err := a.StartLive("sim-idling", 500000, false); err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	if _, err := a.Car(); err != nil {
		t.Fatal(err)
	}
	s, _ := a.SaveCar("Test")
	for _, kind := range []string{"", "brakes"} {
		if _, err := a.PrepareService(kind); err == nil {
			t.Errorf("%q is a service", kind)
		}
	}
	if a.ResetService("", 12345) == nil || a.UndoService(12345) == nil {
		t.Error("without permission")
	}
	p, err := a.PrepareService("inspection")
	if err != nil || p.Token == "" || len(p.Checks) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	if a.ResetService("wrong", 12345) == nil || a.ResetService(p.Token, 12345) == nil {
		t.Error("a wrong attempt must end the permission")
	}
	for _, shop := range []int{0, -1, 100000} {
		p, _ = a.PrepareService("inspection")
		if err := a.ResetService(p.Token, shop); err == nil || !strings.Contains(err.Error(), "workshop number") {
			t.Errorf("%d: %v", shop, err)
		}
	}
	p, _ = a.PrepareService("inspection")
	if err := a.ResetService(p.Token, 12345); err != nil {
		t.Fatal(err)
	}
	if a.ResetService(p.Token, 12345) == nil {
		t.Error("reset twice")
	}
	if r, err := a.Faults(); err != nil || r.Service["inspection-days"] != 0 || r.Service["inspection-days-left"] != 365 || r.Service["oil-days"] != 387 {
		t.Errorf("%v %v", r.Service, err)
	}
	if err := a.UndoService(12345); err != nil {
		t.Fatal(err)
	}
	if r, _ := a.Faults(); r.Service["inspection-days"] != 387 {
		t.Errorf("%v", r.Service)
	}
	if a.UndoService(12345) == nil {
		t.Error("undone twice")
	}
	b, _ := os.ReadFile(p.File)
	for _, want := range []string{"Inspection", "22A7: 0183", "Last change:", "Reset.", "old values are back"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the file misses %q:\n%s", want, b)
		}
	}
	if page, _ := a.CarPage(s.Current); !strings.Contains(page.History[len(page.History)-1].Note+page.History[0].Note+page.History[1].Note, "service reset") {
		t.Errorf("%+v", page.History)
	}
	// Locked in this car: say so, and change nothing.
	p, err = a.PrepareService("oil")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ResetService(p.Token, 12345); err == nil || !strings.Contains(err.Error(), "nothing was changed") || !strings.Contains(err.Error(), "login") {
		t.Errorf("%v", err)
	}
}
