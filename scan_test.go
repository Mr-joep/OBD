package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"canmon/internal/scan"
	"canmon/internal/sim"
)

func TestScan(t *testing.T) {
	dir := t.TempDir()
	a := &App{dir: dir}
	o := scan.Options{Parked: true, Level: scan.Quick, State: scan.EngineOff}
	if _, err := a.StartScan(o); err == nil {
		t.Error("scans without a connection")
	}
	if _, err := a.StartLive("sim-can", 500000, true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.StartScan(o); !errors.Is(err, errLocked) {
		t.Errorf("listen only: %v", err)
	}
	for _, x := range []struct{ id, state string }{{"sim-parked", scan.EngineOff}, {"sim-idling", scan.Idle}} {
		if _, err := a.StartLive(x.id, 500000, false); err != nil {
			t.Fatal(err)
		}
		o.State = x.state
		if st, err := a.StartScan(o); err != nil || st.Open || !st.Rounds[len(st.Rounds)-1].Complete {
			t.Fatalf("%+v %v", st, err)
		}
	}
	a.Stop() // the scan stays
	km := 123456.0
	d := scan.Details{Car: scan.Car{Make: "Volkswagen", Model: "Golf 7", Year: 2018}, Dashboard: scan.Dashboard{Odometer: &km}}
	p, err := a.PreviewScan(d)
	if err != nil || len(p.Units) != 5 || p.Units[0].Answers < 20 || p.Units[0].Changing == 0 || len(p.Hidden) == 0 || !strings.Contains(p.Text, "123456") {
		t.Errorf("%+v %v", p.Units, err)
	}
	first, err := a.SaveScan(d)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.SaveScan(d)
	if err != nil || first == second {
		t.Errorf("%s %s %v", first, second, err)
	}
	file, err := os.Open(second)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	f, err := scan.Read(file)
	if err != nil || f.Adapter.Kind != "elm327" || f.Adapter.Version == "" || f.Car.VINStart != sim.ParkedVIN[:11] {
		t.Errorf("%+v %v", f, err)
	}
	if err := a.NewScan(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveScan(d); err == nil {
		t.Error("saved an empty scan")
	}
}
