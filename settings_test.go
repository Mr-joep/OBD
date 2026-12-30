package main

import (
	"os"
	"path/filepath"
	"testing"
)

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
