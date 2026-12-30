package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecording(t *testing.T) {
	for _, id := range []string{"sim-elm", "sim-can"} {
		t.Run(id, func(t *testing.T) {
			a := &App{dir: t.TempDir()}
			files := func() int { l, _ := os.ReadDir(a.dir); return len(l) }
			read := func(n int) {
				for i := 0; i < n; i++ {
					if _, err := a.ReadValues([]string{"01:0C", "01:05"}); err != nil {
						t.Fatal(err)
					}
				}
				time.Sleep(60 * time.Millisecond) // some raw traffic
			}
			if _, err := a.StartRecording(); err == nil {
				t.Error("records without a connection")
			}
			if _, err := a.StartLive(id, 500000, false); err != nil {
				t.Fatal(err)
			}
			defer a.Stop()
			read(1)
			if files() != 0 {
				t.Error("saved before the recording was started")
			}
			if a.PauseRecording(true) != errNotRecording {
				t.Error("paused nothing")
			}
			file, err := a.StartRecording()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.StartRecording(); err == nil {
				t.Error("started twice")
			}
			size := func(ext string) int {
				b, _ := os.ReadFile(strings.TrimSuffix(file, filepath.Ext(file)) + ext)
				return strings.Count(string(b), "\n")
			}
			read(3)
			a.PauseRecording(true)
			read(5)
			a.PauseRecording(false)
			read(2)
			got, err := a.StopRecording()
			if err != nil || got != file {
				t.Errorf("%q %v", got, err)
			}
			if n := size(".csv"); n != 1+2*5 {
				t.Errorf("%d lines", n)
			}
			raw := size(".log")
			if (raw > 0) != (id == "sim-can") {
				t.Errorf("%d raw messages", raw)
			}
			read(2) // still connected, no longer saved
			if size(".csv") != 11 || size(".log") != raw {
				t.Error("saved after the recording was stopped")
			}
			// A second recording gets its own file; disconnecting completes it.
			second, err := a.StartRecording()
			if err != nil || second == file {
				t.Errorf("%q %v", second, err)
			}
			read(1)
			before := files()
			a.Stop()
			if b, _ := os.ReadFile(second); files() != before || len(b) < 30 {
				t.Errorf("second recording: %q", b)
			}
		})
	}
	a := &App{dir: t.TempDir()}
	a.StartLive("sim-elm", 500000, false)
	a.StartRecording()
	if file, err := a.StopRecording(); file != "" || err != nil {
		t.Errorf("%q %v", file, err)
	}
	if l, _ := os.ReadDir(a.dir); len(l) != 0 {
		t.Error("left an empty file")
	}
	a.Stop()
}
