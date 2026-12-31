package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecordings(t *testing.T) {
	a, dir := &App{}, t.TempDir()
	a.SetFolder(dir)
	if l, err := a.Recordings(); err != nil || l == nil || len(l) != 0 {
		t.Errorf("empty folder: %v %v", l, err)
	}
	for _, n := range []string{"2026-12-30 20.39.32.321.csv", "2026-12-31 14.11.13.068.log", "2020-01-01 10.00.00.000.CSV", "my drive.csv", "golf.obdscan"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Mkdir(filepath.Join(dir, "folder.csv"), 0o700)
	old := time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local)
	os.Chtimes(filepath.Join(dir, "my drive.csv"), old, old)
	l, err := a.Recordings()
	if err != nil || len(l) != 4 {
		t.Fatalf("%v %v", l, err)
	}
	if !l[0].Raw || l[0].Renamed || l[1].Name != "my drive.csv" || !l[1].Renamed || l[2].Raw || l[3].Renamed || l[3].Size != 1 {
		t.Errorf("%+v", l)
	}
}

func TestFolder(t *testing.T) {
	a := &App{}
	dir := t.TempDir()
	if got, err := a.SetFolder(dir); got != dir || err != nil {
		t.Errorf("%q %v", got, err)
	}
	if _, err := a.SetFolder("relative"); err == nil {
		t.Error("accepted a relative folder")
	}
	if got, _ := a.recordingsDir(); got != dir {
		t.Error("a refused folder replaced the good one")
	}
	gone := filepath.Join(dir, "gone")
	if _, err := a.SetFolder(gone); err == nil {
		t.Error("no error for a missing folder")
	}
	if err := a.connectAndRecord(t); err == nil {
		t.Error("recorded into a missing folder")
	}
	if _, err := os.Stat(gone); err == nil {
		t.Error("made the missing folder")
	}
	a.StayAwake()
}

func (a *App) connectAndRecord(t *testing.T) error {
	if _, err := a.StartLive("sim-elm", 500000, false); err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	_, err := a.StartRecording()
	return err
}
