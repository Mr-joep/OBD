package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"canmon/internal/account"
)

// testApp has its own folder and its own Garage.
func testApp(t *testing.T) *App {
	return &App{dir: t.TempDir(), acc: account.Open(filepath.Join(t.TempDir(), "account.dat"), "http://127.0.0.1:1"), codes: account.OpenCodebook(filepath.Join(t.TempDir(), "codes.json"))}
}

func TestRecordings(t *testing.T) {
	a := testApp(t)
	if l, err := a.Recordings(); err != nil || l == nil || len(l) != 0 {
		t.Errorf("empty folder: %v %v", l, err)
	}
	csv := "\ufefftime,name,value,unit\n2026-12-31 00:00:00.000,Engine speed,800,rpm\n2026-12-31 00:01:30.000,Engine speed,900,rpm\n"
	for n, text := range map[string]string{"2026-12-30 20.39.32.321.csv": "x", "2026-12-31 14.11.13.068.log": "(1798722673.000000) can0 100#00\n(1798722675.000000) can0 100#00\n",
		"2020-01-01 10.00.00.000.CSV": "", "my drive.csv": csv, "golf.obdscan": "x"} {
		if err := os.WriteFile(filepath.Join(a.dir, n), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Mkdir(filepath.Join(a.dir, "folder.csv"), 0o700)
	l, err := a.Recordings()
	if err != nil || len(l) != 4 {
		t.Fatalf("%v %v", l, err)
	}
	if !l[0].Raw || l[0].Renamed || l[0].Seconds != 2 || l[1].Name != "my drive.csv" || !l[1].Renamed || l[1].Seconds != 90 ||
		l[1].Time != time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local).UnixMilli() || l[2].Raw || l[2].Seconds != -1 || l[3].Renamed || l[3].Seconds != -1 {
		t.Errorf("%+v", l)
	}

	for _, bad := range []string{"", " ", "a/b", `a\b`, "..", "a:b", "x?", "con", "dot.", "a\nb"} {
		if a.RenameRecording("my drive.csv", bad) == nil {
			t.Errorf("accepted the name %q", bad)
		}
	}
	if a.RenameRecording("my drive.csv", "2026-12-30 20.39.32.321") == nil {
		t.Error("replaced another recording")
	}
	for _, bad := range []string{`..\x.csv`, "../x.csv", "golf.obdscan", "missing.csv", `C:\x.csv`, "folder.csv", tagFile} {
		if a.RenameRecording(bad, "y") == nil || a.DeleteRecording(bad) == nil || a.SetRecordingCar(bad, "") == nil {
			t.Errorf("%q can be reached", bad)
		}
	}
	defer func(f func(string) error) { recycle = f }(recycle)
	gone := ""
	recycle = func(p string) error { gone = p; return nil }
	if err := a.DeleteRecording("my drive.csv"); err != nil || gone != filepath.Join(a.dir, "my drive.csv") {
		t.Errorf("%q %v", gone, err)
	}
}

// A recording knows its car, also after the car or the file gets another name.
func TestRecordingCar(t *testing.T) {
	a := testApp(t)
	if _, err := a.StartLive("sim-parked", 500000, false); err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	if _, err := a.Car(); err != nil {
		t.Fatal(err)
	}
	file, err := a.StartRecording()
	if err != nil {
		t.Fatal(err)
	}
	if a.RenameRecording(filepath.Base(file), "x") == nil {
		t.Error("renamed a running recording")
	}
	if _, err := a.ReadValues([]string{"01:0C"}); err != nil {
		t.Fatal(err)
	}
	s, err := a.SaveCar("") // halfway the recording
	if err != nil || s.Current == "" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := a.StopRecording(); err != nil {
		t.Fatal(err)
	}
	if err := a.RenameCar(s.Current, "Blue one"); err != nil {
		t.Fatal(err)
	}
	if err := a.RenameRecording(filepath.Base(file), "To work"); err != nil {
		t.Fatal(err)
	}
	l, _ := a.Recordings()
	if len(l) != 1 || l[0].Name != "To work.csv" || l[0].Car != s.Current || l[0].CarName != "Blue one" {
		t.Errorf("%+v", l)
	}
	a.SetRecordingCar("To work.csv", "")
	if l, _ := a.Recordings(); l[0].Car != "" || l[0].CarName != "" {
		t.Errorf("%+v", l)
	}
	if err := a.SetRecordingCar("To work.csv", s.Current); err != nil {
		t.Error(err)
	}
	if err := a.DeleteCar(s.Current); err != nil {
		t.Error(err)
	}
	if l, _ := a.Recordings(); l[0].Car != "" || l[0].CarName != "Blue one" {
		t.Errorf("the recording of a deleted car: %+v", l)
	}
}
