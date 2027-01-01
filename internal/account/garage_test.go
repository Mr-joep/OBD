package account

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"canmon/internal/obd"
)

var misfire = obd.FaultReport{Faults: []obd.Fault{{Unit: "Engine", Code: "P0300", Kind: "Stored", Text: "Misfires"}}, Clean: []string{"Airbag"}}

// A Garage without an account, that joins one later.
func TestGarageWithoutAccount(t *testing.T) {
	w, s, open := setup(t)
	a := open()
	if st := a.Status(vin, true); !st.CanSave || st.LoggedIn {
		t.Errorf("%+v", st)
	}
	if err := a.SaveCar(vin, "", golf); err != nil {
		t.Fatal(err)
	}
	a.AddFaults(vin, misfire, "")
	a.SetSettings(vin, json.RawMessage(`{"values":["01:0C"]}`))
	id := a.Status(vin, true).Current
	if err := a.AddNote(id, -1, " "); err == nil {
		t.Error("an empty note")
	}
	if err := a.AddNote(id, 9_000_000, ""); err == nil {
		t.Error("an impossible mileage")
	}
	time.Sleep(2 * time.Millisecond)
	if err := a.AddNote(id, 123456, "New oil"); err != nil {
		t.Fatal(err)
	}
	if err := a.RenameCar(id, "My Golf"); err != nil {
		t.Fatal(err)
	}
	a = Open(a.path, s.URL) // start the program again
	p, err := a.Page(id)
	if err != nil || p.Name != "My Golf" || p.Mileage != 123456 || p.URL != "" || p.Year != 2018 || len(p.History) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, e := range p.History {
		if e.Faults == nil || e.Units == nil || (e.Mileage == 123456) != (e.Note == "New oil") || (e.Mileage == -1) != (len(e.Faults) == 1) {
			t.Errorf("%+v", e)
		}
	}

	login(t, a)
	doSync(t, a)
	if len(w.rows["cars"]) != 1 || len(w.rows["events"]) != 2 || len(w.rows["settings"]) != 1 || a.Status("", false).Waiting != 0 {
		t.Errorf("not everything went along: %+v", w.rows)
	}
	if p, _ := a.Page(id); p.URL == "" || p.Mileage != 123456 || len(p.History) != 2 {
		t.Errorf("%+v", p)
	}

	// Another laptop sees the history, also one that ran an older version.
	w.polls = 0
	b := open()
	login(t, b)
	doSync(t, b)
	b.s.Events, b.s.Whole = map[string]event{}, false
	doSync(t, b)
	p, _ = b.Page(id)
	if len(p.History) != 2 || p.Name != "My Golf" {
		t.Fatalf("%+v", p)
	}
	// It removes the line with the mileage, everywhere.
	for _, e := range p.History {
		if e.Mileage > 0 {
			b.RemoveEvent(e.ID)
		}
	}
	doSync(t, b)
	doSync(t, a)
	for _, x := range []*Account{a, b} {
		if p, _ := x.Page(id); len(p.History) != 1 || p.Mileage != -1 {
			t.Errorf("%+v", p)
		}
	}
	// Clearing is always a new line, even when the faults are the same.
	if added, _ := a.AddFaults(vin, misfire, "Cleared"); !added {
		t.Error("clearing is missing in the history")
	}
	a.DeleteCar(id)
	doSync(t, a)
	doSync(t, b)
	for _, x := range []*Account{a, b} {
		if st := x.Status(vin, true); len(st.Cars) != 0 || st.Waiting != 0 || len(x.s.Events) != 0 {
			t.Errorf("after deleting: %+v, %d events", st, len(x.s.Events))
		}
	}
}

// The car tells its own mileage, and better than somebody can type it.
func TestMileageOfCar(t *testing.T) {
	_, _, open := setup(t)
	a := open()
	a.SaveCar(vin, "", golf)
	id := a.Status(vin, true).Current
	a.AddNote(id, 999999, "")
	r := obd.FaultReport{Faults: []obd.Fault{{Unit: "Engine", Code: "P0300", Kind: "Stored", When: "2026-11-03 08:15", KM: 123100}}, KM: 123456}
	if added, err := a.AddFaults(vin, r, ""); !added || err != nil {
		t.Fatal(added, err)
	}
	p, _ := Open(a.path, "").Page(id)
	if p.Mileage != 123456 || !slices.ContainsFunc(p.History, func(e Event) bool { return e.Mileage == 123456 && len(e.Faults) == 1 && e.Faults[0].KM == 123100 }) {
		t.Errorf("%+v", p)
	}
	// Driving on with the same fault is not a new line, but the mileage counts.
	r.KM, r.Faults[0].KM, r.Faults[0].When = 123460, 123459, "2026-11-04 09:00"
	if added, _ := a.AddFaults(vin, r, ""); added {
		t.Error("the same fault twice")
	}
	if p, _ := a.Page(id); p.Mileage != 123460 || len(p.History) != 2 {
		t.Errorf("%+v", p)
	}
}

func TestHistoryLimit(t *testing.T) {
	_, _, open := setup(t)
	a := open()
	a.SaveCar(vin, "", golf)
	id := a.Status(vin, true).Current
	for i := 0; i < mostEvents+5; i++ {
		e := event{item: item{ID: newID()}, Car: id, Happened: time.Unix(int64(i), 0)}
		a.s.Events[e.ID] = e
	}
	a.prune()
	if h := a.history(id); len(h) != mostEvents || h[0].Happened.Unix() != mostEvents+4 {
		t.Errorf("%d lines", len(h))
	}
}
